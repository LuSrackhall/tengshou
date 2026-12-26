package service_test

// issue #182：assets 计价合同从 contract_assets 签约快照推导 rate_cents 预填
// （natural_month 精确合计 / annual_average 年租 ÷ 12 估算 / daily_to_month
// 不可折算），并覆盖合同级字段优先、manual 不回归、显式单价覆盖与边界。

import (
	"context"
	"strings"
	"testing"

	"github.com/LuSrackhall/tengshou/internal/model"
	"github.com/LuSrackhall/tengshou/internal/service"
)

func saveAssetsContract(t *testing.T, svc *service.Service, partyID, title string, assets []model.Asset, data map[string]any) model.Contract {
	t.Helper()
	links := make([]service.ContractAssetInput, 0, len(assets))
	for _, a := range assets {
		links = append(links, service.ContractAssetInput{AssetID: a.ID})
	}
	return mustContract(t, svc, service.ContractInput{
		Year: 2026, Title: title, PartyBID: partyID,
		LeaseStart: "2026-01-01", LeaseEnd: "2026-12-31",
		Assets: links, Data: data,
	})
}

func TestAssetsSnapshotPrefillNaturalMonth(t *testing.T) {
	svc, _, _ := openService(t)
	ctx := context.Background()
	party := mustParty(t, svc, "资产预填租户")
	a1 := saveRentAsset(t, svc, "预填房产甲", model.RentSchemeNaturalMonth, 1000, 0, 0)
	a2 := saveRentAsset(t, svc, "预填房产乙", model.RentSchemeNaturalMonth, 1200, 0, 0)
	contract := saveAssetsContract(t, svc, party.ID, "多资产自然月预填合同", []model.Asset{a1, a2}, nil)
	if contract.PricingMode != model.PricingModeAssets || contract.Amount != 26400 {
		t.Fatalf("saved contract pricing = %+v", contract)
	}

	view, err := svc.GetContractBilling(ctx, contract.ID)
	if err != nil || !view.PrefillFound || view.PrefillCents != 220000 ||
		view.PrefillState != service.PrefillStateAssetsMonthly {
		t.Fatalf("billing view prefill = %+v err=%v", view, err)
	}
	cents, ok, err := svc.PrefillContractRateCents(ctx, contract.ID)
	if err != nil || !ok || cents != 220000 {
		t.Fatalf("prefill rate = %d %v %v", cents, ok, err)
	}

	whole := mustGenerateBills(t, svc, service.GenerateBillsInput{ContractID: contract.ID, Mode: "whole"})
	if len(whole) != 1 || whole[0].AmountCents != 2640000 ||
		whole[0].RuleSnapshot.Rules.RateCents != 220000 {
		t.Fatalf("whole bill = %+v", whole)
	}

	// 同配置合同按月批量：12 期、每期 220000、Σ=2640000。
	b1 := saveRentAsset(t, svc, "预填房产丙", model.RentSchemeNaturalMonth, 1000, 0, 0)
	b2 := saveRentAsset(t, svc, "预填房产丁", model.RentSchemeNaturalMonth, 1200, 0, 0)
	monthlyContract := saveAssetsContract(t, svc, party.ID, "多资产自然月按月合同", []model.Asset{b1, b2}, nil)
	monthly := mustGenerateBills(t, svc, service.GenerateBillsInput{ContractID: monthlyContract.ID, Mode: "monthly"})
	if len(monthly) != 12 {
		t.Fatalf("monthly bill count = %d, want 12", len(monthly))
	}
	var sum int64
	for _, bill := range monthly {
		if bill.AmountCents != 220000 {
			t.Fatalf("monthly bill amount = %d, want 220000", bill.AmountCents)
		}
		sum += bill.AmountCents
	}
	if sum != 2640000 {
		t.Fatalf("monthly sum = %d, want 2640000", sum)
	}
}

func TestAssetsSnapshotPrefillSingleAndAnnualAverage(t *testing.T) {
	svc, _, _ := openService(t)
	ctx := context.Background()
	party := mustParty(t, svc, "年租预填租户")

	// 单资产 natural_month。
	singleAsset := saveRentAsset(t, svc, "单资产月租房产", model.RentSchemeNaturalMonth, 1800, 0, 0)
	single := saveAssetsContract(t, svc, party.ID, "单资产自然月合同", []model.Asset{singleAsset}, nil)
	view, err := svc.GetContractBilling(ctx, single.ID)
	if err != nil || !view.PrefillFound || view.PrefillCents != 180000 ||
		view.PrefillState != service.PrefillStateAssetsMonthly {
		t.Fatalf("single asset prefill = %+v err=%v", view, err)
	}

	// annual_average：annual_rent=36000、daily_rent=100 → 300000 分（估算/合计口径）。
	annualAsset := saveRentAsset(t, svc, "年租平摊房产", model.RentSchemeAnnualAverage, 0, 100, 36000)
	annual := saveAssetsContract(t, svc, party.ID, "年租平摊合同", []model.Asset{annualAsset}, nil)
	view, err = svc.GetContractBilling(ctx, annual.ID)
	if err != nil || !view.PrefillFound || view.PrefillCents != 300000 ||
		view.PrefillState != service.PrefillStateAssetsEstimated {
		t.Fatalf("annual average prefill = %+v err=%v", view, err)
	}
	bills := mustGenerateBills(t, svc, service.GenerateBillsInput{ContractID: annual.ID, Mode: "whole"})
	if len(bills) != 1 || bills[0].AmountCents != 3600000 {
		t.Fatalf("annual average whole bill = %+v", bills)
	}

	// 混合 natural_month 1000 + annual_average 年租 12000（÷12=1000）→ 200000、assets_estimated。
	mixMonthly := saveRentAsset(t, svc, "混合月租房产", model.RentSchemeNaturalMonth, 1000, 0, 0)
	mixAnnual := saveRentAsset(t, svc, "混合年租房产", model.RentSchemeAnnualAverage, 0, 50, 12000)
	mixed := saveAssetsContract(t, svc, party.ID, "混合方案合同", []model.Asset{mixMonthly, mixAnnual}, nil)
	view, err = svc.GetContractBilling(ctx, mixed.ID)
	if err != nil || !view.PrefillFound || view.PrefillCents != 200000 ||
		view.PrefillState != service.PrefillStateAssetsEstimated {
		t.Fatalf("mixed prefill = %+v err=%v", view, err)
	}
}

func TestAssetsSnapshotPrefillUnconvertible(t *testing.T) {
	svc, _, _ := openService(t)
	ctx := context.Background()
	party := mustParty(t, svc, "不可折算租户")

	assertUnconvertible := func(t *testing.T, contractID string) {
		t.Helper()
		view, err := svc.GetContractBilling(ctx, contractID)
		if err != nil || view.PrefillFound || view.PrefillCents != 0 ||
			view.PrefillState != service.PrefillStateAssetsUnconvertible {
			t.Fatalf("unconvertible view = %+v err=%v", view, err)
		}
		cents, ok, err := svc.PrefillContractRateCents(ctx, contractID)
		if err != nil || ok || cents != 0 {
			t.Fatalf("unconvertible prefill rate = %d %v %v", cents, ok, err)
		}
		_, err = svc.GenerateBills(ctx, service.GenerateBillsInput{ContractID: contractID, Mode: "whole"})
		if billErrorCode(err) != "invalid_billing_rules" || !strings.Contains(err.Error(), "未获取到有效单价") {
			t.Fatalf("unconvertible generate = %v", err)
		}
	}

	// 纯 daily_to_month。
	dailyAsset := saveRentAsset(t, svc, "日租折月房产", model.RentSchemeDailyToMonth, 0, 100, 0)
	pureDaily := saveAssetsContract(t, svc, party.ID, "纯日租折月合同", []model.Asset{dailyAsset}, nil)
	assertUnconvertible(t, pureDaily.ID)

	// 混合含 daily_to_month（natural_month 1000 + daily 100）。
	monthlyAsset := saveRentAsset(t, svc, "混合日租月租房产", model.RentSchemeNaturalMonth, 1000, 0, 0)
	mixedDaily := saveAssetsContract(t, svc, party.ID, "混合日租折月合同", []model.Asset{monthlyAsset, dailyAsset}, nil)
	assertUnconvertible(t, mixedDaily.ID)
}

func TestAssetsSnapshotPrefillPriorityAndCompatibility(t *testing.T) {
	svc, _, _ := openService(t)
	ctx := context.Background()
	party := mustParty(t, svc, "预填优先级租户")

	// 合同级字段优先：先建 monthly_rent 动态金额字段，再保存带 contract.Data 的 assets 合同。
	if _, err := svc.CreateField(ctx, service.FieldInput{
		Entity: model.FieldEntityContract, Key: "monthly_rent", Label: "月租金",
		Type: model.FieldTypeMoney, InLedger: boolPtr(false), InTemplate: boolPtr(false),
	}); err != nil {
		t.Fatal(err)
	}
	a1 := saveRentAsset(t, svc, "优先级房产甲", model.RentSchemeNaturalMonth, 1000, 0, 0)
	a2 := saveRentAsset(t, svc, "优先级房产乙", model.RentSchemeNaturalMonth, 1200, 0, 0)
	fieldContract := saveAssetsContract(t, svc, party.ID, "合同字段优先合同", []model.Asset{a1, a2},
		map[string]any{"monthly_rent": 500})
	view, err := svc.GetContractBilling(ctx, fieldContract.ID)
	if err != nil || !view.PrefillFound || view.PrefillCents != 50000 ||
		view.PrefillState != service.PrefillStateContractField {
		t.Fatalf("contract field priority prefill = %+v err=%v", view, err)
	}

	// manual 合同（旧式单 asset_id 链接、无租金字段）不从资产快照推导。
	manualAsset := saveRentAsset(t, svc, "手工合同房产", model.RentSchemeNaturalMonth, 3000, 0, 0)
	manual := mustContract(t, svc, service.ContractInput{
		Year: 2026, Title: "手工金额合同", PartyBID: party.ID, Amount: 3000,
		LeaseStart: "2026-01-01", LeaseEnd: "2026-12-31", AssetID: manualAsset.ID,
	})
	if manual.PricingMode != model.PricingModeManual {
		t.Fatalf("manual pricing mode = %q", manual.PricingMode)
	}
	view, err = svc.GetContractBilling(ctx, manual.ID)
	if err != nil || view.PrefillFound || view.PrefillCents != 0 || view.PrefillState != "" {
		t.Fatalf("manual prefill = %+v err=%v", view, err)
	}
	if _, err := svc.GenerateBills(ctx, service.GenerateBillsInput{ContractID: manual.ID, Mode: "whole"}); billErrorCode(err) != "invalid_billing_rules" ||
		!strings.Contains(err.Error(), "未获取到有效单价") {
		t.Fatalf("manual generate error = %v", err)
	}

	// 显式 RateCents 覆盖预填（整年 = 12 × 100000）。
	overrideA1 := saveRentAsset(t, svc, "覆盖房产甲", model.RentSchemeNaturalMonth, 1000, 0, 0)
	overrideA2 := saveRentAsset(t, svc, "覆盖房产乙", model.RentSchemeNaturalMonth, 1200, 0, 0)
	overrideContract := saveAssetsContract(t, svc, party.ID, "显式单价合同", []model.Asset{overrideA1, overrideA2}, nil)
	bills := mustGenerateBills(t, svc, service.GenerateBillsInput{
		ContractID: overrideContract.ID, Mode: "whole", RateCents: int64Ptr(100000),
	})
	if len(bills) != 1 || bills[0].AmountCents != 1200000 ||
		bills[0].RuleSnapshot.Rules.RateCents != 100000 {
		t.Fatalf("explicit rate override = %+v", bills)
	}

	// UpdateContractBilling 未给 rate_cents 时回填预填并返回 prefill_state。
	updateA1 := saveRentAsset(t, svc, "回填房产甲", model.RentSchemeNaturalMonth, 1000, 0, 0)
	updateA2 := saveRentAsset(t, svc, "回填房产乙", model.RentSchemeNaturalMonth, 1200, 0, 0)
	updateContract := saveAssetsContract(t, svc, party.ID, "合同覆盖回填合同", []model.Asset{updateA1, updateA2}, nil)
	updated, err := svc.UpdateContractBilling(ctx, updateContract.ID, map[string]any{"unit": "month"})
	if err != nil || updated.Rules.RateCents != 220000 ||
		updated.PrefillState != service.PrefillStateAssetsMonthly {
		t.Fatalf("contract billing backfill = %+v err=%v", updated, err)
	}
	// 显式 rate_cents 仍按手填保存。
	explicit, err := svc.UpdateContractBilling(ctx, updateContract.ID, map[string]any{"rate_cents": 8800})
	if err != nil || explicit.Rules.RateCents != 8800 || explicit.Source != "contract" {
		t.Fatalf("explicit contract rate = %+v err=%v", explicit, err)
	}
}

func TestAssetsSnapshotPrefillBoundaries(t *testing.T) {
	svc, _, _ := openService(t)
	ctx := context.Background()
	party := mustParty(t, svc, "预填边界租户")

	// ① 非正租金键（rent: 0）不命中合同级字段，回退资产快照。
	if _, err := svc.CreateField(ctx, service.FieldInput{
		Entity: model.FieldEntityContract, Key: "rent", Label: "月租金",
		Type: model.FieldTypeMoney, InLedger: boolPtr(false), InTemplate: boolPtr(false),
	}); err != nil {
		t.Fatal(err)
	}
	zeroFieldAsset := saveRentAsset(t, svc, "零租金键房产", model.RentSchemeNaturalMonth, 1500, 0, 0)
	zeroFieldContract := saveAssetsContract(t, svc, party.ID, "零租金键回退合同",
		[]model.Asset{zeroFieldAsset}, map[string]any{"rent": 0})
	view, err := svc.GetContractBilling(ctx, zeroFieldContract.ID)
	if err != nil || !view.PrefillFound || view.PrefillCents != 150000 ||
		view.PrefillState != service.PrefillStateAssetsMonthly {
		t.Fatalf("zero rent field fallback = %+v err=%v", view, err)
	}

	// ② 已终止合同仍按签约快照预填，单价与终止前一致。
	termAsset := saveRentAsset(t, svc, "终止预填房产", model.RentSchemeNaturalMonth, 2100, 0, 0)
	termContract := mustContract(t, svc, service.ContractInput{
		Year: 2026, Title: "终止预填合同", PartyBID: party.ID,
		LeaseStart: "2026-01-01", LeaseEnd: "2026-12-31", Status: "生效",
		Assets: []service.ContractAssetInput{{AssetID: termAsset.ID}},
	})
	before, err := svc.GetContractBilling(ctx, termContract.ID)
	if err != nil || !before.PrefillFound || before.PrefillCents != 210000 ||
		before.PrefillState != service.PrefillStateAssetsMonthly {
		t.Fatalf("before termination prefill = %+v err=%v", before, err)
	}
	if _, err := svc.TerminateContract(ctx, termContract.ID, service.TerminationInput{
		TerminatedOn: "2026-06-30", Reason: "提前退租",
	}); err != nil {
		t.Fatalf("terminate contract: %v", err)
	}
	after, err := svc.GetContractBilling(ctx, termContract.ID)
	if err != nil || !after.PrefillFound || after.PrefillCents != before.PrefillCents ||
		after.PrefillState != service.PrefillStateAssetsMonthly {
		t.Fatalf("after termination prefill = %+v err=%v", after, err)
	}
}
