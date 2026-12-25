package httpapi_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/LuSrackhall/tengshou/internal/model"
)

type assetRevenueHTTPRow struct {
	AssetID              string `json:"asset_id"`
	AssetName            string `json:"asset_name"`
	TotalContractedCents int64  `json:"total_contracted_cents"`
	TotalContractedText  string `json:"total_contracted_text"`
	ActiveContractCount  int    `json:"active_contract_count"`
	HasSnapshot          bool   `json:"has_snapshot"`
	NoSnapshotOnly       bool   `json:"no_snapshot_only"`
	SnapshotCount        int    `json:"snapshot_count"`
}

type assetRevenueHTTPResponse struct {
	Items   []assetRevenueHTTPRow `json:"items"`
	Total   int                   `json:"total"`
	Limit   int                   `json:"limit"`
	Offset  int                   `json:"offset"`
	Summary struct {
		TotalContractedCents int64                 `json:"total_contracted_cents"`
		TotalContractedText  string                `json:"total_contracted_text"`
		AssetCount           int                   `json:"asset_count"`
		HasSnapshotCount     int                   `json:"has_snapshot_count"`
		NoSnapshotCount      int                   `json:"no_snapshot_count"`
		Ranking              []assetRevenueHTTPRow `json:"ranking"`
	} `json:"summary"`
	Filter map[string]any `json:"filter"`
}

// seedAssetRevenueHTTP builds three assets (one disabled) and three contracts
// so the asset revenue endpoint has snapshot, legacy and empty rows to serve.
func seedAssetRevenueHTTP(t *testing.T, f *fixture) (a1, a2, a3 string) {
	t.Helper()
	ctx := context.Background()
	names := []string{"收益楼甲", "收益楼乙", "收益楼丙"}
	enabled := []bool{true, true, false}
	ids := make([]string, 0, len(names))
	for i, name := range names {
		a := model.Asset{Name: name, Enabled: enabled[i], RentScheme: model.RentSchemeNaturalMonth, MonthlyRent: 1000}
		if err := f.store.PutAsset(ctx, &a); err != nil {
			t.Fatalf("put asset %s: %v", name, err)
		}
		ids = append(ids, a.ID)
	}
	contracts := []struct {
		no      string
		year    int
		start   string
		end     string
		status  string
		assetID string
		amount  float64
	}{
		{"HT-AR-01", 2026, "2026-01-01", "2026-12-31", model.ContractActive, ids[0], 36000},
		{"HT-AR-02", 2025, "2025-01-01", "2025-12-31", model.ContractTerminated, ids[0], 30000},
		{"HT-AR-03", 2026, "2026-06-01", "2026-12-31", model.ContractActive, ids[1], 12000},
	}
	for _, c := range contracts {
		contract := model.Contract{
			ContractNo: c.no, Title: "收益接口测试合同", Status: c.status, Year: c.year,
			LeaseStart: c.start, LeaseEnd: c.end,
			Assets: []model.ContractAsset{{AssetID: c.assetID, Amount: c.amount}},
		}
		if err := f.store.PutContract(ctx, &contract); err != nil {
			t.Fatalf("put contract %s: %v", c.no, err)
		}
	}
	return ids[0], ids[1], ids[2]
}

func getAssetRevenueHTTP(t *testing.T, f *fixture, query string) (int, assetRevenueHTTPResponse) {
	t.Helper()
	resp, body := f.appRequest(t, http.MethodGet, "/app/api/v1/asset-revenue"+query, nil, nil)
	var out assetRevenueHTTPResponse
	if len(body) > 0 {
		if err := json.Unmarshal(body, &out); err != nil {
			t.Fatalf("decode asset revenue: %v body=%s", err, body)
		}
	}
	return resp.StatusCode, out
}

func assetRevenueIDs(rows []assetRevenueHTTPRow) []string {
	out := make([]string, 0, len(rows))
	for _, row := range rows {
		out = append(out, row.AssetID)
	}
	return out
}

func TestAppAssetRevenueEndpoint(t *testing.T) {
	f := newFixture(t)
	a1, a2, a3 := seedAssetRevenueHTTP(t, f)

	status, got := getAssetRevenueHTTP(t, f, "")
	if status != http.StatusOK {
		t.Fatalf("default list status = %d", status)
	}
	if got.Items == nil || got.Summary.Ranking == nil {
		t.Fatalf("items and ranking must be non-null arrays: %+v", got)
	}
	if got.Total != 3 || got.Limit != 50 || got.Offset != 0 {
		t.Fatalf("default envelope = total %d limit %d offset %d", got.Total, got.Limit, got.Offset)
	}
	if got.Summary.TotalContractedCents != 7800000 || got.Summary.TotalContractedText != "78000.00" {
		t.Fatalf("summary total = %d %q", got.Summary.TotalContractedCents, got.Summary.TotalContractedText)
	}
	if got.Summary.AssetCount != 3 || got.Summary.HasSnapshotCount != 2 || got.Summary.NoSnapshotCount != 1 {
		t.Fatalf("summary counts = %+v", got.Summary)
	}
	if len(got.Summary.Ranking) != 3 || got.Summary.Ranking[0].AssetID != a1 || got.Summary.Ranking[1].AssetID != a2 {
		t.Fatalf("ranking order = %v", assetRevenueIDs(got.Summary.Ranking))
	}
	if got.Items[0].AssetID != a1 || got.Items[0].TotalContractedCents != 6600000 ||
		got.Items[0].TotalContractedText != "66000.00" || got.Items[0].ActiveContractCount != 1 || !got.Items[0].HasSnapshot {
		t.Fatalf("first row = %+v", got.Items[0])
	}
	if got.Items[2].AssetID != a3 || got.Items[2].HasSnapshot {
		t.Fatalf("no-snapshot row = %+v", got.Items[2])
	}
	if len(got.Filter) != 0 {
		t.Fatalf("default filter echo = %v, want empty object", got.Filter)
	}

	// 筛选叠加：每个过滤都应同时作用于 items 与 summary.ranking。
	filters := []struct {
		name      string
		query     string
		wantTotal int
		wantCents int64
		wantIDs   []string
	}{
		{"q", "?q=" + url.QueryEscape("收益楼甲"), 3, 6600000, nil},
		{"asset_id", "?asset_id=" + url.QueryEscape(a1), 3, 6600000, nil},
		{"year", "?year=2026", 3, 4800000, nil},
		{"lease range", "?lease_start=2026-01-01&lease_end=2026-12-31", 3, 4800000, nil},
		{"status enabled", "?status=enabled", 2, 7800000, []string{a1, a2}},
		{"status disabled", "?status=disabled", 1, 0, []string{a3}},
		{"lease_status rented", "?lease_status=rented", 2, 7800000, []string{a1, a2}},
		{"lease_status vacant", "?lease_status=vacant", 1, 0, []string{a3}},
		{"stacked", "?q=" + url.QueryEscape("收益楼") + "&year=2026&status=enabled", 2, 4800000, []string{a1, a2}},
	}
	for _, tc := range filters {
		status, got := getAssetRevenueHTTP(t, f, tc.query)
		if status != http.StatusOK {
			t.Fatalf("%s: status = %d", tc.name, status)
		}
		if got.Total != tc.wantTotal {
			t.Fatalf("%s: total = %d, want %d", tc.name, got.Total, tc.wantTotal)
		}
		if got.Summary.TotalContractedCents != tc.wantCents {
			t.Fatalf("%s: total cents = %d, want %d", tc.name, got.Summary.TotalContractedCents, tc.wantCents)
		}
		if len(got.Summary.Ranking) != len(got.Items) {
			t.Fatalf("%s: ranking and items differ: %d vs %d", tc.name, len(got.Summary.Ranking), len(got.Items))
		}
		gotIDs := assetRevenueIDs(got.Items)
		rankIDs := assetRevenueIDs(got.Summary.Ranking)
		if strings.Join(gotIDs, ",") != strings.Join(rankIDs, ",") {
			t.Fatalf("%s: ranking ids %v != item ids %v", tc.name, rankIDs, gotIDs)
		}
		if tc.wantIDs != nil && strings.Join(gotIDs, ",") != strings.Join(tc.wantIDs, ",") {
			t.Fatalf("%s: ids = %v, want %v", tc.name, gotIDs, tc.wantIDs)
		}
	}
	status, yearGot := getAssetRevenueHTTP(t, f, "?year=2026")
	if status != http.StatusOK || yearGot.Summary.TotalContractedCents != 4800000 {
		t.Fatalf("year summary total = %d status=%d", yearGot.Summary.TotalContractedCents, status)
	}
	if yearGot.Filter["year"] != float64(2026) || yearGot.Filter["status"] != nil {
		t.Fatalf("filter echo = %v", yearGot.Filter)
	}

	// 分页与 ranking_limit 透传。
	status, page := getAssetRevenueHTTP(t, f, "?limit=1&offset=1")
	if status != http.StatusOK || page.Total != 3 || page.Limit != 1 || page.Offset != 1 || len(page.Items) != 1 || page.Items[0].AssetID != a2 {
		t.Fatalf("page = %+v status=%d", page, status)
	}
	status, ranked := getAssetRevenueHTTP(t, f, "?ranking_limit=1")
	if status != http.StatusOK || len(ranked.Summary.Ranking) != 1 || ranked.Summary.Ranking[0].AssetID != a1 {
		t.Fatalf("ranking_limit = %+v status=%d", ranked.Summary.Ranking, status)
	}
}

func TestAppAssetRevenueValidationErrors(t *testing.T) {
	f := newFixture(t)
	cases := []struct {
		query string
		code  string
	}{
		{"year=abc", "invalid_year"},
		{"year=-1", "invalid_year"},
		{"year=0", "invalid_year"},
		{"year=10000", "invalid_year"},
		{"lease_start=2026-2-1", "invalid_lease_start"},
		{"lease_end=2026-02-30", "invalid_lease_end"},
		{"lease_start=2026-12-01&lease_end=2026-01-01", "invalid_lease_range"},
		{"status=active", "invalid_status"},
		{"lease_status=active", "invalid_lease_status"},
		{"limit=abc", "invalid_limit"},
		{"offset=-1", "invalid_offset"},
		{"offset=abc", "invalid_offset"},
		{"ranking_limit=abc", "invalid_ranking_limit"},
	}
	for _, tc := range cases {
		resp, body := f.appRequest(t, http.MethodGet, "/app/api/v1/asset-revenue?"+tc.query, nil, nil)
		if resp.StatusCode != http.StatusBadRequest {
			t.Fatalf("%s: status = %d body=%s", tc.query, resp.StatusCode, body)
		}
		var payload struct {
			Error struct {
				Code    string `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
		}
		if err := json.Unmarshal(body, &payload); err != nil {
			t.Fatalf("%s: decode: %v body=%s", tc.query, err, body)
		}
		if payload.Error.Code != tc.code {
			t.Fatalf("%s: code = %q, want %q", tc.query, payload.Error.Code, tc.code)
		}
		if payload.Error.Message == "" || !strings.ContainsFunc(payload.Error.Message, func(r rune) bool { return r >= 0x4e00 && r <= 0x9fff }) {
			t.Fatalf("%s: message must be non-empty Chinese: %q", tc.query, payload.Error.Message)
		}
	}
	for _, query := range []string{"year=1", "year=9999", "lease_start=2024-02-29", "lease_start=2026-01-01&lease_end=2026-01-01", "status=enabled", "lease_status=vacant"} {
		if status, got := getAssetRevenueHTTP(t, f, "?"+query); status != http.StatusOK || got.Total != 0 {
			t.Fatalf("valid %s: status=%d total=%d", query, status, got.Total)
		}
	}
}

func TestAppAssetRevenueResourceListing(t *testing.T) {
	f := newFixture(t)
	resp, body := f.appRequest(t, http.MethodGet, "/app/api/v1", nil, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("app api root status = %d", resp.StatusCode)
	}
	var payload struct {
		Resources []string `json:"resources"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		t.Fatalf("decode: %v body=%s", err, body)
	}
	found := false
	for _, resource := range payload.Resources {
		if resource == "/app/api/v1/asset-revenue" {
			found = true
		}
	}
	if !found {
		t.Fatalf("resources missing /app/api/v1/asset-revenue: %v", payload.Resources)
	}
}

func TestAppAssetRevenueReadOnly(t *testing.T) {
	f := newFixture(t)
	seedAssetRevenueHTTP(t, f)
	before := assetRevenueHTTPState(t, f)
	for _, query := range []string{"", "?year=2026", "?status=enabled&lease_status=rented"} {
		if status, _ := getAssetRevenueHTTP(t, f, query); status != http.StatusOK {
			t.Fatalf("query %q status = %d", query, status)
		}
	}
	if after := assetRevenueHTTPState(t, f); after != before {
		t.Fatalf("asset revenue endpoint mutated state:\nbefore=%s\nafter=%s", before, after)
	}
}

func assetRevenueHTTPState(t *testing.T, f *fixture) string {
	t.Helper()
	ctx := context.Background()
	assets, err := f.reader.ListAssets(ctx, model.ListFilter{Limit: 500})
	if err != nil {
		t.Fatal(err)
	}
	contracts, err := f.reader.ListContracts(ctx, model.ListFilter{Limit: 500})
	if err != nil {
		t.Fatal(err)
	}
	payments, err := f.reader.ListPayments(ctx, model.PaymentFilter{Limit: 500})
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
