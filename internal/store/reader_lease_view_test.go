package store_test

// S3 倒计时与资产在租视图（REQ-006 / REQ-007）：合同读取派生 days_remaining；
// 资产读取派生当前租户/合同/到期日/剩余天数/空置天数/在租资产应收；
// 按资产名搜合同、按当前租户名搜资产、按租赁状态筛选。

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/LuSrackhall/tengshou/internal/model"
	"github.com/LuSrackhall/tengshou/internal/store"
)

func leaseDay(offset int) string {
	return time.Now().UTC().AddDate(0, 0, offset).Format("2006-01-02")
}

func putAsset(t *testing.T, st *store.Store, name string) *model.Asset {
	t.Helper()
	asset := model.Asset{AssetType: model.AssetTypeHouse, Name: name, Enabled: true,
		RentScheme: model.RentSchemeNaturalMonth, MonthlyRent: 3000}
	if err := st.PutAsset(context.Background(), &asset); err != nil {
		t.Fatalf("put asset %s: %v", name, err)
	}
	return &asset
}

// TestContractDaysRemaining pins the countdown derivation (COUNT-1): active
// contracts with a lease end date get days_remaining (0 today, negative when
// overdue); drafts, terminated contracts and rows without a lease end date
// leave it unset. Reading through both list and detail paths must agree.
func TestContractDaysRemaining(t *testing.T) {
	st, _ := openStore(t)
	ctx := context.Background()
	cases := []struct {
		name   string
		status string
		end    string
		want   *int
	}{
		{"今天到期", model.ContractActive, leaseDay(0), intPtr(0)},
		{"明天到期", model.ContractActive, leaseDay(1), intPtr(1)},
		{"昨天已到期", model.ContractActive, leaseDay(-1), intPtr(-1)},
		{"草稿不显示", model.ContractDraft, leaseDay(5), nil},
		{"已终止不显示", model.ContractTerminated, leaseDay(5), nil},
		{"归档不显示", model.ContractArchived, leaseDay(5), nil},
		{"无到期日", model.ContractActive, "", nil},
	}
	ids := map[string]string{}
	for _, tc := range cases {
		c := model.Contract{Title: tc.name, Status: tc.status,
			LeaseStart: leaseDay(-30), LeaseEnd: tc.end}
		if err := st.PutContract(ctx, &c); err != nil {
			t.Fatalf("put contract %s: %v", tc.name, err)
		}
		ids[tc.name] = c.ID
	}
	rd := mustReader(t, st)
	for _, tc := range cases {
		got, err := rd.GetContract(ctx, ids[tc.name])
		if err != nil {
			t.Fatalf("get %s: %v", tc.name, err)
		}
		if !equalIntPtr(got.DaysRemaining, tc.want) {
			t.Fatalf("%s detail days_remaining = %v, want %v", tc.name, fmtPtr(got.DaysRemaining), fmtPtr(tc.want))
		}
	}
	// 列表路径（台账）与详情路径同口径。
	list, err := rd.ListContracts(ctx, model.ListFilter{Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	byID := map[string]*int{}
	for _, c := range list.Items {
		byID[c.ID] = c.DaysRemaining
	}
	for _, tc := range cases {
		if !equalIntPtr(byID[ids[tc.name]], tc.want) {
			t.Fatalf("%s list days_remaining = %v, want %v", tc.name, fmtPtr(byID[ids[tc.name]]), fmtPtr(tc.want))
		}
	}
	// 到期徽标语义不变：昨天到期仍是 expired，今天到期在 30 天窗口内是 expiring。
	expired, _ := rd.GetContract(ctx, ids["昨天已到期"])
	if expired.ExpiryState != model.ExpiryStateExpired {
		t.Fatalf("overdue expiry_state = %q, want expired", expired.ExpiryState)
	}
	today, _ := rd.GetContract(ctx, ids["今天到期"])
	if today.ExpiryState != model.ExpiryStateExpiring {
		t.Fatalf("today expiry_state = %q, want expiring", today.ExpiryState)
	}
}

// TestAssetLeaseView pins the derived asset lease view (ASSETVIEW-1/3/4):
// current tenant/contract/lease end/countdown from the earliest-ending active
// contract, snapshot receivable per asset, historical conflicts counted, and
// vacant days counted from the latest termination. Multi-asset links must be
// honored through contract_assets, not only the legacy asset_id mirror.
func TestAssetLeaseView(t *testing.T) {
	st, _ := openStore(t)
	ctx := context.Background()
	party := model.Party{Kind: model.PartyPerson, Name: "租户甲"}
	if err := st.PutParty(ctx, &party); err != nil {
		t.Fatal(err)
	}
	whole := putAsset(t, st, "整租房产")
	linked := putAsset(t, st, "关联房产")
	vacant := putAsset(t, st, "空置房产")

	// 多资产生效合同：whole 是 mirror（asset_id），linked 只经 contract_assets
	// 关联；快照金额按资产各自记录。
	main := model.Contract{Title: "多资产生效合同", PartyBID: party.ID, Status: model.ContractActive,
		LeaseStart: leaseDay(-10), LeaseEnd: leaseDay(10), AssetID: whole.ID,
		Assets: []model.ContractAsset{
			{AssetID: whole.ID, Amount: 1200},
			{AssetID: linked.ID, Amount: 800},
		}}
	if err := st.PutContract(ctx, &main); err != nil {
		t.Fatal(err)
	}
	// 历史冲突：同一资产再来一份生效合同（到期更晚），当前合同仍取最早到期。
	later := model.Contract{Title: "冲突生效合同", PartyBID: party.ID, Status: model.ContractActive,
		LeaseStart: leaseDay(-5), LeaseEnd: leaseDay(20),
		Assets: []model.ContractAsset{{AssetID: linked.ID, Amount: 900}}}
	if err := st.PutContract(ctx, &later); err != nil {
		t.Fatal(err)
	}
	// 空置：最近一次终止日期为 5 天前。
	ended := model.Contract{Title: "已终止合同", Status: model.ContractTerminated,
		TerminatedOn: leaseDay(-5), LeaseStart: leaseDay(-40), LeaseEnd: leaseDay(-6),
		Assets: []model.ContractAsset{{AssetID: vacant.ID}}}
	if err := st.PutContract(ctx, &ended); err != nil {
		t.Fatal(err)
	}

	rd := mustReader(t, st)
	got, err := rd.GetAsset(ctx, whole.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.LeaseStatus != model.LeaseStatusRented || got.ActiveContractCount != 1 {
		t.Fatalf("whole lease = %q count=%d", got.LeaseStatus, got.ActiveContractCount)
	}
	if got.CurrentContractNo != main.ContractNo || got.CurrentPartyBName != "租户甲" ||
		got.CurrentLeaseEnd != leaseDay(10) {
		t.Fatalf("whole current contract = %+v", got)
	}
	if got.DaysRemaining == nil || *got.DaysRemaining != 10 {
		t.Fatalf("whole days_remaining = %v, want 10", fmtPtr(got.DaysRemaining))
	}
	if got.CurrentAssetAmount != 1200 {
		t.Fatalf("whole current amount = %v, want 1200", got.CurrentAssetAmount)
	}
	if got.VacantDays != nil {
		t.Fatalf("rented asset must not carry vacant_days: %v", *got.VacantDays)
	}

	linkedGot, err := rd.GetAsset(ctx, linked.ID)
	if err != nil {
		t.Fatal(err)
	}
	// contract_assets 关联（非 mirror 资产）同样算在租；两份生效合同取最早到期。
	if linkedGot.LeaseStatus != model.LeaseStatusRented || linkedGot.ActiveContractCount != 2 {
		t.Fatalf("linked lease = %q count=%d", linkedGot.LeaseStatus, linkedGot.ActiveContractCount)
	}
	if linkedGot.CurrentContractNo != main.ContractNo ||
		linkedGot.DaysRemaining == nil || *linkedGot.DaysRemaining != 10 {
		t.Fatalf("linked current = %+v days=%v", linkedGot, fmtPtr(linkedGot.DaysRemaining))
	}
	if linkedGot.CurrentAssetAmount != 800 {
		t.Fatalf("linked current amount = %v, want 800", linkedGot.CurrentAssetAmount)
	}

	vacantGot, err := rd.GetAsset(ctx, vacant.ID)
	if err != nil {
		t.Fatal(err)
	}
	if vacantGot.LeaseStatus != model.LeaseStatusVacant || vacantGot.CurrentContractNo != "" ||
		vacantGot.DaysRemaining != nil {
		t.Fatalf("vacant asset = %+v", vacantGot)
	}
	if vacantGot.VacantDays == nil || *vacantGot.VacantDays != 5 {
		t.Fatalf("vacant_days = %v, want 5", fmtPtr(vacantGot.VacantDays))
	}

	// 租赁状态筛选与启用/停用筛选叠加。
	rented, err := rd.ListAssets(ctx, model.ListFilter{LeaseStatus: model.LeaseStatusRented})
	if err != nil {
		t.Fatal(err)
	}
	if rented.Total != 2 {
		t.Fatalf("rented total = %d, want 2", rented.Total)
	}
	vacants, err := rd.ListAssets(ctx, model.ListFilter{LeaseStatus: model.LeaseStatusVacant})
	if err != nil {
		t.Fatal(err)
	}
	if vacants.Total != 1 || vacants.Items[0].ID != vacant.ID {
		t.Fatalf("vacant list = %+v", vacants)
	}
	disabled, err := rd.ListAssets(ctx, model.ListFilter{LeaseStatus: model.LeaseStatusRented, Status: "disabled"})
	if err != nil {
		t.Fatal(err)
	}
	if disabled.Total != 0 {
		t.Fatalf("rented+disabled total = %d, want 0", disabled.Total)
	}
}

// TestListAssetsSearchByTenant: the asset keyword also matches the current
// (active contract) tenant name, alongside the existing name/address/room
// search (ASSETVIEW-5).
func TestListAssetsSearchByTenant(t *testing.T) {
	st, _ := openStore(t)
	ctx := context.Background()
	tenant := model.Party{Kind: model.PartyPerson, Name: "李四"}
	if err := st.PutParty(ctx, &tenant); err != nil {
		t.Fatal(err)
	}
	rented := putAsset(t, st, "沿街商铺")
	free := putAsset(t, st, "后院仓房")
	c := model.Contract{Title: "商铺租赁", PartyBID: tenant.ID, Status: model.ContractActive,
		LeaseStart: leaseDay(-1), LeaseEnd: leaseDay(30),
		Assets: []model.ContractAsset{{AssetID: rented.ID}}}
	if err := st.PutContract(ctx, &c); err != nil {
		t.Fatal(err)
	}
	rd := mustReader(t, st)
	got, err := rd.ListAssets(ctx, model.ListFilter{Query: "李四"})
	if err != nil {
		t.Fatal(err)
	}
	if got.Total != 1 || got.Items[0].ID != rented.ID {
		t.Fatalf("tenant search = %+v", got)
	}
	// 空置资产仍按名称命中；租户名不会误伤不相关的资产。
	byName, err := rd.ListAssets(ctx, model.ListFilter{Query: "后院"})
	if err != nil {
		t.Fatal(err)
	}
	if byName.Total != 1 || byName.Items[0].ID != free.ID {
		t.Fatalf("name search = %+v", byName)
	}
	miss, err := rd.ListAssets(ctx, model.ListFilter{Query: "王五"})
	if err != nil {
		t.Fatal(err)
	}
	if miss.Total != 0 {
		t.Fatalf("unrelated tenant search total = %d, want 0", miss.Total)
	}
}

// TestListContractsSearchByAssetName: the contract keyword also matches the
// name of a linked asset (S2 link first, legacy asset_id fallback).
func TestListContractsSearchByAssetName(t *testing.T) {
	st, _ := openStore(t)
	ctx := context.Background()
	linked := putAsset(t, st, "临江公寓 801")
	legacy := putAsset(t, st, "桥北仓库 3 号")
	viaLink := model.Contract{Title: "通过关联的合同", Status: model.ContractDraft,
		Assets: []model.ContractAsset{{AssetID: linked.ID}}}
	if err := st.PutContract(ctx, &viaLink); err != nil {
		t.Fatal(err)
	}
	viaLegacy := model.Contract{Title: "旧列合同", Status: model.ContractDraft, AssetID: legacy.ID}
	if err := st.PutContract(ctx, &viaLegacy); err != nil {
		t.Fatal(err)
	}
	unrelated := model.Contract{Title: "无关合同", Status: model.ContractDraft}
	if err := st.PutContract(ctx, &unrelated); err != nil {
		t.Fatal(err)
	}
	rd := mustReader(t, st)
	got, err := rd.ListContracts(ctx, model.ListFilter{Query: "临江公寓"})
	if err != nil {
		t.Fatal(err)
	}
	if got.Total != 1 || got.Items[0].ID != viaLink.ID {
		t.Fatalf("linked asset search = %+v", got)
	}
	legacyGot, err := rd.ListContracts(ctx, model.ListFilter{Query: "桥北仓库"})
	if err != nil {
		t.Fatal(err)
	}
	if legacyGot.Total != 1 || legacyGot.Items[0].ID != viaLegacy.ID {
		t.Fatalf("legacy asset search = %+v", legacyGot)
	}
	if got, err := rd.ListContracts(ctx, model.ListFilter{Query: "不存在"}); err != nil || got.Total != 0 {
		t.Fatalf("unmatched search = %+v err=%v", got, err)
	}
}

func intPtr(v int) *int { return &v }

func equalIntPtr(a, b *int) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

func fmtPtr(p *int) string {
	if p == nil {
		return "nil"
	}
	return fmt.Sprint(*p)
}
