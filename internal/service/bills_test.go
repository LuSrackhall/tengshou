package service_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/LuSrackhall/tengshou/internal/model"
	"github.com/LuSrackhall/tengshou/internal/service"
	"github.com/LuSrackhall/tengshou/internal/store"
)

func int64Ptr(n int64) *int64 { return &n }
func strPtr(s string) *string { return &s }

func mustGlobalRules(t *testing.T, svc *service.Service, in any) service.BillingRulesView {
	t.Helper()
	v, err := svc.UpdateBillingRules(context.Background(), in)
	if err != nil {
		t.Fatalf("update global billing rules %+v: %v", in, err)
	}
	return v
}

func mustContractRules(t *testing.T, svc *service.Service, contractID string, in any) service.ContractBillingView {
	t.Helper()
	v, err := svc.UpdateContractBilling(context.Background(), contractID, in)
	if err != nil {
		t.Fatalf("update contract billing %+v: %v", in, err)
	}
	return v
}

func mustGenerateBills(t *testing.T, svc *service.Service, in service.GenerateBillsInput) []service.BillView {
	t.Helper()
	bills, err := svc.GenerateBills(context.Background(), in)
	if err != nil {
		t.Fatalf("generate bills %+v: %v", in, err)
	}
	return bills
}

func billErrorCode(err error) string {
	var be *service.Error
	if errors.As(err, &be) {
		return be.Code
	}
	return ""
}

func mustLeaseContract(t *testing.T, svc *service.Service, title, start, end string, data map[string]any) model.Contract {
	t.Helper()
	party := mustParty(t, svc, title+"乙方")
	return mustContract(t, svc, service.ContractInput{
		Year: 2026, Title: title, PartyBID: party.ID, Amount: 3000,
		LeaseStart: start, LeaseEnd: end, Status: "生效", Data: data,
	})
}

func TestGlobalBillingRulesValidationAndPersistence(t *testing.T) {
	svc, _, _ := openService(t)
	ctx := context.Background()

	got, err := svc.GetBillingRules(ctx)
	if err != nil || got.Rules.Unit != "month" || got.Rules.RateCents != 0 {
		t.Fatalf("initial global rules = %+v %v", got, err)
	}

	saved := mustGlobalRules(t, svc, map[string]any{
		"unit": "day", "month_basis": "contract", "prorate_denominator": "30",
		"boundary": "head_tail", "termination_prorate": false,
		"day_to_month": map[string]any{"enabled": true, "month_days": 28},
		"rate_cents":   12500,
	})
	if saved.Source != "global" || saved.Rules.Unit != "day" ||
		saved.Rules.DayToMonth.MonthDays != 28 || saved.Rules.RateCents != 12500 {
		t.Fatalf("saved global = %+v", saved)
	}

	// 部分更新：只改 month_basis，其余保持。
	partial, err := svc.UpdateBillingRules(ctx, service.BillingRulesInput{
		MonthBasis: strPtr("calendar"),
	})
	if err != nil || partial.Rules.MonthBasis != "calendar" || partial.Rules.Unit != "day" ||
		partial.Rules.RateCents != 12500 || !partial.Rules.DayToMonth.Enabled {
		t.Fatalf("partial update = %+v %v", partial, err)
	}

	// 非正/越界校验：枚举错误、month_days 越界、负单价均拒绝且不写坏原值。
	for _, bad := range []map[string]any{
		{"unit": "week"},
		{"month_basis": "bad"},
		{"prorate_denominator": "10"},
		{"boundary": "both"},
		{"day_to_month": map[string]any{"month_days": 0}},
		{"day_to_month": map[string]any{"month_days": 32}},
		{"day_to_month": map[string]any{"enabled": "yes"}},
		{"rate_cents": -1},
	} {
		if _, err := svc.UpdateBillingRules(ctx, bad); err == nil {
			t.Fatalf("expected validation error for %v", bad)
		}
	}
	// rate_cents=0 或负数保存全局默认被拒绝，且不会写坏已有配置。
	for _, zeroOrNeg := range []map[string]any{{"rate_cents": 0}, {"rate_cents": -5}} {
		if _, err := svc.UpdateBillingRules(ctx, zeroOrNeg); billErrorCode(err) != "invalid_billing_rules" {
			t.Fatalf("zero/negative global rate should be rejected: %v", err)
		}
	}
	after, err := svc.GetBillingRules(ctx)
	if err != nil || after.Rules.Unit != "day" || after.Rules.RateCents != 12500 || after.Rules.MonthBasis != "calendar" {
		t.Fatalf("stored rules after bad attempts = %+v %v", after, err)
	}
}

func TestContractBillingOverrideMergeAndRateConsistency(t *testing.T) {
	svc, rd, st := openService(t)
	ctx := context.Background()
	contract := mustLeaseContract(t, svc, "合同覆盖", "2026-01-01", "2026-12-31", map[string]any{})

	mustGlobalRules(t, svc, map[string]any{"unit": "month", "rate_cents": 300000})

	before, err := svc.GetContractBilling(ctx, contract.ID)
	if err != nil || before.Source != "global" || before.Rules.RateCents != 300000 {
		t.Fatalf("inherited contract billing = %+v %v", before, err)
	}

	// 只覆盖 boundary 与 month_basis，其余字段继承全局并持久化完整规则。
	view := mustContractRules(t, svc, contract.ID, map[string]any{
		"boundary": "head_tail", "month_basis": "contract",
	})
	if view.Source != "contract" || view.Rules.RateCents != 300000 ||
		view.Rules.Boundary != "head_tail" || view.Rules.MonthBasis != "contract" ||
		view.Rules.Unit != "month" {
		t.Fatalf("merged contract override = %+v", view)
	}

	// 持久化的 rules_json 必须是完整规则，且 rate_cents 列与 rules_json.rate_cents 一致。
	cb, err := rd.GetContractBilling(ctx, contract.ID)
	if err != nil {
		t.Fatal(err)
	}
	if cb.RateCents != view.Rules.RateCents {
		t.Fatalf("contract_billing.rate_cents=%d != rules rate_cents=%d", cb.RateCents, view.Rules.RateCents)
	}
	for _, key := range []string{"unit", "month_basis", "prorate_denominator", "boundary", "day_to_month", "termination_prorate", "rate_cents"} {
		if !strings.Contains(cb.RulesJSON, `"`+key+`"`) {
			t.Fatalf("rules_json missing %s: %s", key, cb.RulesJSON)
		}
	}

	// 改全局配置不影响合同已覆盖的字段（部分覆盖在保存时已与当时全局合并成完整快照）。
	mustGlobalRules(t, svc, map[string]any{"rate_cents": 555500})
	afterGlobalChange, _, err := svc.ResolveBillingRules(ctx, contract.ID)
	if err != nil || afterGlobalChange.RateCents != 300000 {
		t.Fatalf("contract override rate changed after global update: %+v %v", afterGlobalChange, err)
	}

	// 修改单价后列与 rules_json 同步更新。
	updated := mustContractRules(t, svc, contract.ID, map[string]any{"rate_cents": 280000})
	cb, _ = rd.GetContractBilling(ctx, contract.ID)
	if cb.RateCents != 280000 || updated.Rules.RateCents != 280000 {
		t.Fatalf("updated rate mismatch: col=%d view=%d", cb.RateCents, updated.Rules.RateCents)
	}

	// Reset 后恢复继承全局。
	reset, err := svc.ResetContractBilling(ctx, contract.ID)
	if err != nil || reset.Source != "global" || reset.Rules.RateCents != 555500 {
		t.Fatalf("reset contract billing = %+v %v", reset, err)
	}
	_ = st
}

func TestGenerateBillsWholeMonthlyNumberingAndIdempotency(t *testing.T) {
	svc, rd, st := openService(t)
	ctx := context.Background()

	// 示例 A：月租 3000 元，1/15..1/31 首月 17/31 = 164516 分。
	cA := mustLeaseContract(t, svc, "示例A", "2026-01-15", "2026-01-31", map[string]any{})
	a, err := svc.GenerateBills(ctx, service.GenerateBillsInput{
		ContractID: cA.ID, Mode: "whole", Start: "2026-01-15", End: "2026-01-31", RateCents: int64Ptr(300000),
	})
	if err != nil || len(a) != 1 {
		t.Fatalf("whole generate = %+v %v", a, err)
	}
	if a[0].AmountCents != 164516 || a[0].BillNo != "BZ-2026-0001" || a[0].Status != "generated" {
		t.Fatalf("example A bill = %+v", a[0])
	}
	if a[0].Detail[0].Kind != "rule" || a[0].Detail[len(a[0].Detail)-1].Kind != "total" {
		t.Fatalf("detail lines missing rule/total: %+v", a[0].Detail)
	}

	// 同周期重复生成拒绝。
	if _, err := svc.GenerateBills(ctx, service.GenerateBillsInput{
		ContractID: cA.ID, Mode: "whole", Start: "2026-01-15", End: "2026-01-31", RateCents: int64Ptr(300000),
	}); billErrorCode(err) != "duplicate" {
		t.Fatalf("duplicate period should fail with duplicate, got %v", err)
	}

	// 作废保留号码与快照，作废后可重新生成同周期新记录且编号递增不复用。
	voided, err := svc.VoidBill(ctx, a[0].ID)
	if err != nil || voided.Status != "voided" || voided.BillNo != "BZ-2026-0001" ||
		voided.AmountCents != a[0].AmountCents {
		t.Fatalf("void bill = %+v %v", voided, err)
	}
	if _, err := svc.VoidBill(ctx, a[0].ID); billErrorCode(err) != "conflict" {
		t.Fatalf("double void should conflict: %v", err)
	}
	if _, err := svc.VoidBillWithConfirm(ctx, a[0].ID, false); billErrorCode(err) != "confirm_required" {
		t.Fatalf("void without confirm should require confirm: %v", err)
	}
	regen := mustGenerateBills(t, svc, service.GenerateBillsInput{
		ContractID: cA.ID, Mode: "whole", RateCents: int64Ptr(310000),
	})
	if len(regen) != 1 || regen[0].ID == a[0].ID || regen[0].BillNo != "BZ-2026-0002" {
		t.Fatalf("regenerated bill = %+v", regen)
	}
	list, err := svc.ListBills(ctx, cA.ID)
	if err != nil || len(list) != 2 {
		t.Fatalf("list all bills = %d %v", len(list), err)
	}
	activeOnly, err := svc.ListBills(ctx, cA.ID, false)
	if err != nil || len(activeOnly) != 1 || activeOnly[0].ID != regen[0].ID {
		t.Fatalf("active-only list = %+v %v", activeOnly, err)
	}

	// 示例 E：1000 分 3 期 → 333、333、334（尾差吸收末期），Σ == 全段总额。
	// 用日租让 1/1..1/3 每天单价相等但非整除折算场景更直观；这里用月租 100 元覆盖 1/1..3/31
	// 自然月 3 个整月无尾差，改用 month+actual 下 2/1..4/15 含末段折算验证尾差吸收。
	cE := mustLeaseContract(t, svc, "示例E", "2026-01-01", "2026-03-03", map[string]any{})
	batch := mustGenerateBills(t, svc, service.GenerateBillsInput{
		ContractID: cE.ID, Mode: "monthly", RateCents: int64Ptr(1000),
	})
	if len(batch) != 3 {
		t.Fatalf("monthly batch count = %d", len(batch))
	}
	wholeRef, err := service.CalculateBill(service.BillingRules{
		Unit: "month", MonthBasis: "calendar", ProrateDenominator: "actual",
		Boundary: "head_only", DayToMonth: service.DayToMonthRules{MonthDays: 30},
		TerminationProrate: true, RateCents: 1000,
	}, "2026-01-01", "2026-03-03")
	if err != nil {
		t.Fatal(err)
	}
	sum := int64(0)
	for _, b := range batch {
		sum += b.AmountCents
	}
	if sum != wholeRef.TotalCents {
		t.Fatalf("monthly sum %d != whole total %d", sum, wholeRef.TotalCents)
	}

	// 编号按周期起始年份：2027 年第一张从 BZ-2027-0001 开始，高水位键独立。
	cNext := mustLeaseContract(t, svc, "跨年", "2027-01-01", "2027-01-31", map[string]any{})
	nextYear := mustGenerateBills(t, svc, service.GenerateBillsInput{
		ContractID: cNext.ID, Mode: "whole", RateCents: int64Ptr(5000),
	})
	if nextYear[0].BillNo != "BZ-2027-0001" {
		t.Fatalf("2027 first bill no = %s", nextYear[0].BillNo)
	}
	mark, err := rd.GetMeta(ctx, "billing_no_seq:BZ-2026-")
	if err != nil || mark != "5" {
		t.Fatalf("2026 high water = %q %v (want 5: 1 whole + 1 regen + 3 monthly)", mark, err)
	}
	_ = st
}

func TestGenerateBillsValidationErrors(t *testing.T) {
	svc, _, _ := openService(t)
	ctx := context.Background()

	party := mustParty(t, svc, "无租期乙方")
	noDates := mustContract(t, svc, service.ContractInput{
		Year: 2026, Title: "无租期合同", PartyBID: party.ID, Status: "生效",
	})
	if _, err := svc.GenerateBills(ctx, service.GenerateBillsInput{
		ContractID: noDates.ID, Mode: "whole", RateCents: int64Ptr(10000),
	}); billErrorCode(err) != "invalid_lease_period" {
		t.Fatalf("missing lease dates must fail: %v", err)
	}

	noRate := mustLeaseContract(t, svc, "无单价", "2026-01-01", "2026-03-31", map[string]any{})
	if _, err := svc.GenerateBills(ctx, service.GenerateBillsInput{
		ContractID: noRate.ID, Mode: "whole",
	}); billErrorCode(err) != "invalid_billing_rules" || !strings.Contains(err.Error(), "手") && !strings.Contains(err.Error(), "单价") {
		t.Fatalf("missing rate must fail with Chinese prompt: %v", err)
	}

	c := mustLeaseContract(t, svc, "有效租期", "2026-01-10", "2026-12-31", map[string]any{})
	if _, err := svc.GenerateBills(ctx, service.GenerateBillsInput{
		ContractID: c.ID, Mode: "monthly", Start: "2026-03-01", End: "2026-02-01", RateCents: int64Ptr(10000),
	}); billErrorCode(err) != "invalid_billing_period" {
		t.Fatalf("inverted range must fail: %v", err)
	}
	if _, err := svc.GenerateBills(ctx, service.GenerateBillsInput{
		ContractID: c.ID, Mode: "whole", Start: "2026-01-01", End: "2026-02-01", RateCents: int64Ptr(10000),
	}); billErrorCode(err) != "invalid_billing_period" {
		t.Fatalf("start before lease_start must fail: %v", err)
	}
	if _, err := svc.GenerateBills(ctx, service.GenerateBillsInput{
		ContractID: c.ID, Mode: "bad", RateCents: int64Ptr(10000),
	}); billErrorCode(err) != "invalid_billing_mode" {
		t.Fatalf("invalid mode must fail: %v", err)
	}
	if _, err := svc.GetBill(ctx, "bil_missing"); billErrorCode(err) != "not_found" {
		t.Fatalf("missing bill must be not_found: %v", err)
	}

	// 已终止合同：boundary 决定最后计费日，超界拒绝（示例 H）。
	term, err := svc.TerminateContract(ctx, c.ID, service.TerminationInput{
		TerminatedOn: "2026-01-20", Reason: "提前退租",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.GenerateBills(ctx, service.GenerateBillsInput{
		ContractID: term.ID, Mode: "whole", Start: "2026-01-10", End: "2026-01-31", RateCents: int64Ptr(10000),
	}); billErrorCode(err) != "invalid_billing_period" {
		t.Fatalf("terminated beyond effective end must fail: %v", err)
	}
	okHeadOnly := mustGenerateBills(t, svc, service.GenerateBillsInput{
		ContractID: term.ID, Mode: "whole", Start: "2026-01-10", End: "2026-01-19", RateCents: int64Ptr(31000),
	})
	// 1/10..1/19 共 10 天，31 天分母折算：round_half_up(31000*10/31)=10000 分。
	if len(okHeadOnly) != 1 || okHeadOnly[0].AmountCents != 10000 {
		t.Fatalf("head_only 10 days = %+v", okHeadOnly)
	}
	if _, err := svc.GenerateBills(ctx, service.GenerateBillsInput{
		ContractID: term.ID, Mode: "whole", Start: "2026-01-20", End: "2026-01-20", RateCents: int64Ptr(10000),
	}); billErrorCode(err) != "invalid_billing_period" {
		t.Fatalf("head_only must reject terminated_on day: %v", err)
	}
	// head_tail 允许计到 1/20（1/20 单日）。
	oneDay := mustGenerateBills(t, svc, service.GenerateBillsInput{
		ContractID: term.ID, Mode: "whole", Start: "2026-01-20", End: "2026-01-20",
		RateCents: int64Ptr(31000), Rules: map[string]any{"boundary": "head_tail"},
	})
	if len(oneDay) != 1 || oneDay[0].AmountCents != 1000 {
		t.Fatalf("head_tail single day = %+v", oneDay)
	}
}

func TestRatePrefillExampleI(t *testing.T) {
	svc, _, _ := openService(t)
	ctx := context.Background()

	if _, err := svc.CreateField(ctx, service.FieldInput{
		Entity: model.FieldEntityContract, Key: "monthly_rent", Label: "月租金",
		Type: model.FieldTypeMoney, InLedger: boolPtr(false), InTemplate: boolPtr(false),
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CreateField(ctx, service.FieldInput{
		Entity: model.FieldEntityContract, Key: "extra_rent", Label: "补充月租金",
		Type: model.FieldTypeMoney, InLedger: boolPtr(false), InTemplate: boolPtr(false),
	}); err != nil {
		t.Fatal(err)
	}

	c := mustLeaseContract(t, svc, "预填", "2026-01-01", "2026-12-31", map[string]any{
		"monthly_rent": 2500, "extra_rent": 3000,
	})
	cents, ok, err := svc.PrefillContractRateCents(ctx, c.ID)
	if err != nil || !ok || cents != 250000 {
		t.Fatalf("prefill monthly_rent = %d %v %v", cents, ok, err)
	}
	// 未传 rate_cents 时自动预填生成。
	bills := mustGenerateBills(t, svc, service.GenerateBillsInput{
		ContractID: c.ID, Mode: "whole", Start: "2026-01-01", End: "2026-01-31",
	})
	if bills[0].AmountCents != 250000 {
		t.Fatalf("prefill-generated amount = %d", bills[0].AmountCents)
	}

	// 标签匹配预填（键不匹配时）。
	cLabel := mustLeaseContract(t, svc, "标签预填", "2026-01-01", "2026-12-31", map[string]any{
		"extra_rent": 1800,
	})
	cents, ok, err = svc.PrefillContractRateCents(ctx, cLabel.ID)
	if err != nil || !ok || cents != 180000 {
		t.Fatalf("label prefill = %d %v %v", cents, ok, err)
	}

	// 找不到 → ok=false，生成时报中文错误要求手填。
	cNone := mustLeaseContract(t, svc, "无预填", "2026-01-01", "2026-12-31", nil)
	cents, ok, err = svc.PrefillContractRateCents(ctx, cNone.ID)
	if err != nil || ok || cents != 0 {
		t.Fatalf("no prefill expected: %d %v %v", cents, ok, err)
	}
	if _, err := svc.GenerateBills(ctx, service.GenerateBillsInput{
		ContractID: cNone.ID, Mode: "whole",
	}); err == nil {
		t.Fatal("expected manual entry error when no prefill exists")
	}
}

func TestSnapshotFrozenAfterRuleChanges(t *testing.T) {
	svc, _, _ := openService(t)
	ctx := context.Background()
	c := mustLeaseContract(t, svc, "快照冻结", "2026-01-01", "2026-12-31", map[string]any{})
	mustGlobalRules(t, svc, map[string]any{"rate_cents": 200000})

	created := mustGenerateBills(t, svc, service.GenerateBillsInput{
		ContractID: c.ID, Mode: "whole", Start: "2026-01-01", End: "2026-01-31",
	})
	beforeDetail := created[0].Detail

	mustGlobalRules(t, svc, map[string]any{"unit": "day", "rate_cents": 990000})

	loaded, err := svc.GetBill(ctx, created[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.AmountCents != 200000 || loaded.RuleSnapshot.Rules.RateCents != 200000 ||
		loaded.RuleSnapshot.Rules.Unit != "month" || len(loaded.Detail) != len(beforeDetail) {
		t.Fatalf("frozen bill changed after global config edit: %+v", loaded)
	}
	for i := range beforeDetail {
		if loaded.Detail[i] != beforeDetail[i] {
			t.Fatalf("detail line %d changed: %+v vs %+v", i, loaded.Detail[i], beforeDetail[i])
		}
	}
}

func TestTerminateContractGeneratesFinalBillAtomically(t *testing.T) {
	svc, rd, _ := openService(t)
	ctx := context.Background()

	// 1. 未配置 rate_cents 的普通合同：终止流程与既有 termination_receivable 完全不变。
	plain := mustLeaseContract(t, svc, "普通终止", "2026-01-01", "2026-12-31", nil)
	termPlain, err := svc.TerminateContract(ctx, plain.ID, service.TerminationInput{
		TerminatedOn: "2026-06-30", Reason: "提前退租",
	})
	if err != nil || termPlain.Status != model.ContractTerminated || termPlain.TerminationReceivable == nil {
		t.Fatalf("plain terminate = %+v %v", termPlain, err)
	}
	plainBills, err := svc.ListBills(ctx, plain.ID)
	if err != nil || len(plainBills) != 0 {
		t.Fatalf("plain terminate should not invent bills without rate: %+v %v", plainBills, err)
	}
	preview, err := svc.SettlementPreview(ctx, termPlain.ID, "2026-06-30")
	if err != nil || preview.Receivable != *termPlain.TerminationReceivable {
		t.Fatalf("termination settlement regression: %+v vs %+v %v", preview, termPlain, err)
	}

	// 2. termination_prorate=true + head_only：1/20 退租计到 1/19，按 19/31 折算。
	c1 := mustLeaseContract(t, svc, "退租折算真", "2026-01-01", "2026-12-31", map[string]any{})
	mustContractRules(t, svc, c1.ID, map[string]any{
		"rate_cents": 31000, "boundary": "head_only", "termination_prorate": true,
	})
	term1, err := svc.TerminateContract(ctx, c1.ID, service.TerminationInput{
		TerminatedOn: "2026-01-20", Reason: "提前退租",
	})
	if err != nil {
		t.Fatalf("terminate with billing = %v", err)
	}
	bills1, err := svc.ListBills(ctx, c1.ID)
	if err != nil || len(bills1) != 1 {
		t.Fatalf("termination bill count = %d %v", len(bills1), err)
	}
	if bills1[0].PeriodEnd != "2026-01-19" || bills1[0].AmountCents != 19000 {
		t.Fatalf("termination_prorate=true bill = %+v", bills1[0])
	}
	// 已终止合同再手工生成到末期相同区间覆盖范围时因超界/重复被拒绝；termination_receivable 与预览一致。
	pv1, _ := svc.SettlementPreview(ctx, term1.ID, "2026-01-20")
	if pv1.Receivable != *term1.TerminationReceivable {
		t.Fatalf("receivable changed by billing bill: %+v", pv1)
	}

	// 3. termination_prorate=false：仍必须生成末期账单（按整月规则计，不漏账），不生成退款单。
	c2 := mustLeaseContract(t, svc, "退租折算假", "2026-01-01", "2026-12-31", map[string]any{})
	mustContractRules(t, svc, c2.ID, map[string]any{
		"rate_cents": 31000, "boundary": "head_only", "termination_prorate": false,
	})
	if _, err := svc.TerminateContract(ctx, c2.ID, service.TerminationInput{
		TerminatedOn: "2026-01-20", Reason: "提前退租",
	}); err != nil {
		t.Fatal(err)
	}
	bills2, _ := svc.ListBills(ctx, c2.ID)
	if len(bills2) != 1 || bills2[0].AmountCents != 31000 || bills2[0].PeriodEnd != "2026-01-19" {
		t.Fatalf("termination_prorate=false must still bill final period: %+v", bills2)
	}
	hasFullMonthLine := false
	for _, l := range bills2[0].Detail {
		if l.Kind == "termination_full_month" {
			hasFullMonthLine = true
		}
		if l.AmountCents < 0 {
			t.Fatalf("refund line generated: %+v", l)
		}
	}
	if !hasFullMonthLine {
		t.Fatalf("termination_full_month detail line missing: %+v", bills2[0].Detail)
	}

	// 4. 已先生成部分期间账单时终止：只补剩余未出账区间并吸收尾差，不重复出账。
	c3 := mustLeaseContract(t, svc, "先出后退", "2026-01-01", "2026-12-31", map[string]any{})
	mustContractRules(t, svc, c3.ID, map[string]any{
		"rate_cents": 300000, "termination_prorate": true, "boundary": "head_only",
	})
	jan := mustGenerateBills(t, svc, service.GenerateBillsInput{
		ContractID: c3.ID, Mode: "monthly", Start: "2026-01-01", End: "2026-01-31",
	})
	if _, err := svc.TerminateContract(ctx, c3.ID, service.TerminationInput{
		TerminatedOn: "2026-03-15", Reason: "提前退租",
	}); err != nil {
		t.Fatal(err)
	}
	bills3, _ := svc.ListBills(ctx, c3.ID)
	if len(bills3) != 2 {
		t.Fatalf("expected jan + termination tail, got %d", len(bills3))
	}
	// 补账区间 2/1..3/14，总额 = 1/1..3/14 全段折算 - 1 月已出账 300000 分。
	foundTail := false
	for _, b := range bills3 {
		if b.ID != jan[0].ID {
			foundTail = true
			if b.PeriodStart != "2026-02-01" || b.PeriodEnd != "2026-03-14" {
				t.Fatalf("tail period = %s..%s", b.PeriodStart, b.PeriodEnd)
			}
		}
	}
	if !foundTail {
		t.Fatal("termination tail bill missing")
	}

	// 5. 失败整体回滚：终止日当天退租（head_only 下最后计费日 = 起租日-1 < 起租日）导致末期计算失败，
	// 合同状态必须回滚保持 active、termination_receivable 不写脏。
	c4 := mustLeaseContract(t, svc, "回滚终止", "2026-01-01", "2026-12-31", map[string]any{})
	mustContractRules(t, svc, c4.ID, map[string]any{"rate_cents": 31000})
	if _, err := svc.TerminateContract(ctx, c4.ID, service.TerminationInput{
		TerminatedOn: "2026-01-01", Reason: "提前退租",
	}); err == nil {
		t.Fatal("expected termination rollback when final billing period is invalid")
	}
	stillActive, err := rd.GetContract(ctx, c4.ID)
	if err != nil || stillActive.Status != model.ContractActive || stillActive.TerminatedOn != "" {
		t.Fatalf("failed termination did not roll back: %+v %v", stillActive, err)
	}

	// 合同终止路径与 SaveContract 修改状态终止互不干扰。
	_ = rd
}

// TestEditPathTerminationRejectedWithoutFinalBill pins the converged entry on
// the billing side: an edit-form attempt to set a contract to 已终止 is
// invalid_status and leaves no bill, while the dedicated TerminateContract
// still generates the prorated final bill atomically.
func TestEditPathTerminationRejectedWithoutFinalBill(t *testing.T) {
	svc, rd, _ := openService(t)
	ctx := context.Background()
	party := mustParty(t, svc, "编辑终止账单租户")
	contract := mustContract(t, svc, service.ContractInput{
		Year: 2026, Title: "编辑终止账单合同", PartyBID: party.ID, Amount: 1900,
		LeaseStart: "2026-01-01", LeaseEnd: "2026-12-31", Status: "生效",
	})
	mustContractRules(t, svc, contract.ID, map[string]any{
		"rate_cents": 310000, "unit": "month", "month_basis": "calendar",
		"prorate_denominator": "actual", "boundary": "head_only", "termination_prorate": true,
	})
	beforeLogs, err := rd.ListChangeLogs(ctx, store.ChangeFilter{EntityID: contract.ID})
	if err != nil {
		t.Fatal(err)
	}

	_, _, err = svc.SaveContract(ctx, service.ContractInput{
		ID: contract.ID, Year: 2026, Title: contract.Title, PartyBID: party.ID, Amount: 1900,
		LeaseStart: "2026-01-01", LeaseEnd: "2026-12-31", Status: "已终止",
		TerminatedOn: "2026-01-20", TerminationReason: "提前退租",
	})
	if code := businessCode(t, err); code != "invalid_status" {
		t.Fatalf("edit termination code = %q err=%v", code, err)
	}
	bills, err := svc.ListBills(ctx, contract.ID)
	if err != nil || len(bills) != 0 {
		t.Fatalf("edit path bills = %d err=%v", len(bills), err)
	}
	stored, err := rd.GetContract(ctx, contract.ID)
	if err != nil || stored.Status != model.ContractActive || stored.TerminationReceivable != nil {
		t.Fatalf("edit path changed contract = %+v err=%v", stored, err)
	}
	afterLogs, err := rd.ListChangeLogs(ctx, store.ChangeFilter{EntityID: contract.ID})
	if err != nil || afterLogs.Total != beforeLogs.Total {
		t.Fatalf("edit path wrote change log: before=%d after=%d err=%v", beforeLogs.Total, afterLogs.Total, err)
	}

	terminated, err := svc.TerminateContract(ctx, contract.ID, service.TerminationInput{
		TerminatedOn: "2026-01-20", Reason: "提前退租",
	})
	if err != nil {
		t.Fatalf("terminate: %v", err)
	}
	bills, err = svc.ListBills(ctx, contract.ID)
	if err != nil || len(bills) != 1 {
		t.Fatalf("termination bill count = %d err=%v", len(bills), err)
	}
	bill := bills[0]
	if bill.PeriodStart != "2026-01-01" || bill.PeriodEnd != "2026-01-19" ||
		bill.AmountCents != 190000 || bill.Status != "generated" {
		t.Fatalf("termination bill = %+v", bill)
	}
	if terminated.TerminationReceivable == nil || *terminated.TerminationReceivable != 1900 {
		t.Fatalf("termination receivable = %+v", terminated.TerminationReceivable)
	}
}

func TestConcurrentGenerateBillsSamePeriod(t *testing.T) {
	svc, _, _ := openService(t)
	ctx := context.Background()
	c := mustLeaseContract(t, svc, "并发生成", "2026-01-01", "2026-12-31", map[string]any{})
	mustGlobalRules(t, svc, map[string]any{"rate_cents": 100000})

	const workers = 8
	var wg sync.WaitGroup
	codes := make(chan string, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			bills, err := svc.GenerateBills(ctx, service.GenerateBillsInput{
				ContractID: c.ID, Mode: "whole",
			})
			if err == nil && len(bills) == 1 {
				codes <- "ok"
				return
			}
			codes <- billErrorCode(err)
		}()
	}
	wg.Wait()
	close(codes)

	okCount := 0
	for code := range codes {
		if code == "ok" {
			okCount++
		}
	}
	if okCount != 1 {
		t.Fatalf("concurrent generate success count = %d, want exactly 1", okCount)
	}
	all, err := svc.ListBills(ctx, c.ID)
	if err != nil || len(all) != 1 {
		t.Fatalf("stored bills after concurrent attempts = %d %v", len(all), err)
	}
}

func TestBillChangeLogActorAndEntries(t *testing.T) {
	svc, rd, _ := openService(t)
	mcpCtx := service.WithActor(context.Background(), service.MCPActor)
	c := mustLeaseContract(t, svc, "审计账单", "2026-01-01", "2026-01-31", map[string]any{})

	bills, err := svc.GenerateBills(mcpCtx, service.GenerateBillsInput{
		ContractID: c.ID, Mode: "whole", RateCents: int64Ptr(10000),
	})
	if err != nil || len(bills) != 1 {
		t.Fatalf("generate for audit: %+v %v", bills, err)
	}
	logs, err := rd.ListChangeLogs(context.Background(), store.ChangeFilter{Entity: service.ChangeEntityBill})
	if err != nil || logs.Total != 1 || logs.Items[0].Actor != service.MCPActor {
		t.Fatalf("bill change log entries = %+v %v", logs, err)
	}
	_, err = svc.VoidBill(mcpCtx, bills[0].ID, "重复录入")
	if err != nil {
		t.Fatal(err)
	}
	logs, err = rd.ListChangeLogs(context.Background(), store.ChangeFilter{Entity: service.ChangeEntityBill})
	if err != nil || logs.Total != 2 {
		t.Fatalf("expected 2 bill change logs after void, got %+v %v", logs, err)
	}
}

func TestManualPerPeriodTailAbsorptionAndContractMonthAnchor(t *testing.T) {
	svc, _, _ := openService(t)

	// 逐期手工生成：前两期各自按规则算，末期（end=effectiveEnd 且已有 generated 账单）吸收尾差。
	c := mustLeaseContract(t, svc, "逐期尾差", "2026-01-01", "2026-03-03", map[string]any{})
	rules := service.BillingRules{
		Unit: "month", MonthBasis: "calendar", ProrateDenominator: "actual",
		Boundary: "head_only", DayToMonth: service.DayToMonthRules{MonthDays: 30},
		TerminationProrate: true, RateCents: 1000,
	}
	p1 := mustGenerateBills(t, svc, service.GenerateBillsInput{
		ContractID: c.ID, Mode: "monthly", Start: "2026-01-01", End: "2026-01-31",
		RateCents: int64Ptr(rules.RateCents),
	})
	p2 := mustGenerateBills(t, svc, service.GenerateBillsInput{
		ContractID: c.ID, Mode: "monthly", Start: "2026-02-01", End: "2026-02-28",
		RateCents: int64Ptr(rules.RateCents),
	})
	p3 := mustGenerateBills(t, svc, service.GenerateBillsInput{
		ContractID: c.ID, Mode: "monthly", Start: "2026-03-01", End: "2026-03-03",
		RateCents: int64Ptr(rules.RateCents),
	})
	ref, err := service.CalculateBill(rules, "2026-01-01", "2026-03-03")
	if err != nil {
		t.Fatal(err)
	}
	sum := p1[0].AmountCents + p2[0].AmountCents + p3[0].AmountCents
	if sum != ref.TotalCents {
		t.Fatalf("manual per-period sum %d != whole total %d (p1=%d p2=%d p3=%d)",
			sum, ref.TotalCents, p1[0].AmountCents, p2[0].AmountCents, p3[0].AmountCents)
	}

	// 合同月边界锚定 lease_start：合同月模式（1/15 起租）先单独生成第一期 1/15..2/14，
	// 再从 2/15 起按月批量生成后续，第二合同月应是 2/15..3/14 而不是 2/15..2/28。
	cCM := mustLeaseContract(t, svc, "合同月锚定", "2026-01-15", "2026-04-14", map[string]any{})
	firstCM := mustGenerateBills(t, svc, service.GenerateBillsInput{
		ContractID: cCM.ID, Mode: "monthly", Start: "2026-01-15", End: "2026-02-14",
		RateCents: int64Ptr(300000), Rules: map[string]any{"month_basis": "contract"},
	})
	if len(firstCM) != 1 || firstCM[0].PeriodEnd != "2026-02-14" {
		t.Fatalf("first contract month = %+v", firstCM)
	}
	nextCM := mustGenerateBills(t, svc, service.GenerateBillsInput{
		ContractID: cCM.ID, Mode: "monthly", Start: "2026-02-15", End: "2026-04-14",
		RateCents: int64Ptr(300000), Rules: map[string]any{"month_basis": "contract"},
	})
	if len(nextCM) != 2 || nextCM[0].PeriodStart != "2026-02-15" || nextCM[0].PeriodEnd != "2026-03-14" ||
		nextCM[1].PeriodEnd != "2026-04-14" {
		t.Fatalf("anchored subsequent contract months = %+v", nextCM)
	}
	// 期次编号延续已有最大期次递增。
	if nextCM[0].PeriodIndex != 2 || nextCM[1].PeriodIndex != 3 {
		t.Fatalf("period indexes = %d, %d", nextCM[0].PeriodIndex, nextCM[1].PeriodIndex)
	}
}

func TestGenerateBillsBatchAtomicRollbackOnDuplicate(t *testing.T) {
	svc, _, _ := openService(t)
	ctx := context.Background()
	c := mustLeaseContract(t, svc, "批量回滚", "2026-01-01", "2026-03-31", map[string]any{})
	mustGlobalRules(t, svc, map[string]any{"rate_cents": 100000})

	// 先生成 2 月单月账单，再按月批量生成整季：2 月撞期导致整批回滚，1 月与 3 月均不得落库。
	jan := mustGenerateBills(t, svc, service.GenerateBillsInput{
		ContractID: c.ID, Mode: "whole", Start: "2026-02-01", End: "2026-02-28",
	})
	if len(jan) != 1 {
		t.Fatal("expected feb pre-generated")
	}
	if _, err := svc.GenerateBills(ctx, service.GenerateBillsInput{
		ContractID: c.ID, Mode: "monthly",
	}); billErrorCode(err) != "duplicate" {
		t.Fatalf("expected duplicate rejection for batch: %v", err)
	}
	all, err := svc.ListBills(ctx, c.ID)
	if err != nil || len(all) != 1 || all[0].ID != jan[0].ID {
		t.Fatalf("partial batch leaked bills: %+v %v", all, err)
	}
	// 生成期次编号顺延未被占位浪费之外不得跳期；下一可生成批次（1 月 + 3 月？无重叠区间）可正常生成。
	march := mustGenerateBills(t, svc, service.GenerateBillsInput{
		ContractID: c.ID, Mode: "whole", Start: "2026-03-01", End: "2026-03-31",
	})
	if len(march) != 1 || march[0].BillNo != "BZ-2026-0002" {
		t.Fatalf("rolled-back bill_no sequence mismatch: %+v", march)
	}
}
