package mcp

// WI-05：MCP 资产收益只读语义业务动词（tengshou_list_asset_revenue）测试。
// 复用 mcp_test 的真实 HTTP 服务夹具与 service 校验。

import (
	"context"
	"io"
	"log/slog"
	"strings"
	"testing"

	"github.com/LuSrackhall/tengshou/internal/model"
)

func seedAssetRevenueMCP(t *testing.T, env *testEnv) (a1, a2, a3 string) {
	t.Helper()
	ctx := context.Background()
	assets := []*model.Asset{
		{Name: "收益楼甲", Enabled: true, RentScheme: model.RentSchemeNaturalMonth, MonthlyRent: 1000},
		{Name: "收益楼乙", Enabled: true, RentScheme: model.RentSchemeNaturalMonth, MonthlyRent: 1000},
		{Name: "停用楼丙", Enabled: false, RentScheme: model.RentSchemeNaturalMonth, MonthlyRent: 1000},
	}
	for _, a := range assets {
		if err := env.store.PutAsset(ctx, a); err != nil {
			t.Fatalf("put asset %s: %v", a.Name, err)
		}
	}
	contracts := []model.Contract{
		{ContractNo: "HT-AR-01", Title: "资产收益合同一", Year: 2026, Status: model.ContractActive,
			LeaseStart: "2026-01-01", LeaseEnd: "2026-12-31",
			Assets: []model.ContractAsset{{AssetID: assets[0].ID, Amount: 36000}}},
		{ContractNo: "HT-AR-02", Title: "资产收益合同二", Year: 2025, Status: model.ContractTerminated,
			LeaseStart: "2025-01-01", LeaseEnd: "2025-12-31",
			Assets: []model.ContractAsset{{AssetID: assets[0].ID, Amount: 30000}}},
		{ContractNo: "HT-AR-03", Title: "资产收益合同三", Year: 2026, Status: model.ContractActive,
			LeaseStart: "2026-06-01", LeaseEnd: "2026-12-31",
			Assets: []model.ContractAsset{{AssetID: assets[1].ID, Amount: 12000}}},
		{ContractNo: "HT-AR-04", Title: "资产收益草稿合同", Year: 2026, Status: model.ContractDraft,
			LeaseStart: "2026-01-01", LeaseEnd: "2026-12-31",
			Assets: []model.ContractAsset{{AssetID: assets[1].ID, Amount: 9999}}},
	}
	for i := range contracts {
		if err := env.store.PutContract(ctx, &contracts[i]); err != nil {
			t.Fatalf("put contract %s: %v", contracts[i].ContractNo, err)
		}
	}
	return assets[0].ID, assets[1].ID, assets[2].ID
}

func TestListAssetRevenueTool(t *testing.T) {
	env := newTestEnv(t, true)
	srv := serverFor(t, env)
	a1, a2, a3 := seedAssetRevenueMCP(t, env)

	got := callToolJSON(t, srv, toolListAssetRevenue, map[string]any{})
	if got["total"] != float64(3) {
		t.Fatalf("total = %v, want 3", got["total"])
	}
	items, ok := got["items"].([]any)
	if !ok || len(items) != 3 {
		t.Fatalf("items = %v", got["items"])
	}
	summary, ok := got["summary"].(map[string]any)
	if !ok {
		t.Fatalf("summary = %v", got["summary"])
	}
	if summary["total_contracted_cents"] != float64(7800000) || summary["total_contracted_text"] != "78000.00" {
		t.Fatalf("summary total = %v / %v", summary["total_contracted_cents"], summary["total_contracted_text"])
	}
	if summary["asset_count"] != float64(3) || summary["has_snapshot_count"] != float64(2) || summary["no_snapshot_count"] != float64(1) {
		t.Fatalf("summary counts = %v", summary)
	}
	ranking, ok := summary["ranking"].([]any)
	if !ok || len(ranking) != 3 {
		t.Fatalf("ranking = %v", summary["ranking"])
	}

	first, _ := items[0].(map[string]any)
	if first["asset_id"] != a1 || first["total_contracted_cents"] != float64(6600000) ||
		first["total_contracted_text"] != "66000.00" || first["has_snapshot"] != true ||
		first["active_contract_count"] != float64(1) {
		t.Fatalf("first row = %v", first)
	}
	second, _ := items[1].(map[string]any)
	if second["asset_id"] != a2 || second["total_contracted_cents"] != float64(1200000) || second["has_snapshot"] != true {
		t.Fatalf("second row = %v", second)
	}
	third, _ := items[2].(map[string]any)
	if third["asset_id"] != a3 || third["has_snapshot"] != false || third["no_snapshot_only"] != true {
		t.Fatalf("third row = %v", third)
	}

	// 参数透传：year / lease 区间 / asset_id / q / status / lease_status / limit+offset / ranking_limit。
	byYear := callToolJSON(t, srv, toolListAssetRevenue, map[string]any{"year": 2026})
	if byYear["summary"].(map[string]any)["total_contracted_cents"] != float64(4800000) {
		t.Fatalf("year filter summary = %v", byYear["summary"])
	}
	byLease := callToolJSON(t, srv, toolListAssetRevenue, map[string]any{
		"lease_start": "2026-01-01", "lease_end": "2026-12-31",
	})
	if byLease["summary"].(map[string]any)["total_contracted_cents"] != float64(4800000) {
		t.Fatalf("lease filter summary = %v", byLease["summary"])
	}
	byAsset := callToolJSON(t, srv, toolListAssetRevenue, map[string]any{"asset_id": a1})
	if byAsset["total"] != float64(3) || byAsset["summary"].(map[string]any)["total_contracted_cents"] != float64(6600000) {
		t.Fatalf("asset_id filter = %v", byAsset)
	}
	byQuery := callToolJSON(t, srv, toolListAssetRevenue, map[string]any{"q": "收益楼甲"})
	if byQuery["total"] != float64(3) || byQuery["summary"].(map[string]any)["total_contracted_cents"] != float64(6600000) {
		t.Fatalf("q filter = %v", byQuery)
	}
	disabled := callToolJSON(t, srv, toolListAssetRevenue, map[string]any{"status": "disabled"})
	if disabled["total"] != float64(1) || disabled["items"].([]any)[0].(map[string]any)["asset_id"] != a3 {
		t.Fatalf("status filter = %v", disabled)
	}
	rented := callToolJSON(t, srv, toolListAssetRevenue, map[string]any{"lease_status": "rented"})
	if rented["total"] != float64(2) {
		t.Fatalf("lease_status filter = %v", rented)
	}
	vacant := callToolJSON(t, srv, toolListAssetRevenue, map[string]any{"lease_status": "vacant"})
	if vacant["total"] != float64(1) || vacant["items"].([]any)[0].(map[string]any)["asset_id"] != a3 {
		t.Fatalf("vacant filter = %v", vacant)
	}
	page := callToolJSON(t, srv, toolListAssetRevenue, map[string]any{"limit": 1, "offset": 1})
	pageItems, _ := page["items"].([]any)
	if len(pageItems) != 1 || pageItems[0].(map[string]any)["asset_id"] != a2 || page["offset"] != float64(1) || page["limit"] != float64(1) {
		t.Fatalf("page = %v", page)
	}
	ranked := callToolJSON(t, srv, toolListAssetRevenue, map[string]any{"ranking_limit": 1})
	if len(ranked["summary"].(map[string]any)["ranking"].([]any)) != 1 {
		t.Fatalf("ranking_limit = %v", ranked["summary"])
	}

	// 非法参数：类型不符走 decodeArgs 参数错误；语义错误由后端返回中文 400。
	if text, isError := callTool(t, srv, toolListAssetRevenue, map[string]any{"year": "abc"}); !isError || !strings.Contains(text, "参数错误") {
		t.Fatalf("year type error: isError=%v text=%s", isError, text)
	}
	if text, isError := callTool(t, srv, toolListAssetRevenue, map[string]any{"year": -1}); !isError || !strings.Contains(text, "年度必须是 1～9999 的整数") {
		t.Fatalf("year range error: isError=%v text=%s", isError, text)
	}
	if text, isError := callTool(t, srv, toolListAssetRevenue, map[string]any{"status": "active"}); !isError || !strings.Contains(text, "status 只能是 enabled 或 disabled") {
		t.Fatalf("status error: isError=%v text=%s", isError, text)
	}
	if text, isError := callTool(t, srv, toolListAssetRevenue, map[string]any{"bogus": 1}); !isError || !strings.Contains(text, "参数错误") {
		t.Fatalf("unknown field: isError=%v text=%s", isError, text)
	}

	// 写开关关闭时只读工具仍可调用（不被 isWriteTool 短路）。
	offSrv := New(Options{
		API:          env.api,
		Version:      "test",
		Logger:       slog.New(slog.NewTextHandler(io.Discard, nil)),
		WriteEnabled: func() bool { return false },
	})
	if offGot := callToolJSON(t, offSrv, toolListAssetRevenue, map[string]any{"asset_id": a1}); offGot["summary"].(map[string]any)["total_contracted_cents"] != float64(6600000) {
		t.Fatalf("write gate off call = %v", offGot)
	}

	// tools/list 中该工具为 readOnlyHint=true，且参数齐全。
	responses := runRPC(t, srv, `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`)
	result, _ := responses[0]["result"].(map[string]any)
	tools, _ := result["tools"].([]any)
	found := false
	for _, raw := range tools {
		tool, _ := raw.(map[string]any)
		if tool["name"] != toolListAssetRevenue {
			continue
		}
		found = true
		annotations, _ := tool["annotations"].(map[string]any)
		if annotations["readOnlyHint"] != true {
			t.Fatalf("annotations = %v", annotations)
		}
		schema, _ := tool["inputSchema"].(map[string]any)
		props, _ := schema["properties"].(map[string]any)
		for _, key := range []string{"q", "asset_id", "year", "lease_start", "lease_end", "status", "lease_status", "limit", "offset", "ranking_limit"} {
			if _, ok := props[key]; !ok {
				t.Fatalf("schema missing property %q: %v", key, props)
			}
		}
	}
	if !found {
		t.Fatal("tengshou_list_asset_revenue missing from tools/list")
	}
}
