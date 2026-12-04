package httpapi_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func TestAppAssetCRUD(t *testing.T) {
	f := newFixture(t)

	resp, body := f.appRequest(t, http.MethodPost, "/app/api/v1/assets", map[string]any{
		"name": "幸福里 3 号院 2 单元 501",
		"data": map[string]any{
			"address": "幸福路 3 号", "room_no": "2-501",
			"area_sqm": 89.5, "note": "临近地铁",
		},
	}, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("create status = %d body=%s", resp.StatusCode, body)
	}
	created := decodeAppItem(t, body)
	id, _ := created["id"].(string)
	if id == "" {
		t.Fatalf("missing id: %s", body)
	}
	if created["asset_type"] != "house" || created["enabled"] != true {
		t.Fatalf("created asset = %#v", created)
	}
	if created["lease_status"] != "vacant" {
		t.Fatalf("lease_status = %v, want vacant", created["lease_status"])
	}

	resp, body = f.appRequest(t, http.MethodGet, "/app/api/v1/assets?status=enabled&q=%E5%B9%B8%E7%A6%8F", nil, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("list status = %d body=%s", resp.StatusCode, body)
	}
	var listed struct {
		Items []map[string]any `json:"items"`
		Total int              `json:"total"`
	}
	if err := json.Unmarshal(body, &listed); err != nil {
		t.Fatalf("decode list: %v body=%s", err, body)
	}
	if listed.Total != 1 || len(listed.Items) != 1 || listed.Items[0]["id"] != id {
		t.Fatalf("listed = %#v", listed)
	}

	resp, body = f.appRequest(t, http.MethodGet, "/app/api/v1/assets/"+id, nil, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("get status = %d body=%s", resp.StatusCode, body)
	}
	var fetched map[string]any
	if err := json.Unmarshal(body, &fetched); err != nil {
		t.Fatalf("decode get: %v body=%s", err, body)
	}
	if fetched["name"] != "幸福里 3 号院 2 单元 501" {
		t.Fatalf("get name = %v", fetched["name"])
	}

	resp, body = f.appRequest(t, http.MethodPut, "/app/api/v1/assets/"+id, map[string]any{
		"name": "幸福里 3 号院 2 单元 501",
		"data": map[string]any{"address": "幸福路 3 号（北门）"}, "enabled": false,
	}, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("update status = %d body=%s", resp.StatusCode, body)
	}
	updated := decodeAppItem(t, body)
	updatedData, _ := updated["data"].(map[string]any)
	if updated["enabled"] != false || updatedData["address"] != "幸福路 3 号（北门）" {
		t.Fatalf("updated asset = %#v", updated)
	}
	// 未提交的普通字段保持原值。
	if updatedData["area_sqm"] != 89.5 || updatedData["room_no"] != "2-501" {
		t.Fatalf("partial update lost fields: %#v", updated)
	}

	resp, body = f.appRequest(t, http.MethodGet, "/app/api/v1/assets?status=disabled", nil, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("list disabled status = %d body=%s", resp.StatusCode, body)
	}
	if err := json.Unmarshal(body, &listed); err != nil {
		t.Fatalf("decode disabled list: %v", err)
	}
	if listed.Total != 1 {
		t.Fatalf("disabled list total = %d body=%s", listed.Total, body)
	}

	resp, body = f.appRequest(t, http.MethodDelete, "/app/api/v1/assets/"+id, nil, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("delete status = %d body=%s", resp.StatusCode, body)
	}
	resp, _ = f.appRequest(t, http.MethodGet, "/app/api/v1/assets/"+id, nil, nil)
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("get deleted status = %d", resp.StatusCode)
	}
}

func TestAppAssetValidationErrors(t *testing.T) {
	f := newFixture(t)

	resp, body := f.appRequest(t, http.MethodPost, "/app/api/v1/assets", map[string]any{"name": " "}, nil)
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("invalid name status = %d body=%s", resp.StatusCode, body)
	}
	var payload struct {
		Error struct {
			Code   string `json:"code"`
			Fields []struct {
				Field string `json:"field"`
			} `json:"fields"`
		} `json:"error"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		t.Fatalf("decode: %v body=%s", err, body)
	}
	if payload.Error.Code != "validation" || len(payload.Error.Fields) != 1 ||
		payload.Error.Fields[0].Field != "name" {
		t.Fatalf("validation payload = %s", body)
	}

	resp, body = f.appRequest(t, http.MethodGet, "/app/api/v1/assets?status=archived", nil, nil)
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("invalid status = %d body=%s", resp.StatusCode, body)
	}
}

// TestAppAssetDynamicFields covers the asset dynamic-field contract end to
// end: the fields payload exposes the asset entity, asset fields are created
// through the same endpoint as contract/party fields, data round-trips through
// POST/GET/PUT and required/unknown keys surface as 422 field errors.
func TestAppAssetDynamicFields(t *testing.T) {
	f := newFixture(t)

	resp, body := f.appRequest(t, http.MethodGet, "/app/api/v1/fields", nil, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("list fields: %d %s", resp.StatusCode, body)
	}
	var grouped struct {
		Asset []map[string]any `json:"asset"`
	}
	if err := json.Unmarshal(body, &grouped); err != nil {
		t.Fatalf("decode fields: %v body=%s", err, body)
	}
	if len(grouped.Asset) != 5 {
		t.Fatalf("asset default fields = %d, want 5", len(grouped.Asset))
	}
	// v0.5 字段内核重划后只有名称是内核字段；地址 / 房号 / 面积 / 备注是
	// 普通字段（前三者房产专属，备注适用全部类型）。
	builtIn := []string{}
	for _, field := range grouped.Asset {
		if field["built_in"] == true {
			builtIn = append(builtIn, field["key"].(string))
		}
		if field["key"] == "address" && field["applies_to"] != "house" {
			t.Fatalf("address applies_to = %v, want house", field["applies_to"])
		}
		if field["key"] == "note" && field["applies_to"] != nil && field["applies_to"] != "" {
			t.Fatalf("note applies_to = %v, want all types", field["applies_to"])
		}
	}
	if len(builtIn) != 1 || builtIn[0] != "name" {
		t.Fatalf("built-in asset fields = %v, want only name", builtIn)
	}

	resp, body = f.appRequest(t, http.MethodPost, "/app/api/v1/fields", map[string]any{
		"entity": "asset", "key": "orientation", "label": "朝向", "type": "text",
		"required": true, "applies_to": "house",
	}, nil)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create asset field: %d %s", resp.StatusCode, body)
	}
	if !strings.Contains(string(body), `"applies_to":"house"`) {
		t.Fatalf("created field missing applies_to: %s", body)
	}
	resp, body = f.appRequest(t, http.MethodPost, "/app/api/v1/fields", map[string]any{
		"entity": "asset", "key": "decor", "label": "装修", "type": "text",
	}, nil)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create optional asset field: %d %s", resp.StatusCode, body)
	}

	decodeValidation := func(t *testing.T, body []byte) map[string]string {
		t.Helper()
		var payload struct {
			Error struct {
				Code   string `json:"code"`
				Fields []struct {
					Field   string `json:"field"`
					Message string `json:"message"`
				} `json:"fields"`
			} `json:"error"`
		}
		if err := json.Unmarshal(body, &payload); err != nil {
			t.Fatalf("decode validation: %v body=%s", err, body)
		}
		if payload.Error.Code != "validation" {
			t.Fatalf("error code = %q body=%s", payload.Error.Code, body)
		}
		out := map[string]string{}
		for _, field := range payload.Error.Fields {
			out[field.Field] = field.Message
		}
		return out
	}

	resp, body = f.appRequest(t, http.MethodPost, "/app/api/v1/assets", map[string]any{
		"name": "缺朝向房产", "data": map[string]any{},
	}, nil)
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("missing required status = %d body=%s", resp.StatusCode, body)
	}
	if fields := decodeValidation(t, body); fields["orientation"] != "必填" {
		t.Fatalf("required validation = %v", fields)
	}

	resp, body = f.appRequest(t, http.MethodPost, "/app/api/v1/assets", map[string]any{
		"name": "幸福里 1-101", "data": map[string]any{"orientation": "朝南", "decor": "精装"},
	}, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("create asset: %d %s", resp.StatusCode, body)
	}
	created := decodeAppItem(t, body)
	id, _ := created["id"].(string)
	data, _ := created["data"].(map[string]any)
	if data["orientation"] != "朝南" {
		t.Fatalf("created data = %#v body=%s", created["data"], body)
	}

	resp, body = f.appRequest(t, http.MethodGet, "/app/api/v1/assets/"+id, nil, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("get asset: %d %s", resp.StatusCode, body)
	}
	var fetched map[string]any
	if err := json.Unmarshal(body, &fetched); err != nil {
		t.Fatalf("decode get: %v", err)
	}
	if fetched["data"].(map[string]any)["orientation"] != "朝南" {
		t.Fatalf("fetched data = %#v", fetched["data"])
	}

	resp, body = f.appRequest(t, http.MethodPost, "/app/api/v1/assets", map[string]any{
		"name": "未知键房产", "data": map[string]any{"nope": "x"},
	}, nil)
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("unknown key status = %d body=%s", resp.StatusCode, body)
	}
	if fields := decodeValidation(t, body); !strings.Contains(fields["nope"], "字段未定义") {
		t.Fatalf("unknown key validation = %v", fields)
	}

	resp, body = f.appRequest(t, http.MethodPut, "/app/api/v1/assets/"+id, map[string]any{
		"name": "幸福里 1-101", "data": map[string]any{"decor": ""},
	}, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("clear data: %d %s", resp.StatusCode, body)
	}
	updated := decodeAppItem(t, body)
	updatedData, _ := updated["data"].(map[string]any)
	if _, ok := updatedData["decor"]; ok {
		t.Fatalf("decor should be cleared: %#v", updated["data"])
	}
	if updatedData["orientation"] != "朝南" {
		t.Fatalf("orientation should be kept: %#v", updated["data"])
	}

	// 必填字段不能被清空。
	resp, body = f.appRequest(t, http.MethodPut, "/app/api/v1/assets/"+id, map[string]any{
		"name": "幸福里 1-101", "data": map[string]any{"orientation": ""},
	}, nil)
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("clear required status = %d body=%s", resp.StatusCode, body)
	}
	if fields := decodeValidation(t, body); fields["orientation"] != "必填" {
		t.Fatalf("clear required validation = %v", fields)
	}
}

// TestAppAssetRent covers the S1 rent contract end to end: create with a
// scheme and amounts, read them back, keep rent on old-client updates that
// omit the fields, and reject invalid schemes / negative amounts with field
// errors.
func TestAppAssetRent(t *testing.T) {
	f := newFixture(t)

	resp, body := f.appRequest(t, http.MethodPost, "/app/api/v1/assets", map[string]any{
		"name":        "月租方案房产",
		"rent_scheme": "daily_to_month",
		"daily_rent":  150.456,
	}, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("create status = %d body=%s", resp.StatusCode, body)
	}
	created := decodeAppItem(t, body)
	id, _ := created["id"].(string)
	if id == "" {
		t.Fatalf("missing id: %s", body)
	}
	if created["rent_scheme"] != "daily_to_month" || created["daily_rent"] != 150.46 {
		t.Fatalf("created rent = %#v", created)
	}

	// GET 回读一致。
	resp, body = f.appRequest(t, http.MethodGet, "/app/api/v1/assets/"+id, nil, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("get status = %d body=%s", resp.StatusCode, body)
	}
	var fetched map[string]any
	if err := json.Unmarshal(body, &fetched); err != nil {
		t.Fatalf("decode get: %v body=%s", err, body)
	}
	if fetched["rent_scheme"] != "daily_to_month" || fetched["daily_rent"] != 150.46 {
		t.Fatalf("fetched rent = %#v", fetched)
	}

	// 旧客户端更新不传租金字段：保持原值。
	resp, body = f.appRequest(t, http.MethodPut, "/app/api/v1/assets/"+id, map[string]any{
		"name": "月租方案房产（改名）",
	}, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("update status = %d body=%s", resp.StatusCode, body)
	}
	updated := decodeAppItem(t, body)
	if updated["rent_scheme"] != "daily_to_month" || updated["daily_rent"] != 150.46 {
		t.Fatalf("partial update lost rent: %#v", updated)
	}

	// 非法方案与负金额返回 422 字段错误。
	validationFields := func(body []byte) map[string]string {
		var payload struct {
			Error struct {
				Code   string `json:"code"`
				Fields []struct {
					Field   string `json:"field"`
					Message string `json:"message"`
				} `json:"fields"`
			} `json:"error"`
		}
		if err := json.Unmarshal(body, &payload); err != nil {
			t.Fatalf("decode validation: %v body=%s", err, body)
		}
		if payload.Error.Code != "validation" {
			t.Fatalf("error code = %q body=%s", payload.Error.Code, body)
		}
		out := map[string]string{}
		for _, field := range payload.Error.Fields {
			out[field.Field] = field.Message
		}
		return out
	}
	resp, body = f.appRequest(t, http.MethodPut, "/app/api/v1/assets/"+id, map[string]any{
		"name": "月租方案房产（改名）", "rent_scheme": "weekly",
	}, nil)
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("invalid scheme status = %d body=%s", resp.StatusCode, body)
	}
	if fields := validationFields(body); fields["rent_scheme"] == "" {
		t.Fatalf("invalid scheme validation = %v", fields)
	}
	resp, body = f.appRequest(t, http.MethodPut, "/app/api/v1/assets/"+id, map[string]any{
		"name": "月租方案房产（改名）", "monthly_rent": -1,
	}, nil)
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("negative rent status = %d body=%s", resp.StatusCode, body)
	}
	if fields := validationFields(body); !strings.Contains(fields["monthly_rent"], "非负") {
		t.Fatalf("negative rent validation = %v", fields)
	}
}
