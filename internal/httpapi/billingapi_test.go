package httpapi_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/LuSrackhall/tengshou/internal/model"
	"github.com/LuSrackhall/tengshou/internal/service"
)

func createBillingContract(t *testing.T, f *fixture, title, start, end string, data map[string]any) string {
	t.Helper()
	if data == nil {
		data = map[string]any{}
	}
	payload := map[string]any{
		"year": 2026, "title": title, "party_b_id": f.partyBID,
		"amount": 3000, "status": "生效", "lease_start": start, "lease_end": end, "data": data,
	}
	resp, body := f.appRequest(t, http.MethodPost, "/app/api/v1/contracts", payload, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("create contract %q: %d %s", title, resp.StatusCode, body)
	}
	id, _ := decodeAppItem(t, body)["id"].(string)
	if id == "" {
		t.Fatalf("create contract missing id: %s", body)
	}
	return id
}

func doBilling(t *testing.T, f *fixture, method, path string, payload any) (int, map[string]any) {
	t.Helper()
	resp, body := f.appRequest(t, method, path, payload, nil)
	var out map[string]any
	if err := json.Unmarshal(body, &out); err != nil {
		t.Fatalf("%s %s decode: %v body=%s", method, path, err, body)
	}
	return resp.StatusCode, out
}

func errCodeOf(t *testing.T, body map[string]any) string {
	t.Helper()
	errObj, ok := body["error"].(map[string]any)
	if !ok {
		t.Fatalf("expected error envelope, got %+v", body)
	}
	code, _ := errObj["code"].(string)
	return code
}

func generateBillsHTTP(t *testing.T, f *fixture, contractID string, payload map[string]any) (int, map[string]any) {
	t.Helper()
	return doBilling(t, f, http.MethodPost, "/app/api/v1/contracts/"+contractID+"/bills", payload)
}

func TestAppBillingRulesAndContractBillingEndpoints(t *testing.T) {
	f := newFixture(t)

	// 初始全局默认：内置默认口径，rate_cents=0。
	code, got := doBilling(t, f, http.MethodGet, "/app/api/v1/settings/billing-rules", nil)
	if code != http.StatusOK || got["source"] != "builtin" {
		t.Fatalf("initial billing rules = %d %+v", code, got)
	}
	rules := got["rules"].(map[string]any)
	if rules["unit"] != "month" || rules["month_basis"] != "calendar" ||
		rules["boundary"] != "head_only" || rules["termination_prorate"] != true ||
		rules["rate_cents"] != float64(0) {
		t.Fatalf("default rules = %+v", rules)
	}

	// 保存全局默认并部分更新。
	code, got = doBilling(t, f, http.MethodPut, "/app/api/v1/settings/billing-rules", map[string]any{
		"rate_cents": 300000, "boundary": "head_tail",
	})
	if code != http.StatusOK || got["source"] != "global" {
		t.Fatalf("update global rules = %d %+v", code, got)
	}
	code, got = doBilling(t, f, http.MethodPut, "/app/api/v1/settings/billing-rules", map[string]any{
		"month_basis": "contract",
	})
	rules = got["rules"].(map[string]any)
	if code != http.StatusOK || rules["month_basis"] != "contract" ||
		rules["rate_cents"] != float64(300000) || rules["boundary"] != "head_tail" {
		t.Fatalf("partial update lost existing fields = %d %+v", code, rules)
	}

	// 全局规则参数校验：非法枚举、month_days 越界、0/负单价、未知字段、空对象、非 JSON。
	for _, bad := range []map[string]any{
		{"unit": "week"},
		{"month_basis": "lunar"},
		{"prorate_denominator": "15"},
		{"boundary": "both"},
		{"termination_prorate": "yes"},
		{"day_to_month": map[string]any{"month_days": 0}},
		{"day_to_month": map[string]any{"month_days": 32}},
		{"rate_cents": 0},
		{"rate_cents": -100},
		{"rate_cents": 10.5},
		{"unit_nam": "day"},
		{},
	} {
		if code, body := doBilling(t, f, http.MethodPut, "/app/api/v1/settings/billing-rules", bad); code != http.StatusBadRequest {
			t.Fatalf("expected 400 for %v, got %d %+v", bad, code, body)
		}
	}
	resp, body := f.appRequest(t, http.MethodPut, "/app/api/v1/settings/billing-rules", nil, map[string]string{"Content-Type": "application/json"})
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("empty body should be 400, got %d %s", resp.StatusCode, body)
	}

	// 写保护：缺少 X-Tengshou-App 头的写请求被拒绝。
	raw, _ := json.Marshal(map[string]any{"rate_cents": 10000})
	req, err := http.NewRequest(http.MethodPut, f.server.URL+"/app/api/v1/settings/billing-rules", strings.NewReader(string(raw)))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	unguarded, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	unguarded.Body.Close()
	if unguarded.StatusCode != http.StatusForbidden {
		t.Fatalf("unguarded write status = %d, want 403", unguarded.StatusCode)
	}

	// 合同级覆盖：默认继承全局，rate 预填来自合同 money 字段。
	if _, err := f.service.CreateField(t.Context(), service.FieldInput{
		Entity: model.FieldEntityContract, Key: "monthly_rent", Label: "月租金",
		Type: model.FieldTypeMoney,
	}); err != nil {
		t.Fatalf("create monthly_rent field: %v", err)
	}
	contractID := createBillingContract(t, f, "计费规则合同", "2026-01-15", "2026-12-31", map[string]any{"monthly_rent": 2500})
	code, got = doBilling(t, f, http.MethodGet, "/app/api/v1/contracts/"+contractID+"/billing", nil)
	if code != http.StatusOK || got["source"] != "global" ||
		got["prefill_found"] != true || got["prefill_cents"] != float64(250000) ||
		got["prefill_state"] != "contract_field" {
		t.Fatalf("contract billing inherited = %d %+v", code, got)
	}
	if got["rules"].(map[string]any)["rate_cents"] != float64(300000) {
		t.Fatalf("contract should inherit global rate_cents: %+v", got)
	}

	// 部分覆盖 unit=day：合并全局后持久化完整规则，全局已有 rate_cents 时继承全局单价。
	code, got = doBilling(t, f, http.MethodPut, "/app/api/v1/contracts/"+contractID+"/billing", map[string]any{
		"unit": "day",
	})
	if code != http.StatusOK || got["source"] != "contract" {
		t.Fatalf("contract override = %d %+v", code, got)
	}
	rules = got["rules"].(map[string]any)
	if rules["unit"] != "day" || rules["month_basis"] != "contract" ||
		rules["rate_cents"] != float64(300000) {
		t.Fatalf("merged contract rules = %+v", rules)
	}

	// 显式覆盖 rate_cents，保持与返回视图一致。
	code, got = doBilling(t, f, http.MethodPut, "/app/api/v1/contracts/"+contractID+"/billing", map[string]any{
		"rate_cents": 8800,
	})
	if code != http.StatusOK || got["rules"].(map[string]any)["rate_cents"] != float64(8800) {
		t.Fatalf("explicit contract rate_cents = %d %+v", code, got)
	}

	// 合同覆盖校验与不存在合同。
	if code, _ := doBilling(t, f, http.MethodPut, "/app/api/v1/contracts/"+contractID+"/billing", map[string]any{
		"day_to_month": map[string]any{"enabled": "bad"},
	}); code != http.StatusBadRequest {
		t.Fatalf("invalid day_to_month type should be 400, got %d", code)
	}
	if code, body := doBilling(t, f, http.MethodGet, "/app/api/v1/contracts/missing-contract/billing", nil); code != http.StatusNotFound || errCodeOf(t, body) != "not_found" {
		t.Fatalf("missing contract billing = %d %+v", code, body)
	}
}

func TestAppGenerateBillsValidationAndDuplicatePeriod(t *testing.T) {
	f := newFixture(t)

	// 无租期合同：422 invalid_lease_period。
	noDatesID := createBillingContract(t, f, "缺租期", "", "", nil)
	if code, body := generateBillsHTTP(t, f, noDatesID, map[string]any{
		"mode": "whole", "rate_cents": 10000,
	}); code != http.StatusUnprocessableEntity || errCodeOf(t, body) != "invalid_lease_period" {
		t.Fatalf("missing lease dates = %d %+v", code, body)
	}

	// 无单价且不可预填：中文提示手填。
	noRateID := createBillingContract(t, f, "无单价", "2026-01-01", "2026-03-31", map[string]any{})
	code, body := generateBillsHTTP(t, f, noRateID, map[string]any{"mode": "whole"})
	if code != http.StatusBadRequest || errCodeOf(t, body) != "invalid_billing_rules" {
		t.Fatalf("missing rate = %d %+v", code, body)
	}
	if !strings.Contains(body["error"].(map[string]any)["message"].(string), "手") {
		t.Fatalf("expected Chinese manual-entry hint, got %+v", body)
	}

	// rate_cents 预填：合同有 rent=2000 时无需手填即可生成首月。
	if _, err := f.service.CreateField(t.Context(), service.FieldInput{
		Entity: model.FieldEntityContract, Key: "rent", Label: "月租金",
		Type: model.FieldTypeMoney,
	}); err != nil {
		t.Fatalf("create rent field: %v", err)
	}
	contractID := createBillingContract(t, f, "账单生成合同", "2026-01-15", "2026-03-31", map[string]any{"rent": 2000})
	code, generated := generateBillsHTTP(t, f, contractID, map[string]any{
		"mode": "monthly", "start": "2026-01-15", "end": "2026-03-31", "rate_cents": 200000,
	})
	if code != http.StatusOK || generated["total"] != float64(3) {
		t.Fatalf("monthly generate = %d %+v", code, generated)
	}
	items := generated["items"].([]any)
	var firstBill map[string]any
	for _, raw := range items {
		m := raw.(map[string]any)
		if m["period_start"] == "2026-01-15" {
			firstBill = m
		}
	}
	if firstBill == nil {
		t.Fatalf("missing first period in %+v", items)
	}
	firstBillNo, _ := firstBill["bill_no"].(string)
	if !strings.HasPrefix(firstBillNo, "BZ-2026-") || firstBill["status"] != "generated" {
		t.Fatalf("unexpected bill_no/status = %+v", firstBill)
	}
	// 首月 1/15..1/31 共 17 天，按 31 天折算：round_half_up(200000*17/31) = 109677。
	if firstBill["amount_cents"] != float64(109677) {
		t.Fatalf("prorated first period amount_cents = %v, want 109677", firstBill["amount_cents"])
	}

	// 重复周期：与已有 generated 重叠 → 409 duplicate，且整批不新增。
	code, body = generateBillsHTTP(t, f, contractID, map[string]any{
		"mode": "monthly", "start": "2026-03-01", "end": "2026-03-31",
	})
	if code != http.StatusConflict || errCodeOf(t, body) != "duplicate" {
		t.Fatalf("duplicate period = %d %+v", code, body)
	}
	code, body = generateBillsHTTP(t, f, contractID, map[string]any{
		"mode": "whole", "start": "2026-01-01", "end": "2026-12-31",
	})
	if code != http.StatusUnprocessableEntity || errCodeOf(t, body) != "invalid_billing_period" {
		t.Fatalf("out of lease range = %d %+v", code, body)
	}

	for _, tc := range []struct {
		payload map[string]any
		status  int
		code    string
	}{
		{map[string]any{"mode": "quarterly"}, http.StatusBadRequest, "invalid_billing_mode"},
		{map[string]any{"mode": "whole", "start": "2026-03-01", "end": "2026-02-01"}, http.StatusUnprocessableEntity, "invalid_billing_period"},
		{map[string]any{"mode": "whole", "start": "bad-date"}, http.StatusUnprocessableEntity, "invalid_billing_period"},
		{map[string]any{"mode": "whole", "amount_cents": 1, "rate_cents": 10000}, http.StatusBadRequest, "amount_not_editable"},
		{map[string]any{"mode": "whole", "amount": 500, "rate_cents": 10000}, http.StatusBadRequest, "amount_not_editable"},
		{map[string]any{"mode": "whole", "bill_no": "BZ-2026-9999"}, http.StatusBadRequest, "amount_not_editable"},
		{map[string]any{"mode": "whole", "rules": "not-an-object"}, http.StatusBadRequest, "invalid_billing_rules"},
		{map[string]any{"mode": "whole", "rules": map[string]any{"month_days": 99}}, http.StatusBadRequest, "invalid_billing_rules"},
	} {
		code, body := generateBillsHTTP(t, f, contractID, tc.payload)
		if code != tc.status || errCodeOf(t, body) != tc.code {
			t.Fatalf("payload %v: got %d %s, want %d %s (%+v)", tc.payload, code, errCodeOf(t, body), tc.status, tc.code, body)
		}
	}

	// 列表查询参数与不存在资源。
	if code, _ := doBilling(t, f, http.MethodGet, "/app/api/v1/contracts/"+contractID+"/bills?include_voided=maybe", nil); code != http.StatusBadRequest {
		t.Fatalf("invalid include_voided should be 400, got %d", code)
	}
	if code, _ := doBilling(t, f, http.MethodGet, "/app/api/v1/contracts/missing/bills", nil); code != http.StatusNotFound {
		t.Fatalf("missing contract bills should be 404, got %d", code)
	}
	if code, _ := doBilling(t, f, http.MethodGet, "/app/api/v1/bills/missing-bill", nil); code != http.StatusNotFound {
		t.Fatalf("missing bill should be 404, got %d", code)
	}
	if code, _ := doBilling(t, f, http.MethodPost, "/app/api/v1/bills/missing-bill/void", map[string]any{}); code != http.StatusNotFound {
		t.Fatalf("void missing bill should be 404, got %d", code)
	}
}

func TestAppVoidAndRegenerateBill(t *testing.T) {
	f := newFixture(t)
	contractID := createBillingContract(t, f, "作废重生成", "2026-01-01", "2026-03-31", nil)

	// 预填缺失时手动 rate_cents 生成整段。
	code, gen := generateBillsHTTP(t, f, contractID, map[string]any{
		"mode": "whole", "rate_cents": 31000, "note": "首期账单",
	})
	if code != http.StatusOK || gen["total"] != float64(1) {
		t.Fatalf("whole generate = %d %+v", code, gen)
	}
	bill := gen["items"].([]any)[0].(map[string]any)
	billID := bill["id"].(string)
	billNo := bill["bill_no"].(string)
	amount := bill["amount_cents"]
	snapshot := bill["rule_snapshot"].(map[string]any)

	// 作废：状态 generated→voided，号码、金额与快照保留。
	code, voided := doBilling(t, f, http.MethodPost, "/app/api/v1/bills/"+billID+"/void", map[string]any{"note": "算错重开"})
	if code != http.StatusOK {
		t.Fatalf("void bill = %d %+v", code, voided)
	}
	voidItem := voided["item"].(map[string]any)
	if voidItem["status"] != "voided" || voidItem["bill_no"] != billNo || voidItem["amount_cents"] != amount {
		t.Fatalf("voided bill changed number/amount = %+v", voidItem)
	}

	// 重复作废 → 409 conflict。
	if code, body := doBilling(t, f, http.MethodPost, "/app/api/v1/bills/"+billID+"/void", nil); code != http.StatusConflict || errCodeOf(t, body) != "conflict" {
		t.Fatalf("double void = %d %+v", code, body)
	}

	// 作废后可重新生成同周期：新 id、新号码，原作废记录仍在。
	code, regen := generateBillsHTTP(t, f, contractID, map[string]any{
		"mode": "whole", "rate_cents": 31000,
	})
	if code != http.StatusOK {
		t.Fatalf("regenerate after void = %d %+v", code, regen)
	}
	newBill := regen["items"].([]any)[0].(map[string]any)
	if newBill["id"] == billID || newBill["bill_no"] == billNo || newBill["status"] != "generated" {
		t.Fatalf("regenerated bill must be a new record with a new number: old=%+v new=%+v", bill, newBill)
	}

	// 默认列表含作废共 2 条；include_voided=0 只返回未作废 1 条。
	code, listAll := doBilling(t, f, http.MethodGet, "/app/api/v1/contracts/"+contractID+"/bills", nil)
	if code != http.StatusOK || listAll["total"] != float64(2) {
		t.Fatalf("list all bills = %d %+v", code, listAll)
	}
	code, listActive := doBilling(t, f, http.MethodGet, "/app/api/v1/contracts/"+contractID+"/bills?include_voided=0", nil)
	if code != http.StatusOK || listActive["total"] != float64(1) {
		t.Fatalf("list active bills = %d %+v", code, listActive)
	}

	// 快照隔离：改全局与合同规则后 GET 旧账单明细/快照完全不变。
	_, _ = doBilling(t, f, http.MethodPut, "/app/api/v1/settings/billing-rules", map[string]any{
		"unit": "day", "rate_cents": 99900,
	})
	_, _ = doBilling(t, f, http.MethodPut, "/app/api/v1/contracts/"+contractID+"/billing", map[string]any{
		"unit": "night", "rate_cents": 12300,
	})
	code, detailResp := doBilling(t, f, http.MethodGet, "/app/api/v1/bills/"+billID, nil)
	if code != http.StatusOK {
		t.Fatalf("get bill detail = %d %+v", code, detailResp)
	}
	gotItem := detailResp["item"].(map[string]any)
	gotSnap := gotItem["rule_snapshot"].(map[string]any)
	gotRules := gotSnap["rules"].(map[string]any)
	origRules := snapshot["rules"].(map[string]any)
	if gotRules["unit"] != origRules["unit"] || gotRules["rate_cents"] != origRules["rate_cents"] ||
		gotItem["amount_cents"] != amount {
		t.Fatalf("snapshot changed after rule update: before=%+v after=%+v", origRules, gotRules)
	}
	if gotSnap["source"] != snapshot["source"] {
		t.Fatalf("snapshot source changed: %+v vs %+v", snapshot["source"], gotSnap["source"])
	}
}

func TestAppTerminatedContractBillingBounds(t *testing.T) {
	f := newFixture(t)
	// 不设单价直接退租：终止本身不生成账单，随后配置规则测试超界。
	contractID := createBillingContract(t, f, "提前退租超界", "2026-01-01", "2026-12-31", nil)
	resp, body := f.appRequest(t, http.MethodPost, "/app/api/v1/contracts/"+contractID+"/terminate", map[string]any{
		"terminated_on": "2026-01-20", "reason": "提前退租",
	}, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("terminate contract: %d %s", resp.StatusCode, body)
	}

	// 默认 head_only：最后计费日 2026-01-19；请求到 1/20 或 1/31 均 422 拒绝。
	_, _ = doBilling(t, f, http.MethodPut, "/app/api/v1/contracts/"+contractID+"/billing", map[string]any{
		"rate_cents": 31000, "boundary": "head_only",
	})
	for _, end := range []string{"2026-01-20", "2026-01-31"} {
		code, out := generateBillsHTTP(t, f, contractID, map[string]any{
			"mode": "whole", "start": "2026-01-01", "end": end,
		})
		if code != http.StatusUnprocessableEntity || errCodeOf(t, out) != "invalid_billing_period" {
			t.Fatalf("head_only end=%s should be 422: got %d %+v", end, code, out)
		}
	}
	// 到 1/19 允许，19 天按 31 天折算：31000*19/31 = 19000。
	code, okGen := generateBillsHTTP(t, f, contractID, map[string]any{
		"mode": "whole", "start": "2026-01-01", "end": "2026-01-19",
	})
	if code != http.StatusOK || okGen["items"].([]any)[0].(map[string]any)["amount_cents"] != float64(19000) {
		t.Fatalf("head_only valid end=1/19 failed: %d %+v", code, okGen)
	}

	// head_tail：最后计费日 2026-01-20；覆盖 1/20 的单日区间允许，到 1/21 拒绝。
	// 注意：UpdateContractBilling 语义是「部分字段合并到全局默认」（见 WI-03），故同时传 rate_cents。
	_, _ = doBilling(t, f, http.MethodPut, "/app/api/v1/contracts/"+contractID+"/billing", map[string]any{
		"boundary": "head_tail", "rate_cents": 31000,
	})
	if code, out := generateBillsHTTP(t, f, contractID, map[string]any{
		"mode": "whole", "start": "2026-01-20", "end": "2026-01-20",
	}); code != http.StatusOK {
		t.Fatalf("head_tail end=1/20 should be allowed: %d %+v", code, out)
	}
	if code, out := generateBillsHTTP(t, f, contractID, map[string]any{
		"mode": "whole", "start": "2026-01-20", "end": "2026-01-21",
	}); code != http.StatusUnprocessableEntity {
		t.Fatalf("head_tail end=1/21 should be 422: %d %+v", code, out)
	}

	// 退租自动末期账单集成：另一份配置了单价的合同退租时自动生成截止最后计费日的末期账单。
	autoID := createBillingContract(t, f, "退租自动末期账单", "2026-02-01", "2026-12-31", nil)
	_, _ = doBilling(t, f, http.MethodPut, "/app/api/v1/contracts/"+autoID+"/billing", map[string]any{
		"rate_cents": 28000, "boundary": "head_only", "termination_prorate": true,
	})
	resp, body = f.appRequest(t, http.MethodPost, "/app/api/v1/contracts/"+autoID+"/terminate", map[string]any{
		"terminated_on": "2026-03-10", "reason": "提前退租",
	}, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("terminate auto contract: %d %s", resp.StatusCode, body)
	}
	code, list := doBilling(t, f, http.MethodGet, "/app/api/v1/contracts/"+autoID+"/bills", nil)
	if code != http.StatusOK || list["total"] != float64(1) {
		t.Fatalf("termination final bill list = %d %+v", code, list)
	}
	last := list["items"].([]any)[0].(map[string]any)
	if last["period_end"] != "2026-03-09" || last["status"] != "generated" {
		t.Fatalf("termination final bill bounds = %+v", last)
	}
}

func TestAppBillingPrefillByMoneyFieldLabel(t *testing.T) {
	f := newFixture(t)
	if _, err := f.service.CreateField(t.Context(), service.FieldInput{
		Entity: model.FieldEntityContract, Key: "extra_month_fee", Label: "月度租金补充",
		Type: model.FieldTypeMoney,
	}); err != nil {
		t.Fatalf("create field: %v", err)
	}
	// 标签不含「月租金/日租金」子串时不触发标签预填，改键/标签匹配后触发。
	contractID := createBillingContract(t, f, "标签预填合同", "2026-01-01", "2026-01-31", map[string]any{"extra_month_fee": 1500})
	code, view := doBilling(t, f, http.MethodGet, "/app/api/v1/contracts/"+contractID+"/billing", nil)
	if code != http.StatusOK || view["prefill_found"] != false {
		t.Fatalf("non-matching label should not prefill: %d %+v", code, view)
	}
	if _, ok := view["prefill_state"]; ok {
		t.Fatalf("no-source response must omit prefill_state: %+v", view)
	}

	// 把标签改为含「月租金」后预填命中，生成时自动取预填单价。
	fields, err := f.reader.ListFieldDefinitions(t.Context(), model.FieldEntityContract, true)
	if err != nil {
		t.Fatal(err)
	}
	for _, fd := range fields {
		if fd.Key == "extra_month_fee" {
			fd.Label = "补充月租金"
			if _, err := f.service.UpdateField(t.Context(), fd.ID, service.FieldInput{
				Entity: fd.Entity, Key: fd.Key, Label: fd.Label, Type: fd.Type,
			}); err != nil {
				t.Fatalf("update field label: %v", err)
			}
		}
	}
	code, view = doBilling(t, f, http.MethodGet, "/app/api/v1/contracts/"+contractID+"/billing", nil)
	if code != http.StatusOK || view["prefill_found"] != true || view["prefill_cents"] != float64(150000) {
		t.Fatalf("label prefill = %d %+v", code, view)
	}
	code, gen := generateBillsHTTP(t, f, contractID, map[string]any{"mode": "whole"})
	if code != http.StatusOK || gen["items"].([]any)[0].(map[string]any)["amount_cents"] != float64(150000) {
		t.Fatalf("generate with prefilled rate = %d %+v", code, gen)
	}

	// 全局 rate_cents 仍为 0（builtin）时，合同覆盖未传 rate_cents 会回退到预填单价。
	otherID := createBillingContract(t, f, "预填回退合同", "2026-01-01", "2026-01-31", map[string]any{"extra_month_fee": 1500})
	code, view = doBilling(t, f, http.MethodPut, "/app/api/v1/contracts/"+otherID+"/billing", map[string]any{
		"unit": "month",
	})
	if code != http.StatusOK || view["rules"].(map[string]any)["rate_cents"] != float64(150000) {
		t.Fatalf("prefill fallback on contract update = %d %+v", code, view)
	}
}

func createRentAssetWithAnnualAPI(t *testing.T, f *fixture, name string, rent map[string]any) string {
	t.Helper()
	payload := map[string]any{
		"name": name, "data": map[string]any{"address": "幸福路 1 号", "room_no": "501"},
	}
	for key, value := range rent {
		payload[key] = value
	}
	resp, body := f.appRequest(t, http.MethodPost, "/app/api/v1/assets", payload, nil)
	if resp.StatusCode != http.StatusOK {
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

func createAssetsContractAPI(t *testing.T, f *fixture, title string, assetIDs []string) string {
	t.Helper()
	assets := make([]map[string]any, 0, len(assetIDs))
	for _, id := range assetIDs {
		assets = append(assets, map[string]any{"asset_id": id})
	}
	resp, body := f.appRequest(t, http.MethodPost, "/app/api/v1/contracts", map[string]any{
		"year": 2026, "title": title, "party_b_id": f.partyBID,
		"lease_start": "2026-01-01", "lease_end": "2026-12-31", "status": "draft",
		"assets": assets,
	}, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("create assets contract %s: %d %s", title, resp.StatusCode, body)
	}
	id, _ := decodeAppItem(t, body)["id"].(string)
	if id == "" {
		t.Fatalf("create assets contract missing id: %s", body)
	}
	return id
}

func TestAppBillingPrefillFromAssetSnapshots(t *testing.T) {
	f := newFixture(t)

	// 多资产 natural_month 1000 + 1200 → assets_monthly，直接生成整段 1 张 ¥26,400.00。
	a1 := createRentAssetWithAnnualAPI(t, f, "预填接口房产甲", map[string]any{
		"rent_scheme": model.RentSchemeNaturalMonth, "monthly_rent": 1000,
	})
	a2 := createRentAssetWithAnnualAPI(t, f, "预填接口房产乙", map[string]any{
		"rent_scheme": model.RentSchemeNaturalMonth, "monthly_rent": 1200,
	})
	multiID := createAssetsContractAPI(t, f, "接口多资产预填合同", []string{a1, a2})
	code, view := doBilling(t, f, http.MethodGet, "/app/api/v1/contracts/"+multiID+"/billing", nil)
	if code != http.StatusOK || view["prefill_found"] != true ||
		view["prefill_cents"] != float64(220000) || view["prefill_state"] != "assets_monthly" {
		t.Fatalf("multi-asset prefill view = %d %+v", code, view)
	}
	code, gen := generateBillsHTTP(t, f, multiID, map[string]any{"mode": "whole"})
	if code != http.StatusOK || gen["total"] != float64(1) {
		t.Fatalf("multi-asset whole generate = %d %+v", code, gen)
	}
	if got := gen["items"].([]any)[0].(map[string]any)["amount_cents"]; got != float64(2640000) {
		t.Fatalf("multi-asset whole amount_cents = %v, want 2640000", got)
	}
	resp, detailBody := f.get(t, "/app/api/v1/contracts/"+multiID, false)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("contract detail: %d %s", resp.StatusCode, detailBody)
	}
	var detail struct {
		Contract model.Contract `json:"contract"`
	}
	if err := json.Unmarshal(detailBody, &detail); err != nil {
		t.Fatal(err)
	}
	if detail.Contract.Amount != 26400 {
		t.Fatalf("contract amount after bills = %v, want 26400", detail.Contract.Amount)
	}

	// annual_average（annual_rent 36000、daily_rent 100）→ assets_estimated，不传 rate 生成 200。
	annualAsset := createRentAssetWithAnnualAPI(t, f, "预填接口年租房产", map[string]any{
		"rent_scheme": model.RentSchemeAnnualAverage, "annual_rent": 36000, "daily_rent": 100,
	})
	annualID := createAssetsContractAPI(t, f, "接口年租预填合同", []string{annualAsset})
	code, view = doBilling(t, f, http.MethodGet, "/app/api/v1/contracts/"+annualID+"/billing", nil)
	if code != http.StatusOK || view["prefill_found"] != true ||
		view["prefill_cents"] != float64(300000) || view["prefill_state"] != "assets_estimated" {
		t.Fatalf("annual_average prefill view = %d %+v", code, view)
	}
	if code, gen = generateBillsHTTP(t, f, annualID, map[string]any{"mode": "whole"}); code != http.StatusOK {
		t.Fatalf("annual_average generate without rate = %d %+v", code, gen)
	}

	// daily_to_month（daily_rent 100）→ assets_unconvertible；不传 rate 生成 400。
	dailyAsset := createRentAssetWithAnnualAPI(t, f, "预填接口日租房产", map[string]any{
		"rent_scheme": model.RentSchemeDailyToMonth, "daily_rent": 100,
	})
	dailyID := createAssetsContractAPI(t, f, "接口日租预填合同", []string{dailyAsset})
	code, view = doBilling(t, f, http.MethodGet, "/app/api/v1/contracts/"+dailyID+"/billing", nil)
	if code != http.StatusOK || view["prefill_found"] != false || view["prefill_state"] != "assets_unconvertible" {
		t.Fatalf("daily_to_month prefill view = %d %+v", code, view)
	}
	if cents, ok := view["prefill_cents"]; ok && cents != float64(0) {
		t.Fatalf("daily_to_month prefill_cents = %v, want absent or 0", cents)
	}
	code, body := generateBillsHTTP(t, f, dailyID, map[string]any{"mode": "whole"})
	if code != http.StatusBadRequest || errCodeOf(t, body) != "invalid_billing_rules" {
		t.Fatalf("daily_to_month generate = %d %+v", code, body)
	}
	if msg, _ := body["error"].(map[string]any)["message"].(string); !strings.Contains(msg, "未获取到有效单价") {
		t.Fatalf("daily_to_month error message = %q", msg)
	}
}
