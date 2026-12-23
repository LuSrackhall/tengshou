package service_test

// 合同台账只读展示明细（issue #158）：Service.ListContracts 为 app 列表附带
// 每件资产的 asset_name/months/partial_days/formula，不写库、不改合同金额；
// 缺租期草稿跳过、明细计算失败仅 Warn 不阻断、批量读取失败向上报错。

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
	"testing"

	_ "modernc.org/sqlite"

	"github.com/LuSrackhall/tengshou/internal/model"
	"github.com/LuSrackhall/tengshou/internal/service"
)

func TestListContractsFillsAssetDisplay(t *testing.T) {
	svc, rd, st := openService(t)
	ctx := context.Background()
	party := mustParty(t, svc, "来源提示租户")
	monthly := saveRentAsset(t, svc, "自然月房产", model.RentSchemeNaturalMonth, 3000, 0, 0)
	daily := saveRentAsset(t, svc, "日租房产", model.RentSchemeDailyToMonth, 0, 150, 0)
	annual := saveRentAsset(t, svc, "年租房产", model.RentSchemeAnnualAverage, 0, 150, 36000)

	contract := mustContract(t, svc, service.ContractInput{
		Year: 2026, Title: "三资产展示合同", PartyBID: party.ID,
		LeaseStart: "2026-01-01", LeaseEnd: "2026-12-31",
		Assets: []service.ContractAssetInput{
			{AssetID: monthly.ID}, {AssetID: daily.ID}, {AssetID: annual.ID},
		},
	})
	list, err := svc.ListContracts(ctx, model.ListFilter{})
	if err != nil {
		t.Fatal(err)
	}
	if list.Total != 1 || len(list.Items) != 1 {
		t.Fatalf("list = %+v", list)
	}
	item := list.Items[0]
	if len(item.Assets) != 3 {
		t.Fatalf("assets = %+v", item.Assets)
	}
	wantIDs := []string{monthly.ID, daily.ID, annual.ID}
	wantNames := []string{"自然月房产", "日租房产", "年租房产"}
	wantMonths := []int{12, 0, 12}
	wantPartial := []int{0, 365, 0}
	wantFormulas := []string{"12 个月 × 3,000.00", "365 天 × 150.00", "1 年 × 36,000.00"}
	wantAmounts := []float64{36000, 54750, 36000}
	for i, link := range item.Assets {
		if link.AssetID != wantIDs[i] || link.AssetName != wantNames[i] ||
			link.Months != wantMonths[i] || link.PartialDays != wantPartial[i] ||
			link.Formula != wantFormulas[i] || link.Amount != wantAmounts[i] {
			t.Fatalf("asset[%d] = %+v", i, link)
		}
	}
	if contract.Amount != 126750 || item.Amount != 126750 {
		t.Fatalf("amount = %v / %v, want 126750 unchanged", contract.Amount, item.Amount)
	}

	// 自然月残月：12 个整月 + 17 天按 formula 原文，不反推月数。
	partialAsset := saveRentAsset(t, svc, "残月房产", model.RentSchemeNaturalMonth, 1000, 0, 0)
	partial := mustContract(t, svc, service.ContractInput{
		Year: 2027, Title: "残月展示合同", PartyBID: party.ID,
		LeaseStart: "2027-01-01", LeaseEnd: "2028-01-17",
		Assets: []service.ContractAssetInput{{AssetID: partialAsset.ID}},
	})
	partialList, err := svc.ListContracts(ctx, model.ListFilter{Year: 2027})
	if err != nil {
		t.Fatal(err)
	}
	if len(partialList.Items) != 1 || len(partialList.Items[0].Assets) != 1 {
		t.Fatalf("partial list = %+v", partialList)
	}
	pl := partialList.Items[0].Assets[0]
	if pl.Months != 12 || pl.PartialDays != 17 ||
		pl.Formula != "12 个月 × 1,000.00 + 17/31 × 1,000.00" || pl.Amount != 12548.39 {
		t.Fatalf("partial asset = %+v", pl)
	}
	if partial.Amount != 12548.39 {
		t.Fatalf("partial contract amount = %v", partial.Amount)
	}

	// 缺租期草稿：跳过明细计算，仍附名称，Formula 空、Months 0、合同金额 0。
	draftAsset := saveRentAsset(t, svc, "草稿房产", model.RentSchemeNaturalMonth, 1000, 0, 0)
	draft := mustContract(t, svc, service.ContractInput{
		Year: 2028, Title: "缺租期草稿合同", PartyBID: party.ID, Status: "草稿",
		Assets: []service.ContractAssetInput{{AssetID: draftAsset.ID}},
	})
	if draft.Amount != 0 {
		t.Fatalf("draft amount = %v, want 0", draft.Amount)
	}
	draftList, err := svc.ListContracts(ctx, model.ListFilter{Year: 2028})
	if err != nil {
		t.Fatal(err)
	}
	if len(draftList.Items) != 1 || len(draftList.Items[0].Assets) != 1 {
		t.Fatalf("draft list = %+v", draftList)
	}
	dl := draftList.Items[0].Assets[0]
	if dl.AssetName != "草稿房产" || dl.Formula != "" || dl.Months != 0 || dl.PartialDays != 0 {
		t.Fatalf("draft asset = %+v", dl)
	}

	// 明细计算失败不阻断（slog.Warn 路径）：直接写 pricing_mode=assets、
	// 快照月租 0、租期合法 → ListContracts 成功，仍附名称，明细为空。
	brokenAsset := saveRentAsset(t, svc, "坏租金房产", model.RentSchemeNaturalMonth, 0, 0, 0)
	broken := model.Contract{
		Title: "坏租金合同", Year: 2029, PricingMode: model.PricingModeAssets,
		Status: model.ContractDraft, LeaseStart: "2029-01-01", LeaseEnd: "2029-12-31",
		Assets: []model.ContractAsset{{
			AssetID: brokenAsset.ID, Position: 0,
			RentScheme: model.RentSchemeNaturalMonth, MonthlyRent: 0,
		}},
	}
	if err := st.PutContract(ctx, &broken); err != nil {
		t.Fatal(err)
	}
	brokenList, err := svc.ListContracts(ctx, model.ListFilter{Year: 2029})
	if err != nil {
		t.Fatalf("broken pricing must not block list: %v", err)
	}
	if len(brokenList.Items) != 1 || len(brokenList.Items[0].Assets) != 1 {
		t.Fatalf("broken list = %+v", brokenList)
	}
	bl := brokenList.Items[0].Assets[0]
	if bl.AssetName != "坏租金房产" || bl.Formula != "" || bl.Months != 0 {
		t.Fatalf("broken asset = %+v", bl)
	}

	// 手工合同：Assets 保持 nil，JSON 不含 assets 键；资产合同含附加展示字段。
	manual := mustContract(t, svc, service.ContractInput{
		Year: 2026, Title: "手工金额合同", PartyBID: party.ID, Amount: 500,
	})
	manualList, err := svc.ListContracts(ctx, model.ListFilter{Year: 2026})
	if err != nil {
		t.Fatal(err)
	}
	var manualItem, assetItem model.Contract
	for _, entry := range manualList.Items {
		switch entry.ID {
		case manual.ID:
			manualItem = entry
		case contract.ID:
			assetItem = entry
		}
	}
	if manualItem.ID == "" || assetItem.ID == "" {
		t.Fatalf("missing items: %+v", manualList.Items)
	}
	if manualItem.Assets != nil {
		t.Fatalf("manual contract assets should stay nil: %+v", manualItem.Assets)
	}
	manualJSON, err := json.Marshal(manualItem)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(manualJSON), `"assets"`) {
		t.Fatalf("manual contract JSON must not contain assets: %s", manualJSON)
	}
	assetJSON, err := json.Marshal(assetItem)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"assets":[`, `"asset_name":"自然月房产"`, `"formula":"12 个月 × 3,000.00"`} {
		if !strings.Contains(string(assetJSON), want) {
			t.Fatalf("asset contract JSON missing %s: %s", want, assetJSON)
		}
	}

	// 详情路径不受影响：GetContractDetail 仍填充 Assets[0].Asset。
	detail, err := rd.GetContractDetail(ctx, contract.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(detail.Contract.Assets) != 3 || detail.Contract.Assets[0].Asset == nil ||
		detail.Contract.Assets[0].Asset.Name != "自然月房产" {
		t.Fatalf("detail assets = %+v", detail.Contract.Assets)
	}

	// 错误路径：批量读取失败向上传播（读取合同资产快照: …），不返回半成品。
	raw, err := sql.Open("sqlite", "file:"+st.Path())
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	if _, err := raw.ExecContext(ctx, `DROP TABLE contract_assets`); err != nil {
		t.Fatalf("drop contract_assets: %v", err)
	}
	if _, err := svc.ListContracts(ctx, model.ListFilter{}); err == nil ||
		!strings.Contains(err.Error(), "读取合同资产快照") {
		t.Fatalf("dropped table error = %v, want wrapped 读取合同资产快照", err)
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := rd.ListContractAssetsWithNames(cancelled, []string{contract.ID}); err == nil {
		t.Fatal("cancelled ctx must return an error")
	}
}
