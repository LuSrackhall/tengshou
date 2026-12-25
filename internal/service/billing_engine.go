package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/LuSrackhall/tengshou/internal/model"
	"github.com/LuSrackhall/tengshou/internal/store"
)

// Billing modes used by WI-03 service orchestration and UI/API contracts.
const (
	BillingModeWhole   = "whole"
	BillingModeMonthly = "monthly"
)

// BillingPeriod is one inclusive billing sub-period [Start, End] (YYYY-MM-DD).
type BillingPeriod struct {
	Start       string
	End         string
	PeriodIndex int
}

// ResolveBillingRules resolves contract_billing.rules_json → app_meta
// billing_rules_default → built-in defaults, returning effective rules and
// source ("global" or "contract"). Read-only.
func (s *Service) ResolveBillingRules(ctx context.Context, contractID string) (BillingRules, string, error) {
	return resolveBillingRulesFrom(ctx, s.rd, contractID)
}

func resolveBillingRulesFrom(ctx context.Context, rd *store.Reader, contractID string) (BillingRules, string, error) {
	base := DefaultBillingRules()
	raw, err := rd.GetMeta(ctx, billingRulesDefaultKey)
	if err != nil {
		return base, "", fmt.Errorf("读取全局计费规则: %w", err)
	}
	global, _, err := parseBillingRulesJSON(base, raw)
	if err != nil {
		return base, "", err
	}
	contractID = strings.TrimSpace(contractID)
	if contractID != "" {
		cb, err := rd.GetContractBilling(ctx, contractID)
		if err == nil {
			effective, _, err := parseBillingRulesJSON(global, cb.RulesJSON)
			return effective, "contract", err
		}
		if !errors.Is(err, store.ErrNotFound) {
			return base, "", fmt.Errorf("读取合同计费规则: %w", err)
		}
	}
	return global, "global", nil
}

// EffectiveBillingEnd computes the inclusive last billed day for a contract.
// Natural expiry always includes lease_end; early termination applies boundary
// to terminated_on and never exceeds lease_end.
func EffectiveBillingEnd(rules BillingRules, leaseEnd, terminatedOn string) (string, error) {
	end, err := parseBillingDate("到期日", leaseEnd)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(terminatedOn) == "" {
		return end.Format(billingDateLayout), nil
	}
	term, err := parseBillingDate("终止日", terminatedOn)
	if err != nil {
		return "", err
	}
	if term.After(end) {
		return end.Format(billingDateLayout), nil
	}
	if rules.Boundary == "head_tail" {
		return term.Format(billingDateLayout), nil
	}
	last := term.AddDate(0, 0, -1)
	if last.Before(end) {
		return last.Format(billingDateLayout), nil
	}
	return end.Format(billingDateLayout), nil
}

// SplitBillingPeriods splits the inclusive [start, end] interval into billing
// periods matching the active rule mode: calendar months for month+calendar
// (and day/night periods aligned by natural month), contract-month boundaries
// anchored at start for month+contract.
func SplitBillingPeriods(rules BillingRules, mode, start, end string) ([]BillingPeriod, error) {
	if mode != BillingModeWhole && mode != BillingModeMonthly {
		return nil, business("invalid_billing_mode", "生成方式 mode 无效（应为 whole / monthly）")
	}
	startDate, err := parseBillingDate("账单起始日", start)
	if err != nil {
		return nil, err
	}
	endDate, err := parseBillingDate("账单结束日", end)
	if err != nil {
		return nil, err
	}
	if endDate.Before(startDate) {
		return nil, business("invalid_billing_period", "结束日 %s 早于起始日 %s", end, start)
	}
	out := []BillingPeriod{}
	if mode == BillingModeWhole {
		return append(out, BillingPeriod{
			Start: startDate.Format(billingDateLayout), End: endDate.Format(billingDateLayout), PeriodIndex: 1,
		}), nil
	}
	if rules.Unit == "month" && rules.MonthBasis == "contract" {
		for _, seg := range contractMonthPeriods(startDate, endDate) {
			out = append(out, BillingPeriod{
				Start: seg.start.Format(billingDateLayout), End: seg.end.Format(billingDateLayout), PeriodIndex: len(out) + 1,
			})
		}
		return out, nil
	}
	for cursor := firstOfMonth(startDate); !cursor.After(endDate); cursor = cursor.AddDate(0, 1, 0) {
		monthEnd := lastOfMonth(cursor)
		segStart := startDate
		if cursor.After(segStart) {
			segStart = cursor
		}
		segEnd := endDate
		if monthEnd.Before(segEnd) {
			segEnd = monthEnd
		}
		out = append(out, BillingPeriod{
			Start: segStart.Format(billingDateLayout), End: segEnd.Format(billingDateLayout), PeriodIndex: len(out) + 1,
		})
	}
	return out, nil
}

// ComputeBillSnapshots computes one RuleSnapshot per period for the inclusive
// [start, end] interval with tail-difference absorption.
//
// Rules:
//   - mode == "whole": one snapshot whose TotalCents is the exact whole-period total.
//   - mode == "monthly": each non-final period uses its own rule calculation;
//     the final period absorbs so Σ periods + priorGeneratedCents == refTotalCents,
//     where refTotalCents is the one-shot calculation of [refStart, refEnd]
//     (callers pass [leaseStart, effectiveEnd] when generating through term end
//     so prior periods' rounding is absorbed; otherwise [start, end]).
func ComputeBillSnapshots(rules BillingRules, mode, start, end string, priorGeneratedCents int64, isTermination bool) ([]*RuleSnapshot, error) {
	if err := rules.Validate(); err != nil {
		return nil, err
	}
	periods, err := SplitBillingPeriods(rules, mode, start, end)
	if err != nil {
		return nil, err
	}
	ref, err := CalculateBill(rules, start, end, isTermination)
	if err != nil {
		return nil, err
	}
	out := make([]*RuleSnapshot, 0, len(periods))
	var allocated int64
	for i, p := range periods {
		isLast := i == len(periods)-1
		snap, err := CalculateBill(rules, p.Start, p.End, isTermination && isLast)
		if err != nil {
			return nil, err
		}
		if mode == BillingModeMonthly && isLast {
			target := ref.TotalCents - priorGeneratedCents - allocated
			applyTailAdjustment(snap, target)
		}
		allocated += snap.TotalCents
		out = append(out, snap)
	}
	return out, nil
}

// ComputeFinalPeriodSnapshot computes the standalone final-period snapshot for
// a contract's remaining interval [start, end] when earlier periods were
// already generated for [leaseStart, effectiveEnd] and sum to priorBilledCents.
func ComputeFinalPeriodSnapshot(rules BillingRules, leaseStart, start, end string, priorBilledCents int64, isTermination bool) (*RuleSnapshot, error) {
	snap, err := CalculateBill(rules, start, end, isTermination)
	if err != nil {
		return nil, err
	}
	ref, err := CalculateBill(rules, leaseStart, end, isTermination)
	if err != nil {
		return nil, err
	}
	applyTailAdjustment(snap, ref.TotalCents-priorBilledCents)
	return snap, nil
}

func applyTailAdjustment(snap *RuleSnapshot, target int64) {
	var lineSum int64
	for _, line := range snap.Lines {
		lineSum += line.AmountCents
	}
	if delta := target - lineSum; delta != 0 {
		snap.Lines = append(snap.Lines, BillDetailLine{
			Kind: "tail_adjustment", Label: "末期尾差吸收",
			AmountCents: delta,
		})
	}
	snap.TotalCents = target
}

// TerminationBillPlan computes the final-period [start, end] and snapshot for
// an early termination, honoring boundary and termination_prorate without
// acquiring any service lock. Used by WI-03 inside TerminateContract.
func TerminationBillPlan(rules BillingRules, leaseStart, leaseEnd, terminatedOn string, priorBilledCents int64) (BillingPeriod, *RuleSnapshot, error) {
	if err := rules.Validate(); err != nil {
		return BillingPeriod{}, nil, err
	}
	if strings.TrimSpace(terminatedOn) == "" {
		return BillingPeriod{}, nil, business("invalid_termination", "终止日期不能为空")
	}
	startDate, err := parseBillingDate("起租日", leaseStart)
	if err != nil {
		return BillingPeriod{}, nil, err
	}
	endStr, err := EffectiveBillingEnd(rules, leaseEnd, terminatedOn)
	if err != nil {
		return BillingPeriod{}, nil, err
	}
	endDate, _ := parseBillingDate("最后计费日", endStr)
	if endDate.Before(startDate) {
		return BillingPeriod{}, nil, business("invalid_billing_period", "退租最后计费日 %s 早于起租日 %s", endStr, leaseStart)
	}
	snap, err := ComputeFinalPeriodSnapshot(rules, leaseStart, leaseStart, endStr, priorBilledCents, true)
	if err != nil {
		return BillingPeriod{}, nil, err
	}
	return BillingPeriod{Start: startDate.Format(billingDateLayout), End: endStr, PeriodIndex: 1}, snap, nil
}

// DetailJSON marshals the full display breakdown (规则行 / 各段明细 / 合计) for
// bills.detail_json. Readers of detail_json depend only on the frozen JSON.
func (snap *RuleSnapshot) DetailJSON() (string, error) {
	lines := BillDetailLines(snap)
	raw, err := json.Marshal(lines)
	if err != nil {
		return "", fmt.Errorf("编码账单明细: %w", err)
	}
	return string(raw), nil
}

// SnapshotJSON marshals the frozen rule snapshot for bills.rule_snapshot_json.
func (snap *RuleSnapshot) SnapshotJSON() (string, error) {
	raw, err := json.Marshal(snap)
	if err != nil {
		return "", fmt.Errorf("编码规则快照: %w", err)
	}
	return string(raw), nil
}

// ParseBillDetailJSON parses stored detail_json without touching current
// configuration — existing bills depend only on their frozen snapshot/detail.
func ParseBillDetailJSON(detailJSON string) ([]BillDetailLine, error) {
	var lines []BillDetailLine
	if err := json.Unmarshal([]byte(detailJSON), &lines); err != nil {
		return nil, fmt.Errorf("解析账单明细 JSON: %w", err)
	}
	return lines, nil
}

// ParseRuleSnapshotJSON parses a stored rule_snapshot_json.
func ParseRuleSnapshotJSON(snapshotJSON string) (*RuleSnapshot, error) {
	var snap RuleSnapshot
	if err := json.Unmarshal([]byte(snapshotJSON), &snap); err != nil {
		return nil, fmt.Errorf("解析规则快照 JSON: %w", err)
	}
	return &snap, nil
}

// DetectContractRateCents scans contract data fields for rate prefill per
// REQ-014: keys rent / monthly_rent / daily_rent first, then money fields whose
// label contains 月租金 or 日租金; returns the first positive value in cents.
func DetectContractRateCents(data map[string]any, fields []model.FieldDefinition) (int64, bool) {
	for _, key := range []string{"rent", "monthly_rent", "daily_rent"} {
		if cents, ok := rateValueToCents(data[key]); ok {
			return cents, true
		}
	}
	for _, f := range fields {
		if f.Archived || f.Entity != model.FieldEntityContract {
			continue
		}
		if f.Type == model.FieldTypeMoney &&
			(strings.Contains(f.Label, "月租金") || strings.Contains(f.Label, "日租金")) {
			if cents, ok := rateValueToCents(data[f.Key]); ok {
				return cents, true
			}
		}
	}
	return 0, false
}

func rateValueToCents(raw any) (int64, bool) {
	if raw == nil {
		return 0, false
	}
	var yuan float64
	switch v := raw.(type) {
	case float64:
		yuan = v
	case int64:
		yuan = float64(v)
	case int:
		yuan = float64(v)
	case json.Number:
		f, err := v.Float64()
		if err != nil {
			return 0, false
		}
		yuan = f
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(v), 64)
		if err != nil {
			return 0, false
		}
		yuan = f
	default:
		return 0, false
	}
	if yuan <= 0 {
		return 0, false
	}
	cents := MoneyToCents(yuan)
	return cents, cents > 0
}
