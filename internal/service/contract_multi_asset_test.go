package service_test

// S2 多资产合同与自动计价的端到端服务测试（requirements 第 6 节 S2 /
// implementation-plan S2.4-S2.6、S2.9）：多资产保存与校验、草稿重算与
// 签约快照锁定、内容锁与生命周期、逐资产占用、续签带出资产/押金、终止
// 结算与计价预览。

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"

	"github.com/LuSrackhall/tengshou/internal/model"
	"github.com/LuSrackhall/tengshou/internal/service"
)

func floatPtr(v float64) *float64 { return &v }

// saveRentAsset creates an asset archive with one rent scheme configured.
func saveRentAsset(t *testing.T, svc *service.Service, name, scheme string, monthly, daily, annual float64) model.Asset {
	t.Helper()
	asset, _, err := svc.SaveAsset(context.Background(), service.AssetInput{
		Name: name, Data: map[string]any{"address": "幸福路 1 号", "room_no": "501"},
		RentScheme: &scheme, MonthlyRent: floatPtr(monthly), DailyRent: floatPtr(daily), AnnualRent: floatPtr(annual),
	})
	if err != nil {
		t.Fatalf("save asset %s: %v", name, err)
	}
	return asset
}

func TestSaveContractMultiAssetAutoPricing(t *testing.T) {
	svc, rd, _ := openService(t)
	ctx := context.Background()
	party := mustParty(t, svc, "多资产租户")
	a1 := saveRentAsset(t, svc, "幸福里 501", model.RentSchemeNaturalMonth, 3000, 0, 0)
	a2 := saveRentAsset(t, svc, "幸福里 502", model.RentSchemeDailyToMonth, 0, 150, 0)

	contract, _, err := svc.SaveContract(ctx, service.ContractInput{
		Year: 2026, Title: "多资产租赁合同", PartyBID: party.ID,
		LeaseStart: "2026-01-01", LeaseEnd: "2026-12-31",
		Assets: []service.ContractAssetInput{{AssetID: a1.ID}, {AssetID: a2.ID}},
	})
	if err != nil {
		t.Fatalf("save multi-asset contract: %v", err)
	}
	if contract.PricingMode != model.PricingModeAssets {
		t.Fatalf("pricing mode = %q, want assets", contract.PricingMode)
	}
	if contract.AssetID != a1.ID {
		t.Fatalf("asset_id mirror = %q, want first asset %q", contract.AssetID, a1.ID)
	}
	if len(contract.Assets) != 2 || contract.Assets[0].AssetID != a1.ID ||
		contract.Assets[1].AssetID != a2.ID {
		t.Fatalf("asset links = %+v", contract.Assets)
	}
	// 2026 全年：A 方案 12 × 3,000 = 36,000；B 方案 365 天 × 150 = 54,750。
	if contract.Assets[0].Amount != 36000 || contract.Assets[1].Amount != 54750 {
		t.Fatalf("per-asset amounts = %+v", contract.Assets)
	}
	if contract.Amount != 90750 {
		t.Fatalf("contract amount = %v, want 90750", contract.Amount)
	}

	// 读回路径带快照与顺序（position 由保存顺序归一）。
	stored, err := rd.GetContract(ctx, contract.ID)
	if err != nil || len(stored.Assets) != 2 || stored.Assets[1].Position != 1 {
		t.Fatalf("stored links = %+v err=%v", stored.Assets, err)
	}

	// 同一资产重复选择被拒绝。
	_, _, err = svc.SaveContract(ctx, service.ContractInput{
		Year: 2026, Title: "重复资产", PartyBID: party.ID,
		Assets: []service.ContractAssetInput{{AssetID: a1.ID}, {AssetID: a1.ID}},
	})
	if code := businessCode(t, err); code != "duplicate_asset" {
		t.Fatalf("duplicate asset code = %q", code)
	}

	// 手工金额合同最多一件资产。
	_, _, err = svc.SaveContract(ctx, service.ContractInput{
		Year: 2026, Title: "手工多资产", PartyBID: party.ID, Amount: 100,
		Assets: []service.ContractAssetInput{},
	})
	if err != nil {
		t.Fatalf("empty assets on create should stay manual: %v", err)
	}
	manual := mustContract(t, svc, service.ContractInput{
		Year: 2026, Title: "手工单资产", PartyBID: party.ID, AssetID: a1.ID,
	})
	if manual.PricingMode != model.PricingModeManual || len(manual.Assets) != 1 {
		t.Fatalf("legacy asset_id contract = %+v", manual)
	}
	_, _, err = svc.SaveContract(ctx, service.ContractInput{
		ID: manual.ID, Title: manual.Title, PartyBID: party.ID,
		Assets: []service.ContractAssetInput{{AssetID: a1.ID}, {AssetID: a2.ID}},
	})
	if code := businessCode(t, err); code != "invalid_assets" ||
		!strings.Contains(err.Error(), "多资产合同必须按资产自动计价") {
		t.Fatalf("manual multi-asset code = %q err=%v", code, err)
	}

	// 自动计价合同显式清空资产被拒绝（至少保留一件）。
	_, _, err = svc.SaveContract(ctx, service.ContractInput{
		ID: contract.ID, Title: contract.Title, PartyBID: party.ID,
		Assets: []service.ContractAssetInput{},
	})
	if code := businessCode(t, err); code != "invalid_assets" ||
		!strings.Contains(err.Error(), "至少选择一件资产") {
		t.Fatalf("auto empty assets code = %q err=%v", code, err)
	}

	// 缺租金的资产被选中：错误必须指明是哪件资产。
	noRent := mustAsset(t, svc, "未配租金房产")
	_, _, err = svc.SaveContract(ctx, service.ContractInput{
		Year: 2026, Title: "缺租金合同", PartyBID: party.ID,
		Assets: []service.ContractAssetInput{{AssetID: noRent.ID}},
	})
	if code := businessCode(t, err); code != "invalid_pricing" ||
		!strings.Contains(err.Error(), "未配租金房产") || !strings.Contains(err.Error(), "月租金") {
		t.Fatalf("missing rent code = %q err=%v", code, err)
	}
}

func TestContractDraftRepriceAndSignedLock(t *testing.T) {
	svc, rd, st := openService(t)
	ctx := context.Background()
	party := mustParty(t, svc, "重算租户")
	asset := saveRentAsset(t, svc, "重算房产", model.RentSchemeNaturalMonth, 3000, 0, 0)
	tpl := model.Template{Name: "换版模板", Version: 1, HTML: "<p>x</p>", IsActive: true}
	if err := st.PutTemplate(ctx, &tpl); err != nil {
		t.Fatal(err)
	}

	draft := mustContract(t, svc, service.ContractInput{
		Year: 2026, Title: "重算合同", PartyBID: party.ID,
		LeaseStart: "2026-01-01", LeaseEnd: "2026-12-31",
		Assets: []service.ContractAssetInput{{AssetID: asset.ID}},
	})
	if draft.Amount != 36000 || draft.Assets[0].MonthlyRent != 3000 {
		t.Fatalf("draft pricing = %+v", draft)
	}

	// 资产调价：草稿保存按档案当前租金重新取快照并重算（ASSET-3）。
	if _, _, err := svc.SaveAsset(ctx, service.AssetInput{
		ID: asset.ID, Name: asset.Name, MonthlyRent: floatPtr(3500),
	}); err != nil {
		t.Fatalf("reprice asset: %v", err)
	}
	repriced := mustContract(t, svc, service.ContractInput{
		ID: draft.ID, Title: draft.Title, PartyBID: party.ID,
		LeaseStart: draft.LeaseStart, LeaseEnd: draft.LeaseEnd,
	})
	if repriced.Amount != 42000 || repriced.Assets[0].MonthlyRent != 3500 {
		t.Fatalf("repriced draft = %+v", repriced)
	}

	// 草稿改为生效：锁定当前快照。
	active := mustContract(t, svc, service.ContractInput{
		ID: draft.ID, Title: draft.Title, PartyBID: party.ID,
		LeaseStart: draft.LeaseStart, LeaseEnd: draft.LeaseEnd, Status: "生效",
	})
	if active.Status != model.ContractActive || active.Amount != 42000 {
		t.Fatalf("activated contract = %+v", active)
	}

	// 再次调价：已生效合同的快照与金额不变。
	if _, _, err := svc.SaveAsset(ctx, service.AssetInput{
		ID: asset.ID, Name: asset.Name, MonthlyRent: floatPtr(9000),
	}); err != nil {
		t.Fatalf("reprice asset again: %v", err)
	}
	kept := mustContract(t, svc, service.ContractInput{
		ID: draft.ID, Title: draft.Title, PartyBID: party.ID,
		LeaseStart: draft.LeaseStart, LeaseEnd: draft.LeaseEnd, Status: "生效",
	})
	if kept.Amount != 42000 || kept.Assets[0].MonthlyRent != 3500 {
		t.Fatalf("signed contract repriced: %+v", kept)
	}

	// 内容锁：已签订合同修改内容被拒绝（LIFE-5）。
	_, _, err := svc.SaveContract(ctx, service.ContractInput{
		ID: draft.ID, Title: "改名", PartyBID: party.ID,
		LeaseStart: draft.LeaseStart, LeaseEnd: draft.LeaseEnd,
	})
	if code := businessCode(t, err); code != "immutable_content" {
		t.Fatalf("content lock code = %q err=%v", code, err)
	}
	_, _, err = svc.SaveContract(ctx, service.ContractInput{
		ID: draft.ID, Title: draft.Title, PartyBID: party.ID,
		LeaseStart: draft.LeaseStart, LeaseEnd: draft.LeaseEnd, Deposit: 500,
	})
	if code := businessCode(t, err); code != "immutable_content" {
		t.Fatalf("deposit lock code = %q err=%v", code, err)
	}

	// 模板可以自由更换（用于生成不同格式的 PDF）。
	withTemplate := mustContract(t, svc, service.ContractInput{
		ID: draft.ID, Title: draft.Title, PartyBID: party.ID,
		LeaseStart: draft.LeaseStart, LeaseEnd: draft.LeaseEnd, TemplateID: tpl.ID,
	})
	if withTemplate.TemplateID != tpl.ID || withTemplate.Amount != 42000 {
		t.Fatalf("template swap = %+v", withTemplate)
	}

	// 状态不能回退/复效。
	_, _, err = svc.SaveContract(ctx, service.ContractInput{
		ID: draft.ID, Title: draft.Title, PartyBID: party.ID,
		LeaseStart: draft.LeaseStart, LeaseEnd: draft.LeaseEnd, Status: "草稿",
	})
	if code := businessCode(t, err); code != "invalid_status" {
		t.Fatalf("status rollback code = %q err=%v", code, err)
	}

	stored, err := rd.GetContract(ctx, draft.ID)
	if err != nil || stored.Amount != 42000 || stored.PricingMode != model.PricingModeAssets {
		t.Fatalf("stored contract = %+v err=%v", stored, err)
	}
}

// 内容锁与生命周期收敛：编辑保存不能进入已终止（走专用终止动作），终止后归档
// 允许、复效拒绝（LIFE-5）；内容修改仍被内容锁拒绝。
func TestContractContentLockAllowsTermination(t *testing.T) {
	svc, _, _ := openService(t)
	ctx := context.Background()
	party := mustParty(t, svc, "锁定租户")
	contract := mustContract(t, svc, service.ContractInput{
		Year: 2026, Title: "锁定合同", PartyBID: party.ID,
		LeaseStart: "2026-01-01", LeaseEnd: "2026-12-31", Status: "生效",
	})

	_, _, err := svc.SaveContract(ctx, service.ContractInput{
		ID: contract.ID, Title: contract.Title, PartyBID: party.ID,
		LeaseStart: contract.LeaseStart, LeaseEnd: contract.LeaseEnd,
		Status: "已终止", TerminatedOn: "2026-06-30", TerminationReason: "提前退租",
	})
	if code := businessCode(t, err); code != "invalid_status" {
		t.Fatalf("edit termination code = %q err=%v", code, err)
	}

	terminated, err := svc.TerminateContract(ctx, contract.ID, service.TerminationInput{
		TerminatedOn: "2026-06-30", Reason: "提前退租",
	})
	if err != nil || terminated.Status != model.ContractTerminated || terminated.TerminatedOn != "2026-06-30" {
		t.Fatalf("terminate = %+v err=%v", terminated, err)
	}

	// 内容修改仍被内容锁拒绝（含已终止合同）。
	_, _, err = svc.SaveContract(ctx, service.ContractInput{
		ID: contract.ID, Title: "改名合同", PartyBID: party.ID,
		LeaseStart: contract.LeaseStart, LeaseEnd: contract.LeaseEnd, Status: "已终止",
		TerminatedOn: "2026-06-30", TerminationReason: "提前退租",
	})
	if code := businessCode(t, err); code != "immutable_content" {
		t.Fatalf("content lock code = %q err=%v", code, err)
	}

	// 终止后归档允许；复效拒绝。
	archived := mustContract(t, svc, service.ContractInput{
		ID: contract.ID, Title: contract.Title, PartyBID: party.ID,
		LeaseStart: contract.LeaseStart, LeaseEnd: contract.LeaseEnd, Status: "归档",
	})
	if archived.Status != model.ContractArchived {
		t.Fatalf("archived = %+v", archived)
	}
	_, _, err = svc.SaveContract(ctx, service.ContractInput{
		ID: contract.ID, Title: contract.Title, PartyBID: party.ID,
		LeaseStart: contract.LeaseStart, LeaseEnd: contract.LeaseEnd, Status: "生效",
	})
	if code := businessCode(t, err); code != "invalid_status" {
		t.Fatalf("archived resurrection code = %q err=%v", code, err)
	}
}

func TestContractOccupancyMultiAsset(t *testing.T) {
	svc, _, _ := openService(t)
	ctx := context.Background()
	party := mustParty(t, svc, "占用租户")
	a1 := saveRentAsset(t, svc, "占用房产甲", model.RentSchemeNaturalMonth, 3000, 0, 0)
	a2 := saveRentAsset(t, svc, "占用房产乙", model.RentSchemeNaturalMonth, 2000, 0, 0)

	first := mustContract(t, svc, service.ContractInput{
		Year: 2026, Title: "乙房产首合同", PartyBID: party.ID, AssetID: a2.ID,
		LeaseStart: "2026-01-01", LeaseEnd: "2026-12-31", Status: "生效",
	})

	// 多资产合同中第二件资产与生效合同重叠 → 硬拦并写明资产名称与合同编号。
	_, _, err := svc.SaveContract(ctx, service.ContractInput{
		Year: 2026, Title: "多资产冲突", PartyBID: party.ID,
		LeaseStart: "2026-06-01", LeaseEnd: "2027-05-31", Status: "生效",
		Assets: []service.ContractAssetInput{{AssetID: a1.ID}, {AssetID: a2.ID}},
	})
	if code := businessCode(t, err); code != "lease_conflict" ||
		!strings.Contains(err.Error(), "占用房产乙") ||
		!strings.Contains(err.Error(), first.ContractNo) {
		t.Fatalf("multi-asset conflict code = %q err=%v", code, err)
	}

	// 草稿只提示，不硬拦。
	draft, warnings, err := svc.SaveContract(ctx, service.ContractInput{
		Year: 2026, Title: "多资产冲突草稿", PartyBID: party.ID,
		LeaseStart: "2026-06-01", LeaseEnd: "2027-05-31",
		Assets: []service.ContractAssetInput{{AssetID: a1.ID}, {AssetID: a2.ID}},
	})
	if err != nil {
		t.Fatalf("overlapping draft: %v", err)
	}
	joined := strings.Join(warnings, "；")
	if !strings.Contains(joined, "占用房产乙") || !strings.Contains(joined, "合同改为「生效」时将被拦截") {
		t.Fatalf("draft warnings = %#v", warnings)
	}

	// 续签来源合同不参与冲突：新合同引用同一资产且来源会被联动终止。
	renewal, _, err := svc.SaveContract(ctx, service.ContractInput{
		Year: 2027, Title: "续签乙房产", PartyBID: party.ID,
		LeaseStart: "2027-01-01", LeaseEnd: "2027-12-31", Status: "生效",
		Assets:           []service.ContractAssetInput{{AssetID: a2.ID}},
		SourceContractID: first.ID,
	})
	if err != nil {
		t.Fatalf("renewal should exclude its source from the conflict: %v", err)
	}
	if renewal.SourceContractID != first.ID {
		t.Fatalf("renewal source = %q", renewal.SourceContractID)
	}
	_ = draft
}

func TestRenewalCarriesAssetsAndDeposit(t *testing.T) {
	svc, rd, _ := openService(t)
	ctx := context.Background()
	party := mustParty(t, svc, "续签资产租户")
	a1 := saveRentAsset(t, svc, "续签房产甲", model.RentSchemeNaturalMonth, 3000, 0, 0)
	a2 := saveRentAsset(t, svc, "续签房产乙", model.RentSchemeDailyToMonth, 0, 150, 0)
	source := mustContract(t, svc, service.ContractInput{
		Year: 2026, Title: "续签源合同", PartyBID: party.ID,
		LeaseStart: "2026-01-01", LeaseEnd: "2026-12-31", Status: "生效",
		Assets:  []service.ContractAssetInput{{AssetID: a1.ID}, {AssetID: a2.ID}},
		Deposit: 5000,
	})

	draft, err := svc.RenewalDraft(ctx, source.ID)
	if err != nil {
		t.Fatalf("renewal draft: %v", err)
	}
	// 日期默认各顺延一年；签约日默认今天；金额不沿用（自动重算）。
	if draft.Input.LeaseStart != "2027-01-01" || draft.Input.LeaseEnd != "2027-12-31" {
		t.Fatalf("renewal dates = %s → %s", draft.Input.LeaseStart, draft.Input.LeaseEnd)
	}
	if draft.Input.SignedOn == "" {
		t.Fatalf("renewal signed_on should default to today: %+v", draft.Input)
	}
	if len(draft.Input.Assets) != 2 || draft.Input.Assets[0].AssetID != a1.ID ||
		draft.Input.Assets[1].AssetID != a2.ID {
		t.Fatalf("renewal assets = %+v", draft.Input.Assets)
	}
	if draft.Source.PricingMode != model.PricingModeAssets || draft.Input.PricingMode != model.PricingModeAssets {
		t.Fatalf("renewal pricing mode source=%q input=%q, want assets",
			draft.Source.PricingMode, draft.Input.PricingMode)
	}
	if containsString(draft.Reused, model.FieldAmount) {
		t.Fatalf("reused = %v, must not contain %q for assets renewal", draft.Reused, model.FieldAmount)
	}
	if draft.Input.AssetID != a1.ID || draft.Input.Deposit != 5000 || draft.Input.Amount != 0 {
		t.Fatalf("renewal input = %+v", draft.Input)
	}
	// 来源基线按 position 顺序携带资产 ID，金额取来源实际金额而非置 0 的 input.amount。
	if draft.Source.Amount != source.Amount || draft.Source.Deposit != 5000 ||
		len(draft.Source.Assets) != 2 || draft.Source.Assets[0].AssetID != a1.ID ||
		draft.Source.Assets[1].AssetID != a2.ID {
		t.Fatalf("source baseline (assets multi-asset) = %+v, want amount=%v",
			draft.Source, source.Amount)
	}
	for _, key := range []string{"assets", "deposit"} {
		if !containsString(draft.Reused, key) {
			t.Fatalf("reused = %v, missing %q", draft.Reused, key)
		}
	}

	// 保存草稿：按当前资产租金重新快照（a1 调价到 3,200）。
	if _, _, err := svc.SaveAsset(ctx, service.AssetInput{
		ID: a1.ID, Name: a1.Name, MonthlyRent: floatPtr(3200),
	}); err != nil {
		t.Fatalf("reprice: %v", err)
	}
	renewed := mustContract(t, svc, draft.Input)
	if renewed.Status != model.ContractDraft || renewed.Deposit != 5000 ||
		renewed.PricingMode != model.PricingModeAssets {
		t.Fatalf("renewed = %+v", renewed)
	}
	if renewed.Assets[0].MonthlyRent != 3200 || len(renewed.Assets) != 2 {
		t.Fatalf("renewed snapshot = %+v", renewed.Assets)
	}
	// 2027 全年：12 × 3,200 + 365 天 × 150 = 38,400 + 54,750。
	if renewed.Amount != 93150 {
		t.Fatalf("renewed amount = %v, want 93150", renewed.Amount)
	}
	// 草稿续签不终止来源合同。
	src, err := rd.GetContract(ctx, source.ID)
	if err != nil || src.Status != model.ContractActive {
		t.Fatalf("source status after draft renewal = %+v err=%v", src, err)
	}
}

func TestTerminateAssetsContractSettlement(t *testing.T) {
	svc, rd, _ := openService(t)
	ctx := context.Background()
	party := mustParty(t, svc, "结算租户")
	asset := saveRentAsset(t, svc, "结算房产", model.RentSchemeNaturalMonth, 3100, 0, 0)
	contract := mustContract(t, svc, service.ContractInput{
		Year: 2026, Title: "结算合同", PartyBID: party.ID,
		LeaseStart: "2026-01-01", LeaseEnd: "2026-12-31", Status: "生效",
		Assets: []service.ContractAssetInput{{AssetID: asset.ID}},
	})
	if contract.Amount != 37200 {
		t.Fatalf("full amount = %v, want 37200", contract.Amount)
	}

	// 结算预览与终止动作共用同一核算：2026-02-28 终止 = 1、2 月两个整月。
	preview, err := svc.SettlementPreview(ctx, contract.ID, "2026-02-28")
	if err != nil {
		t.Fatalf("settlement preview: %v", err)
	}
	if preview.Receivable != 6200 || preview.ContractAmount != 37200 {
		t.Fatalf("settlement preview = %+v", preview)
	}
	if _, err := svc.SettlementPreview(ctx, contract.ID, "2025-12-01"); businessCode(t, err) != "invalid_termination" {
		t.Fatalf("settlement before lease start = %v", err)
	}

	terminated, err := svc.TerminateContract(ctx, contract.ID, service.TerminationInput{
		TerminatedOn: "2026-02-28", Reason: "提前退租",
	})
	if err != nil {
		t.Fatalf("terminate: %v", err)
	}
	if terminated.TerminationReceivable == nil || *terminated.TerminationReceivable != 6200 {
		t.Fatalf("termination receivable = %+v", terminated.TerminationReceivable)
	}
	stored, err := rd.GetContract(ctx, contract.ID)
	if err != nil || stored.TerminationReceivable == nil || *stored.TerminationReceivable != 6200 {
		t.Fatalf("stored termination receivable = %+v err=%v", stored.TerminationReceivable, err)
	}
	if len(stored.Assets) != 1 {
		t.Fatalf("termination lost asset links: %+v", stored.Assets)
	}

	// 终止晚于到期日：按全额结算（不追加额外租金）。
	late := mustContract(t, svc, service.ContractInput{
		Year: 2026, Title: "到期后终止", PartyBID: party.ID,
		LeaseStart: "2026-01-01", LeaseEnd: "2026-12-31", Status: "生效",
		Assets: []service.ContractAssetInput{{AssetID: asset.ID}},
	})
	// 资产已被上一份终止合同释放，重新出租前先建立新合同（同一资产）。
	lateTerminated, err := svc.TerminateContract(ctx, late.ID, service.TerminationInput{
		TerminatedOn: "2027-03-01", Reason: "其他",
	})
	if err != nil {
		t.Fatalf("late termination: %v", err)
	}
	if lateTerminated.TerminationReceivable == nil || *lateTerminated.TerminationReceivable != 37200 {
		t.Fatalf("late termination receivable = %+v", lateTerminated.TerminationReceivable)
	}

	// 手工合同沿用合同金额。
	manual := mustContract(t, svc, service.ContractInput{
		Year: 2026, Title: "手工结算合同", PartyBID: party.ID, Amount: 1200,
		LeaseStart: "2026-01-01", LeaseEnd: "2026-12-31", Status: "生效",
	})
	manualTerminated, err := svc.TerminateContract(ctx, manual.ID, service.TerminationInput{
		TerminatedOn: "2026-06-30", Reason: "提前退租",
	})
	if err != nil || manualTerminated.TerminationReceivable == nil ||
		*manualTerminated.TerminationReceivable != 1200 {
		t.Fatalf("manual termination receivable = %+v err=%v", manualTerminated.TerminationReceivable, err)
	}
}

// 终止结算覆盖专用终止与续签联动路径（REQ-005 LIFE-4 / 4.5）：编辑保存不能
// 进入已终止（invalid_status，不写 termination_receivable），专用终止动作与
// 续签联动按签约快照写入 termination_receivable；手工合同取合同金额。
func TestTerminationSettlementCoversDedicatedAndRenewalPaths(t *testing.T) {
	svc, rd, _ := openService(t)
	ctx := context.Background()
	party := mustParty(t, svc, "全路径结算租户")

	// 月租 3,000、2026 全年（金额 36,000），6 月 30 日终止按快照重算 = 6 个
	// 整月 = 18,000；编辑保存被拒且不写 termination_receivable，专用动作写入。
	asset := saveRentAsset(t, svc, "终止结算房产", model.RentSchemeNaturalMonth, 3000, 0, 0)
	contract := mustContract(t, svc, service.ContractInput{
		Year: 2026, Title: "终止结算合同", PartyBID: party.ID,
		LeaseStart: "2026-01-01", LeaseEnd: "2026-12-31", Status: "生效",
		Assets: []service.ContractAssetInput{{AssetID: asset.ID}},
	})
	if contract.Amount != 36000 {
		t.Fatalf("full amount = %v, want 36000", contract.Amount)
	}
	_, _, err := svc.SaveContract(ctx, service.ContractInput{
		ID: contract.ID, Title: contract.Title, PartyBID: party.ID,
		LeaseStart: contract.LeaseStart, LeaseEnd: contract.LeaseEnd,
		Status: "已终止", TerminatedOn: "2026-06-30", TerminationReason: "提前退租",
	})
	if code := businessCode(t, err); code != "invalid_status" {
		t.Fatalf("edit termination code = %q err=%v", code, err)
	}
	if stored, err := rd.GetContract(ctx, contract.ID); err != nil || stored.TerminationReceivable != nil {
		t.Fatalf("rejected edit path wrote receivable = %+v err=%v", stored.TerminationReceivable, err)
	}
	terminated, err := svc.TerminateContract(ctx, contract.ID, service.TerminationInput{
		TerminatedOn: "2026-06-30", Reason: "提前退租",
	})
	if err != nil || terminated.TerminationReceivable == nil || *terminated.TerminationReceivable != 18000 {
		t.Fatalf("dedicated termination receivable = %+v err=%v", terminated.TerminationReceivable, err)
	}
	if stored, err := rd.GetContract(ctx, contract.ID); err != nil ||
		stored.TerminationReceivable == nil || *stored.TerminationReceivable != 18000 {
		t.Fatalf("stored dedicated receivable = %+v err=%v", stored.TerminationReceivable, err)
	}

	// 手工金额合同：编辑终止被拒，专用终止沿用合同金额。
	manual := mustContract(t, svc, service.ContractInput{
		Year: 2026, Title: "终止结算手工合同", PartyBID: party.ID, Amount: 1200,
		LeaseStart: "2026-01-01", LeaseEnd: "2026-12-31", Status: "生效",
	})
	_, _, err = svc.SaveContract(ctx, service.ContractInput{
		ID: manual.ID, Title: manual.Title, PartyBID: party.ID, Amount: 1200,
		LeaseStart: manual.LeaseStart, LeaseEnd: manual.LeaseEnd,
		Status: "已终止", TerminatedOn: "2026-06-30", TerminationReason: "提前退租",
	})
	if code := businessCode(t, err); code != "invalid_status" {
		t.Fatalf("manual edit termination code = %q err=%v", code, err)
	}
	manualTerminated, err := svc.TerminateContract(ctx, manual.ID, service.TerminationInput{
		TerminatedOn: "2026-06-30", Reason: "提前退租",
	})
	if err != nil || manualTerminated.TerminationReceivable == nil ||
		*manualTerminated.TerminationReceivable != 1200 {
		t.Fatalf("manual termination receivable = %+v err=%v", manualTerminated.TerminationReceivable, err)
	}

	// 续签联动提前终止：来源 2026 全年月租 3,000，续签 2026-10-01 起租并
	// 确认提前终止，来源终止日 2026-09-30 → 9 个整月 = 27,000。
	sourceAsset := saveRentAsset(t, svc, "联动终止房产", model.RentSchemeNaturalMonth, 3000, 0, 0)
	source := mustContract(t, svc, service.ContractInput{
		Year: 2026, Title: "联动终止源合同", PartyBID: party.ID,
		LeaseStart: "2026-01-01", LeaseEnd: "2026-12-31", Status: "生效",
		Assets: []service.ContractAssetInput{{AssetID: sourceAsset.ID}},
	})
	renewed := mustContract(t, svc, service.ContractInput{
		Year: 2026, Title: "联动续签合同", PartyBID: party.ID,
		LeaseStart: "2026-10-01", LeaseEnd: "2027-09-30", Status: "生效",
		Assets:           []service.ContractAssetInput{{AssetID: sourceAsset.ID}},
		SourceContractID: source.ID, RenewalTerminationConfirm: true,
	})
	if renewed.SourceContractID != source.ID {
		t.Fatalf("renewal source = %q", renewed.SourceContractID)
	}
	closedSource, err := rd.GetContract(ctx, source.ID)
	if err != nil || closedSource.Status != model.ContractTerminated ||
		closedSource.TerminatedOn != "2026-09-30" ||
		closedSource.TerminationReason != model.TerminationReasonRenewal {
		t.Fatalf("source after linkage = %+v err=%v", closedSource, err)
	}
	if closedSource.TerminationReceivable == nil || *closedSource.TerminationReceivable != 27000 {
		t.Fatalf("renewal-linkage receivable = %+v", closedSource.TerminationReceivable)
	}
}

// 押金校验与取整（REQ-004）：负数押金触发字段级校验错误并指明「押金」；
// 超过两位小数按分四舍五入后落库。
func TestContractDepositValidationAndRounding(t *testing.T) {
	svc, rd, _ := openService(t)
	ctx := context.Background()
	party := mustParty(t, svc, "押金租户")

	_, _, err := svc.SaveContract(ctx, service.ContractInput{
		Year: 2026, Title: "负押金合同", PartyBID: party.ID, Amount: 100, Deposit: -1,
	})
	var validation *service.ValidationErrors
	if !errors.As(err, &validation) {
		t.Fatalf("negative deposit = %v, want validation error", err)
	}
	found := false
	for _, item := range validation.Items {
		if item.Field == "deposit" && item.Label == "押金" && strings.Contains(item.Message, "非负") {
			found = true
		}
	}
	if !found {
		t.Fatalf("deposit validation items = %+v", validation.Items)
	}
	if list, err := svc.ListContracts(ctx, model.ListFilter{}); err != nil || list.Total != 0 {
		t.Fatalf("rejected save persisted: total=%d err=%v", list.Total, err)
	}

	contract := mustContract(t, svc, service.ContractInput{
		Year: 2026, Title: "押金取整合同", PartyBID: party.ID, Amount: 100, Deposit: 123.456,
	})
	if contract.Deposit != 123.46 {
		t.Fatalf("deposit rounding = %v, want 123.46", contract.Deposit)
	}
	stored, err := rd.GetContract(ctx, contract.ID)
	if err != nil || stored.Deposit != 123.46 {
		t.Fatalf("stored deposit = %v err=%v", stored.Deposit, err)
	}
}

func TestPreviewContractPrice(t *testing.T) {
	svc, _, _ := openService(t)
	ctx := context.Background()
	party := mustParty(t, svc, "预览租户")
	a1 := saveRentAsset(t, svc, "预览房产甲", model.RentSchemeNaturalMonth, 3000, 0, 0)
	a2 := saveRentAsset(t, svc, "预览房产乙", model.RentSchemeDailyToMonth, 0, 60, 0)

	preview, err := svc.PreviewContractPrice(ctx, service.PricePreviewInput{
		LeaseStart: "2026-01-01", LeaseEnd: "2026-12-31",
		Assets: []service.ContractAssetInput{{AssetID: a1.ID}, {AssetID: a2.ID}},
	})
	if err != nil {
		t.Fatalf("preview: %v", err)
	}
	// 12 × 3,000 = 36,000；365 天 × 60 = 21,900。
	if preview.Amount != 57900 || len(preview.Items) != 2 {
		t.Fatalf("preview = %+v", preview)
	}
	first, second := preview.Items[0], preview.Items[1]
	if first.AssetName != "预览房产甲" || first.Months != 12 || first.PartialDays != 0 ||
		first.Amount != 36000 || first.Formula != "12 个月 × 3,000.00" {
		t.Fatalf("first item = %+v", first)
	}
	if second.Months != 0 || second.PartialDays != 365 || second.Amount != 21900 ||
		second.Formula != "365 天 × 60.00" {
		t.Fatalf("second item = %+v", second)
	}

	// 缺租期：草稿返回 0 + 提示，不报错。
	partial, err := svc.PreviewContractPrice(ctx, service.PricePreviewInput{
		Assets: []service.ContractAssetInput{{AssetID: a1.ID}},
	})
	if err != nil || partial.Amount != 0 || len(partial.Warnings) == 0 ||
		!strings.Contains(strings.Join(partial.Warnings, "；"), "待补全租期后计算") {
		t.Fatalf("partial preview = %+v err=%v", partial, err)
	}

	// 缺租金：业务错误指名资产。
	noRent := mustAsset(t, svc, "预览缺租金房产")
	if _, err := svc.PreviewContractPrice(ctx, service.PricePreviewInput{
		LeaseStart: "2026-01-01", LeaseEnd: "2026-12-31",
		Assets: []service.ContractAssetInput{{AssetID: noRent.ID}},
	}); businessCode(t, err) != "invalid_pricing" || !strings.Contains(err.Error(), "预览缺租金房产") {
		t.Fatalf("missing rent preview = %v", err)
	}

	// 同一资产重复：422。
	if _, err := svc.PreviewContractPrice(ctx, service.PricePreviewInput{
		Assets: []service.ContractAssetInput{{AssetID: a1.ID}, {AssetID: a1.ID}},
	}); businessCode(t, err) != "duplicate_asset" {
		t.Fatalf("duplicate preview = %v", err)
	}

	// 草稿合同按当前档案租金；生效后沿用已存快照。
	draft := mustContract(t, svc, service.ContractInput{
		Year: 2026, Title: "预览草稿合同", PartyBID: party.ID,
		LeaseStart: "2026-01-01", LeaseEnd: "2026-12-31",
		Assets: []service.ContractAssetInput{{AssetID: a1.ID}},
	})
	if _, _, err := svc.SaveAsset(ctx, service.AssetInput{
		ID: a1.ID, Name: a1.Name, MonthlyRent: floatPtr(4000),
	}); err != nil {
		t.Fatalf("reprice: %v", err)
	}
	draftPreview, err := svc.PreviewContractPrice(ctx, service.PricePreviewInput{
		ContractID: draft.ID,
		Assets:     []service.ContractAssetInput{{AssetID: a1.ID}},
	})
	if err != nil || draftPreview.Amount != 48000 {
		t.Fatalf("draft preview = %+v err=%v", draftPreview, err)
	}
	active := mustContract(t, svc, service.ContractInput{
		ID: draft.ID, Title: draft.Title, PartyBID: party.ID,
		LeaseStart: draft.LeaseStart, LeaseEnd: draft.LeaseEnd, Status: "生效",
	})
	if _, _, err := svc.SaveAsset(ctx, service.AssetInput{
		ID: a1.ID, Name: a1.Name, MonthlyRent: floatPtr(9000),
	}); err != nil {
		t.Fatalf("reprice again: %v", err)
	}
	activePreview, err := svc.PreviewContractPrice(ctx, service.PricePreviewInput{
		ContractID: active.ID, LeaseStart: "2026-01-01", LeaseEnd: "2026-12-31",
	})
	if err != nil || activePreview.Amount != 48000 {
		t.Fatalf("active preview = %+v err=%v", activePreview, err)
	}
}

func TestExcelPreservesAssetsAndRejectsAutoAmountEdit(t *testing.T) {
	svc, rd, _ := openService(t)
	ctx := context.Background()
	party := mustParty(t, svc, "Excel 资产租户")
	asset := saveRentAsset(t, svc, "Excel 房产", model.RentSchemeNaturalMonth, 3000, 0, 0)
	contract := mustContract(t, svc, service.ContractInput{
		Year: 2026, Title: "Excel 资产合同", PartyBID: party.ID,
		LeaseStart: "2026-01-01", LeaseEnd: "2026-12-31",
		Assets: []service.ContractAssetInput{{AssetID: asset.ID}},
	})

	ledger, err := svc.LedgerWorkbook(ctx, model.ListFilter{})
	if err != nil {
		t.Fatal(err)
	}
	// 未改金额的往返：不报错，关联与快照保留。
	preview, err := svc.PreviewImport(ctx, ledger, service.ImportOptions{FileName: "台账.xlsx"})
	if err != nil {
		t.Fatal(err)
	}
	if preview.Summary.Error != 0 {
		t.Fatalf("unchanged import errors = %+v", preview.Rows)
	}
	if _, err := svc.CommitImport(ctx, ledger, service.ImportOptions{FileName: "台账.xlsx"}); err != nil {
		t.Fatal(err)
	}
	stored, err := rd.GetContract(ctx, contract.ID)
	if err != nil || len(stored.Assets) != 1 || stored.PricingMode != model.PricingModeAssets {
		t.Fatalf("assets lost on import: %+v err=%v", stored, err)
	}
	if stored.Assets[0].MonthlyRent != 3000 || stored.Amount != 36000 {
		t.Fatalf("snapshot changed on import: %+v", stored.Assets)
	}

	// 改金额列：自动计价合同该行报错，不允许 Excel 改金额。
	workbook := editWorkbook(t, ledger, func(f *excelize.File, header []string) {
		setCell(t, f, header, "金额（元）", 2, "9999")
	})
	preview, err = svc.PreviewImport(ctx, workbook, service.ImportOptions{FileName: "台账.xlsx"})
	if err != nil {
		t.Fatal(err)
	}
	if preview.Summary.Error != 1 {
		t.Fatalf("amount edit should be an error row: %+v", preview.Summary)
	}
	found := false
	for _, row := range preview.Rows {
		for _, item := range row.Errors {
			if strings.Contains(item.Message, "自动计价合同的金额由资产租金计算") {
				found = true
			}
		}
	}
	if !found {
		t.Fatalf("amount edit message missing: %+v", preview.Rows)
	}
}
