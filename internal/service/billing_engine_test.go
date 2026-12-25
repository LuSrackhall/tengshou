package service_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/LuSrackhall/tengshou/internal/model"
	"github.com/LuSrackhall/tengshou/internal/service"
	"github.com/LuSrackhall/tengshou/internal/store"
)

func TestCalculateBillExamplesAtoF(t *testing.T) {
	// 示例 A: 月租 3000 元，1/15..1/31 = 17/31 天 = 164516 分
	snap, err := service.CalculateBill(rulesWithRate(300000), "2026-01-15", "2026-01-31")
	if err != nil || snap.TotalCents != 164516 {
		t.Fatalf("example A = %d, %v", snap.TotalCents, err)
	}
	// 闰年 2 月 29 天与整年 365 天
	snap, err = service.CalculateBill(rulesWithRate(300000), "2024-02-01", "2024-02-29")
	if err != nil || snap.TotalCents != 300000 {
		t.Fatalf("leap Feb full month = %d, %v", snap.TotalCents, err)
	}
	snap, err = service.CalculateBill(rulesWithRate(300000), "2024-01-01", "2024-12-31")
	if err != nil || snap.TotalCents != 3600000 || len(snap.Lines) != 12 {
		t.Fatalf("leap year = %d / %d lines", snap.TotalCents, len(snap.Lines))
	}
	snap, err = service.CalculateBill(rulesWithRate(300000), "2026-01-01", "2026-12-31")
	if err != nil || snap.TotalCents != 3600000 {
		t.Fatalf("2026 full year = %d", snap.TotalCents)
	}

	// 示例 B / 合同月：1/31 起租，下一合同月首日 = 2/28
	contractRules := rulesWithRate(300000)
	contractRules.MonthBasis = "contract"
	periods, err := service.SplitBillingPeriods(contractRules, service.BillingModeMonthly, "2026-01-31", "2026-03-31")
	if err != nil {
		t.Fatal(err)
	}
	if len(periods) != 3 || periods[0].End != "2026-02-27" || periods[1].Start != "2026-02-28" || periods[1].End != "2026-03-30" {
		t.Fatalf("contract month periods = %+v", periods)
	}
	// 首个整合同月 [1/31, 2/27] 按整月单价
	snap, err = service.CalculateBill(contractRules, "2026-01-31", "2026-02-27")
	if err != nil || snap.TotalCents != 300000 {
		t.Fatalf("first contract month = %d (%v), want 300000", snap.TotalCents, err)
	}
	// 不足段跨自然月按自然月再分段：[1/31, 2/15] = 1天/31 + 15天/28
	snap, err = service.CalculateBill(contractRules, "2026-01-31", "2026-02-15")
	if err != nil {
		t.Fatal(err)
	}
	want := int64(300000/31 + 300000*15/28)
	if snap.TotalCents != want {
		t.Fatalf("cross-month partial = %d, want %d", snap.TotalCents, want)
	}
	// prorate_denominator=30 时跨月不足段按 30 分母（1/31..2/15 → 10000 + 150000 = 160000）
	fixed30 := contractRules
	fixed30.ProrateDenominator = "30"
	snap, err = service.CalculateBill(fixed30, "2026-01-31", "2026-02-15")
	if err != nil || snap.TotalCents != 160000 {
		t.Fatalf("fixed30 partial = %d (%v), want 160000", snap.TotalCents, err)
	}

	// 示例 C: 日租 100 元 × 31 天 = 3100 元；转月租 = 1 月 + 1 天
	daily := rulesWithRate(10000)
	daily.Unit = "day"
	snap, err = service.CalculateBill(daily, "2026-01-01", "2026-01-31")
	if err != nil || snap.TotalCents != 310000 {
		t.Fatalf("daily 31d = %d, %v", snap.TotalCents, err)
	}
	daily.DayToMonth = service.DayToMonthRules{Enabled: true, MonthDays: 30}
	snap, err = service.CalculateBill(daily, "2026-01-01", "2026-01-31")
	if err != nil || snap.TotalCents != 310000 || len(snap.Lines) != 2 ||
		snap.Lines[0].Kind != "full_month" || snap.Lines[1].Days != 1 {
		t.Fatalf("day_to_month = %+v, %v", snap, err)
	}
	// 间夜口径：1 天 = 1 间夜
	night := daily
	night.Unit = "night"
	night.DayToMonth.Enabled = false
	snap, err = service.CalculateBill(night, "2026-01-01", "2026-01-01")
	if err != nil || snap.TotalCents != 10000 {
		t.Fatalf("1 night = %+v, %v", snap, err)
	}

	// 示例 D: boundary 只作用于提前退租
	if got, err := service.EffectiveBillingEnd(daily, "2026-12-31", ""); err != nil || got != "2026-12-31" {
		t.Fatalf("natural expiry = %s, %v", got, err)
	}
	if got, err := service.EffectiveBillingEnd(daily, "2026-12-31", "2026-01-20"); err != nil || got != "2026-01-19" {
		t.Fatalf("head_only = %s, %v", got, err)
	}
	tail := daily
	tail.Boundary = "head_tail"
	if got, err := service.EffectiveBillingEnd(tail, "2026-12-31", "2026-01-20"); err != nil || got != "2026-01-20" {
		t.Fatalf("head_tail = %s, %v", got, err)
	}
	// 终止日晚于 lease_end 时收敛到 lease_end
	if got, err := service.EffectiveBillingEnd(tail, "2026-12-31", "2027-02-01"); err != nil || got != "2026-12-31" {
		t.Fatalf("capped end = %s, %v", got, err)
	}

	// 舍入 half-up（15 分 / 30 天 × 1 天 = 0.5 分 → 1 分）
	halfRules := rulesWithRate(15)
	halfRules.MonthBasis = "contract"
	snap, err = service.CalculateBill(halfRules, "2026-02-01", "2026-02-01")
	if err != nil || snap.TotalCents != 1 {
		t.Fatalf("half-up 15/30 = %d (%v), want 1", snap.TotalCents, err)
	}
}

func TestRuleResolutionChainAndSnapshotFreeze(t *testing.T) {
	svc, _, st := openService(t)
	ctx := context.Background()
	party := mustParty(t, svc, "规则测试")
	contract := mustContract(t, svc, service.ContractInput{
		Year: 2026, Title: "规则合同", PartyBID: party.ID,
		LeaseStart: "2026-01-01", LeaseEnd: "2026-03-31", Status: "生效",
	})

	// 内置默认（rate_cents=0 未配置）
	r, source, err := svc.ResolveBillingRules(ctx, contract.ID)
	if err != nil || source != "global" || r.RateCents != 0 || r.Unit != "month" {
		t.Fatalf("built-in default = %+v %s %v", r, source, err)
	}
	// 全局默认 app_meta billing_rules_default
	global := rulesWithRate(300000)
	raw, _ := json.Marshal(global)
	if err := st.SetMeta(ctx, "billing_rules_default", string(raw)); err != nil {
		t.Fatal(err)
	}
	r, source, err = svc.ResolveBillingRules(ctx, contract.ID)
	if err != nil || source != "global" || r.RateCents != 300000 {
		t.Fatalf("global = %+v %s %v", r, source, err)
	}
	// 合同覆盖 contract_billing.rules_json（部分字段合并）
	cbJSON := `{"unit":"day","rate_cents":10000}`
	if err := st.PutContractBilling(ctx, &store.ContractBilling{
		ContractID: contract.ID, RulesJSON: cbJSON, RateCents: 10000,
	}); err != nil {
		t.Fatal(err)
	}
	r, source, err = svc.ResolveBillingRules(ctx, contract.ID)
	if err != nil || source != "contract" || r.Unit != "day" || r.RateCents != 10000 || r.MonthBasis != "calendar" {
		t.Fatalf("contract override = %+v %s %v", r, source, err)
	}

	// 示例 F: 生成快照后修改全局配置，旧账单明细只依赖快照不变
	period, snap, err := service.TerminationBillPlan(r, "2026-01-01", "2026-03-31", "2026-01-20", 0)
	if err != nil || period.End != "2026-01-19" {
		t.Fatalf("termination plan = %+v %v", period, err)
	}
	detailJSON, err := snap.DetailJSON()
	if err != nil {
		t.Fatal(err)
	}
	snapshotJSON, err := snap.SnapshotJSON()
	if err != nil {
		t.Fatal(err)
	}
	global.Unit = "month"
	global.RateCents = 999900
	raw, _ = json.Marshal(global)
	if err := st.SetMeta(ctx, "billing_rules_default", string(raw)); err != nil {
		t.Fatal(err)
	}
	lines, err := service.ParseBillDetailJSON(detailJSON)
	if err != nil {
		t.Fatal(err)
	}
	if lines[0].Kind != "rule" || lines[len(lines)-1].Kind != "total" ||
		lines[len(lines)-1].AmountCents != snap.TotalCents {
		t.Fatalf("detail lines malformed: %+v", lines)
	}
	loadedSnap, err := service.ParseRuleSnapshotJSON(snapshotJSON)
	if err != nil || loadedSnap.Rules.RateCents != 10000 || loadedSnap.TotalCents != snap.TotalCents {
		t.Fatalf("frozen snapshot mismatch: %+v %v", loadedSnap, err)
	}
}

func TestTailAbsorptionWholeVsMonthlyAndManual(t *testing.T) {
	rules := rulesWithRate(1000)
	wholeSnaps, err := service.ComputeBillSnapshots(rules, service.BillingModeWhole, "2026-01-15", "2026-03-31", 0, false)
	if err != nil || len(wholeSnaps) != 1 {
		t.Fatalf("whole snaps = %d %v", len(wholeSnaps), err)
	}
	monthlySnaps, err := service.ComputeBillSnapshots(rules, service.BillingModeMonthly, "2026-01-15", "2026-03-31", 0, false)
	if err != nil || len(monthlySnaps) != 3 {
		t.Fatalf("monthly snaps = %d %v", len(monthlySnaps), err)
	}
	sum := int64(0)
	for _, s := range monthlySnaps {
		sum += s.TotalCents
	}
	if sum != wholeSnaps[0].TotalCents {
		t.Fatalf("Σ monthly = %d, want whole %d", sum, wholeSnaps[0].TotalCents)
	}
	// 逐期手工生成末期吸收已生成各期合计：lease 1/1..1/3 日租 1 分（全段 3 分？用折算场景构造 1000 分 3 期）
	tailRules := rulesWithRate(1000)
	// 2026-01-01..2026-03-03 按月折算，末期单独调用时吸收前两期合计
	periods, err := service.SplitBillingPeriods(tailRules, service.BillingModeMonthly, "2026-01-01", "2026-03-03")
	if err != nil || len(periods) != 3 {
		t.Fatalf("periods: %v", err)
	}
	s1, err := service.CalculateBill(tailRules, periods[0].Start, periods[0].End)
	if err != nil {
		t.Fatal(err)
	}
	s2, err := service.CalculateBill(tailRules, periods[1].Start, periods[1].End)
	if err != nil {
		t.Fatal(err)
	}
	lastSnap, err := service.ComputeFinalPeriodSnapshot(tailRules, "2026-01-01", periods[2].Start, periods[2].End, s1.TotalCents+s2.TotalCents, false)
	if err != nil {
		t.Fatal(err)
	}
	ref, err := service.CalculateBill(tailRules, "2026-01-01", "2026-03-03")
	if err != nil {
		t.Fatal(err)
	}
	if s1.TotalCents+s2.TotalCents+lastSnap.TotalCents != ref.TotalCents {
		t.Fatalf("manual tail sum = %d, want %d", s1.TotalCents+s2.TotalCents+lastSnap.TotalCents, ref.TotalCents)
	}
}

func TestTerminationProrateFalseAndBoundary(t *testing.T) {
	rules := rulesWithRate(31000)
	rules.TerminationProrate = false
	// head_only：1/20 退租 → 最后计费日 1/19，不足段按整月规则计
	period, snap, err := service.TerminationBillPlan(rules, "2026-01-01", "2026-12-31", "2026-01-20", 0)
	if err != nil || period.End != "2026-01-19" || snap.TotalCents != 31000 {
		t.Fatalf("termination_prorate=false head_only = %+v %+v %v", period, snap, err)
	}
	rules.Boundary = "head_tail"
	period, snap, err = service.TerminationBillPlan(rules, "2026-01-01", "2026-12-31", "2026-01-20", 0)
	if err != nil || period.End != "2026-01-20" || snap.TotalCents != 31000 {
		t.Fatalf("termination_prorate=false head_tail = %+v %+v %v", period, snap, err)
	}
	// 正常退租（termination_prorate=true）按天折算
	rules.TerminationProrate = true
	rules.Boundary = "head_only"
	_, snap, err = service.TerminationBillPlan(rules, "2026-01-01", "2026-12-31", "2026-01-20", 0)
	if err != nil || snap.TotalCents != 31000*19/31 {
		t.Fatalf("termination_prorate=true = %+v %v", snap, err)
	}
}

func TestDetectContractRateCentsExampleI(t *testing.T) {
	fields := []model.FieldDefinition{
		{Entity: "contract", Key: "custom_rent", Label: "月租金（补充）", Type: model.FieldTypeMoney},
		{Entity: "contract", Key: "daily_label", Label: "日租金", Type: model.FieldTypeMoney},
	}
	if cents, ok := service.DetectContractRateCents(map[string]any{"monthly_rent": 2500}, fields); !ok || cents != 250000 {
		t.Fatalf("monthly_rent prefill = %d %v", cents, ok)
	}
	if cents, ok := service.DetectContractRateCents(map[string]any{"rent": "1200.5"}, fields); !ok || cents != 120050 {
		t.Fatalf("rent prefill = %d %v", cents, ok)
	}
	if cents, ok := service.DetectContractRateCents(map[string]any{"custom_rent": 800}, fields); !ok || cents != 80000 {
		t.Fatalf("label prefill = %d %v", cents, ok)
	}
	if cents, ok := service.DetectContractRateCents(map[string]any{}, fields); ok || cents != 0 {
		t.Fatalf("no prefill expected: %d %v", cents, ok)
	}
}

func TestBillInsertDuplicateAndVoidWithStore(t *testing.T) {
	svc, rd, st := openService(t)
	ctx := context.Background()
	// 通过 st 直接验证引擎输出可序列化后写入 WI-01 表结构、同周期拒重与作废重生成
	partyID := "pty_test_billing"
	if err := st.PutParty(ctx, &model.Party{ID: partyID, Kind: model.PartyPerson, Name: "存储联测", Data: map[string]any{}}); err != nil {
		t.Fatal(err)
	}
	contract := mustContract(t, svc, service.ContractInput{
		Year: 2026, Title: "存储联测合同", PartyBID: partyID,
		LeaseStart: "2026-01-01", LeaseEnd: "2026-03-31", Status: "生效",
	})
	snaps, err := service.ComputeBillSnapshots(rulesWithRate(123456), service.BillingModeMonthly, "2026-01-01", "2026-03-31", 0, false)
	if err != nil || len(snaps) != 3 {
		t.Fatal(err)
	}
	for i, snap := range snaps {
		p := "2026-0" + string(rune('1'+i))
		detailJSON, _ := snap.DetailJSON()
		snapshotJSON, _ := snap.SnapshotJSON()
		bill := &store.Bill{
			ContractID: contract.ID, BillNo: "BZ-2026-000" + string(rune('1'+i)),
			PeriodIndex: i + 1, PeriodStart: p + "-01", PeriodEnd: p + "-28",
			AmountCents: snap.TotalCents, DetailJSON: detailJSON, RuleSnapshotJSON: snapshotJSON,
		}
		if err := st.InsertBill(ctx, bill); err != nil {
			t.Fatalf("insert bill %d: %v", i, err)
		}
	}
	if err := st.InsertBill(ctx, &store.Bill{
		ContractID: contract.ID, BillNo: "BZ-2026-0099",
		PeriodStart: "2026-01-01", PeriodEnd: "2026-01-28",
	}); err == nil {
		t.Fatal("partial unique index should reject duplicate active period")
	}
	bills, err := rd.ListBillsByContract(ctx, contract.ID)
	if err != nil || len(bills) != 3 {
		t.Fatalf("list bills = %d %v", len(bills), err)
	}
	if err := st.VoidBill(ctx, bills[0].ID, "2026-02-01T00:00:00Z"); err != nil {
		t.Fatal(err)
	}
	lines, err := service.ParseBillDetailJSON(bills[0].DetailJSON)
	if err != nil || lines[0].Kind != "rule" || lines[len(lines)-1].Kind != "total" {
		t.Fatalf("detail lines from stored bill: %+v %v", lines, err)
	}
}
