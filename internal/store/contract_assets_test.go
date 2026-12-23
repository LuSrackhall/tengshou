package store_test

// 多资产合同关联的存储层测试（S2）：PutContract 事务、快照顺序、nil 保持 /
// 空清空语义、失败回滚、级联删除、旧 asset_id 回退与占用查询。

import (
	"context"
	"errors"
	"testing"

	"github.com/LuSrackhall/tengshou/internal/model"
	"github.com/LuSrackhall/tengshou/internal/store"
)

func putTestAsset(t *testing.T, st *store.Store, a *model.Asset) {
	t.Helper()
	if err := st.PutAsset(context.Background(), a); err != nil {
		t.Fatal(err)
	}
}

func TestPutContractPersistsOrderedAssetLinks(t *testing.T) {
	st, _ := openStore(t)
	ctx := context.Background()
	assets := []model.Asset{
		{Name: "幸福里 501", RentScheme: model.RentSchemeNaturalMonth, MonthlyRent: 3000},
		{Name: "幸福里 502", RentScheme: model.RentSchemeDailyToMonth, DailyRent: 150},
		{Name: "幸福里 503", RentScheme: model.RentSchemeAnnualAverage, AnnualRent: 36000, DailyRent: 150},
	}
	for i := range assets {
		putTestAsset(t, st, &assets[i])
	}
	contract := model.Contract{
		Title: "多资产合同", Status: model.ContractActive, Year: 2026,
		PricingMode: model.PricingModeAssets, Deposit: 3000,
		Amount: 126750,
		// 顺序与 position 故意打乱：写库以 slice 顺序为准并归一 position。
		Assets: []model.ContractAsset{
			{AssetID: assets[1].ID, RentScheme: model.RentSchemeDailyToMonth, DailyRent: 150, Amount: 54750},
			{AssetID: assets[0].ID, RentScheme: model.RentSchemeNaturalMonth, MonthlyRent: 3000, Amount: 36000},
			{AssetID: assets[2].ID, RentScheme: model.RentSchemeAnnualAverage, AnnualRent: 36000, DailyRent: 150, Amount: 36000},
		},
	}
	if err := st.PutContract(ctx, &contract); err != nil {
		t.Fatal(err)
	}
	rd := mustReader(t, st)
	got, err := rd.GetContract(ctx, contract.ID)
	if err != nil {
		t.Fatal(err)
	}
	wantOrder := []string{assets[1].ID, assets[0].ID, assets[2].ID}
	if len(got.Assets) != len(wantOrder) {
		t.Fatalf("assets = %+v", got.Assets)
	}
	for i, a := range got.Assets {
		if a.AssetID != wantOrder[i] {
			t.Fatalf("asset[%d] = %s, want %s (slice order is authoritative)", i, a.AssetID, wantOrder[i])
		}
		if a.Position != i {
			t.Fatalf("asset[%d] position = %d, want %d", i, a.Position, i)
		}
	}
	if got.PricingMode != model.PricingModeAssets || got.Deposit != 3000 {
		t.Fatalf("pricing/deposit = %q/%v", got.PricingMode, got.Deposit)
	}
	if got.TerminationReceivable != nil {
		t.Fatalf("termination receivable = %v, want nil", *got.TerminationReceivable)
	}
	if got.Assets[0].DailyRent != 150 || got.Assets[1].MonthlyRent != 3000 {
		t.Fatalf("snapshots lost rent amounts: %+v", got.Assets)
	}

	// 批量读取供看板/模板使用：有行的合同返回快照，无行的合同没有 map 项。
	batch, err := rd.ListContractAssetsForContracts(ctx, []string{contract.ID, "ctr_missing", contract.ID})
	if err != nil {
		t.Fatal(err)
	}
	if len(batch[contract.ID]) != 3 {
		t.Fatalf("batch assets = %+v", batch)
	}
	if _, ok := batch["ctr_missing"]; ok {
		t.Fatal("missing contract must not appear in the batch map")
	}

	// 详情按顺序填充完整档案，并把第一件镜像到旧 Asset 字段。
	detail, err := rd.GetContractDetail(ctx, contract.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(detail.Assets) != 3 || detail.Assets[0].ID != assets[1].ID {
		t.Fatalf("detail assets = %+v", detail.Assets)
	}
	if detail.Asset == nil || detail.Asset.ID != assets[1].ID {
		t.Fatalf("detail.Asset = %+v, want first linked asset", detail.Asset)
	}
	if detail.Contract.Assets[0].Asset == nil || detail.Contract.Assets[0].Asset.Name != "幸福里 502" {
		t.Fatalf("snapshot asset detail not filled: %+v", detail.Contract.Assets[0])
	}
}

func TestPutContractAssetLinkSemantics(t *testing.T) {
	st, _ := openStore(t)
	ctx := context.Background()
	one := model.Asset{Name: "一号房产", MonthlyRent: 1000}
	two := model.Asset{Name: "二号房产", MonthlyRent: 2000}
	putTestAsset(t, st, &one)
	putTestAsset(t, st, &two)

	contract := model.Contract{
		Title: "语义合同", AssetID: one.ID,
		Assets: []model.ContractAsset{{AssetID: one.ID, RentScheme: model.RentSchemeNaturalMonth, MonthlyRent: 1000}},
	}
	if err := st.PutContract(ctx, &contract); err != nil {
		t.Fatal(err)
	}
	rd := mustReader(t, st)

	// Assets == nil：保持已有关联，只更新合同行。
	got, err := rd.GetContract(ctx, contract.ID)
	if err != nil {
		t.Fatal(err)
	}
	got.Assets = nil
	got.Title = "语义合同（改名）"
	if err := st.PutContract(ctx, &got); err != nil {
		t.Fatal(err)
	}
	kept, err := rd.GetContract(ctx, contract.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(kept.Assets) != 1 || kept.Assets[0].AssetID != one.ID {
		t.Fatalf("nil assets should keep links, got %+v", kept.Assets)
	}
	if kept.Title != "语义合同（改名）" {
		t.Fatalf("title = %q", kept.Title)
	}

	// 非 nil：整体替换，顺序按新 slice。
	kept.Assets = []model.ContractAsset{
		{AssetID: two.ID, RentScheme: model.RentSchemeNaturalMonth, MonthlyRent: 2000},
		{AssetID: one.ID, RentScheme: model.RentSchemeNaturalMonth, MonthlyRent: 1000},
	}
	if err := st.PutContract(ctx, &kept); err != nil {
		t.Fatal(err)
	}
	replaced, err := rd.GetContract(ctx, contract.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(replaced.Assets) != 2 || replaced.Assets[0].AssetID != two.ID || replaced.Assets[1].AssetID != one.ID {
		t.Fatalf("replaced assets = %+v", replaced.Assets)
	}

	// 非 nil 空 slice：显式清空关联表。旧列 asset_id 此时仍指向一号房产
	// （生产里服务层会同步清空镜像），读取按兼容回退合成一条；表里已无行。
	replaced.Assets = []model.ContractAsset{}
	if err := st.PutContract(ctx, &replaced); err != nil {
		t.Fatal(err)
	}
	cleared, err := rd.GetContract(ctx, contract.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(cleared.Assets) != 1 || cleared.Assets[0].AssetID != one.ID {
		t.Fatalf("legacy fallback after clearing links = %+v", cleared.Assets)
	}
	batch, err := rd.ListContractAssetsForContracts(ctx, []string{contract.ID})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := batch[contract.ID]; ok {
		t.Fatalf("stored links were not cleared: %+v", batch[contract.ID])
	}

	// 同时清空旧列后，读取不再回退。
	cleared.Assets = []model.ContractAsset{}
	cleared.AssetID = ""
	if err := st.PutContract(ctx, &cleared); err != nil {
		t.Fatal(err)
	}
	empty, err := rd.GetContract(ctx, contract.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(empty.Assets) != 0 {
		t.Fatalf("cleared assets = %+v", empty.Assets)
	}
}

// TestGetContractLegacyAssetFallback pins the read-time fallback: a contract
// written with only the legacy asset_id column (direct store callers, or a
// row the backfill could not reach) still reports one synthesized snapshot
// from the asset archive, so details and templates are not empty.
func TestGetContractLegacyAssetFallback(t *testing.T) {
	st, _ := openStore(t)
	ctx := context.Background()
	asset := model.Asset{Name: "旧列房产", RentScheme: model.RentSchemeDailyToMonth, DailyRent: 150}
	putTestAsset(t, st, &asset)
	contract := model.Contract{Title: "旧列合同", AssetID: asset.ID}
	if err := st.PutContract(ctx, &contract); err != nil {
		t.Fatal(err)
	}
	rd := mustReader(t, st)
	got, err := rd.GetContract(ctx, contract.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Assets) != 1 {
		t.Fatalf("fallback assets = %+v", got.Assets)
	}
	fallback := got.Assets[0]
	if fallback.AssetID != asset.ID || fallback.RentScheme != model.RentSchemeDailyToMonth || fallback.DailyRent != 150 {
		t.Fatalf("fallback = %+v, want current archive configuration", fallback)
	}

	// 资产档案也不存在时只带 asset_id，不报错。
	dangling := model.Contract{Title: "悬空合同", AssetID: "ast_missing"}
	if err := st.PutContract(ctx, &dangling); err != nil {
		t.Fatal(err)
	}
	got, err = rd.GetContract(ctx, dangling.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Assets) != 1 || got.Assets[0].AssetID != "ast_missing" {
		t.Fatalf("dangling fallback = %+v", got.Assets)
	}
	detail, err := rd.GetContractDetail(ctx, dangling.ID)
	if err != nil {
		t.Fatal(err)
	}
	if detail.Asset != nil || len(detail.Assets) != 0 {
		t.Fatalf("dangling detail should have no archive: %+v", detail.Assets)
	}
}

func TestPutContractRollsBackOnDuplicateAsset(t *testing.T) {
	st, _ := openStore(t)
	ctx := context.Background()
	asset := model.Asset{Name: "回滚房产", MonthlyRent: 1000}
	putTestAsset(t, st, &asset)
	contract := model.Contract{
		Title:  "回滚合同",
		Assets: []model.ContractAsset{{AssetID: asset.ID, RentScheme: model.RentSchemeNaturalMonth, MonthlyRent: 1000}},
	}
	if err := st.PutContract(ctx, &contract); err != nil {
		t.Fatal(err)
	}
	rd := mustReader(t, st)
	got, err := rd.GetContract(ctx, contract.ID)
	if err != nil {
		t.Fatal(err)
	}
	got.Title = "回滚合同（不该保存）"
	got.Assets = []model.ContractAsset{
		{AssetID: asset.ID, RentScheme: model.RentSchemeNaturalMonth, MonthlyRent: 1000},
		{AssetID: asset.ID, RentScheme: model.RentSchemeNaturalMonth, MonthlyRent: 1000},
	}
	err = st.PutContract(ctx, &got)
	if err == nil {
		t.Fatal("duplicate asset link must be rejected")
	}
	if errors.Is(err, store.ErrDuplicateContractNo) {
		t.Fatalf("duplicate asset must not masquerade as duplicate contract number: %v", err)
	}

	// 合同行与关联必须一起回滚：标题保持旧值，关联保持一条。
	after, err := rd.GetContract(ctx, contract.ID)
	if err != nil {
		t.Fatal(err)
	}
	if after.Title != "回滚合同" {
		t.Fatalf("contract row was not rolled back: title = %q", after.Title)
	}
	if len(after.Assets) != 1 {
		t.Fatalf("asset links were not rolled back: %+v", after.Assets)
	}
}

func TestDeleteContractCascadesAssetLinks(t *testing.T) {
	st, _ := openStore(t)
	ctx := context.Background()
	one := model.Asset{Name: "级联一号", MonthlyRent: 1000}
	two := model.Asset{Name: "级联二号", MonthlyRent: 2000}
	putTestAsset(t, st, &one)
	putTestAsset(t, st, &two)
	contract := model.Contract{
		Title: "级联合同",
		Assets: []model.ContractAsset{
			{AssetID: one.ID, RentScheme: model.RentSchemeNaturalMonth, MonthlyRent: 1000},
			{AssetID: two.ID, RentScheme: model.RentSchemeNaturalMonth, MonthlyRent: 2000},
		},
	}
	if err := st.PutContract(ctx, &contract); err != nil {
		t.Fatal(err)
	}
	if err := st.DeleteContract(ctx, contract.ID); err != nil {
		t.Fatal(err)
	}
	rd := mustReader(t, st)
	if _, err := rd.GetContract(ctx, contract.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("get deleted contract: %v", err)
	}
	batch, err := rd.ListContractAssetsForContracts(ctx, []string{contract.ID})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := batch[contract.ID]; ok {
		t.Fatalf("asset links survived the contract delete: %+v", batch[contract.ID])
	}
	// 资产本身不受影响（删除合同只删关联）。
	if _, err := rd.GetAsset(ctx, one.ID); err != nil {
		t.Fatalf("asset lost by cascade: %v", err)
	}
}

// TestContractsForAssetUsesLinks pins the S2 occupancy queries: an asset is
// referenced through contract_assets even when the legacy asset_id column
// points elsewhere, archived contracts are excluded from occupancy, and the
// delete guard counts every reference including archived/legacy rows.
func TestContractsForAssetUsesLinks(t *testing.T) {
	st, _ := openStore(t)
	ctx := context.Background()
	shared := model.Asset{Name: "共享房产", MonthlyRent: 1000}
	other := model.Asset{Name: "其他房产", MonthlyRent: 2000}
	putTestAsset(t, st, &shared)
	putTestAsset(t, st, &other)
	current := model.Contract{Title: "生效合同", Status: model.ContractActive, AssetID: other.ID,
		Assets: []model.ContractAsset{
			{AssetID: other.ID, RentScheme: model.RentSchemeNaturalMonth, MonthlyRent: 2000},
			{AssetID: shared.ID, RentScheme: model.RentSchemeNaturalMonth, MonthlyRent: 1000},
		}}
	archived := model.Contract{Title: "归档合同", Status: model.ContractArchived,
		Assets: []model.ContractAsset{{AssetID: shared.ID, RentScheme: model.RentSchemeNaturalMonth, MonthlyRent: 1000}}}
	legacy := model.Contract{Title: "旧列合同", Status: model.ContractDraft, AssetID: shared.ID}
	for _, c := range []*model.Contract{&current, &archived, &legacy} {
		if err := st.PutContract(ctx, c); err != nil {
			t.Fatal(err)
		}
	}
	rd := mustReader(t, st)
	contracts, err := rd.ContractsForAsset(ctx, shared.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	ids := map[string]bool{}
	for _, c := range contracts {
		ids[c.ID] = true
	}
	if !ids[current.ID] || !ids[legacy.ID] {
		t.Fatalf("occupancy misses linked/legacy contracts: %+v", contracts)
	}
	if ids[archived.ID] {
		t.Fatal("archived contract must not occupy the asset")
	}
	count, err := rd.CountContractsByAsset(ctx, shared.ID)
	if err != nil {
		t.Fatal(err)
	}
	if count != 3 {
		t.Fatalf("reference count = %d, want 3 (archived and legacy included)", count)
	}

	// 排除当前保存中的合同后，只剩旧列合同。
	contracts, err = rd.ContractsForAsset(ctx, shared.ID, current.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(contracts) != 1 || contracts[0].ID != legacy.ID {
		t.Fatalf("exclude current = %+v", contracts)
	}
}

func TestContractPricingFieldsRoundTrip(t *testing.T) {
	st, _ := openStore(t)
	ctx := context.Background()
	zero := 0.0
	settled := model.Contract{Title: "已结算合同", Status: model.ContractTerminated,
		TerminatedOn: "2026-01-01", TerminationReceivable: &zero}
	unsettled := model.Contract{Title: "未结算合同"}
	for _, c := range []*model.Contract{&settled, &unsettled} {
		if err := st.PutContract(ctx, c); err != nil {
			t.Fatal(err)
		}
	}
	rd := mustReader(t, st)
	got, err := rd.GetContract(ctx, settled.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.TerminationReceivable == nil || *got.TerminationReceivable != 0 {
		t.Fatalf("settled zero must stay non-nil: %+v", got.TerminationReceivable)
	}
	if got.PricingMode != model.PricingModeManual {
		t.Fatalf("default pricing mode = %q, want manual", got.PricingMode)
	}
	got, err = rd.GetContract(ctx, unsettled.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.TerminationReceivable != nil {
		t.Fatalf("unsettled receivable = %v, want nil", *got.TerminationReceivable)
	}
}

// TestListContractAssetsWithNamesBatch pins the issue #158 batch read: stored
// links keep position order and join the asset name, a legacy asset_id-only
// contract synthesizes one Position 0 link from the archive (Amount 0), a
// dangling legacy id still yields its id as name, and a cancelled context
// surfaces an error. ListContractAssetsForContracts keeps its old shape.
func TestListContractAssetsWithNamesBatch(t *testing.T) {
	st, _ := openStore(t)
	ctx := context.Background()
	assets := []model.Asset{
		{Name: "幸福里 501", RentScheme: model.RentSchemeNaturalMonth, MonthlyRent: 3000},
		{Name: "幸福里 502", RentScheme: model.RentSchemeDailyToMonth, DailyRent: 150},
		{Name: "幸福里 503", RentScheme: model.RentSchemeAnnualAverage, AnnualRent: 36000, DailyRent: 150},
	}
	for i := range assets {
		putTestAsset(t, st, &assets[i])
	}
	contract := model.Contract{
		Title: "命名合同", Status: model.ContractActive, Year: 2026,
		PricingMode: model.PricingModeAssets,
		Assets: []model.ContractAsset{
			{AssetID: assets[1].ID, RentScheme: model.RentSchemeDailyToMonth, DailyRent: 150, Amount: 54750},
			{AssetID: assets[0].ID, RentScheme: model.RentSchemeNaturalMonth, MonthlyRent: 3000, Amount: 36000},
			{AssetID: assets[2].ID, RentScheme: model.RentSchemeAnnualAverage, AnnualRent: 36000, DailyRent: 150, Amount: 36000},
		},
	}
	if err := st.PutContract(ctx, &contract); err != nil {
		t.Fatal(err)
	}
	plain := model.Contract{Title: "无资产合同", Status: model.ContractDraft, Year: 2026}
	if err := st.PutContract(ctx, &plain); err != nil {
		t.Fatal(err)
	}
	legacyAsset := model.Asset{Name: "旧列房产", RentScheme: model.RentSchemeDailyToMonth, DailyRent: 150}
	putTestAsset(t, st, &legacyAsset)
	legacy := model.Contract{Title: "旧列合同", AssetID: legacyAsset.ID}
	dangling := model.Contract{Title: "悬空旧列合同", AssetID: "ast_missing"}
	for _, c := range []*model.Contract{&legacy, &dangling} {
		if err := st.PutContract(ctx, c); err != nil {
			t.Fatal(err)
		}
	}
	rd := mustReader(t, st)
	got, err := rd.ListContractAssetsWithNames(ctx, []string{
		contract.ID, plain.ID, legacy.ID, dangling.ID, contract.ID, " ",
	})
	if err != nil {
		t.Fatal(err)
	}
	links := got[contract.ID]
	if len(links) != 3 {
		t.Fatalf("links = %+v", links)
	}
	wantOrder := []string{assets[1].ID, assets[0].ID, assets[2].ID}
	wantNames := []string{"幸福里 502", "幸福里 501", "幸福里 503"}
	for i := range links {
		if links[i].AssetID != wantOrder[i] || links[i].Position != i || links[i].AssetName != wantNames[i] {
			t.Fatalf("link[%d] = %+v, want id=%s position=%d name=%s", i, links[i], wantOrder[i], i, wantNames[i])
		}
	}
	if links[0].DailyRent != 150 || links[1].MonthlyRent != 3000 || links[1].Amount != 36000 || links[2].AnnualRent != 36000 {
		t.Fatalf("rent snapshots lost: %+v", links)
	}
	if _, ok := got[plain.ID]; ok {
		t.Fatalf("contract without assets must not appear: %+v", got[plain.ID])
	}
	legacyLinks := got[legacy.ID]
	if len(legacyLinks) != 1 || legacyLinks[0].Position != 0 || legacyLinks[0].AssetID != legacyAsset.ID ||
		legacyLinks[0].RentScheme != model.RentSchemeDailyToMonth || legacyLinks[0].DailyRent != 150 ||
		legacyLinks[0].AssetName != "旧列房产" || legacyLinks[0].Amount != 0 {
		t.Fatalf("legacy link = %+v", legacyLinks)
	}
	danglingLinks := got[dangling.ID]
	if len(danglingLinks) != 1 || danglingLinks[0].AssetName != "ast_missing" || danglingLinks[0].Position != 0 {
		t.Fatalf("dangling legacy link = %+v", danglingLinks)
	}
	// 原批量方法行为不变：只看 contract_assets 行，不返回 legacy 合同。
	old, err := rd.ListContractAssetsForContracts(ctx, []string{contract.ID, legacy.ID})
	if err != nil {
		t.Fatal(err)
	}
	if len(old[contract.ID]) != 3 {
		t.Fatalf("old batch = %+v", old)
	}
	if _, ok := old[legacy.ID]; ok {
		t.Fatalf("old batch must not synthesize legacy links: %+v", old[legacy.ID])
	}
	// 取消的 ctx 返回非 nil error。
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := rd.ListContractAssetsWithNames(cancelled, []string{contract.ID}); err == nil {
		t.Fatal("cancelled ctx must return an error")
	}
}
