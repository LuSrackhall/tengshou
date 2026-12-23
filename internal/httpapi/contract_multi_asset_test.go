package httpapi_test

// S2.9 / S2.4 HTTP 面：多资产合同保存（金额由服务端计算、asset_id 镜像）、
// 计价预览接口（每件资产方案/租金/小计/公式 + 合计）与错误分支。

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/LuSrackhall/tengshou/internal/model"
)

func createRentAssetAPI(t *testing.T, f *fixture, name, scheme string, monthly, daily float64) string {
	t.Helper()
	resp, body := f.appRequest(t, http.MethodPost, "/app/api/v1/assets", map[string]any{
		"name": name, "data": map[string]any{"address": "幸福路 1 号", "room_no": "501"},
		"rent_scheme": scheme, "monthly_rent": monthly, "daily_rent": daily,
	}, nil)
	if resp.StatusCode != 200 {
		t.Fatalf("create asset %s: %d %s", name, resp.StatusCode, body)
	}
	var out struct {
		Item model.Asset `json:"item"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		t.Fatal(err)
	}
	return out.Item.ID
}

func TestAppMultiAssetContractAndPricePreview(t *testing.T) {
	f := newFixture(t)
	a1 := createRentAssetAPI(t, f, "接口房产甲", model.RentSchemeNaturalMonth, 3000, 0)
	a2 := createRentAssetAPI(t, f, "接口房产乙", model.RentSchemeDailyToMonth, 0, 150)

	// 多资产保存：自动计价、金额 = Σ 资产应收、asset_id 镜像第一件。
	resp, body := f.appRequest(t, http.MethodPost, "/app/api/v1/contracts", map[string]any{
		"year": 2026, "title": "接口多资产合同", "party_b_id": f.partyBID,
		"lease_start": "2026-01-01", "lease_end": "2026-12-31", "status": "draft",
		"assets": []map[string]any{{"asset_id": a1}, {"asset_id": a2}},
	}, nil)
	if resp.StatusCode != 200 {
		t.Fatalf("save multi-asset: %d %s", resp.StatusCode, body)
	}
	var saved struct {
		Item model.Contract `json:"item"`
	}
	if err := json.Unmarshal(body, &saved); err != nil {
		t.Fatal(err)
	}
	if saved.Item.PricingMode != model.PricingModeAssets || saved.Item.Amount != 90750 ||
		saved.Item.AssetID != a1 || len(saved.Item.Assets) != 2 {
		t.Fatalf("saved contract = %+v", saved.Item)
	}

	// 详情返回完整资产档案列表与计价模式。
	resp, body = f.get(t, "/app/api/v1/contracts/"+saved.Item.ID, false)
	if resp.StatusCode != 200 || !strings.Contains(string(body), `"pricing_mode":"assets"`) ||
		!strings.Contains(string(body), "接口房产甲") {
		t.Fatalf("contract detail: %d %s", resp.StatusCode, body)
	}

	// app 合同列表附带只读资产展示明细（issue #158）；公共 API 响应不变。
	resp, body = f.get(t, "/app/api/v1/contracts?year=2026", false)
	if resp.StatusCode != 200 {
		t.Fatalf("app list contracts: %d %s", resp.StatusCode, body)
	}
	for _, want := range []string{
		`"assets"`, `"asset_name":"接口房产甲"`,
		`"formula":"12 个月 × 3,000.00"`, `"formula":"365 天 × 150.00"`,
	} {
		if !strings.Contains(string(body), want) {
			t.Fatalf("app list contracts missing %s: %s", want, body)
		}
	}
	resp, body = f.get(t, "/api/v1/contracts?year=2026", true)
	if resp.StatusCode != 200 || strings.Contains(string(body), `"formula"`) {
		t.Fatalf("public list contracts must not carry display details: %d %s", resp.StatusCode, body)
	}

	// 计价预览：每件资产方案/租金/小计与合计，公式为展示明细。
	resp, body = f.appRequest(t, http.MethodPost, "/app/api/v1/contracts/price-preview", map[string]any{
		"lease_start": "2026-01-01", "lease_end": "2026-12-31",
		"assets": []map[string]any{{"asset_id": a1}, {"asset_id": a2}},
	}, nil)
	if resp.StatusCode != 200 {
		t.Fatalf("price preview: %d %s", resp.StatusCode, body)
	}
	for _, want := range []string{
		`"amount":90750`, `"asset_name":"接口房产甲"`, `"formula":"12 个月 × 3,000.00"`,
		`"formula":"365 天 × 150.00"`, `"months":12`, `"partial_days":365`,
	} {
		if !strings.Contains(string(body), want) {
			t.Fatalf("price preview missing %s: %s", want, body)
		}
	}

	// 缺租期：amount 0 + 提示，不报错。
	resp, body = f.appRequest(t, http.MethodPost, "/app/api/v1/contracts/price-preview", map[string]any{
		"assets": []map[string]any{{"asset_id": a1}},
	}, nil)
	if resp.StatusCode != 200 || !strings.Contains(string(body), "待补全租期后计算") {
		t.Fatalf("partial preview: %d %s", resp.StatusCode, body)
	}

	// 缺租金：422 并指明资产。
	noRent := createRentAssetAPI(t, f, "接口缺租金房产", model.RentSchemeNaturalMonth, 0, 0)
	resp, body = f.appRequest(t, http.MethodPost, "/app/api/v1/contracts/price-preview", map[string]any{
		"lease_start": "2026-01-01", "lease_end": "2026-12-31",
		"assets": []map[string]any{{"asset_id": noRent}},
	}, nil)
	if resp.StatusCode != http.StatusUnprocessableEntity ||
		!strings.Contains(string(body), "接口缺租金房产") {
		t.Fatalf("missing rent preview: %d %s", resp.StatusCode, body)
	}

	// 同一资产重复：422。
	resp, body = f.appRequest(t, http.MethodPost, "/app/api/v1/contracts/price-preview", map[string]any{
		"lease_start": "2026-01-01", "lease_end": "2026-12-31",
		"assets": []map[string]any{{"asset_id": a1}, {"asset_id": a1}},
	}, nil)
	if resp.StatusCode != http.StatusUnprocessableEntity ||
		!strings.Contains(string(body), "同一资产不能重复选择") {
		t.Fatalf("duplicate asset preview: %d %s", resp.StatusCode, body)
	}
}
