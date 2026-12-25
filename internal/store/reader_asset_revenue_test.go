package store_test

import (
	"context"
	"database/sql"
	"fmt"
	"testing"
	"time"

	"github.com/LuSrackhall/tengshou/internal/model"
	"github.com/LuSrackhall/tengshou/internal/store"
)

func revenueTestAsset(t *testing.T, st *store.Store, name string) *model.Asset {
	t.Helper()
	a := model.Asset{AssetType: model.AssetTypeHouse, Name: name, Enabled: true,
		RentScheme: model.RentSchemeNaturalMonth, MonthlyRent: 3000}
	if err := st.PutAsset(context.Background(), &a); err != nil {
		t.Fatalf("put asset %s: %v", name, err)
	}
	return &a
}

func revenueRowByID(t *testing.T, rows []model.AssetRevenueRow, id string) model.AssetRevenueRow {
	t.Helper()
	for _, r := range rows {
		if r.AssetID == id {
			return r
		}
	}
	t.Fatalf("no revenue row for %s in %+v", id, rows)
	return model.AssetRevenueRow{}
}

func revenuePutContract(t *testing.T, ctx context.Context, st *store.Store, c *model.Contract) {
	t.Helper()
	if c.Title == "" {
		c.Title = "测试租约"
	}
	if err := st.PutContract(ctx, c); err != nil {
		t.Fatal(err)
	}
}

func revenueRows(t *testing.T, rd *store.Reader, f store.AssetRevenueFilter) []model.AssetRevenueRow {
	t.Helper()
	rows, err := rd.ListAssetRevenueRows(context.Background(), f)
	if err != nil {
		t.Fatalf("ListAssetRevenueRows: %v", err)
	}
	if rows == nil {
		t.Fatal("ListAssetRevenueRows returned nil, want non-nil slice")
	}
	return rows
}

// TestListAssetRevenueRowsExampleA pins example A: one asset across an active
// and a terminated contract sums the frozen snapshots, counts only the active
// contract, and reports the latest lease with its source contract number.
func TestListAssetRevenueRowsExampleA(t *testing.T) {
	st, _ := openStore(t)
	ctx := context.Background()
	a := revenueTestAsset(t, st, "梅园 1 号")
	c1 := model.Contract{ContractNo: "HT-2026-001", Title: "年度租约", Status: model.ContractActive,
		Year: 2026, LeaseStart: "2026-01-01", LeaseEnd: "2026-12-31",
		Assets: []model.ContractAsset{{AssetID: a.ID, Amount: 36000}}}
	revenuePutContract(t, ctx, st, &c1)
	c2 := model.Contract{ContractNo: "HT-2025-001", Title: "往年租约", Status: model.ContractTerminated,
		Year: 2025, LeaseStart: "2025-01-01", LeaseEnd: "2025-12-31",
		Assets: []model.ContractAsset{{AssetID: a.ID, Amount: 30000}}}
	revenuePutContract(t, ctx, st, &c2)
	rd := mustReader(t, st)
	rows := revenueRows(t, rd, store.AssetRevenueFilter{})
	if len(rows) != 1 {
		t.Fatalf("rows = %d, want 1", len(rows))
	}
	r := rows[0]
	if r.AssetID != a.ID || r.AssetName != "梅园 1 号" {
		t.Fatalf("row identity = %+v", r)
	}
	if r.TotalContractedCents != 6600000 || r.TotalContractedText != "66000.00" {
		t.Fatalf("total = %d/%q, want 6600000/66000.00", r.TotalContractedCents, r.TotalContractedText)
	}
	if r.ActiveContractCount != 1 {
		t.Fatalf("active_contract_count = %d, want 1", r.ActiveContractCount)
	}
	if r.LatestLeaseStart != "2026-01-01" || r.LatestLeaseEnd != "2026-12-31" ||
		r.LatestContractNo != "HT-2026-001" || r.LatestContractID != c1.ID {
		t.Fatalf("latest lease = %+v", r)
	}
	if !r.HasSnapshot || r.NoSnapshotOnly || r.SnapshotCount != 2 || r.LegacySnapshotCount != 0 {
		t.Fatalf("snapshot fields = %+v", r)
	}
}

// TestListAssetRevenueRowsExampleBAndC pins per-asset snapshot split and that
// a later asset price change never touches already-signed snapshots.
func TestListAssetRevenueRowsExampleBAndC(t *testing.T) {
	st, _ := openStore(t)
	ctx := context.Background()
	a := revenueTestAsset(t, st, "甲楼 101")
	b := revenueTestAsset(t, st, "甲楼 102")
	c := model.Contract{ContractNo: "HT-2026-002", Title: "多资产合同", Status: model.ContractActive,
		Year: 2026, LeaseStart: "2026-01-01", LeaseEnd: "2026-12-31",
		Assets: []model.ContractAsset{{AssetID: a.ID, Amount: 12000}, {AssetID: b.ID, Amount: 18000}}}
	revenuePutContract(t, ctx, st, &c)
	rd := mustReader(t, st)
	rows := revenueRows(t, rd, store.AssetRevenueFilter{})
	if got := revenueRowByID(t, rows, a.ID).TotalContractedCents; got != 1200000 {
		t.Fatalf("A total = %d, want 1200000", got)
	}
	if got := revenueRowByID(t, rows, b.ID).TotalContractedCents; got != 1800000 {
		t.Fatalf("B total = %d, want 1800000", got)
	}
	// Example C: raising the asset's monthly rent must not change the signed snapshot.
	a.MonthlyRent = 3500
	if err := st.PutAsset(ctx, a); err != nil {
		t.Fatal(err)
	}
	rows = revenueRows(t, rd, store.AssetRevenueFilter{})
	if got := revenueRowByID(t, rows, a.ID).TotalContractedCents; got != 1200000 {
		t.Fatalf("A total after price change = %d, want 1200000", got)
	}
}

// TestListAssetRevenueRowsYearAndLeaseFilters pins examples D and E: year
// narrowing and lease-interval overlap (both ends inclusive).
func TestListAssetRevenueRowsYearAndLeaseFilters(t *testing.T) {
	st, _ := openStore(t)
	ctx := context.Background()
	a := revenueTestAsset(t, st, "年度筛选楼")
	c1 := model.Contract{ContractNo: "HT-2026-010", Status: model.ContractActive, Year: 2026,
		LeaseStart: "2026-01-01", LeaseEnd: "2026-12-31",
		Assets: []model.ContractAsset{{AssetID: a.ID, Amount: 36000}}}
	c2 := model.Contract{ContractNo: "HT-2025-010", Status: model.ContractTerminated, Year: 2025,
		LeaseStart: "2025-01-01", LeaseEnd: "2025-12-31",
		Assets: []model.ContractAsset{{AssetID: a.ID, Amount: 30000}}}
	for _, c := range []*model.Contract{&c1, &c2} {
		revenuePutContract(t, ctx, st, c)
	}
	rd := mustReader(t, st)
	if got := revenueRowByID(t, revenueRows(t, rd, store.AssetRevenueFilter{}), a.ID).TotalContractedCents; got != 6600000 {
		t.Fatalf("all years total = %d, want 6600000", got)
	}
	if got := revenueRowByID(t, revenueRows(t, rd, store.AssetRevenueFilter{Year: 2026}), a.ID).TotalContractedCents; got != 3600000 {
		t.Fatalf("year 2026 total = %d, want 3600000", got)
	}

	e := revenueTestAsset(t, st, "区间边界楼")
	leases := []struct {
		no    string
		start string
		end   string
		amt   float64
	}{
		{"HT-E-1", "2026-01-01", "2026-12-31", 1000}, // overlaps
		{"HT-E-2", "2025-01-01", "2026-05-31", 2000}, // ends before window: excluded
		{"HT-E-3", "2027-01-01", "2027-12-31", 4000}, // starts after window: excluded
		{"HT-E-4", "2025-01-01", "2026-06-01", 8},    // touches start: included
		{"HT-E-5", "2026-12-31", "2027-01-01", 16},   // touches end: included
		{"HT-E-6", "", "", 32},                       // no lease dates: excluded by interval filter
	}
	for _, l := range leases {
		c := model.Contract{ContractNo: l.no, Status: model.ContractActive, Year: 2026,
			LeaseStart: l.start, LeaseEnd: l.end,
			Assets: []model.ContractAsset{{AssetID: e.ID, Amount: l.amt}}}
		revenuePutContract(t, ctx, st, &c)
	}
	got := revenueRowByID(t, revenueRows(t, rd, store.AssetRevenueFilter{
		LeaseStart: "2026-06-01", LeaseEnd: "2026-12-31"}), e.ID)
	if got.TotalContractedCents != ((1000 + 8 + 16) * 100) {
		t.Fatalf("lease overlap total = %d, want 102400 (row %+v)", got.TotalContractedCents, got)
	}
	if got.LatestLeaseEnd != "2027-01-01" || got.LatestContractNo != "HT-E-5" {
		t.Fatalf("lease overlap latest = %q / %q", got.LatestLeaseEnd, got.LatestContractNo)
	}
}

// TestListAssetRevenueRowsSnapshotSemantics pins example F and the snapshot
// flags: a legacy asset_id fallback is not a zero-yuan snapshot, and a real
// zero-amount snapshot is still a snapshot.
func TestListAssetRevenueRowsSnapshotSemantics(t *testing.T) {
	st, _ := openStore(t)
	ctx := context.Background()
	legacy := revenueTestAsset(t, st, "存量无快照楼")
	zero := revenueTestAsset(t, st, "零元快照楼")
	plain := revenueTestAsset(t, st, "完全无合同楼")
	mixed := revenueTestAsset(t, st, "混合来源楼")

	legacyContract := model.Contract{ContractNo: "HT-F-1", Status: model.ContractActive, Year: 2026,
		LeaseStart: "2026-01-01", LeaseEnd: "2026-12-31", AssetID: legacy.ID}
	revenuePutContract(t, ctx, st, &legacyContract)
	zeroContract := model.Contract{ContractNo: "HT-F-2", Status: model.ContractActive, Year: 2026,
		LeaseStart: "2026-01-01", LeaseEnd: "2026-12-31",
		Assets: []model.ContractAsset{{AssetID: zero.ID, Amount: 0}}}
	revenuePutContract(t, ctx, st, &zeroContract)
	mixReal := model.Contract{ContractNo: "HT-F-3", Status: model.ContractActive, Year: 2026,
		LeaseStart: "2026-01-01", LeaseEnd: "2026-12-31",
		Assets: []model.ContractAsset{{AssetID: mixed.ID, Amount: 5}}}
	revenuePutContract(t, ctx, st, &mixReal)
	mixLegacy := model.Contract{ContractNo: "HT-F-4", Status: model.ContractTerminated, Year: 2026,
		LeaseStart: "2025-01-01", LeaseEnd: "2025-12-31", AssetID: mixed.ID}
	revenuePutContract(t, ctx, st, &mixLegacy)
	// draft and archived contracts never count.
	for i, status := range []string{model.ContractDraft, model.ContractArchived} {
		c := model.Contract{ContractNo: fmt.Sprintf("HT-F-D%d", i), Status: status, Year: 2026,
			LeaseStart: "2026-01-01", LeaseEnd: "2026-12-31",
			Assets: []model.ContractAsset{{AssetID: zero.ID, Amount: 999}}}
		revenuePutContract(t, ctx, st, &c)
	}

	rd := mustReader(t, st)
	rows := revenueRows(t, rd, store.AssetRevenueFilter{})
	l := revenueRowByID(t, rows, legacy.ID)
	if l.HasSnapshot || !l.NoSnapshotOnly || l.SnapshotCount != 0 || l.LegacySnapshotCount != 1 || l.TotalContractedCents != 0 || l.TotalContractedText != "0.00" {
		t.Fatalf("legacy row = %+v", l)
	}
	z := revenueRowByID(t, rows, zero.ID)
	if !z.HasSnapshot || z.NoSnapshotOnly || z.SnapshotCount != 1 || z.TotalContractedCents != 0 || z.TotalContractedText != "0.00" {
		t.Fatalf("zero snapshot row = %+v", z)
	}
	p := revenueRowByID(t, rows, plain.ID)
	if p.HasSnapshot || !p.NoSnapshotOnly || p.SnapshotCount != 0 {
		t.Fatalf("plain row = %+v", p)
	}
	m := revenueRowByID(t, rows, mixed.ID)
	if !m.HasSnapshot || m.NoSnapshotOnly || m.SnapshotCount != 1 || m.LegacySnapshotCount != 1 || m.TotalContractedCents != 500 {
		t.Fatalf("mixed row = %+v", m)
	}
}

// TestListAssetRevenueRowsQueryUnion pins the q union: a contract-side hit
// keeps all its pairs, while an asset-side hit keeps only the matching asset.
func TestListAssetRevenueRowsQueryUnion(t *testing.T) {
	st, _ := openStore(t)
	ctx := context.Background()
	a1 := revenueTestAsset(t, st, "梧桐公寓 101")
	a2 := revenueTestAsset(t, st, "梧桐公寓 102")
	a3 := revenueTestAsset(t, st, "松林小屋")
	a1.Data = map[string]any{"address": "东区大道 1 号", "room_no": "101"}
	if err := st.PutAsset(ctx, a1); err != nil {
		t.Fatal(err)
	}
	tenant := model.Party{Kind: model.PartyPerson, Name: "王小明"}
	if err := st.PutParty(ctx, &tenant); err != nil {
		t.Fatal(err)
	}
	cAlpha := model.Contract{ContractNo: "HT-1001", Title: "普通租约", Status: model.ContractActive,
		Year: 2026, LeaseStart: "2026-01-01", LeaseEnd: "2026-12-31",
		Assets: []model.ContractAsset{{AssetID: a1.ID, Amount: 10000}, {AssetID: a3.ID, Amount: 5000}}}
	revenuePutContract(t, ctx, st, &cAlpha)
	cBeta := model.Contract{ContractNo: "HT-1002", Title: "特别标题租约", Status: model.ContractActive,
		Year: 2026, LeaseStart: "2026-01-01", LeaseEnd: "2026-12-31", PartyBID: tenant.ID,
		Assets: []model.ContractAsset{{AssetID: a2.ID, Amount: 20000}}}
	revenuePutContract(t, ctx, st, &cBeta)
	rd := mustReader(t, st)

	// address hit: asset-side only -> only a1's own pair is kept.
	rows := revenueRows(t, rd, store.AssetRevenueFilter{Query: "东区大道"})
	if got := revenueRowByID(t, rows, a1.ID).TotalContractedCents; got != 1000000 {
		t.Fatalf("address hit a1 = %d", got)
	}
	if got := revenueRowByID(t, rows, a3.ID).TotalContractedCents; got != 0 {
		t.Fatalf("address hit a3 = %d, want 0 (asset-side hit keeps only the matching asset)", got)
	}
	// contract-number hit: contract-side -> all pairs of that contract kept.
	rows = revenueRows(t, rd, store.AssetRevenueFilter{Query: "HT-1001"})
	if got := revenueRowByID(t, rows, a3.ID).TotalContractedCents; got != 500000 {
		t.Fatalf("contract-side hit a3 = %d, want 500000", got)
	}
	// asset name hit -> only the matching asset's pair.
	rows = revenueRows(t, rd, store.AssetRevenueFilter{Query: "梧桐公寓 101"})
	if got := revenueRowByID(t, rows, a1.ID).TotalContractedCents; got != 1000000 {
		t.Fatalf("name hit a1 = %d", got)
	}
	if got := revenueRowByID(t, rows, a2.ID).TotalContractedCents; got != 0 {
		t.Fatalf("name hit a2 = %d, want 0", got)
	}
	// party name hit (contract side) -> a2's contract included.
	rows = revenueRows(t, rd, store.AssetRevenueFilter{Query: "王小明"})
	if got := revenueRowByID(t, rows, a2.ID).TotalContractedCents; got != 2000000 {
		t.Fatalf("party hit a2 = %d", got)
	}
	// title hit -> contract side keeps both a1 and a3 from cBeta (single asset cBeta).
	rows = revenueRows(t, rd, store.AssetRevenueFilter{Query: "特别标题"})
	if got := revenueRowByID(t, rows, a2.ID).TotalContractedCents; got != 2000000 {
		t.Fatalf("title hit a2 = %d", got)
	}
	// asset_id exact filter narrows pairs to that asset only.
	rows = revenueRows(t, rd, store.AssetRevenueFilter{AssetID: a1.ID})
	if got := revenueRowByID(t, rows, a1.ID).TotalContractedCents; got != 1000000 {
		t.Fatalf("asset_id filter a1 = %d", got)
	}
	if got := revenueRowByID(t, rows, a3.ID).TotalContractedCents; got != 0 {
		t.Fatalf("asset_id filter a3 = %d, want 0", got)
	}
}

// TestListAssetRevenueRowsStatusLeaseFilters pins that Status and LeaseStatus
// filter the ListAssets base (asset enabled state / lease state), not contract status.
func TestListAssetRevenueRowsStatusLeaseFilters(t *testing.T) {
	st, _ := openStore(t)
	ctx := context.Background()
	active := revenueTestAsset(t, st, "在租启用楼")
	disabled := revenueTestAsset(t, st, "停用空置楼")
	disabled.Enabled = false
	if err := st.PutAsset(ctx, disabled); err != nil {
		t.Fatal(err)
	}
	c := model.Contract{ContractNo: "HT-S-1", Status: model.ContractActive, Year: 2026,
		LeaseStart: "2026-01-01", LeaseEnd: "2026-12-31",
		Assets: []model.ContractAsset{{AssetID: active.ID, Amount: 100}}}
	revenuePutContract(t, ctx, st, &c)
	rd := mustReader(t, st)
	enabledRows := revenueRows(t, rd, store.AssetRevenueFilter{Status: "enabled"})
	if len(enabledRows) != 1 || enabledRows[0].AssetID != active.ID {
		t.Fatalf("status enabled rows = %+v", enabledRows)
	}
	rentedRows := revenueRows(t, rd, store.AssetRevenueFilter{LeaseStatus: model.LeaseStatusRented})
	if len(rentedRows) != 1 || rentedRows[0].AssetID != active.ID {
		t.Fatalf("lease_status rented rows = %+v", rentedRows)
	}
	vacantRows := revenueRows(t, rd, store.AssetRevenueFilter{LeaseStatus: model.LeaseStatusVacant})
	if len(vacantRows) != 1 || vacantRows[0].AssetID != disabled.ID {
		t.Fatalf("lease_status vacant rows = %+v", vacantRows)
	}
	stacked := revenueRows(t, rd, store.AssetRevenueFilter{Status: "disabled", LeaseStatus: model.LeaseStatusVacant})
	if len(stacked) != 1 || stacked[0].AssetID != disabled.ID {
		t.Fatalf("stacked rows = %+v", stacked)
	}
}

// TestListAssetRevenueRowsPrecisionAndLatestTie pins integer-cent precision with
// cents and the same-lease_end contract_no ascending tie break.
func TestListAssetRevenueRowsPrecisionAndLatestTie(t *testing.T) {
	st, _ := openStore(t)
	ctx := context.Background()
	a := revenueTestAsset(t, st, "精度楼")
	c1 := model.Contract{ContractNo: "HT-P-1", Status: model.ContractActive, Year: 2026,
		LeaseStart: "2025-01-01", LeaseEnd: "2026-12-31",
		Assets: []model.ContractAsset{{AssetID: a.ID, Amount: 1234.56}}}
	c2 := model.Contract{ContractNo: "HT-P-2", Status: model.ContractActive, Year: 2026,
		LeaseStart: "2025-06-01", LeaseEnd: "2026-12-31",
		Assets: []model.ContractAsset{{AssetID: a.ID, Amount: 0.01}}}
	for _, c := range []*model.Contract{&c1, &c2} {
		revenuePutContract(t, ctx, st, c)
	}
	rd := mustReader(t, st)
	row := revenueRowByID(t, revenueRows(t, rd, store.AssetRevenueFilter{}), a.ID)
	if row.TotalContractedCents != 123457 || row.TotalContractedText != "1234.57" {
		t.Fatalf("precision = %d/%q, want 123457/1234.57", row.TotalContractedCents, row.TotalContractedText)
	}
	if row.LatestContractNo != "HT-P-1" || row.LatestLeaseStart != "2025-01-01" {
		t.Fatalf("tie break = %+v", row)
	}
}

// TestListAssetRevenueRowsLargeDataNoTruncation constructs more than 500 assets
// and contracts: every asset must be returned (ListAssets pages must not truncate).
func TestListAssetRevenueRowsLargeDataNoTruncation(t *testing.T) {
	st, path := openStore(t)
	db, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	const n = 501
	now := "2026-01-01T00:00:00Z"
	for i := 0; i < n; i++ {
		aid := fmt.Sprintf("ast_bulk_%04d", i)
		cid := fmt.Sprintf("ctr_bulk_%04d", i)
		if _, err := tx.Exec(`INSERT INTO assets (id, asset_type, name, data_json, enabled, rent_scheme,
			monthly_rent, daily_rent, annual_rent, created_at, updated_at)
			VALUES (?, 'house', ?, '{}', 1, 'natural_month', 0, 0, 0, ?, ?)`,
			aid, fmt.Sprintf("批量资产 %04d", i), now, now); err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(`INSERT INTO contracts (id, contract_no, year, title, status, lease_start, lease_end,
			amount, data_json, created_at, updated_at, pricing_mode, deposit)
			VALUES (?, ?, 2026, '批量合同', 'active', '2026-01-01', '2026-12-31', 100, '{}', ?, ?, 'manual', 0)`,
			cid, fmt.Sprintf("BULK-%04d", i), now, now); err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(`INSERT INTO contract_assets (contract_id, asset_id, position, rent_scheme,
			monthly_rent, daily_rent, annual_rent, amount) VALUES (?, ?, 0, 'natural_month', 0, 0, 0, 100)`,
			cid, aid); err != nil {
			t.Fatal(err)
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	rd := mustReader(t, st)
	rows := revenueRows(t, rd, store.AssetRevenueFilter{})
	if len(rows) != n {
		t.Fatalf("rows = %d, want %d (no truncation)", len(rows), n)
	}
	var sum int64
	for _, r := range rows {
		sum += r.TotalContractedCents
	}
	if sum != n*10000 {
		t.Fatalf("sum = %d, want %d", sum, n*10000)
	}
}

// TestListAssetRevenueRowsOrphanSnapshot pins the supplement row for a snapshot
// whose asset archive was deleted: name falls back to the asset id, enabled
// is false, and lease status follows ActiveContractCount > 0.
func TestListAssetRevenueRowsOrphanSnapshot(t *testing.T) {
	st, _ := openStore(t)
	ctx := context.Background()
	a := revenueTestAsset(t, st, "将被删除的楼")
	c := model.Contract{ContractNo: "HT-O-1", Status: model.ContractActive, Year: 2026,
		LeaseStart: "2026-01-01", LeaseEnd: "2026-12-31",
		Assets: []model.ContractAsset{{AssetID: a.ID, Amount: 250}}}
	revenuePutContract(t, ctx, st, &c)
	if err := st.DeleteAsset(ctx, a.ID); err != nil {
		t.Fatal(err)
	}
	rd := mustReader(t, st)
	rows := revenueRows(t, rd, store.AssetRevenueFilter{})
	r := revenueRowByID(t, rows, a.ID)
	if r.AssetName != a.ID || r.Enabled || r.LeaseStatus != model.LeaseStatusRented {
		t.Fatalf("orphan row = %+v", r)
	}
	if r.ActiveContractCount != 1 || r.TotalContractedCents != 25000 || r.SnapshotCount != 1 || !r.HasSnapshot {
		t.Fatalf("orphan aggregates = %+v", r)
	}
	if got := len(revenueRows(t, rd, store.AssetRevenueFilter{Status: "enabled"})); got != 0 {
		t.Fatalf("orphan should be excluded by status=enabled, got %d rows", got)
	}
	if got := len(revenueRows(t, rd, store.AssetRevenueFilter{Status: "disabled"})); got != 1 {
		t.Fatalf("orphan should be included by status=disabled, got %d rows", got)
	}
}

// TestListAssetRevenueRowsDaysRemainingD4 pins example G: an active contract
// whose lease ended yesterday keeps its amount, rented asset and days_remaining=-1.
func TestListAssetRevenueRowsDaysRemainingD4(t *testing.T) {
	st, _ := openStore(t)
	ctx := context.Background()
	a := revenueTestAsset(t, st, "到期不释放楼")
	yesterday := time.Now().AddDate(0, 0, -1).Format("2006-01-02")
	c := model.Contract{ContractNo: "HT-G-1", Status: model.ContractActive, Year: 2026,
		LeaseStart: "2025-01-01", LeaseEnd: yesterday,
		Assets: []model.ContractAsset{{AssetID: a.ID, Amount: 36000}}}
	revenuePutContract(t, ctx, st, &c)
	rd := mustReader(t, st)
	r := revenueRowByID(t, revenueRows(t, rd, store.AssetRevenueFilter{}), a.ID)
	if r.TotalContractedCents != 3600000 || r.LeaseStatus != model.LeaseStatusRented {
		t.Fatalf("D4 row = %+v", r)
	}
	if r.DaysRemaining == nil || *r.DaysRemaining != -1 {
		t.Fatalf("days_remaining = %v, want -1", r.DaysRemaining)
	}
}
