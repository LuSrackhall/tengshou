package service

// WI-03 服务层编排与校验（REQ-002/009~014，AC-1/5~10）：
// 全局与合同级计费规则读写、账单生成/列表/详情/作废、rate_cents 预填与退租末期账单。
// 金额一律整数分，生成与作废均持有 s.writeLock() 并在单个 SQLite 事务内完成。
// 事务 SQL 助手见同包 bills_tx.go。

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/LuSrackhall/tengshou/internal/model"
	"github.com/LuSrackhall/tengshou/internal/store"
)

const (
	// ChangeEntityBill is the change_log entity for bills.
	ChangeEntityBill = "bill"
	// BillStatusGenerated marks an active bill.
	BillStatusGenerated = "generated"
	// BillStatusVoided marks a voided bill (number and snapshot retained).
	BillStatusVoided = "voided"

	billSeqKeyPrefix    = "billing_no_seq:"
	billSeqMax          = 999999
	billAllocRetries    = 5
	defaultGlobalSource = "builtin"
)

// BillingRulesInput is a partial update payload for billing rules. Nil fields
// are inherited from the current rules; JSON callers may also pass map[string]any.
type BillingRulesInput struct {
	Unit               *string          `json:"unit,omitempty"`
	MonthBasis         *string          `json:"month_basis,omitempty"`
	ProrateDenominator *string          `json:"prorate_denominator,omitempty"`
	Boundary           *string          `json:"boundary,omitempty"`
	DayToMonth         *DayToMonthRules `json:"day_to_month,omitempty"`
	DayToMonthEnabled  *bool            `json:"day_to_month_enabled,omitempty"`
	MonthDays          *int             `json:"month_days,omitempty"`
	TerminationProrate *bool            `json:"termination_prorate,omitempty"`
	RateCents          *int64           `json:"rate_cents,omitempty"`
}

// ContractBillingInput is the partial override payload for one contract's rules.
type ContractBillingInput struct {
	BillingRulesInput
}

// BillingRulesView wraps global billing rules and their configuration source
// ("global" once saved in app_meta, or "builtin" when unset).
type BillingRulesView struct {
	Rules  BillingRules `json:"rules"`
	Source string       `json:"source"`
}

// ContractBillingView describes the effective billing rules of a contract and
// whether they come from global defaults or contract-level override.
type ContractBillingView struct {
	ContractID   string       `json:"contract_id"`
	Rules        BillingRules `json:"rules"`
	Source       string       `json:"source"`
	PrefillCents int64        `json:"prefill_cents,omitempty"`
	PrefillFound bool         `json:"prefill_found"`
	// PrefillState 预填来源：contract_field / assets_monthly / assets_estimated /
	// assets_unconvertible（空 = 无来源，旧响应形态不变）。
	PrefillState string `json:"prefill_state,omitempty"`
	UpdatedAt    string `json:"updated_at,omitempty"`
}

// GenerateBillsInput is the payload for generating bills of one contract.
// Amounts are never accepted from callers; they are computed by the engine.
type GenerateBillsInput struct {
	ContractID           string         `json:"contract_id"`
	Mode                 string         `json:"mode"`
	Start                string         `json:"start,omitempty"`
	End                  string         `json:"end,omitempty"`
	RateCents            *int64         `json:"rate_cents,omitempty"`
	Rules                map[string]any `json:"rules,omitempty"`
	RuleOverrides        map[string]any `json:"rule_overrides,omitempty"`
	PersistRules         bool           `json:"persist_rules,omitempty"`
	SaveContractOverride bool           `json:"save_contract_override,omitempty"`
	Note                 string         `json:"note,omitempty"`
}

// BillView is the service-facing view of one bill with parsed detail lines and
// frozen rule snapshot. Reading a bill never re-reads current rule settings.
type BillView struct {
	ID           string           `json:"id"`
	ContractID   string           `json:"contract_id"`
	BillNo       string           `json:"bill_no"`
	PeriodIndex  int              `json:"period_index"`
	PeriodStart  string           `json:"period_start"`
	PeriodEnd    string           `json:"period_end"`
	AmountCents  int64            `json:"amount_cents"`
	Detail       []BillDetailLine `json:"detail"`
	RuleSnapshot RuleSnapshot     `json:"rule_snapshot"`
	Status       string           `json:"status"`
	Note         string           `json:"note"`
	CreatedAt    string           `json:"created_at"`
	UpdatedAt    string           `json:"updated_at"`
}

// BillList is a list wrapper with count for HTTP responses.
type BillList struct {
	Items []BillView `json:"items"`
	Total int        `json:"total"`
}

// GetBillingRules returns the current global billing rules (default rule set
// when app_meta billing_rules_default is unset).
func (s *Service) GetBillingRules(ctx context.Context) (BillingRulesView, error) {
	base := DefaultBillingRules()
	raw, err := s.rd.GetMeta(ctx, billingRulesDefaultKey)
	if err != nil {
		return BillingRulesView{}, fmt.Errorf("读取全局计费规则: %w", err)
	}
	rules, configured, err := parseBillingRulesJSON(base, raw)
	if err != nil {
		return BillingRulesView{}, err
	}
	source := "global"
	if !configured {
		source = defaultGlobalSource
	}
	return BillingRulesView{Rules: rules, Source: source}, nil
}

// UpdateBillingRules validates and persists global billing rules into
// app_meta.billing_rules_default. Partial updates merge onto stored rules.
// rate_cents=0 is allowed to represent "no default unit price configured"
// (callers then prefill or enter it per contract); negative values are rejected.
func (s *Service) UpdateBillingRules(ctx context.Context, in any) (BillingRulesView, error) {
	unlock := s.writeLock()
	defer unlock()

	base := DefaultBillingRules()
	raw, err := s.rd.GetMeta(ctx, billingRulesDefaultKey)
	if err != nil {
		return BillingRulesView{}, fmt.Errorf("读取全局计费规则: %w", err)
	}
	current, _, err := parseBillingRulesJSON(base, raw)
	if err != nil {
		return BillingRulesView{}, err
	}
	next, err := mergeBillingRulesInputStrict(current, in)
	if err != nil {
		return BillingRulesView{}, err
	}
	if next.RateCents <= 0 {
		return BillingRulesView{}, business("invalid_billing_rules", "默认单价 rate_cents 必须大于 0（单位：分）")
	}
	encoded, err := json.Marshal(next)
	if err != nil {
		return BillingRulesView{}, fmt.Errorf("编码全局计费规则: %w", err)
	}
	before := current
	_, err = s.txExec(ctx, func(conn *sql.Conn) (any, error) {
		if err := upsertAppMeta(ctx, conn, billingRulesDefaultKey, string(encoded)); err != nil {
			return nil, err
		}
		changes := billingRulesChanges(before, next)
		return nil, appendChangeLogTx(ctx, conn, s.newChangeLog(ctx,
			model.ChangeEntitySettings, billingRulesDefaultKey, model.ChangeActionUpdate,
			"更新全局计费规则默认配置", changes))
	})
	if err != nil {
		return BillingRulesView{}, err
	}
	return BillingRulesView{Rules: next, Source: "global"}, nil
}

// GetContractBilling returns the effective rules of one contract with its
// source ("global" or "contract") and REQ-014 rate prefill suggestion.
func (s *Service) GetContractBilling(ctx context.Context, contractID string) (ContractBillingView, error) {
	contract, err := s.getBillContract(ctx, contractID)
	if err != nil {
		return ContractBillingView{}, err
	}
	return s.contractBillingView(ctx, contract)
}

func (s *Service) contractBillingView(ctx context.Context, contract model.Contract) (ContractBillingView, error) {
	rules, source, err := resolveBillingRulesFrom(ctx, s.rd, contract.ID)
	if err != nil {
		return ContractBillingView{}, err
	}
	view := ContractBillingView{ContractID: contract.ID, Rules: rules, Source: source}
	prefill, err := s.contractRatePrefill(ctx, contract)
	if err != nil {
		return ContractBillingView{}, err
	}
	view.PrefillCents, view.PrefillFound, view.PrefillState = prefill.Cents, prefill.Found, prefill.State
	if cb, err := s.rd.GetContractBilling(ctx, contract.ID); err == nil {
		view.UpdatedAt = cb.UpdatedAt.UTC().Format(time.RFC3339Nano)
	} else if !errors.Is(err, store.ErrNotFound) {
		return ContractBillingView{}, fmt.Errorf("读取合同计费规则: %w", err)
	}
	return view, nil
}

// UpdateContractBilling merges a partial override onto current global defaults,
// persists a full BillingRules JSON document into contract_billing (with column
// rate_cents equal to rules_json.rate_cents) and returns source="contract".
func (s *Service) UpdateContractBilling(ctx context.Context, contractID string, in any) (ContractBillingView, error) {
	unlock := s.writeLock()
	defer unlock()

	contract, err := s.getBillContract(ctx, contractID)
	if err != nil {
		return ContractBillingView{}, err
	}
	beforeView, err := s.contractBillingView(ctx, contract)
	if err != nil {
		return ContractBillingView{}, err
	}
	globalView, err := s.GetBillingRules(ctx)
	if err != nil {
		return ContractBillingView{}, err
	}
	merged, err := mergeBillingRulesInputStrict(globalView.Rules, in)
	if err != nil {
		return ContractBillingView{}, err
	}
	if merged.RateCents <= 0 {
		prefill, err := s.contractRatePrefill(ctx, contract)
		if err != nil {
			return ContractBillingView{}, err
		}
		if prefill.Found {
			merged.RateCents = prefill.Cents
		}
	}
	if err := merged.Validate(); err != nil {
		return ContractBillingView{}, err
	}
	now := model.Now().UTC().Format(time.RFC3339Nano)
	_, err = s.txExec(ctx, func(conn *sql.Conn) (any, error) {
		if err := saveContractOverrideTx(ctx, conn, contract.ID, merged); err != nil {
			return nil, err
		}
		return nil, appendChangeLogTx(ctx, conn, s.newChangeLog(ctx,
			model.ChangeEntityContract, contract.ID, model.ChangeActionUpdate,
			fmt.Sprintf("更新合同 %s 计费规则覆盖（单价 %s 元）", contract.ContractNo, moneySpan(merged.RateCents)),
			billingRulesChanges(beforeView.Rules, merged)))
	})
	if err != nil {
		return ContractBillingView{}, err
	}
	return ContractBillingView{
		ContractID: contract.ID, Rules: merged, Source: "contract",
		PrefillCents: beforeView.PrefillCents, PrefillFound: beforeView.PrefillFound,
		PrefillState: beforeView.PrefillState, UpdatedAt: now,
	}, nil
}

// ResetContractBilling removes a contract's override so it inherits global rules.
func (s *Service) ResetContractBilling(ctx context.Context, contractID string) (ContractBillingView, error) {
	unlock := s.writeLock()
	defer unlock()

	contract, err := s.getBillContract(ctx, contractID)
	if err != nil {
		return ContractBillingView{}, err
	}
	_, err = s.txExec(ctx, func(conn *sql.Conn) (any, error) {
		if _, err := conn.ExecContext(ctx,
			`DELETE FROM contract_billing WHERE contract_id = ?`, contract.ID); err != nil {
			return nil, fmt.Errorf("清除合同计费规则覆盖: %w", err)
		}
		return nil, appendChangeLogTx(ctx, conn, s.newChangeLog(ctx,
			model.ChangeEntityContract, contract.ID, model.ChangeActionUpdate,
			fmt.Sprintf("恢复合同 %s 继承全局计费规则", contract.ContractNo), nil))
	})
	if err != nil {
		return ContractBillingView{}, err
	}
	return s.contractBillingView(ctx, contract)
}

// GenerateBills generates one whole-period bill (mode=whole, default) or a
// monthly batch (mode=monthly) for a contract. lease_start/lease_end must be
// present and ordered; the requested [start, end] must fall inside the
// contract's effective billing interval [lease_start, effectiveEnd] (for
// terminated contracts effectiveEnd applies boundary and never exceeds
// lease_end). Duplicate generated periods, bill_no allocation, insertion and
// audit logging happen under s.writeLock() in a single SQLite transaction.
func (s *Service) GenerateBills(ctx context.Context, in GenerateBillsInput) ([]BillView, error) {
	unlock := s.writeLock()
	defer unlock()

	contract, err := s.getBillContract(ctx, in.ContractID)
	if err != nil {
		return nil, err
	}
	leaseStart, leaseEnd, err := normalizeContractLease(contract)
	if err != nil {
		return nil, err
	}
	mode := strings.TrimSpace(in.Mode)
	if mode == "" {
		mode = BillingModeWhole
	}
	if mode != BillingModeWhole && mode != BillingModeMonthly {
		return nil, business("invalid_billing_mode", "生成方式 mode 无效（应为 whole / monthly）")
	}

	effective, source, err := resolveBillingRulesFrom(ctx, s.rd, contract.ID)
	if err != nil {
		return nil, err
	}
	overrideMap := map[string]any{}
	for k, v := range in.Rules {
		overrideMap[k] = v
	}
	for k, v := range in.RuleOverrides {
		overrideMap[k] = v
	}
	if in.RateCents != nil {
		overrideMap["rate_cents"] = *in.RateCents
	}
	if len(overrideMap) > 0 {
		effective, err = mergeBillingRulesMapStrict(effective, overrideMap)
		if err != nil {
			return nil, err
		}
	}
	if effective.RateCents <= 0 {
		prefill, err := s.contractRatePrefill(ctx, contract)
		if err != nil {
			return nil, err
		}
		if prefill.Found {
			effective.RateCents = prefill.Cents
		}
	}
	if err := effective.Validate(); err != nil {
		return nil, business("invalid_billing_rules", "未获取到有效单价，请手动填写（手填）计费单价 rate_cents（大于 0 的整数分）后再生成：%s", err.Error())
	}

	effectiveEnd, err := EffectiveBillingEnd(effective, leaseEnd, contract.TerminatedOn)
	if err != nil {
		return nil, business("invalid_lease_period", "%s", err.Error())
	}
	start, end, err := normalizeBillRange(in.Start, in.End, leaseStart, effectiveEnd)
	if err != nil {
		return nil, err
	}
	isTerminationContext := strings.TrimSpace(contract.TerminatedOn) != "" && end == effectiveEnd
	note := truncateRunes(strings.TrimSpace(in.Note), 500)

	existing, err := s.rd.ListBillsByContract(ctx, contract.ID)
	if err != nil {
		return nil, fmt.Errorf("读取合同已有账单: %w", err)
	}
	priorCents := int64(0)
	maxPeriodIndex := 0
	for _, b := range existing {
		if b.Status == BillStatusGenerated {
			priorCents += b.AmountCents
		}
		if b.PeriodIndex > maxPeriodIndex {
			maxPeriodIndex = b.PeriodIndex
		}
	}

	candidates, err := buildBillCandidates(
		effective, source, mode, leaseStart, effectiveEnd, start, end,
		priorCents, isTerminationContext)
	if err != nil {
		return nil, err
	}

	persistOverride := in.PersistRules || in.SaveContractOverride
	out := make([]BillView, 0, len(candidates))
	_, err = s.txExec(ctx, func(conn *sql.Conn) (any, error) {
		for i := range candidates {
			c := &candidates[i]
			exists, err := activeBillPeriodExistsTx(ctx, conn, contract.ID, c.PeriodStart, c.PeriodEnd)
			if err != nil {
				return nil, err
			}
			if exists {
				return nil, business("duplicate", "账单周期 [%s, %s] 已存在未作废账单，不可重复生成；如需重算请先作废原账单", c.PeriodStart, c.PeriodEnd)
			}
		}
		if persistOverride {
			if err := saveContractOverrideTx(ctx, conn, contract.ID, effective); err != nil {
				return nil, err
			}
		}
		nextIndex := maxPeriodIndex
		for i := range candidates {
			c := &candidates[i]
			nextIndex++
			var row *store.Bill
			for attempt := 0; attempt < billAllocRetries; attempt++ {
				billNo, err := nextBillNoTx(ctx, conn, c.PeriodStart)
				if err != nil {
					return nil, err
				}
				row, err = insertBillTx(ctx, conn, contract.ID, billNo, nextIndex,
					c.PeriodStart, c.PeriodEnd, c.AmountCents, c.DetailJSON, c.SnapshotJSON, note)
				if errors.Is(err, store.ErrDuplicateBillNo) {
					continue
				}
				if err != nil {
					return nil, err
				}
				break
			}
			if row == nil {
				return nil, fmt.Errorf("分配账单编号失败：连续 %d 次与已有号码冲突", billAllocRetries)
			}
			view, err := billViewFromRow(*row)
			if err != nil {
				return nil, err
			}
			out = append(out, view)
			summary := fmt.Sprintf("生成账单 %s：合同 %s，周期 %s～%s，金额 %s 元",
				view.BillNo, contract.ContractNo, view.PeriodStart, view.PeriodEnd, moneySpan(view.AmountCents))
			if err := appendChangeLogTx(ctx, conn, s.newChangeLog(ctx,
				ChangeEntityBill, view.ID, model.ChangeActionCreate, summary,
				billChanges(view))); err != nil {
				return nil, err
			}
		}
		return nil, nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// ListBills returns one contract's bills ordered newest period first. By
// default both generated and voided bills are returned with their status; pass
// includeVoided=false to return only generated bills.
func (s *Service) ListBills(ctx context.Context, contractID string, includeVoided ...bool) ([]BillView, error) {
	contract, err := s.getBillContract(ctx, contractID)
	if err != nil {
		return nil, err
	}
	keepVoided := true
	if len(includeVoided) > 0 && !includeVoided[0] {
		keepVoided = false
	}
	rows, err := s.rd.ListBillsByContract(ctx, contract.ID)
	if err != nil {
		return nil, fmt.Errorf("查询合同账单: %w", err)
	}
	out := make([]BillView, 0, len(rows))
	for _, r := range rows {
		if !keepVoided && r.Status != BillStatusGenerated {
			continue
		}
		v, err := billViewFromRow(r)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, nil
}

// ListContractBills returns a BillList wrapper (with count) for one contract.
func (s *Service) ListContractBills(ctx context.Context, contractID string, includeVoided ...bool) (BillList, error) {
	items, err := s.ListBills(ctx, contractID, includeVoided...)
	if err != nil {
		return BillList{}, err
	}
	return BillList{Items: items, Total: len(items)}, nil
}

// GetBill returns one bill by id, parsed purely from its stored detail_json and
// rule_snapshot_json (independent of subsequent rule changes).
func (s *Service) GetBill(ctx context.Context, id string) (BillView, error) {
	trimmed := strings.TrimSpace(id)
	if trimmed == "" {
		return BillView{}, business("not_found", "账单不存在")
	}
	row, err := s.rd.GetBill(ctx, trimmed)
	if err != nil {
		if isNotFound(err) {
			return BillView{}, business("not_found", "账单不存在")
		}
		return BillView{}, fmt.Errorf("查询账单: %w", err)
	}
	return billViewFromRow(row)
}

// VoidBill marks one generated bill voided, keeping its bill_no, detail lines
// and rule snapshot. Voided bills may be re-generated as new records.
func (s *Service) VoidBill(ctx context.Context, id string, note ...string) (BillView, error) {
	unlock := s.writeLock()
	defer unlock()

	trimmed := strings.TrimSpace(id)
	if trimmed == "" {
		return BillView{}, business("not_found", "账单不存在")
	}
	existing, err := s.rd.GetBill(ctx, trimmed)
	if err != nil {
		if isNotFound(err) {
			return BillView{}, business("not_found", "账单不存在")
		}
		return BillView{}, fmt.Errorf("查询账单: %w", err)
	}
	if existing.Status != BillStatusGenerated {
		return BillView{}, business("conflict", "账单 %s 已作废，不能重复作废", existing.BillNo)
	}
	voidNote := ""
	if len(note) > 0 {
		voidNote = truncateRunes(strings.TrimSpace(note[0]), 500)
	}
	now := model.Now().UTC().Format(time.RFC3339Nano)
	_, err = s.txExec(ctx, func(conn *sql.Conn) (any, error) {
		res, err := conn.ExecContext(ctx, `
			UPDATE bills SET status = ?, updated_at = ? WHERE id = ? AND status = ?`,
			BillStatusVoided, now, trimmed, BillStatusGenerated)
		if err != nil {
			return nil, fmt.Errorf("作废账单: %w", err)
		}
		n, _ := res.RowsAffected()
		if n == 0 {
			return nil, business("conflict", "账单 %s 已作废，不能重复作废", existing.BillNo)
		}
		summary := fmt.Sprintf("作废账单 %s（周期 %s～%s，金额 %s 元，号码与快照保留）",
			existing.BillNo, existing.PeriodStart, existing.PeriodEnd, moneySpan(existing.AmountCents))
		if voidNote != "" {
			summary += "；备注：" + voidNote
		}
		return nil, appendChangeLogTx(ctx, conn, s.newChangeLog(ctx,
			ChangeEntityBill, existing.ID, model.ChangeActionUpdate, summary,
			[]model.FieldChange{{Field: "status", Label: "状态", Old: "已生成", New: "已作废"}}))
	})
	if err != nil {
		return BillView{}, err
	}
	return s.GetBill(ctx, existing.ID)
}

// VoidBillWithConfirm voids a bill only when confirm is true (MCP destructive
// operation gate, REQ-013 / package 3).
func (s *Service) VoidBillWithConfirm(ctx context.Context, id string, confirm bool, note ...string) (BillView, error) {
	if !confirm {
		return BillView{}, business("confirm_required", "作废账单是破坏性操作，需要人工确认：请让用户确认后以 confirm=true 重试")
	}
	return s.VoidBill(ctx, id, note...)
}

// PrefillContractRateCents returns the suggested rate_cents scanned from the
// contract's money fields (REQ-014) or derived from the signed asset snapshots
// for assets-priced contracts, with ok=false when no source is available.
func (s *Service) PrefillContractRateCents(ctx context.Context, contractID string) (int64, bool, error) {
	contract, err := s.getBillContract(ctx, contractID)
	if err != nil {
		return 0, false, err
	}
	result, err := s.contractRatePrefill(ctx, contract)
	if err != nil {
		return 0, false, err
	}
	return result.Cents, result.Found, nil
}

func (s *Service) contractRatePrefill(ctx context.Context, contract model.Contract) (contractRatePrefillResult, error) {
	fields, err := s.rd.ListFieldDefinitions(ctx, model.FieldEntityContract, true)
	if err != nil {
		return contractRatePrefillResult{}, fmt.Errorf("读取合同字段定义: %w", err)
	}
	data := contract.Data
	if data == nil {
		data = map[string]any{}
	}
	if cents, ok := DetectContractRateCents(data, fields); ok {
		return contractRatePrefillResult{Cents: cents, Found: true, State: PrefillStateContractField}, nil
	}
	if contract.PricingMode == model.PricingModeAssets {
		return assetSnapshotRatePrefill(contract.Assets), nil
	}
	return contractRatePrefillResult{}, nil
}

func (s *Service) getBillContract(ctx context.Context, id string) (model.Contract, error) {
	trimmed := strings.TrimSpace(id)
	if trimmed == "" {
		return model.Contract{}, business("not_found", "合同不存在")
	}
	contract, err := s.rd.GetContract(ctx, trimmed)
	if err != nil {
		if isNotFound(err) {
			return model.Contract{}, business("not_found", "合同不存在")
		}
		return model.Contract{}, fmt.Errorf("查询合同: %w", err)
	}
	return contract, nil
}

func normalizeContractLease(contract model.Contract) (string, string, error) {
	if strings.TrimSpace(contract.LeaseStart) == "" || strings.TrimSpace(contract.LeaseEnd) == "" {
		return "", "", business("invalid_lease_period", "合同必须填写完整的租赁起租日（lease_start）与到期日（lease_end）后才能生成账单")
	}
	start, okStart := normalizeDate(contract.LeaseStart)
	end, okEnd := normalizeDate(contract.LeaseEnd)
	if !okStart || !okEnd || start == "" || end == "" {
		return "", "", business("invalid_lease_period", "合同起租日或到期日格式无效（应为 YYYY-MM-DD）")
	}
	if end < start {
		return "", "", business("invalid_lease_period", "租赁到期日 %s 早于起租日 %s", end, start)
	}
	return start, end, nil
}

func normalizeBillRange(inStart, inEnd, leaseStart, effectiveEnd string) (string, string, error) {
	if strings.TrimSpace(effectiveEnd) == "" || effectiveEnd < leaseStart {
		return "", "", business("invalid_billing_period",
			"合同最后计费日 %s 早于起租日 %s，无法生成账单（请检查退租日期与 boundary 设置）", effectiveEnd, leaseStart)
	}
	start := strings.TrimSpace(inStart)
	if start == "" {
		start = leaseStart
	} else {
		norm, ok := normalizeDate(start)
		if !ok || norm == "" {
			return "", "", business("invalid_billing_period", "账单起始日格式无效（应为 YYYY-MM-DD）：%s", inStart)
		}
		start = norm
	}
	end := strings.TrimSpace(inEnd)
	if end == "" {
		end = effectiveEnd
	} else {
		norm, ok := normalizeDate(end)
		if !ok || norm == "" {
			return "", "", business("invalid_billing_period", "账单结束日格式无效（应为 YYYY-MM-DD）：%s", inEnd)
		}
		end = norm
	}
	startDate, _ := time.Parse(billingDateLayout, start)
	endDate, _ := time.Parse(billingDateLayout, end)
	if endDate.Before(startDate) {
		return "", "", business("invalid_billing_period", "账单结束日 %s 早于起始日 %s", end, start)
	}
	if start < leaseStart || end > effectiveEnd {
		return "", "", business("invalid_billing_period",
			"生成区间 [%s, %s] 超出合同有效计费区间 [%s, %s]（已终止合同最后计费日受 boundary 与 lease_end 限制）",
			start, end, leaseStart, effectiveEnd)
	}
	return start, end, nil
}

type billCandidate struct {
	PeriodStart  string
	PeriodEnd    string
	AmountCents  int64
	DetailJSON   string
	SnapshotJSON string
}

func buildBillCandidates(
	rules BillingRules, source, mode, leaseStart, effectiveEnd, start, end string,
	priorGeneratedCents int64, isTerminationContext bool,
) ([]billCandidate, error) {
	if mode == BillingModeWhole {
		isTerm := isTerminationContext && end == effectiveEnd
		snap, err := CalculateBill(rules, start, end, isTerm)
		if err != nil {
			return nil, err
		}
		snap.Source = source
		return []billCandidate{makeBillCandidate(start, end, snap)}, nil
	}

	periods, err := monthlyPeriodsForRange(rules, leaseStart, start, end)
	if err != nil {
		return nil, err
	}
	if len(periods) == 0 {
		return nil, business("invalid_billing_period", "生成区间 [%s, %s] 未划分出任何账期", start, end)
	}

	ref, err := CalculateBill(rules, leaseStart, end, isTerminationContext && end == effectiveEnd)
	if err != nil {
		return nil, err
	}

	out := make([]billCandidate, 0, len(periods))
	var allocated int64
	for i, p := range periods {
		isLast := i == len(periods)-1
		isContractFinalPeriod := end == effectiveEnd
		snap, err := CalculateBill(rules, p.Start, p.End, isTerminationContext && isLast && isContractFinalPeriod)
		if err != nil {
			return nil, err
		}
		snap.Source = source
		// Tail absorption applies to the final period of a monthly batch, or
		// when generating the contract's final period alone after earlier bills
		// already exist (REQ-007). A standalone first/only period with no prior
		// bills keeps its normal rule amount.
		if isLast && isContractFinalPeriod && (len(periods) > 1 || priorGeneratedCents > 0) {
			target := ref.TotalCents - priorGeneratedCents - allocated
			applyTailAdjustment(snap, target)
		}
		allocated += snap.TotalCents
		out = append(out, makeBillCandidate(p.Start, p.End, snap))
	}
	return out, nil
}

func monthlyPeriodsForRange(rules BillingRules, leaseStart, start, end string) ([]BillingPeriod, error) {
	if rules.Unit != "month" || rules.MonthBasis != "contract" || start == leaseStart {
		return SplitBillingPeriods(rules, BillingModeMonthly, start, end)
	}
	// Contract-month boundaries are anchored at the contract's lease_start so
	// generating a later sub-range never shifts month boundaries.
	all, err := SplitBillingPeriods(rules, BillingModeMonthly, leaseStart, end)
	if err != nil {
		return nil, err
	}
	out := make([]BillingPeriod, 0, len(all))
	for _, p := range all {
		ps, pe := p.Start, p.End
		if pe < start {
			continue
		}
		if ps < start {
			ps = start
		}
		if pe > end {
			pe = end
		}
		if ps <= pe {
			out = append(out, BillingPeriod{Start: ps, End: pe})
		}
	}
	return out, nil
}

func makeBillCandidate(start, end string, snap *RuleSnapshot) billCandidate {
	detailJSON, _ := snap.DetailJSON()
	snapshotJSON, _ := snap.SnapshotJSON()
	return billCandidate{
		PeriodStart: start, PeriodEnd: end,
		AmountCents: snap.TotalCents, DetailJSON: detailJSON, SnapshotJSON: snapshotJSON,
	}
}

func billViewFromRow(r store.Bill) (BillView, error) {
	detail, err := ParseBillDetailJSON(r.DetailJSON)
	if err != nil {
		return BillView{}, err
	}
	if detail == nil {
		detail = []BillDetailLine{}
	}
	snap, err := ParseRuleSnapshotJSON(r.RuleSnapshotJSON)
	if err != nil {
		return BillView{}, err
	}
	return BillView{
		ID: r.ID, ContractID: r.ContractID, BillNo: r.BillNo,
		PeriodIndex: r.PeriodIndex, PeriodStart: r.PeriodStart, PeriodEnd: r.PeriodEnd,
		AmountCents: r.AmountCents, Detail: detail, RuleSnapshot: *snap,
		Status: r.Status, Note: r.Note,
		CreatedAt: r.CreatedAt.UTC().Format(time.RFC3339Nano),
		UpdatedAt: r.UpdatedAt.UTC().Format(time.RFC3339Nano),
	}, nil
}

func billChanges(view BillView) []model.FieldChange {
	return []model.FieldChange{
		{Field: "bill_no", Label: "账单编号", New: view.BillNo},
		{Field: "period_start", Label: "周期起始日", New: view.PeriodStart},
		{Field: "period_end", Label: "周期截止日", New: view.PeriodEnd},
		{Field: "amount_cents", Label: "账单金额（分）", New: strconv.FormatInt(view.AmountCents, 10)},
	}
}

func billingRulesChanges(before, after BillingRules) []model.FieldChange {
	if before == after {
		return nil
	}
	changes := []model.FieldChange{}
	add := func(key, label, oldV, newV string) {
		if oldV != newV {
			changes = append(changes, model.FieldChange{Field: key, Label: label, Old: oldV, New: newV})
		}
	}
	add("unit", "计费单位", before.Unit, after.Unit)
	add("month_basis", "月租口径", before.MonthBasis, after.MonthBasis)
	add("prorate_denominator", "折算分母", before.ProrateDenominator, after.ProrateDenominator)
	add("boundary", "退租边界", before.Boundary, after.Boundary)
	add("day_to_month.enabled", "日转月开关", strconv.FormatBool(before.DayToMonth.Enabled), strconv.FormatBool(after.DayToMonth.Enabled))
	add("day_to_month.month_days", "日转月天数", strconv.Itoa(before.DayToMonth.MonthDays), strconv.Itoa(after.DayToMonth.MonthDays))
	add("termination_prorate", "退租折算开关", strconv.FormatBool(before.TerminationProrate), strconv.FormatBool(after.TerminationProrate))
	add("rate_cents", "单价（分）", strconv.FormatInt(before.RateCents, 10), strconv.FormatInt(after.RateCents, 10))
	return changes
}

func mergeBillingRulesInputStrict(current BillingRules, in any) (BillingRules, error) {
	override, err := ruleOverrideMap(in)
	if err != nil {
		return current, err
	}
	return mergeBillingRulesMapStrict(current, override)
}

func ruleOverrideMap(in any) (map[string]any, error) {
	out := map[string]any{}
	switch v := in.(type) {
	case nil:
		return out, nil
	case json.RawMessage:
		if len(v) == 0 {
			return out, nil
		}
		if err := json.Unmarshal(v, &out); err != nil {
			return nil, business("invalid_billing_rules", "计费规则 JSON 格式无效：%s", err.Error())
		}
		return ruleOverrideMap(out)
	case []byte:
		return ruleOverrideMap(json.RawMessage(v))
	case BillingRulesInput:
		mergeBillingRulesInputMap(out, v)
		return out, nil
	case *BillingRulesInput:
		if v != nil {
			mergeBillingRulesInputMap(out, *v)
		}
		return out, nil
	case ContractBillingInput:
		mergeBillingRulesInputMap(out, v.BillingRulesInput)
		return out, nil
	case *ContractBillingInput:
		if v != nil {
			mergeBillingRulesInputMap(out, v.BillingRulesInput)
		}
		return out, nil
	case BillingRules:
		raw, err := json.Marshal(v)
		if err != nil {
			return nil, err
		}
		if err := json.Unmarshal(raw, &out); err != nil {
			return nil, err
		}
		return out, nil
	case map[string]any:
		for k, val := range v {
			if k == "rules" || k == "rule_overrides" || k == "override" {
				if sub, ok := val.(map[string]any); ok {
					for sk, sv := range sub {
						out[sk] = sv
					}
					continue
				}
				return nil, business("invalid_billing_rules", "%s 必须为对象", k)
			}
			out[k] = val
		}
		return out, nil
	default:
		raw, err := json.Marshal(in)
		if err != nil {
			return nil, business("invalid_billing_rules", "计费规则参数格式无效")
		}
		if err := json.Unmarshal(raw, &out); err != nil {
			return nil, business("invalid_billing_rules", "计费规则参数格式无效")
		}
		if sub, ok := out["rules"].(map[string]any); ok {
			for sk, sv := range sub {
				out[sk] = sv
			}
			delete(out, "rules")
		}
		return out, nil
	}
}

func mergeBillingRulesInputMap(dst map[string]any, in BillingRulesInput) {
	if in.Unit != nil {
		dst["unit"] = *in.Unit
	}
	if in.MonthBasis != nil {
		dst["month_basis"] = *in.MonthBasis
	}
	if in.ProrateDenominator != nil {
		dst["prorate_denominator"] = *in.ProrateDenominator
	}
	if in.Boundary != nil {
		dst["boundary"] = *in.Boundary
	}
	if in.TerminationProrate != nil {
		dst["termination_prorate"] = *in.TerminationProrate
	}
	if in.RateCents != nil {
		dst["rate_cents"] = *in.RateCents
	}
	d := map[string]any{}
	if in.DayToMonth != nil {
		d["enabled"] = in.DayToMonth.Enabled
		if in.DayToMonth.MonthDays != 0 {
			d["month_days"] = in.DayToMonth.MonthDays
		}
	}
	if in.DayToMonthEnabled != nil {
		d["enabled"] = *in.DayToMonthEnabled
	}
	if in.MonthDays != nil {
		d["month_days"] = *in.MonthDays
	}
	if len(d) > 0 {
		dst["day_to_month"] = d
	}
}

// mergeBillingRulesMapStrict applies a partial override with strict type
// checks, then validates enum/month_days values (and month_days bounds) via
// MergeBillingRules using a positive placeholder rate so a 0 rate_cents (unset
// global default) does not mask enum errors.
func mergeBillingRulesMapStrict(base BillingRules, override map[string]any) (BillingRules, error) {
	filtered := map[string]any{}
	for k, v := range override {
		switch k {
		case "unit", "month_basis", "prorate_denominator", "boundary",
			"termination_prorate", "rate_cents", "day_to_month":
			filtered[k] = v
		case "day_to_month_enabled":
			d := map[string]any{}
			if prev, ok := filtered["day_to_month"].(map[string]any); ok {
				for pk, pv := range prev {
					d[pk] = pv
				}
			}
			d["enabled"] = v
			filtered["day_to_month"] = d
		case "month_days":
			d := map[string]any{}
			if prev, ok := filtered["day_to_month"].(map[string]any); ok {
				for pk, pv := range prev {
					d[pk] = pv
				}
			}
			d["month_days"] = v
			filtered["day_to_month"] = d
		}
	}
	if rawDTM, ok := filtered["day_to_month"]; ok {
		switch dtm := rawDTM.(type) {
		case DayToMonthRules:
			filtered["day_to_month"] = map[string]any{"enabled": dtm.Enabled, "month_days": dtm.MonthDays}
		case *DayToMonthRules:
			if dtm == nil {
				delete(filtered, "day_to_month")
			} else {
				filtered["day_to_month"] = map[string]any{"enabled": dtm.Enabled, "month_days": dtm.MonthDays}
			}
		case json.RawMessage:
			var m map[string]any
			if err := json.Unmarshal(dtm, &m); err != nil {
				return base, business("invalid_billing_rules", "日转月配置 day_to_month 必须为对象")
			}
			filtered["day_to_month"] = m
		}
	}
	// Validate types and enum values on a copy that has a positive rate first,
	// then apply an explicitly supplied rate_cents (0 allowed for global default).
	rateRaw, hasRate := filtered["rate_cents"]
	delete(filtered, "rate_cents")
	probe := base
	if probe.RateCents <= 0 {
		probe.RateCents = 1
	}
	merged, err := MergeBillingRules(probe, filtered)
	if err != nil {
		return base, err
	}
	if hasRate {
		n, err := parseRuleInt64(rateRaw)
		if err != nil {
			return base, business("invalid_billing_rules", "单价 rate_cents 必须为整数分")
		}
		merged.RateCents = n
	} else {
		merged.RateCents = base.RateCents
	}
	if merged.RateCents < 0 {
		return base, business("invalid_billing_rules", "单价 rate_cents 不能为负数")
	}
	return merged, nil
}
