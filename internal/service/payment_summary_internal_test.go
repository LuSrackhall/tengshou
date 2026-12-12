package service

// 收款摘要「到期应收」内部测试（receivables-due-basis）：直接驱动
// dueReceivableCents 与 model.NewPaymentSummary，覆盖自然月、首残月、
// 日租折月、年租平摊、未来起租、手工/终止/非法租期兜底与状态边界。

import (
	"testing"
	"time"

	"github.com/LuSrackhall/tengshou/internal/model"
)

func dueOn(t *testing.T, contract model.Contract, assets []model.ContractAsset, asOf string) int64 {
	t.Helper()
	date, err := time.Parse("2006-01-02", asOf)
	if err != nil {
		t.Fatal(err)
	}
	cents, err := dueReceivableCents(contract, assets, date)
	if err != nil {
		t.Fatalf("dueReceivableCents(%s): %v", asOf, err)
	}
	return cents
}

func TestDueReceivableCents(t *testing.T) {
	natural := model.Contract{
		ID: "ctr_natural", Status: model.ContractActive, PricingMode: model.PricingModeAssets,
		LeaseStart: "2026-01-01", LeaseEnd: "2026-12-31", Amount: 36000,
	}
	monthly := []model.ContractAsset{{AssetID: "a1", RentScheme: model.RentSchemeNaturalMonth, MonthlyRent: 3000}}
	if got := dueOn(t, natural, monthly, "2026-03-15"); got != 900000 {
		t.Fatalf("natural months due = %d, want 900000", got)
	}
	// 到期日之后全期到期（整年特例 = 12 个月 × 3000）。
	if got := dueOn(t, natural, monthly, "2027-01-15"); got != 3600000 {
		t.Fatalf("full term due = %d, want 3600000", got)
	}
	// 起租日之前为 0。
	if got := dueOn(t, natural, monthly, "2025-12-31"); got != 0 {
		t.Fatalf("future lease due = %d, want 0", got)
	}

	// 首残月：17/31 × 3100 = 1700。
	partialStart := natural
	partialStart.LeaseStart = "2026-01-15"
	partialStart.Amount = 37200
	partialMonthly := []model.ContractAsset{{AssetID: "a1", RentScheme: model.RentSchemeNaturalMonth, MonthlyRent: 3100}}
	if got := dueOn(t, partialStart, partialMonthly, "2026-01-20"); got != 170000 {
		t.Fatalf("partial first month due = %d, want 170000", got)
	}

	// 日租折月：17 天 + 28 天 = 45 天 × 100 = 4500。
	daily := model.Contract{
		ID: "ctr_daily", Status: model.ContractActive, PricingMode: model.PricingModeAssets,
		LeaseStart: "2026-01-15", LeaseEnd: "2026-03-31", Amount: 7500,
	}
	dailyAssets := []model.ContractAsset{{AssetID: "a2", RentScheme: model.RentSchemeDailyToMonth, DailyRent: 100}}
	if got := dueOn(t, daily, dailyAssets, "2026-02-10"); got != 450000 {
		t.Fatalf("daily due = %d, want 450000", got)
	}

	// 年租平摊：6 个整月 × (12000 ÷ 12) = 6000。
	annual := model.Contract{
		ID: "ctr_annual", Status: model.ContractActive, PricingMode: model.PricingModeAssets,
		LeaseStart: "2026-01-01", LeaseEnd: "2026-12-31", Amount: 12000,
	}
	annualAssets := []model.ContractAsset{{AssetID: "a3", RentScheme: model.RentSchemeAnnualAverage, AnnualRent: 12000, DailyRent: 200}}
	if got := dueOn(t, annual, annualAssets, "2026-06-15"); got != 600000 {
		t.Fatalf("annual due = %d, want 600000", got)
	}

	// 手工合同 / 无资产快照 / 非法租期：到期应收 = 合同应收。
	manual := model.Contract{ID: "ctr_manual", Status: model.ContractActive, PricingMode: model.PricingModeManual, Amount: 5000}
	if got := dueOn(t, manual, nil, "2026-06-15"); got != 500000 {
		t.Fatalf("manual due = %d, want 500000", got)
	}
	noAssets := natural
	noAssets.Amount = 36000
	if got := dueOn(t, noAssets, nil, "2026-03-15"); got != 3600000 {
		t.Fatalf("missing snapshot due = %d, want contract receivable", got)
	}
	badLease := natural
	badLease.LeaseStart = "not-a-date"
	if got := dueOn(t, badLease, monthly, "2026-03-15"); got != 3600000 {
		t.Fatalf("invalid lease due = %d, want contract receivable", got)
	}

	// 终止合同：全部按已存结算额到期，不看计价模式与租期。
	settled := 1234.56
	terminated := model.Contract{
		ID: "ctr_terminated", Status: model.ContractTerminated, PricingMode: model.PricingModeAssets,
		LeaseStart: "2026-01-01", LeaseEnd: "2026-12-31", Amount: 36000,
		TerminationReceivable: &settled,
	}
	if got := dueOn(t, terminated, monthly, "2026-03-15"); got != 123456 {
		t.Fatalf("terminated due = %d, want 123456", got)
	}
	// 归档保留结算额（指针优先于状态）。
	archived := terminated
	archived.Status = model.ContractArchived
	if got := dueOn(t, archived, monthly, "2026-03-15"); got != 123456 {
		t.Fatalf("archived settled due = %d, want 123456", got)
	}

	// 到期应收不得超过合同应收。
	capped := natural
	capped.Amount = 10000
	if got := dueOn(t, capped, monthly, "2027-01-15"); got != 1000000 {
		t.Fatalf("capped due = %d, want 1000000", got)
	}
}

func TestNewPaymentSummaryStates(t *testing.T) {
	// 应收 36000、到期 9000、已收 3000：部分收，欠款只看到期部分。
	partial := model.NewPaymentSummary(3600000, 900000, 300000, 0)
	if partial.State != model.PaymentStatePartial || partial.Outstanding != 6000 ||
		partial.Prepaid != 0 || partial.Overpaid != 0 || partial.DueReceivable != 9000 {
		t.Fatalf("partial summary = %+v", partial)
	}
	// 已收覆盖到期：已收齐，无预收（已收=到期）。
	paid := model.NewPaymentSummary(3600000, 900000, 900000, 0)
	if paid.State != model.PaymentStatePaid || paid.Outstanding != 0 ||
		paid.Prepaid != 0 || paid.Overpaid != 0 {
		t.Fatalf("paid summary = %+v", paid)
	}
	// 已收超过到期但未超过合同：预收，不是应退。
	prepaid := model.NewPaymentSummary(3600000, 900000, 1200000, 0)
	if prepaid.State != model.PaymentStatePaid || prepaid.Outstanding != 0 ||
		prepaid.Prepaid != 3000 || prepaid.Overpaid != 0 {
		t.Fatalf("prepaid summary = %+v", prepaid)
	}
	// 已收超过合同：多收应退优先，预收=0。
	overpaid := model.NewPaymentSummary(3600000, 900000, 3700000, 0)
	if overpaid.State != model.PaymentStateOverpaid || overpaid.Prepaid != 0 ||
		overpaid.Overpaid != 1000 {
		t.Fatalf("overpaid summary = %+v", overpaid)
	}
	// 一分未收且到期>0：未收。
	unpaid := model.NewPaymentSummary(3600000, 900000, 0, 0)
	if unpaid.State != model.PaymentStateUnpaid || unpaid.Outstanding != 9000 {
		t.Fatalf("unpaid summary = %+v", unpaid)
	}
	// 到期应收按合同应收封顶。
	clamped := model.NewPaymentSummary(100000, 200000, 100000, 0)
	if clamped.DueReceivable != 1000 || clamped.State != model.PaymentStatePaid || clamped.Outstanding != 0 {
		t.Fatalf("clamped summary = %+v", clamped)
	}
	// 应收=0 视为已收齐；再收钱才算多收。
	zero := model.NewPaymentSummary(0, 0, 0, 0)
	if zero.State != model.PaymentStatePaid || zero.Outstanding != 0 {
		t.Fatalf("zero summary = %+v", zero)
	}
}
