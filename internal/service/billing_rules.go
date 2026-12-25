package service

import (
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

const billingRulesDefaultKey = "billing_rules_default"

// BillingRules is the full set of configurable billing options. All money is
// stored in integer cents; no float arithmetic is used to compute amounts.
type BillingRules struct {
	Unit               string          `json:"unit"`
	MonthBasis         string          `json:"month_basis"`
	ProrateDenominator string          `json:"prorate_denominator"`
	Boundary           string          `json:"boundary"`
	DayToMonth         DayToMonthRules `json:"day_to_month"`
	TerminationProrate bool            `json:"termination_prorate"`
	RateCents          int64           `json:"rate_cents"`
}

// DayToMonthRules controls converting a daily/nightly rate into whole months.
type DayToMonthRules struct {
	Enabled   bool `json:"enabled"`
	MonthDays int  `json:"month_days"`
}

// BillDetailLine records one calculation step shown in the bill breakdown.
type BillDetailLine struct {
	Kind        string `json:"kind"`
	Label       string `json:"label"`
	Days        int    `json:"days,omitempty"`
	Denominator int    `json:"denominator,omitempty"`
	RateCents   int64  `json:"rate_cents,omitempty"`
	AmountCents int64  `json:"amount_cents"`
}

// RuleSnapshot is the frozen rule set and computed breakdown of one bill.
type RuleSnapshot struct {
	Rules       BillingRules     `json:"rules"`
	Source      string           `json:"source"`
	PeriodStart string           `json:"period_start"`
	PeriodEnd   string           `json:"period_end"`
	Lines       []BillDetailLine `json:"lines"`
	TotalCents  int64            `json:"total_cents"`
}

// DefaultBillingRules returns the built-in default rules.
func DefaultBillingRules() BillingRules {
	return BillingRules{
		Unit:               "month",
		MonthBasis:         "calendar",
		ProrateDenominator: "actual",
		Boundary:           "head_only",
		DayToMonth: DayToMonthRules{
			Enabled:   false,
			MonthDays: 30,
		},
		TerminationProrate: true,
		RateCents:          0,
	}
}

// Validate checks all seven configurable fields and returns a Chinese error
// naming the first invalid field.
func (r BillingRules) Validate() error {
	switch r.Unit {
	case "month", "day", "night":
	default:
		return business("invalid_billing_rules", "计费单位 unit 无效（应为 month / day / night）")
	}
	switch r.MonthBasis {
	case "calendar", "contract":
	default:
		return business("invalid_billing_rules", "月租计费口径 month_basis 无效（应为 calendar / contract）")
	}
	switch r.ProrateDenominator {
	case "actual", "30":
	default:
		return business("invalid_billing_rules", "折算分母 prorate_denominator 无效（应为 actual / 30）")
	}
	switch r.Boundary {
	case "head_only", "head_tail":
	default:
		return business("invalid_billing_rules", "退租边界 boundary 无效（应为 head_only / head_tail）")
	}
	if r.DayToMonth.MonthDays < 1 || r.DayToMonth.MonthDays > 31 {
		return business("invalid_billing_rules", "日转月折算天数 month_days 必须为 1～31 的整数")
	}
	if r.RateCents <= 0 {
		return business("invalid_billing_rules", "单价 rate_cents 必填且必须大于 0")
	}
	return nil
}

// MergeBillingRules applies a partial override on top of base rules. The
// override may be supplied as a map or as a BillingRules struct; only non-zero
// fields are applied so a contract override can inherit global settings.
func MergeBillingRules(base BillingRules, override map[string]any) (BillingRules, error) {
	out := base
	for key, raw := range override {
		switch key {
		case "unit":
			s, ok := raw.(string)
			if !ok {
				return out, business("invalid_billing_rules", "计费单位 unit 必须为字符串")
			}
			out.Unit = s
		case "month_basis":
			s, ok := raw.(string)
			if !ok {
				return out, business("invalid_billing_rules", "月租计费口径 month_basis 必须为字符串")
			}
			out.MonthBasis = s
		case "prorate_denominator":
			s, ok := raw.(string)
			if !ok {
				return out, business("invalid_billing_rules", "折算分母 prorate_denominator 必须为字符串")
			}
			out.ProrateDenominator = s
		case "boundary":
			s, ok := raw.(string)
			if !ok {
				return out, business("invalid_billing_rules", "退租边界 boundary 必须为字符串")
			}
			out.Boundary = s
		case "termination_prorate":
			b, ok := raw.(bool)
			if !ok {
				return out, business("invalid_billing_rules", "退租折算开关 termination_prorate 必须为布尔值")
			}
			out.TerminationProrate = b
		case "rate_cents":
			n, err := parseRuleInt64(raw)
			if err != nil {
				return out, business("invalid_billing_rules", "单价 rate_cents 必须为整数分")
			}
			out.RateCents = n
		case "day_to_month":
			m, ok := raw.(map[string]any)
			if !ok {
				return out, business("invalid_billing_rules", "日转月配置 day_to_month 必须为对象")
			}
			if v, exists := m["enabled"]; exists {
				b, ok := v.(bool)
				if !ok {
					return out, business("invalid_billing_rules", "日转月开关 enabled 必须为布尔值")
				}
				out.DayToMonth.Enabled = b
			}
			if v, exists := m["month_days"]; exists {
				n, err := parseRuleInt(v)
				if err != nil {
					return out, business("invalid_billing_rules", "日转月折算天数 month_days 必须为整数")
				}
				out.DayToMonth.MonthDays = n
			}
		}
	}
	return out, out.Validate()
}

func parseRuleInt64(raw any) (int64, error) {
	switch v := raw.(type) {
	case int64:
		return v, nil
	case int:
		return int64(v), nil
	case float64:
		if v != float64(int64(v)) {
			return 0, errors.New("not an integer")
		}
		return int64(v), nil
	case json.Number:
		return v.Int64()
	case string:
		return strconv.ParseInt(strings.TrimSpace(v), 10, 64)
	default:
		return 0, errors.New("not an integer")
	}
}

func parseRuleInt(raw any) (int, error) {
	v, err := parseRuleInt64(raw)
	if err != nil {
		return 0, err
	}
	return int(v), nil
}

// parseBillingRulesJSON decodes a stored rule JSON document on top of base,
// returning the merged rules and whether any override fields were present.
func parseBillingRulesJSON(base BillingRules, raw string) (BillingRules, bool, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || trimmed == "{}" {
		return base, false, nil
	}
	var override map[string]any
	if err := json.Unmarshal([]byte(trimmed), &override); err != nil {
		return base, false, fmt.Errorf("解析计费规则 JSON: %w", err)
	}
	if len(override) == 0 {
		return base, false, nil
	}
	// Treat as a full BillingRules document only when every top-level field
	// is present; partial contract overrides merge onto base instead.
	fullKeys := []string{"unit", "month_basis", "prorate_denominator", "boundary", "day_to_month", "termination_prorate", "rate_cents"}
	allPresent := true
	for _, k := range fullKeys {
		if _, ok := override[k]; !ok {
			allPresent = false
			break
		}
	}
	if allPresent {
		var full BillingRules
		if err := json.Unmarshal([]byte(trimmed), &full); err != nil {
			return base, false, fmt.Errorf("解析计费规则 JSON: %w", err)
		}
		return full, true, full.Validate()
	}
	merged, err := MergeBillingRules(base, override)
	return merged, true, err
}

// BillDetailLines renders the full display breakdown for a snapshot: a rule
// line (规则行), segment lines (整月部分 / 折算部分) and the total line (合计).
func BillDetailLines(snap *RuleSnapshot) []BillDetailLine {
	out := make([]BillDetailLine, 0, len(snap.Lines)+2)
	out = append(out, BillDetailLine{
		Kind: "rule", Label: billingRuleSummary(snap.Rules, snap.Source),
		RateCents: snap.Rules.RateCents,
	})
	out = append(out, snap.Lines...)
	out = append(out, BillDetailLine{
		Kind: "total", Label: "合计", AmountCents: snap.TotalCents,
	})
	return out
}

func billingRuleSummary(rules BillingRules, source string) string {
	sourceLabel := "全局默认"
	if source == "contract" {
		sourceLabel = "合同覆盖"
	}
	unitLabel := map[string]string{"month": "月租", "day": "日租", "night": "间夜"}[rules.Unit]
	basisLabel := "自然月"
	if rules.MonthBasis == "contract" {
		basisLabel = "合同月"
	}
	boundaryLabel := "算头不算尾"
	if rules.Boundary == "head_tail" {
		boundaryLabel = "算头算尾"
	}
	s := fmt.Sprintf("来源：%s；单位：%s；口径：%s；折算分母：%s；边界：%s；单价：%s 元",
		sourceLabel, unitLabel, basisLabel, rules.ProrateDenominator, boundaryLabel, moneySpan(rules.RateCents))
	if rules.Unit != "month" && rules.DayToMonth.Enabled {
		s += fmt.Sprintf("；日转月：%d 天/月", rules.DayToMonth.MonthDays)
	}
	return s
}

// CalculateBill computes the full-period amount and detail lines for the
// inclusive [start, end] interval. All amounts are integer cents, rounded with
// integer half-up at each line. When isTermination is true and
// termination_prorate=false, the final partial period is charged at the full
// monthly rate instead of prorated.
func CalculateBill(rules BillingRules, start, end string, isTermination ...bool) (*RuleSnapshot, error) {
	term := len(isTermination) > 0 && isTermination[0]
	if err := rules.Validate(); err != nil {
		return nil, err
	}
	startDate, err := parseBillingDate("起租日", start)
	if err != nil {
		return nil, err
	}
	endDate, err := parseBillingDate("结束日", end)
	if err != nil {
		return nil, err
	}
	if endDate.Before(startDate) {
		return nil, business("invalid_lease_period", "结束日 %s 早于起租日 %s",
			endDate.Format(billingDateLayout), startDate.Format(billingDateLayout))
	}
	snap := &RuleSnapshot{
		Rules:       rules,
		PeriodStart: startDate.Format(billingDateLayout),
		PeriodEnd:   endDate.Format(billingDateLayout),
		Lines:       []BillDetailLine{},
	}
	switch rules.Unit {
	case "month":
		if rules.MonthBasis == "contract" {
			calcContractMonthBill(snap, startDate, endDate, term)
		} else {
			calcCalendarMonthBill(snap, startDate, endDate, term)
		}
	case "day", "night":
		calcDailyBill(snap, startDate, endDate)
	}
	for _, line := range snap.Lines {
		snap.TotalCents += line.AmountCents
	}
	return snap, nil
}

func calcCalendarMonthBill(snap *RuleSnapshot, start, end time.Time, isTermination bool) {
	rate := snap.Rules.RateCents
	for cursor := firstOfMonth(start); !cursor.After(end); cursor = cursor.AddDate(0, 1, 0) {
		monthEnd := lastOfMonth(cursor)
		segStart := start
		if cursor.After(segStart) {
			segStart = cursor
		}
		segEnd := end
		if monthEnd.Before(segEnd) {
			segEnd = monthEnd
		}
		days := daysInclusive(segStart, segEnd)
		daysInMonth := monthEnd.Day()
		ym := cursor.Format("2006-01")
		if segStart.Equal(cursor) && segEnd.Equal(monthEnd) {
			snap.Lines = append(snap.Lines, BillDetailLine{
				Kind: "full_month", Label: fmt.Sprintf("%s 整月", ym),
				Days: days, Denominator: daysInMonth,
				RateCents: rate, AmountCents: rate,
			})
			continue
		}
		if isTermination && !snap.Rules.TerminationProrate {
			snap.Lines = append(snap.Lines, BillDetailLine{
				Kind:        "termination_full_month",
				Label:       fmt.Sprintf("退租末期按整月规则计（%s，%d 天，不折算）", ym, days),
				Days:        days,
				Denominator: daysInMonth,
				RateCents:   rate, AmountCents: rate,
			})
			continue
		}
		amount := roundHalfUpDiv(rate*int64(days), int64(daysInMonth))
		snap.Lines = append(snap.Lines, BillDetailLine{
			Kind: "prorated", Label: fmt.Sprintf("%s 折算（%d/%d 天）", ym, days, daysInMonth),
			Days: days, Denominator: daysInMonth,
			RateCents: rate, AmountCents: amount,
		})
	}
}

// calcContractMonthBill walks contract-month segments anchored at the contract
// start date (起租日) so partial periods never shift subsequent month boundaries.
func calcContractMonthBill(snap *RuleSnapshot, start, end time.Time, isTermination bool) {
	rate := snap.Rules.RateCents
	for _, seg := range contractMonthPeriods(start, end) {
		segStart, segEnd := seg.start, seg.end
		days := daysInclusive(segStart, segEnd)
		if seg.full {
			snap.Lines = append(snap.Lines, BillDetailLine{
				Kind: "full_month", Label: fmt.Sprintf("第 %d 合同月整月", seg.index+1),
				Days: days, RateCents: rate, AmountCents: rate,
			})
			continue
		}
		if isTermination && !snap.Rules.TerminationProrate {
			snap.Lines = append(snap.Lines, BillDetailLine{
				Kind:  "termination_full_month",
				Label: fmt.Sprintf("退租末期按整月规则计（第 %d 合同月，%d 天，不折算）", seg.index+1, days),
				Days:  days, RateCents: rate, AmountCents: rate,
			})
			continue
		}
		label := fmt.Sprintf("第 %d 合同月折算（%d 天）", seg.index+1, days)
		if seg.index == 0 {
			label = fmt.Sprintf("首段折算（%d 天）", days)
		} else if seg.end.Equal(end) {
			label = fmt.Sprintf("末期折算（%d 天）", days)
		}
		amount := calcContractMonthPartial(snap, seg, rate)
		snap.Lines = append(snap.Lines, BillDetailLine{
			Kind: "prorated", Label: label,
			Days: days, RateCents: rate, AmountCents: amount,
		})
	}
}

type contractMonthSegment struct {
	start, end time.Time
	index      int
	full       bool
}

// contractMonthPeriods splits [start, end] on contract-month anniversaries of
// anchor: 1/31 -> 2/28 -> 3/31 (遇月底取月末). Each period is inclusive.
func contractMonthPeriods(anchor, end time.Time) []contractMonthSegment {
	out := []contractMonthSegment{}
	if end.Before(anchor) {
		return out
	}
	for k := 0; ; k++ {
		periodStart := addMonthsClamped(anchor, k)
		periodEnd := addMonthsClamped(anchor, k+1).AddDate(0, 0, -1)
		if periodStart.After(end) {
			break
		}
		segStart, segEnd := periodStart, periodEnd
		if segEnd.After(end) {
			segEnd = end
		}
		full := segStart.Equal(periodStart) && segEnd.Equal(periodEnd)
		out = append(out, contractMonthSegment{start: segStart, end: segEnd, index: k, full: full})
	}
	return out
}

// calcContractMonthPartial splits a partial contract-month segment along
// natural-month boundaries, then prorates each slice with the configured
// denominator (actual days of that natural month, or fixed 30).
func calcContractMonthPartial(snap *RuleSnapshot, seg contractMonthSegment, rate int64) int64 {
	total := int64(0)
	for cursor := firstOfMonth(seg.start); !cursor.After(seg.end); cursor = cursor.AddDate(0, 1, 0) {
		monthEnd := lastOfMonth(cursor)
		sliceStart := seg.start
		if cursor.After(sliceStart) {
			sliceStart = cursor
		}
		sliceEnd := seg.end
		if monthEnd.Before(sliceEnd) {
			sliceEnd = monthEnd
		}
		days := daysInclusive(sliceStart, sliceEnd)
		denom := monthEnd.Day()
		if snap.Rules.ProrateDenominator == "30" {
			denom = 30
		}
		total += roundHalfUpDiv(rate*int64(days), int64(denom))
	}
	return total
}

func addMonthsClamped(start time.Time, n int) time.Time {
	year := start.Year()
	month := int(start.Month()) - 1 + n
	year += month / 12
	month = month%12 + 1
	day := start.Day()
	if last := lastOfMonth(time.Date(year, time.Month(month), 1, 0, 0, 0, 0, time.UTC)); day > last.Day() {
		day = last.Day()
	}
	return time.Date(year, time.Month(month), day, 0, 0, 0, 0, time.UTC)
}

func calcDailyBill(snap *RuleSnapshot, start, end time.Time) {
	days := daysInclusive(start, end)
	rate := snap.Rules.RateCents
	if snap.Rules.DayToMonth.Enabled {
		md := snap.Rules.DayToMonth.MonthDays
		months := days / md
		remainder := days % md
		if months > 0 {
			snap.Lines = append(snap.Lines, BillDetailLine{
				Kind: "full_month", Label: fmt.Sprintf("整月 %d 个月（%d 天/月）", months, md),
				Days: months * md, Denominator: md,
				RateCents: rate * int64(md), AmountCents: rate * int64(md) * int64(months),
			})
		}
		if remainder > 0 {
			snap.Lines = append(snap.Lines, BillDetailLine{
				Kind: "prorated", Label: fmt.Sprintf("剩余 %d 天", remainder),
				Days: remainder, RateCents: rate,
				AmountCents: rate * int64(remainder),
			})
		}
		return
	}
	unitLabel := "天"
	if snap.Rules.Unit == "night" {
		unitLabel = "间夜"
	}
	snap.Lines = append(snap.Lines, BillDetailLine{
		Kind: "daily", Label: fmt.Sprintf("%d %s × %s", days, unitLabel, moneySpan(rate)),
		Days: days, RateCents: rate, AmountCents: rate * int64(days),
	})
}

// roundHalfUpDiv computes round_half_up(num / den) using integers only.
func roundHalfUpDiv(num, den int64) int64 {
	if den <= 0 {
		return 0
	}
	if num >= 0 {
		return (num + den/2) / den
	}
	return -((-num + den/2) / den)
}
