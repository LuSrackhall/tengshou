package service_test

import (
	"context"
	"errors"
	"testing"

	"github.com/LuSrackhall/tengshou/internal/model"
	"github.com/LuSrackhall/tengshou/internal/service"
)

// TestCreateContractExplicitPricingMode pins the create-time pricing_mode
// channel (issue #189 §2): explicit manual keeps the input amount, explicit
// assets recomputes from the rent snapshot, and the combination constraints
// still hold for every create path.
func TestCreateContractExplicitPricingMode(t *testing.T) {
	svc, _, _ := openService(t)
	ctx := context.Background()
	party := mustParty(t, svc, "口径租户")
	a1 := saveRentAsset(t, svc, "口径房产甲", model.RentSchemeNaturalMonth, 1000, 0, 0)
	a2 := saveRentAsset(t, svc, "口径房产乙", model.RentSchemeNaturalMonth, 2000, 0, 0)

	manual, _, err := svc.SaveContract(ctx, service.ContractInput{
		Year: 2026, Title: "显式手工单资产", PartyBID: party.ID,
		LeaseStart: "2026-01-01", LeaseEnd: "2026-12-31",
		AssetID: a1.ID, Amount: 1000, PricingMode: model.PricingModeManual,
	})
	if err != nil {
		t.Fatalf("manual single asset: %v", err)
	}
	if manual.PricingMode != model.PricingModeManual || manual.Amount != 1000 ||
		len(manual.Assets) != 1 || manual.Assets[0].AssetID != a1.ID {
		t.Fatalf("manual single asset contract = %+v", manual)
	}

	_, _, err = svc.SaveContract(ctx, service.ContractInput{
		Year: 2026, Title: "显式手工双资产", PartyBID: party.ID,
		Assets:      []service.ContractAssetInput{{AssetID: a1.ID}, {AssetID: a2.ID}},
		PricingMode: model.PricingModeManual,
	})
	if code := businessCode(t, err); code != "invalid_assets" {
		t.Fatalf("manual with two assets code = %q, want invalid_assets", code)
	}

	_, _, err = svc.SaveContract(ctx, service.ContractInput{
		Year: 2026, Title: "显式自动零资产", PartyBID: party.ID,
		Assets:      []service.ContractAssetInput{},
		PricingMode: model.PricingModeAssets,
	})
	if code := businessCode(t, err); code != "invalid_assets" {
		t.Fatalf("assets with zero assets code = %q, want invalid_assets", code)
	}

	legacyManual, _, err := svc.SaveContract(ctx, service.ContractInput{
		Year: 2026, Title: "显式手工仅 asset_id", PartyBID: party.ID,
		LeaseStart: "2026-01-01", LeaseEnd: "2026-12-31",
		AssetID: a1.ID, Amount: 888, PricingMode: model.PricingModeManual,
	})
	if err != nil {
		t.Fatalf("manual asset_id: %v", err)
	}
	if legacyManual.PricingMode != model.PricingModeManual || legacyManual.Amount != 888 ||
		len(legacyManual.Assets) != 1 || legacyManual.AssetID != a1.ID {
		t.Fatalf("manual asset_id contract = %+v", legacyManual)
	}

	legacyAssets, _, err := svc.SaveContract(ctx, service.ContractInput{
		Year: 2026, Title: "显式自动仅 asset_id", PartyBID: party.ID,
		LeaseStart: "2026-01-01", LeaseEnd: "2026-12-31",
		AssetID: a1.ID, PricingMode: model.PricingModeAssets,
	})
	if err != nil {
		t.Fatalf("assets asset_id: %v", err)
	}
	if legacyAssets.PricingMode != model.PricingModeAssets || legacyAssets.Amount != 12000 ||
		len(legacyAssets.Assets) != 1 || legacyAssets.AssetID != a1.ID {
		t.Fatalf("assets asset_id contract = %+v", legacyAssets)
	}

	legacyInfer, _, err := svc.SaveContract(ctx, service.ContractInput{
		Year: 2026, Title: "未声明口径单资产", PartyBID: party.ID,
		LeaseStart: "2026-01-01", LeaseEnd: "2026-12-31",
		Assets: []service.ContractAssetInput{{AssetID: a1.ID}},
	})
	if err != nil {
		t.Fatalf("implicit assets: %v", err)
	}
	if legacyInfer.PricingMode != model.PricingModeAssets || legacyInfer.Amount != 12000 {
		t.Fatalf("implicit assets contract = %+v", legacyInfer)
	}

	// 非法 pricing_mode：负载保持 0 件资产，确保命中字段校验（422）而不是
	// 先返回 invalid_assets（409）。
	var validation *service.ValidationErrors
	_, _, err = svc.SaveContract(ctx, service.ContractInput{
		Year: 2026, Title: "非法口径", PartyBID: party.ID,
		Assets: []service.ContractAssetInput{}, PricingMode: "foo",
	})
	if !errors.As(err, &validation) || len(validation.Items) == 0 ||
		validation.Items[0].Field != "pricing_mode" {
		t.Fatalf("invalid pricing_mode error = %v", err)
	}
}

// TestRenewalInheritsSourcePricingMode pins the renewal inheritance path
// (issue #189 §2): an undeclared pricing_mode on a renewal create inherits the
// source contract mode, so a manual source stays manual even with assets, and
// clearing the assets of an assets source is rejected instead of silently
// downgrading to manual.
func TestRenewalInheritsSourcePricingMode(t *testing.T) {
	svc, _, _ := openService(t)
	ctx := context.Background()
	party := mustParty(t, svc, "续签继承租户")
	a1 := saveRentAsset(t, svc, "继承房产甲", model.RentSchemeNaturalMonth, 1000, 0, 0)
	a2 := saveRentAsset(t, svc, "继承房产乙", model.RentSchemeNaturalMonth, 2000, 0, 0)

	manualSource := mustContract(t, svc, service.ContractInput{
		Year: 2025, Title: "手工来源合同（2025 年）", PartyBID: party.ID,
		Amount: 1000, LeaseStart: "2025-01-01", LeaseEnd: "2025-12-31",
		Status: model.ContractActive,
	})
	if manualSource.PricingMode != model.PricingModeManual {
		t.Fatalf("manual source pricing mode = %q", manualSource.PricingMode)
	}

	inherited, _, err := svc.SaveContract(ctx, service.ContractInput{
		Year: 2026, Title: "续签继承手工口径", PartyBID: party.ID,
		LeaseStart: "2026-01-01", LeaseEnd: "2026-12-31",
		Assets:           []service.ContractAssetInput{{AssetID: a1.ID}},
		Amount:           1000,
		SourceContractID: manualSource.ID,
	})
	if err != nil {
		t.Fatalf("renewal inheriting manual: %v", err)
	}
	if inherited.PricingMode != model.PricingModeManual || inherited.Amount != 1000 ||
		len(inherited.Assets) != 1 || inherited.Assets[0].AssetID != a1.ID {
		t.Fatalf("inherited manual renewal = %+v", inherited)
	}

	_, _, err = svc.SaveContract(ctx, service.ContractInput{
		Year: 2026, Title: "续签继承手工口径双资产", PartyBID: party.ID,
		LeaseStart: "2026-01-01", LeaseEnd: "2026-12-31",
		Assets:           []service.ContractAssetInput{{AssetID: a1.ID}, {AssetID: a2.ID}},
		Amount:           1000,
		SourceContractID: manualSource.ID,
	})
	if code := businessCode(t, err); code != "invalid_assets" {
		t.Fatalf("inherited manual with two assets code = %q, want invalid_assets", code)
	}

	assetsSource := mustContract(t, svc, service.ContractInput{
		Year: 2026, Title: "自动计价来源合同", PartyBID: party.ID,
		LeaseStart: "2026-01-01", LeaseEnd: "2026-12-31", Status: model.ContractActive,
		Assets: []service.ContractAssetInput{{AssetID: a1.ID}, {AssetID: a2.ID}},
	})
	if assetsSource.PricingMode != model.PricingModeAssets {
		t.Fatalf("assets source pricing mode = %q", assetsSource.PricingMode)
	}

	for _, tc := range []struct {
		name    string
		assets  []service.ContractAssetInput
		assetID string
	}{
		{"empty assets slice", []service.ContractAssetInput{}, ""},
		{"omitted assets and asset_id", nil, ""},
	} {
		t.Run("renew assets source with "+tc.name, func(t *testing.T) {
			_, _, err := svc.SaveContract(ctx, service.ContractInput{
				Year: 2027, Title: "清空资产的自动续签", PartyBID: party.ID,
				LeaseStart: "2027-01-01", LeaseEnd: "2027-12-31",
				Assets: tc.assets, AssetID: tc.assetID,
				SourceContractID: assetsSource.ID,
			})
			if code := businessCode(t, err); code != "invalid_assets" {
				t.Fatalf("assets renewal clearing assets code = %q, want invalid_assets", code)
			}
		})
	}
}

// TestUpdateIgnoresPricingMode pins that updates ignore pricing_mode and keep
// the stored mode (editing never switches manual <-> assets, issue #189 §2).
func TestUpdateIgnoresPricingMode(t *testing.T) {
	svc, _, _ := openService(t)
	ctx := context.Background()
	party := mustParty(t, svc, "口径更新租户")
	a1 := saveRentAsset(t, svc, "更新房产甲", model.RentSchemeNaturalMonth, 1000, 0, 0)

	manual := mustContract(t, svc, service.ContractInput{
		Year: 2026, Title: "更新手工合同", PartyBID: party.ID,
		LeaseStart: "2026-01-01", LeaseEnd: "2026-12-31",
		AssetID: a1.ID, Amount: 1000, PricingMode: model.PricingModeManual,
	})
	updatedManual, _, err := svc.SaveContract(ctx, service.ContractInput{
		ID: manual.ID, Title: manual.Title, PartyBID: party.ID,
		LeaseStart: manual.LeaseStart, LeaseEnd: manual.LeaseEnd,
		Amount: manual.Amount, PricingMode: model.PricingModeAssets,
	})
	if err != nil {
		t.Fatalf("update manual contract: %v", err)
	}
	if updatedManual.PricingMode != model.PricingModeManual || updatedManual.Amount != 1000 {
		t.Fatalf("manual contract switched on update: %+v", updatedManual)
	}

	assetsDraft := mustContract(t, svc, service.ContractInput{
		Year: 2026, Title: "更新自动合同", PartyBID: party.ID,
		LeaseStart: "2026-01-01", LeaseEnd: "2026-12-31",
		Assets: []service.ContractAssetInput{{AssetID: a1.ID}},
	})
	if assetsDraft.PricingMode != model.PricingModeAssets {
		t.Fatalf("assets draft pricing mode = %q", assetsDraft.PricingMode)
	}
	updatedAssets, _, err := svc.SaveContract(ctx, service.ContractInput{
		ID: assetsDraft.ID, Title: assetsDraft.Title, PartyBID: party.ID,
		LeaseStart: assetsDraft.LeaseStart, LeaseEnd: assetsDraft.LeaseEnd,
		Amount: assetsDraft.Amount, PricingMode: model.PricingModeManual,
	})
	if err != nil {
		t.Fatalf("update assets contract: %v", err)
	}
	if updatedAssets.PricingMode != model.PricingModeAssets || updatedAssets.Amount != 12000 {
		t.Fatalf("assets contract switched on update: %+v", updatedAssets)
	}
}
