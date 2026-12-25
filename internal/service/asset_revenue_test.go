package service_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"testing"

	"github.com/LuSrackhall/tengshou/internal/model"
	"github.com/LuSrackhall/tengshou/internal/service"
	"github.com/LuSrackhall/tengshou/internal/store"
)

func revenueTestAsset(t *testing.T, st *store.Store, name string, enabled bool) model.Asset {
	t.Helper()
	a := model.Asset{Name: name, Enabled: enabled, RentScheme: model.RentSchemeNaturalMonth, MonthlyRent: 1000}
	if err := st.PutAsset(context.Background(), &a); err != nil {
		t.Fatalf("put asset %s: %v", name, err)
	}
	return a
}

func revenueTestSnapshotContract(t *testing.T, st *store.Store, no, assetID string, cents int64, year int, start, end, status string) model.Contract {
	t.Helper()
	c := model.Contract{
		ContractNo: no, Title: "收益测试合同", Status: status, Year: year,
		LeaseStart: start, LeaseEnd: end,
		Assets: []model.ContractAsset{{AssetID: assetID, Amount: float64(cents) / 100}},
	}
	if err := st.PutContract(context.Background(), &c); err != nil {
		t.Fatalf("put contract %s: %v", no, err)
	}
	return c
}

// TestListAssetRevenueSortSummaryAndEnvelope pins the WI-02 sort order and
// envelope shape: snapshot rows before no-snapshot rows, then cents descending,
// asset name ascending, asset id ascending; the summary covers the whole
// filtered set and the ranking is the same sorted set's top slice.
func TestListAssetRevenueSortSummaryAndEnvelope(t *testing.T) {
	svc, _, st := openService(t)
	ctx := context.Background()

	zeta := revenueTestAsset(t, st, "Zeta 楼", true)
	delta := revenueTestAsset(t, st, "Delta 楼", true)
	gamma := revenueTestAsset(t, st, "Gamma 楼", true)
	alpha := revenueTestAsset(t, st, "Alpha 楼", true)
	beta := revenueTestAsset(t, st, "Beta 楼", true)
	same1 := revenueTestAsset(t, st, "同名楼", true)
	same2 := revenueTestAsset(t, st, "同名楼", true)
	zero := revenueTestAsset(t, st, "Zero 零元楼", true)
	empty := revenueTestAsset(t, st, "Empty 空资产楼", true)
	noSnap := revenueTestAsset(t, st, "NoSnap 无快照楼", true)

	for _, x := range []struct {
		no    string
		id    string
		cents int64
	}{
		{"HT-R-Z", zeta.ID, 9000000},
		{"HT-R-D", delta.ID, 8000000},
		{"HT-R-G", gamma.ID, 8000000},
		{"HT-R-A", alpha.ID, 5000000},
		{"HT-R-B", beta.ID, 5000000},
		{"HT-R-S1", same1.ID, 1000000},
		{"HT-R-S2", same2.ID, 1000000},
	} {
		revenueTestSnapshotContract(t, st, x.no, x.id, x.cents, 2026, "2026-01-01", "2026-12-31", model.ContractActive)
	}
	// 0 元真实快照：HasSnapshot 仍为 true，必须排在无快照行之前。
	revenueTestSnapshotContract(t, st, "HT-R-ZERO", zero.ID, 0, 2026, "2026-01-01", "2026-12-31", model.ContractActive)
	// 无 contract_assets 行的 legacy 回退：amount=0 且 HasSnapshot=false。
	legacy := model.Contract{
		ContractNo: "HT-R-LEGACY", Title: "无快照存量合同", Status: model.ContractActive,
		Year: 2026, LeaseStart: "2026-01-01", LeaseEnd: "2026-12-31", AssetID: noSnap.ID,
	}
	if err := st.PutContract(ctx, &legacy); err != nil {
		t.Fatalf("put legacy contract: %v", err)
	}

	res, err := svc.ListAssetRevenue(ctx, service.AssetRevenueInput{})
	if err != nil {
		t.Fatalf("ListAssetRevenue: %v", err)
	}
	if res.Total != 10 {
		t.Fatalf("total = %d, want 10", res.Total)
	}
	if res.Limit != 50 || res.Offset != 0 {
		t.Fatalf("default page = %d/%d, want 50/0", res.Limit, res.Offset)
	}
	if res.Summary.AssetCount != 10 || res.Summary.HasSnapshotCount != 8 || res.Summary.NoSnapshotCount != 2 {
		t.Fatalf("summary counts = %+v", res.Summary)
	}
	if res.Summary.TotalContractedCents != 37000000 || res.Summary.TotalContractedText != "370000.00" {
		t.Fatalf("summary total = %d/%q", res.Summary.TotalContractedCents, res.Summary.TotalContractedText)
	}

	sameIDs := []string{same1.ID, same2.ID}
	sort.Strings(sameIDs)
	want := []string{zeta.ID, delta.ID, gamma.ID, alpha.ID, beta.ID, sameIDs[0], sameIDs[1], zero.ID, empty.ID, noSnap.ID}
	if len(res.Items) != len(want) {
		t.Fatalf("items = %d, want %d", len(res.Items), len(want))
	}
	for i := range want {
		if res.Items[i].AssetID != want[i] {
			t.Fatalf("items[%d] = %s, want %s (order: %+v)", i, res.Items[i].AssetID, want[i], res.Items)
		}
	}
	if res.Items[len(res.Items)-1].HasSnapshot || res.Items[len(res.Items)-2].HasSnapshot {
		t.Fatalf("no-snapshot rows must be last: %+v", res.Items)
	}
	if !res.Items[len(res.Items)-3].HasSnapshot {
		t.Fatalf("zero-amount snapshot row must precede the no-snapshot rows: %+v", res.Items[len(res.Items)-3])
	}
	if len(res.Summary.Ranking) != 10 {
		t.Fatalf("len(ranking) = %d, want 10", len(res.Summary.Ranking))
	}
	for i := range res.Summary.Ranking {
		if res.Summary.Ranking[i].AssetID != res.Items[i].AssetID {
			t.Fatalf("ranking[%d] not same source as items: %s vs %s", i, res.Summary.Ranking[i].AssetID, res.Items[i].AssetID)
		}
	}

	// The JSON envelope keeps the contract field names (q, not query).
	raw, err := json.Marshal(res)
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{`"items"`, `"total"`, `"limit"`, `"offset"`, `"summary"`, `"total_contracted_cents"`, `"total_contracted_text"`, `"asset_count"`, `"has_snapshot_count"`, `"no_snapshot_count"`, `"ranking"`, `"filter"`} {
		if !strings.Contains(string(raw), key) {
			t.Fatalf("envelope JSON missing %s: %s", key, raw)
		}
	}
}

// TestListAssetRevenueFilterEcho pins the effective-filter echo and that the
// service passes the filter into the read model.
func TestListAssetRevenueFilterEcho(t *testing.T) {
	svc, _, st := openService(t)
	ctx := context.Background()
	a := revenueTestAsset(t, st, "筛选对象 101", true)
	revenueTestSnapshotContract(t, st, "HT-FE-1", a.ID, 3600000, 2026, "2026-01-01", "2026-12-31", model.ContractActive)

	res, err := svc.ListAssetRevenue(ctx, service.AssetRevenueInput{
		AssetID: " " + a.ID + " ", Query: " 筛选对象 ", Year: "2026",
		LeaseStart: " 2026-01-01 ", LeaseEnd: "2026-12-31", Status: "enabled", LeaseStatus: "rented",
	})
	if err != nil {
		t.Fatalf("ListAssetRevenue: %v", err)
	}
	want := service.AssetRevenueFilterEcho{
		AssetID: a.ID, Q: "筛选对象", Year: 2026,
		LeaseStart: "2026-01-01", LeaseEnd: "2026-12-31",
		Status: "enabled", LeaseStatus: "rented",
	}
	if res.Filter != want {
		t.Fatalf("filter echo = %+v, want %+v", res.Filter, want)
	}
	if res.Total != 1 || len(res.Items) != 1 || res.Items[0].AssetID != a.ID {
		t.Fatalf("filtered result = %+v", res)
	}
}

// TestListAssetRevenueFiltersStack covers year, lease interval, status,
// lease_status, asset_id and q stacking at the service boundary.
func TestListAssetRevenueFiltersStack(t *testing.T) {
	svc, _, st := openService(t)
	ctx := context.Background()
	a := revenueTestAsset(t, st, "筛选楼", true)
	revenueTestSnapshotContract(t, st, "HT-F-2026", a.ID, 3600000, 2026, "2026-01-01", "2026-12-31", model.ContractActive)
	revenueTestSnapshotContract(t, st, "HT-F-2025", a.ID, 3000000, 2025, "2025-01-01", "2025-12-31", model.ContractTerminated)
	b := revenueTestAsset(t, st, "停用楼", false)

	res, err := svc.ListAssetRevenue(ctx, service.AssetRevenueInput{})
	if err != nil {
		t.Fatal(err)
	}
	if res.Summary.TotalContractedCents != 6600000 {
		t.Fatalf("all total = %d, want 6600000", res.Summary.TotalContractedCents)
	}
	byYear, err := svc.ListAssetRevenue(ctx, service.AssetRevenueInput{Year: "2026"})
	if err != nil || byYear.Summary.TotalContractedCents != 3600000 {
		t.Fatalf("year filter = %+v err=%v", byYear, err)
	}
	if byYear.Filter.Year != 2026 {
		t.Fatalf("year echo = %d", byYear.Filter.Year)
	}
	byLease, err := svc.ListAssetRevenue(ctx, service.AssetRevenueInput{LeaseStart: "2026-01-01", LeaseEnd: "2026-12-31"})
	if err != nil || byLease.Summary.TotalContractedCents != 3600000 {
		t.Fatalf("lease filter = %+v err=%v", byLease, err)
	}
	disabled, err := svc.ListAssetRevenue(ctx, service.AssetRevenueInput{Status: "disabled"})
	if err != nil || disabled.Total != 1 || disabled.Items[0].AssetID != b.ID {
		t.Fatalf("status filter = %+v err=%v", disabled, err)
	}
	rented, err := svc.ListAssetRevenue(ctx, service.AssetRevenueInput{LeaseStatus: "rented"})
	if err != nil || rented.Total != 1 || rented.Items[0].AssetID != a.ID {
		t.Fatalf("lease_status filter = %+v err=%v", rented, err)
	}
	byID, err := svc.ListAssetRevenue(ctx, service.AssetRevenueInput{AssetID: a.ID})
	if err != nil || len(byID.Items) != 2 || byID.Items[0].AssetID != a.ID || byID.Items[0].TotalContractedCents != 6600000 {
		t.Fatalf("asset_id filter = %+v err=%v", byID, err)
	}
	byQuery, err := svc.ListAssetRevenue(ctx, service.AssetRevenueInput{Query: "筛选楼"})
	if err != nil || byQuery.Summary.TotalContractedCents != 6600000 {
		t.Fatalf("query filter = %+v err=%v", byQuery, err)
	}
}

// TestListAssetRevenuePaginationAndRankingLimit pins normalization: default
// limit 50 / max 500 / offset floor, empty slice non-nil, ranking_limit
// default 50.
func TestListAssetRevenuePaginationAndRankingLimit(t *testing.T) {
	svc, _, st := openService(t)
	ctx := context.Background()
	for i := 0; i < 55; i++ {
		a := revenueTestAsset(t, st, fmt.Sprintf("Paginate 楼 %02d", i), true)
		revenueTestSnapshotContract(t, st, fmt.Sprintf("HT-P-%02d", i), a.ID, int64(550000-i*10000), 2026, "2026-01-01", "2026-12-31", model.ContractActive)
	}

	res, err := svc.ListAssetRevenue(ctx, service.AssetRevenueInput{})
	if err != nil {
		t.Fatal(err)
	}
	if res.Total != 55 || res.Limit != 50 || len(res.Items) != 50 {
		t.Fatalf("default page: total=%d limit=%d items=%d", res.Total, res.Limit, len(res.Items))
	}
	if len(res.Summary.Ranking) != 50 {
		t.Fatalf("default ranking = %d, want 50", len(res.Summary.Ranking))
	}

	second, err := svc.ListAssetRevenue(ctx, service.AssetRevenueInput{Limit: 10, Offset: 50})
	if err != nil || len(second.Items) != 5 || second.Offset != 50 {
		t.Fatalf("second page = %+v err=%v", second, err)
	}
	capped, err := svc.ListAssetRevenue(ctx, service.AssetRevenueInput{Limit: 1000, Offset: -5})
	if err != nil || capped.Limit != 500 || capped.Offset != 0 || len(capped.Items) != 55 {
		t.Fatalf("cap page = %+v err=%v", capped, err)
	}
	smallRank, err := svc.ListAssetRevenue(ctx, service.AssetRevenueInput{RankingLimit: 2})
	if err != nil || len(smallRank.Summary.Ranking) != 2 {
		t.Fatalf("small ranking = %d err=%v", len(smallRank.Summary.Ranking), err)
	}
	empty, err := svc.ListAssetRevenue(ctx, service.AssetRevenueInput{Status: "disabled"})
	if err != nil {
		t.Fatal(err)
	}
	if empty.Total != 0 || len(empty.Items) != 0 || empty.Items == nil || empty.Summary.Ranking == nil || empty.Summary.AssetCount != 0 || empty.Summary.TotalContractedText != "0.00" {
		t.Fatalf("empty result = %+v", empty)
	}
}

// TestListAssetRevenueValidation pins every invalid-filter code and its
// user-facing Chinese message.
func TestListAssetRevenueValidation(t *testing.T) {
	svc, _, _ := openService(t)
	ctx := context.Background()
	cases := []struct {
		name string
		in   service.AssetRevenueInput
		code string
		msg  string
	}{
		{"year letters", service.AssetRevenueInput{Year: "abc"}, "invalid_year", "年度必须是 1～9999 的整数"},
		{"year negative", service.AssetRevenueInput{Year: "-1"}, "invalid_year", "年度必须是 1～9999 的整数"},
		{"year zero", service.AssetRevenueInput{Year: "0"}, "invalid_year", "年度必须是 1～9999 的整数"},
		{"year too big", service.AssetRevenueInput{Year: "10000"}, "invalid_year", "年度必须是 1～9999 的整数"},
		{"lease_start loose", service.AssetRevenueInput{LeaseStart: "2026-2-1"}, "invalid_lease_start", "lease_start 必须是 YYYY-MM-DD 格式的有效日期"},
		{"lease_start calendar", service.AssetRevenueInput{LeaseStart: "2026-02-30"}, "invalid_lease_start", "lease_start 必须是 YYYY-MM-DD 格式的有效日期"},
		{"lease_end bad", service.AssetRevenueInput{LeaseEnd: "bad"}, "invalid_lease_end", "lease_end 必须是 YYYY-MM-DD 格式的有效日期"},
		{"lease range reversed", service.AssetRevenueInput{LeaseStart: "2026-12-01", LeaseEnd: "2026-01-01"}, "invalid_lease_range", "租期起始日期不能晚于结束日期"},
		{"status contract status", service.AssetRevenueInput{Status: "active"}, "invalid_status", "status 只能是 enabled 或 disabled"},
		{"lease_status contract status", service.AssetRevenueInput{LeaseStatus: "active"}, "invalid_lease_status", "lease_status 只能是 rented 或 vacant"},
	}
	for _, tc := range cases {
		res, err := svc.ListAssetRevenue(ctx, tc.in)
		if err == nil {
			t.Fatalf("%s: expected error, got %+v", tc.name, res)
		}
		var ve *service.AssetRevenueValidationError
		if !errors.As(err, &ve) {
			t.Fatalf("%s: error type = %T (%v), want *service.AssetRevenueValidationError", tc.name, err, err)
		}
		if ve.Code != tc.code || ve.Message != tc.msg {
			t.Fatalf("%s: got %s/%q, want %s/%q", tc.name, ve.Code, ve.Message, tc.code, tc.msg)
		}
	}
	valid := []service.AssetRevenueInput{
		{}, {Year: "1"}, {Year: "9999"}, {LeaseStart: "2024-02-29"},
		{LeaseStart: "2026-01-01", LeaseEnd: "2026-01-01"},
		{Status: "enabled"}, {LeaseStatus: "vacant"},
	}
	for i, in := range valid {
		if _, err := svc.ListAssetRevenue(ctx, in); err != nil {
			t.Fatalf("valid input %d: %v", i, err)
		}
	}
}

// TestListAssetRevenueReadOnly pins that listing does not mutate any asset,
// contract, snapshot, or payment data.
func TestListAssetRevenueReadOnly(t *testing.T) {
	svc, rd, st := openService(t)
	ctx := context.Background()
	a := revenueTestAsset(t, st, "只读楼", true)
	revenueTestSnapshotContract(t, st, "HT-RO-1", a.ID, 3600000, 2026, "2026-01-01", "2026-12-31", model.ContractActive)

	before := revenueStateSnapshot(t, rd)
	if _, err := svc.ListAssetRevenue(ctx, service.AssetRevenueInput{Year: "2026"}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ListAssetRevenue(ctx, service.AssetRevenueInput{}); err != nil {
		t.Fatal(err)
	}
	after := revenueStateSnapshot(t, rd)
	if before != after {
		t.Fatalf("ListAssetRevenue mutated state:\nbefore=%s\nafter=%s", before, after)
	}
}

func revenueStateSnapshot(t *testing.T, rd *store.Reader) string {
	t.Helper()
	ctx := context.Background()
	assets, err := rd.ListAssets(ctx, model.ListFilter{Limit: 500})
	if err != nil {
		t.Fatal(err)
	}
	contracts, err := rd.ListContracts(ctx, model.ListFilter{Limit: 500})
	if err != nil {
		t.Fatal(err)
	}
	payments, err := rd.ListPayments(ctx, model.PaymentFilter{Limit: 500})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(struct {
		Assets    any
		Contracts any
		Payments  any
	}{assets, contracts, payments})
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}
