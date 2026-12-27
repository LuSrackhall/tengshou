package mcp

// 第一批业务动词的测试：模板导入、合同终止 / 续签、档案与房产修改删除。
// 沿用 mcp_test.go 的进程内真实本地服务模式，零外网依赖。

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tdewolff/canvas"
	"github.com/tdewolff/canvas/renderers/pdf"

	"github.com/LuSrackhall/tengshou/internal/model"
)

// testTemplatePDF builds a one-page PDF without text so the test does not
// depend on a CJK font being installed on the machine.
func testTemplatePDF(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	const wMM, hMM = 210.0, 297.0
	r := pdf.New(&buf, wMM, hMM, &pdf.Options{Compress: true, SubsetFonts: true})
	c := canvas.New(wMM, hMM)
	c.RenderTo(r)
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestImportTemplateTool(t *testing.T) {
	env := newTestEnv(t, true)
	srv := serverFor(t, env)
	dir := t.TempDir()
	if templateImportTimeout < 3*time.Minute {
		t.Fatalf("template import timeout = %v, must cover the 3-minute Word conversion", templateImportTimeout)
	}

	pdfPath := filepath.Join(dir, "lease-template.pdf")
	if err := os.WriteFile(pdfPath, testTemplatePDF(t), 0o600); err != nil {
		t.Fatal(err)
	}
	res := callToolJSON(t, srv, toolImportTemplate, map[string]any{"file_path": pdfPath})
	item := res["item"].(map[string]any)
	if item["kind"] != "pdf" {
		t.Fatalf("imported item = %v", item)
	}
	if item["name"] != "lease-template" {
		t.Fatalf("template name = %v, want file base name", item["name"])
	}
	if res["usage"] == nil || res["warnings"] == nil {
		t.Fatalf("import response missing usage/warnings: %v", res)
	}
	templateID, _ := item["id"].(string)
	if _, err := env.reader.GetTemplate(context.Background(), templateID); err != nil {
		t.Fatalf("template not persisted: %v", err)
	}

	named := callToolJSON(t, srv, toolImportTemplate, map[string]any{
		"file_path": pdfPath, "name": "自定义模板",
	})
	if named["item"].(map[string]any)["name"] != "自定义模板" {
		t.Fatalf("named import = %v", named)
	}

	cases := []struct {
		name string
		args map[string]any
		want string
	}{
		{"missing", map[string]any{"file_path": filepath.Join(dir, "nope.pdf")}, "不存在"},
		{"relative", map[string]any{"file_path": "relative.pdf"}, "绝对路径"},
		{"extension", map[string]any{"file_path": filepath.Join(dir, "note.txt")}, "只支持"},
	}
	if err := os.WriteFile(filepath.Join(dir, "note.txt"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	emptyPath := filepath.Join(dir, "empty.pdf")
	if err := os.WriteFile(emptyPath, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	cases = append(cases, struct {
		name string
		args map[string]any
		want string
	}{"empty", map[string]any{"file_path": emptyPath}, "为空"})

	bigPath := filepath.Join(dir, "big.pdf")
	big, err := os.Create(bigPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := big.Truncate(maxTemplateFileBytes + 1); err != nil {
		t.Fatal(err)
	}
	big.Close()
	cases = append(cases, struct {
		name string
		args map[string]any
		want string
	}{"too large", map[string]any{"file_path": bigPath}, "40MB"})

	for _, tc := range cases {
		text, isError := callTool(t, srv, toolImportTemplate, tc.args)
		if !isError || !strings.Contains(text, tc.want) {
			t.Fatalf("%s import: isError=%v text=%s", tc.name, isError, text)
		}
	}
}

func TestTerminateAndRenewContractTools(t *testing.T) {
	env := newTestEnv(t, true)
	srv := serverFor(t, env)

	// 续签草稿会带出 rent 动态值；先定义该字段，服务端才会接受 data。
	callToolJSON(t, srv, toolCreateField, map[string]any{
		"entity": "contract", "key": "rent", "label": "月租金", "type": "money",
	})

	renewed := callToolJSON(t, srv, toolRenewContract, map[string]any{
		"contract_id": env.contractID,
		"lease_start": "2027-01-01",
		"lease_end":   "2027-12-31",
		"amount":      1500,
		"year":        2027,
		"data":        map[string]any{"rent": 1500},
	})
	item := renewed["item"].(map[string]any)
	if item["status"] != model.ContractDraft {
		t.Fatalf("renewed status = %v", item["status"])
	}
	if item["source_contract_id"] != env.contractID {
		t.Fatalf("source_contract_id = %v", item["source_contract_id"])
	}
	if item["title"] != "幸福村房屋租赁合同" || item["lease_start"] != "2027-01-01" ||
		item["lease_end"] != "2027-12-31" || item["amount"] != float64(1500) {
		t.Fatalf("renewed contract = %v", item)
	}
	if item["pricing_mode"] != model.PricingModeManual {
		t.Fatalf("renewed pricing_mode = %v, want manual", item["pricing_mode"])
	}
	if data, _ := item["data"].(map[string]any); data["rent"] != float64(1500) {
		t.Fatalf("renewed data = %v", item["data"])
	}
	if renewed["warnings"] == nil {
		t.Fatalf("renew response missing warnings: %v", renewed)
	}
	// 续签只产生草稿；源合同在草稿激活前保持生效。
	source := callToolJSON(t, srv, toolGetContract, map[string]any{"id": env.contractID})
	if source["contract"].(map[string]any)["status"] != model.ContractActive {
		t.Fatalf("source contract changed before activation: %v", source["contract"])
	}

	text, isError := callTool(t, srv, toolRenewContract, map[string]any{"contract_id": "ctr_missing"})
	if !isError || !strings.Contains(text, "合同不存在") {
		t.Fatalf("renew missing source: isError=%v text=%s", isError, text)
	}

	for _, args := range []map[string]any{
		{"contract_id": env.contractID, "terminated_on": "2026-06-30", "reason": "提前退租"},
		{"contract_id": env.contractID, "terminated_on": "2026-06-30", "reason": "提前退租", "confirm": false},
	} {
		text, isError = callTool(t, srv, toolTerminateContract, args)
		if !isError || !strings.Contains(text, "确认") {
			t.Fatalf("terminate without confirm: isError=%v text=%s", isError, text)
		}
	}

	terminated := callToolJSON(t, srv, toolTerminateContract, map[string]any{
		"contract_id": env.contractID, "terminated_on": "2026-06-30",
		"reason": "提前退租", "note": "工作调动", "confirm": true,
	})
	terminatedItem := terminated["item"].(map[string]any)
	if terminatedItem["status"] != model.ContractTerminated ||
		terminatedItem["terminated_on"] != "2026-06-30" {
		t.Fatalf("terminated contract = %v", terminatedItem)
	}

	text, isError = callTool(t, srv, toolTerminateContract, map[string]any{
		"contract_id": env.contractID, "terminated_on": "2026-07-01",
		"reason": "作废", "confirm": true,
	})
	if !isError || !strings.Contains(text, "已终止") {
		t.Fatalf("terminate twice: isError=%v text=%s", isError, text)
	}

	// 草稿不能终止：只有生效中的合同可以终止。
	text, isError = callTool(t, srv, toolTerminateContract, map[string]any{
		"contract_id": item["id"], "terminated_on": "2027-06-30",
		"reason": "作废", "confirm": true,
	})
	if !isError || !strings.Contains(text, "只有生效中的合同可以终止") {
		t.Fatalf("terminate draft: isError=%v text=%s", isError, text)
	}
}

func TestUpdateAndDeletePartyTools(t *testing.T) {
	env := newTestEnv(t, true)
	srv := serverFor(t, env)

	callToolJSON(t, srv, toolCreateField, map[string]any{
		"entity": "party", "key": "tag", "label": "标签", "type": "text",
	})

	callToolJSON(t, srv, toolUpdateParty, map[string]any{
		"id": env.partyBID, "data": map[string]any{"address": "幸福村 3 组 12 号"},
	})
	updated := callToolJSON(t, srv, toolUpdateParty, map[string]any{
		"id": env.partyBID, "data": map[string]any{"phone": "13911112222"},
	})
	item := updated["item"].(map[string]any)
	itemData, _ := item["data"].(map[string]any)
	if itemData["phone"] != "13911112222" || item["name"] != "张三" ||
		itemData["address"] != "幸福村 3 组 12 号" {
		t.Fatalf("partial party update = %v", item)
	}

	withData := callToolJSON(t, srv, toolUpdateParty, map[string]any{
		"id": env.partyBID, "data": map[string]any{"tag": "vip"},
	})
	if data, _ := withData["item"].(map[string]any)["data"].(map[string]any); data["tag"] != "vip" {
		t.Fatalf("data merge = %v", withData["item"])
	}
	// is_self 平权：可标记本方；未提供时回填原值，部分更新不能把它清掉。
	selfMarked := callToolJSON(t, srv, toolUpdateParty, map[string]any{
		"id": env.partyBID, "is_self": true,
	})
	if marked, _ := selfMarked["item"].(map[string]any)["is_self"].(bool); !marked {
		t.Fatalf("is_self not set: %v", selfMarked["item"])
	}
	kept := callToolJSON(t, srv, toolUpdateParty, map[string]any{
		"id": env.partyBID, "data": map[string]any{"phone": "13911112223"},
	})
	if marked, _ := kept["item"].(map[string]any)["is_self"].(bool); !marked {
		t.Fatalf("is_self lost on partial update: %v", kept["item"])
	}
	unmarked := callToolJSON(t, srv, toolUpdateParty, map[string]any{
		"id": env.partyBID, "is_self": false,
	})
	if marked, _ := unmarked["item"].(map[string]any)["is_self"].(bool); marked {
		t.Fatalf("is_self not cleared: %v", unmarked["item"])
	}
	deleted := callToolJSON(t, srv, toolUpdateParty, map[string]any{
		"id": env.partyBID, "data": map[string]any{"tag": nil},
	})
	if data, _ := deleted["item"].(map[string]any)["data"].(map[string]any); data != nil {
		if _, ok := data["tag"]; ok {
			t.Fatalf("null data value did not delete the key: %v", data)
		}
	}

	text, isError := callTool(t, srv, toolUpdateParty, map[string]any{
		"id": env.partyBID, "data": map[string]any{"not_a_field": "x"},
	})
	if !isError || !strings.Contains(text, "字段未定义") {
		t.Fatalf("undefined data key: isError=%v text=%s", isError, text)
	}
	text, isError = callTool(t, srv, toolUpdateParty, map[string]any{"id": "pty_missing", "data": map[string]any{"phone": "x"}})
	if !isError || !strings.Contains(text, "相对方不存在") {
		t.Fatalf("update missing party: isError=%v text=%s", isError, text)
	}

	for _, args := range []map[string]any{{"id": env.partyBID}, {"id": env.partyBID, "confirm": false}} {
		text, isError = callTool(t, srv, toolDeleteParty, args)
		if !isError || !strings.Contains(text, "确认") {
			t.Fatalf("delete party without confirm: isError=%v text=%s", isError, text)
		}
	}
	text, isError = callTool(t, srv, toolDeleteParty, map[string]any{"id": env.partyBID, "confirm": true})
	if !isError || !strings.Contains(text, "不能删除") {
		t.Fatalf("delete referenced party: isError=%v text=%s", isError, text)
	}

	created := callToolJSON(t, srv, toolCreateParty, map[string]any{
		"name": "可删除档案", "id_number": "110101199001012345", "is_self": true,
	})
	freshItem := created["item"].(map[string]any)
	if marked, _ := freshItem["is_self"].(bool); !marked {
		t.Fatalf("create_party is_self not passed through: %v", freshItem)
	}
	freshID, _ := freshItem["id"].(string)
	callToolJSON(t, srv, toolDeleteParty, map[string]any{"id": freshID, "confirm": true})
	text, isError = callTool(t, srv, toolGetParty, map[string]any{"id": freshID})
	if !isError {
		t.Fatalf("deleted party still readable: %s", text)
	}
}

func TestAssetTools(t *testing.T) {
	env := newTestEnv(t, true)
	srv := serverFor(t, env)
	ctx := context.Background()

	asset := &model.Asset{
		Name: "幸福村 3 组 12 号",
		Data: map[string]any{
			"address": "幸福村 3 组", "room_no": "12",
			"area_sqm": 88.5, "note": "原备注",
		},
		Enabled: true,
	}
	if err := env.store.PutAsset(ctx, asset); err != nil {
		t.Fatal(err)
	}

	list := callToolJSON(t, srv, toolListAssets, map[string]any{"q": "幸福村"})
	if list["total"] != float64(1) {
		t.Fatalf("asset list = %v", list)
	}
	if list["items"].([]any)[0].(map[string]any)["id"] != asset.ID {
		t.Fatalf("asset list item = %v", list["items"])
	}
	got := callToolJSON(t, srv, toolGetAsset, map[string]any{"id": asset.ID})
	gotData, _ := got["data"].(map[string]any)
	if got["name"] != asset.Name || gotData["area_sqm"] != 88.5 {
		t.Fatalf("get asset = %v", got)
	}

	updated := callToolJSON(t, srv, toolUpdateAsset, map[string]any{
		"id": asset.ID, "data": map[string]any{"note": "新备注"},
	})
	item := updated["item"].(map[string]any)
	itemData, _ := item["data"].(map[string]any)
	if itemData["note"] != "新备注" || item["name"] != asset.Name ||
		itemData["address"] != "幸福村 3 组" || itemData["room_no"] != "12" ||
		itemData["area_sqm"] != 88.5 || item["enabled"] != true {
		t.Fatalf("partial asset update = %v", item)
	}

	cleared := callToolJSON(t, srv, toolUpdateAsset, map[string]any{
		"id": asset.ID, "data": map[string]any{"area_sqm": nil},
	})
	clearedData, _ := cleared["item"].(map[string]any)["data"].(map[string]any)
	if _, ok := clearedData["area_sqm"]; ok {
		t.Fatalf("area_sqm not cleared: %v", clearedData)
	}

	disabled := callToolJSON(t, srv, toolUpdateAsset, map[string]any{
		"id": asset.ID, "enabled": false,
	})
	if disabled["item"].(map[string]any)["enabled"] != false {
		t.Fatalf("asset enabled = %v", disabled["item"])
	}
	disabledData, _ := disabled["item"].(map[string]any)["data"].(map[string]any)
	if _, ok := disabledData["area_sqm"]; ok {
		t.Fatalf("cleared area came back: %v", disabled["item"])
	}

	text, isError := callTool(t, srv, toolUpdateAsset, map[string]any{
		"id": asset.ID, "data": map[string]any{"nope": "x"},
	})
	if !isError || !strings.Contains(text, "字段未定义") {
		t.Fatalf("unknown asset field: isError=%v text=%s", isError, text)
	}
	text, isError = callTool(t, srv, toolUpdateAsset, map[string]any{"id": "ast_missing", "name": "x"})
	if !isError || !strings.Contains(text, "资产档案不存在") {
		t.Fatalf("update missing asset: isError=%v text=%s", isError, text)
	}

	removable := &model.Asset{Name: "待删除房产", Enabled: true}
	if err := env.store.PutAsset(ctx, removable); err != nil {
		t.Fatal(err)
	}
	for _, args := range []map[string]any{{"id": removable.ID}, {"id": removable.ID, "confirm": false}} {
		text, isError = callTool(t, srv, toolDeleteAsset, args)
		if !isError || !strings.Contains(text, "确认") {
			t.Fatalf("delete asset without confirm: isError=%v text=%s", isError, text)
		}
	}

	// 被合同引用的房产不能删除。
	referencing := &model.Contract{
		Year: 2026, Title: "引用房产的合同", ContractNo: "HT-2026-9001",
		AssetID: asset.ID, Status: model.ContractDraft,
	}
	if err := env.store.PutContract(ctx, referencing); err != nil {
		t.Fatal(err)
	}
	text, isError = callTool(t, srv, toolDeleteAsset, map[string]any{"id": asset.ID, "confirm": true})
	if !isError || !strings.Contains(text, "不能删除") {
		t.Fatalf("delete referenced asset: isError=%v text=%s", isError, text)
	}

	deleted := callToolJSON(t, srv, toolDeleteAsset, map[string]any{"id": removable.ID, "confirm": true})
	if deleted["deleted"] != true {
		t.Fatalf("delete asset = %v", deleted)
	}
	text, isError = callTool(t, srv, toolGetAsset, map[string]any{"id": removable.ID})
	if !isError || !strings.Contains(text, "资产档案不存在") {
		t.Fatalf("deleted asset still readable: isError=%v text=%s", isError, text)
	}
}

func TestWriteSwitchGatesBatchOneTools(t *testing.T) {
	env := newTestEnv(t, false)
	srv := New(Options{
		API:          env.api,
		Version:      "test",
		WriteEnabled: func() bool { return false },
	})

	// 读工具不受写开关影响。
	callToolJSON(t, srv, toolListAssets, map[string]any{})

	for _, call := range []struct {
		name string
		args map[string]any
	}{
		{toolImportTemplate, map[string]any{"file_path": "/tmp/x.pdf"}},
		{toolTerminateContract, map[string]any{
			"contract_id": env.contractID, "terminated_on": "2026-06-30",
			"reason": "作废", "confirm": true,
		}},
		{toolUpdateParty, map[string]any{"id": env.partyBID, "data": map[string]any{"phone": "x"}}},
		{toolDeleteAsset, map[string]any{"id": "ast_x", "confirm": true}},
	} {
		text, isError := callTool(t, srv, call.name, call.args)
		if !isError || !strings.Contains(text, "mcp_write_disabled") {
			t.Fatalf("%s with writes off: isError=%v text=%s", call.name, isError, text)
		}
	}
}

func TestAPIPostWithTimeoutExtendsClientDeadline(t *testing.T) {
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/health" {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"status":"ok"}`))
			return
		}
		time.Sleep(120 * time.Millisecond)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	t.Cleanup(slow.Close)

	api, err := NewAPI(APIOptions{
		BaseURLs:     []string{slow.URL},
		Client:       &http.Client{Timeout: 30 * time.Millisecond},
		ProbeTimeout: time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := api.Post(context.Background(), "/app/api/v1/import", map[string]any{"x": 1}); err == nil {
		t.Fatal("default timeout should expire")
	}
	raw, err := api.PostWithTimeout(context.Background(), "/app/api/v1/import",
		map[string]any{"x": 1}, 2*time.Second)
	if err != nil {
		t.Fatalf("post with extended timeout: %v", err)
	}
	if !strings.Contains(string(raw), `"ok"`) {
		t.Fatalf("unexpected response: %s", raw)
	}
}

// TestAssetToolsDynamicFields pins the MCP data passthrough for assets: an
// agent can create asset fields, write and clear custom values through
// tengshou_update_asset, and read them back from list/get.
func TestAssetToolsDynamicFields(t *testing.T) {
	env := newTestEnv(t, true)
	srv := serverFor(t, env)
	ctx := context.Background()

	created := callToolJSON(t, srv, toolCreateField, map[string]any{
		"entity": "asset", "key": "orientation", "label": "朝向", "type": "text",
		"required": true, "applies_to": "house",
	})
	createdItem, _ := created["item"].(map[string]any)
	if createdItem["applies_to"] != "house" {
		t.Fatalf("create field applies_to = %#v, want house", createdItem["applies_to"])
	}
	callToolJSON(t, srv, toolCreateField, map[string]any{
		"entity": "asset", "key": "decor", "label": "装修", "type": "text",
	})

	asset := &model.Asset{
		Name: "幸福村 3 组 12 号",
		Data: map[string]any{"address": "幸福村 3 组"}, Enabled: true,
	}
	if err := env.store.PutAsset(ctx, asset); err != nil {
		t.Fatal(err)
	}

	updated := callToolJSON(t, srv, toolUpdateAsset, map[string]any{
		"id": asset.ID, "data": map[string]any{"orientation": "朝南", "decor": "精装"},
	})
	data, _ := updated["item"].(map[string]any)["data"].(map[string]any)
	if data["orientation"] != "朝南" || data["decor"] != "精装" {
		t.Fatalf("updated data = %#v", data)
	}

	got := callToolJSON(t, srv, toolGetAsset, map[string]any{"id": asset.ID})
	gotData, _ := got["data"].(map[string]any)
	if gotData["orientation"] != "朝南" {
		t.Fatalf("get asset data = %#v", gotData)
	}
	list := callToolJSON(t, srv, toolListAssets, map[string]any{"q": "幸福村"})
	listed, _ := list["items"].([]any)[0].(map[string]any)["data"].(map[string]any)
	if listed["decor"] != "精装" {
		t.Fatalf("list asset data = %#v", listed)
	}

	// 值为 null 删除该键；其它键保持原值。
	cleared := callToolJSON(t, srv, toolUpdateAsset, map[string]any{
		"id": asset.ID, "data": map[string]any{"decor": nil},
	})
	clearedData, _ := cleared["item"].(map[string]any)["data"].(map[string]any)
	if _, ok := clearedData["decor"]; ok {
		t.Fatalf("decor not cleared: %#v", clearedData)
	}
	if clearedData["orientation"] != "朝南" {
		t.Fatalf("orientation lost: %#v", clearedData)
	}

	fields := callToolJSON(t, srv, toolListFields, map[string]any{"entity": "asset"})
	if total, _ := fields["total"].(float64); total < 7 {
		t.Fatalf("asset field total = %v, want >= 7", fields["total"])
	}
	// applies_to 回读一致：create 之后的列表里仍是 house。
	var orientation map[string]any
	for _, raw := range fields["items"].([]any) {
		item, _ := raw.(map[string]any)
		if item["key"] == "orientation" {
			orientation = item
			break
		}
	}
	if orientation == nil || orientation["applies_to"] != "house" {
		t.Fatalf("orientation field applies_to = %#v, want house", orientation)
	}
}

// TestDeleteFieldTool pins the MCP delete-field path: the confirm gate, a real
// delete of an ordinary field, kernel-field rejection and not-found mapping.
func TestDeleteFieldTool(t *testing.T) {
	env := newTestEnv(t, true)
	srv := serverFor(t, env)

	created := callToolJSON(t, srv, toolCreateField, map[string]any{
		"entity": "contract", "key": "removable_note", "label": "可删备注", "type": "text",
	})
	item, _ := created["item"].(map[string]any)
	id, _ := item["id"].(string)
	if id == "" {
		t.Fatalf("create field item = %v", created)
	}

	for _, args := range []map[string]any{{"id": id}, {"id": id, "confirm": false}} {
		text, isError := callTool(t, srv, toolDeleteField, args)
		if !isError || !strings.Contains(text, "确认") {
			t.Fatalf("delete field without confirm: isError=%v text=%s", isError, text)
		}
	}

	deleted := callToolJSON(t, srv, toolDeleteField, map[string]any{"id": id, "confirm": true})
	if deleted["deleted"] != true {
		t.Fatalf("delete field = %v", deleted)
	}

	// 内核字段（built_in）拒绝删除。
	fields := callToolJSON(t, srv, toolListFields, map[string]any{"entity": "contract"})
	var builtInID string
	for _, raw := range fields["items"].([]any) {
		field, _ := raw.(map[string]any)
		if field["key"] == "amount" && field["built_in"] == true {
			builtInID, _ = field["id"].(string)
			break
		}
	}
	if builtInID == "" {
		t.Fatalf("built-in amount field not found: %v", fields)
	}
	text, isError := callTool(t, srv, toolDeleteField, map[string]any{"id": builtInID, "confirm": true})
	if !isError || !strings.Contains(text, "系统字段") {
		t.Fatalf("delete system field: isError=%v text=%s", isError, text)
	}

	text, isError = callTool(t, srv, toolDeleteField, map[string]any{"id": "fld_missing", "confirm": true})
	if !isError || !strings.Contains(text, "字段不存在") {
		t.Fatalf("delete missing field: isError=%v text=%s", isError, text)
	}
}

// 主体多证件（te-x3jvk）：create_party / update_party 支持 documents[] 与
// rep_party_id；只改名称时必须回填证件与负责人，不能把它们清空。
func TestPartyDocumentTools(t *testing.T) {
	env := newTestEnv(t, true)
	srv := serverFor(t, env)
	ctx := context.Background()

	rep := callToolJSON(t, srv, toolCreateParty, map[string]any{
		"name": "MCP 负责人",
		"documents": []map[string]any{
			{"type": model.PartyDocIDCard, "number": "110101199001019001", "primary": true},
		},
	})
	repID, _ := rep["item"].(map[string]any)["id"].(string)
	if repID == "" {
		t.Fatalf("representative not created: %v", rep)
	}

	created := callToolJSON(t, srv, toolCreateParty, map[string]any{
		"name": "MCP 多证件单位", "kind": "organization", "rep_party_id": repID,
		"documents": []map[string]any{
			{"type": model.PartyDocCreditCode, "number": "91330100MCP0001", "primary": true},
			{"type": model.PartyDocIDCard, "number": "110101199001019002"},
		},
	})
	id, _ := created["item"].(map[string]any)["id"].(string)
	party, err := env.reader.GetParty(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if len(party.Documents) != 2 || party.RepPartyID != repID || party.IDNumber != "91330100MCP0001" {
		t.Fatalf("created party = %+v", party)
	}

	// Updating only the name echoes the existing documents and representative.
	callToolJSON(t, srv, toolUpdateParty, map[string]any{"id": id, "name": "MCP 改名单位"})
	renamed, err := env.reader.GetParty(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if renamed.Name != "MCP 改名单位" || len(renamed.Documents) != 2 || renamed.RepPartyID != repID {
		t.Fatalf("name-only update lost data: %+v", renamed)
	}

	// Only id_number (no documents): the service compat path replaces the list
	// with one default-type (organization → credit_code) primary document.
	callToolJSON(t, srv, toolUpdateParty, map[string]any{"id": id, "id_number": "91330100MCP0002"})
	single, err := env.reader.GetParty(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if len(single.Documents) != 1 || single.Documents[0].Type != model.PartyDocCreditCode ||
		!single.Documents[0].Primary || single.Documents[0].Number != "91330100MCP0002" ||
		single.IDNumber != "91330100MCP0002" {
		t.Fatalf("id_number-only update = %+v", single)
	}

	// documents replaces the whole list and re-derives id_number.
	callToolJSON(t, srv, toolUpdateParty, map[string]any{
		"id": id,
		"documents": []map[string]any{
			{"type": model.PartyDocPassport, "number": "E11112222", "primary": true},
		},
	})
	replaced, err := env.reader.GetParty(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if len(replaced.Documents) != 1 || replaced.Documents[0].Type != model.PartyDocPassport ||
		replaced.IDNumber != "E11112222" {
		t.Fatalf("document replacement = %+v", replaced)
	}

	// An empty rep_party_id clears the representative link.
	callToolJSON(t, srv, toolUpdateParty, map[string]any{"id": id, "rep_party_id": ""})
	cleared, err := env.reader.GetParty(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if cleared.RepPartyID != "" {
		t.Fatalf("rep_party_id after clear = %q", cleared.RepPartyID)
	}
}

// TestAssetToolsRent pins the MCP rent passthrough (S1): tengshou_update_asset
// accepts rent_scheme and the three amounts, omitted fields keep their values,
// and the values round-trip through get.
func TestAssetToolsRent(t *testing.T) {
	env := newTestEnv(t, true)
	srv := serverFor(t, env)
	ctx := context.Background()

	asset := &model.Asset{Name: "租金方案房产", Enabled: true}
	if err := env.store.PutAsset(ctx, asset); err != nil {
		t.Fatal(err)
	}

	updated := callToolJSON(t, srv, toolUpdateAsset, map[string]any{
		"id": asset.ID, "rent_scheme": "daily_to_month", "daily_rent": 150.5,
	})
	item := updated["item"].(map[string]any)
	if item["rent_scheme"] != "daily_to_month" || item["daily_rent"] != 150.5 {
		t.Fatalf("rent update = %v", item)
	}

	// 省略租金字段的部分更新保持原值。
	renamed := callToolJSON(t, srv, toolUpdateAsset, map[string]any{
		"id": asset.ID, "name": "租金方案房产（改名）",
	})
	renamedItem := renamed["item"].(map[string]any)
	if renamedItem["name"] != "租金方案房产（改名）" ||
		renamedItem["rent_scheme"] != "daily_to_month" || renamedItem["daily_rent"] != 150.5 {
		t.Fatalf("partial update lost rent: %v", renamedItem)
	}

	// 非法方案被服务端 422 拒绝并经 MCP 透传。
	text, isError := callTool(t, srv, toolUpdateAsset, map[string]any{
		"id": asset.ID, "rent_scheme": "weekly",
	})
	if !isError || !strings.Contains(text, "租金方案") {
		t.Fatalf("invalid rent scheme: isError=%v text=%s", isError, text)
	}

	got := callToolJSON(t, srv, toolGetAsset, map[string]any{"id": asset.ID})
	if got["rent_scheme"] != "daily_to_month" || got["daily_rent"] != 150.5 {
		t.Fatalf("get rent = %v", got)
	}
}
