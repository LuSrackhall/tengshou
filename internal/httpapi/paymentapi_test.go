package httpapi_test

// S4 收款与收据 HTTP 测试（implementation-plan S4.3）：路由、校验、收据号
// 连续、合同详情收款摘要、作废/退款、结算预览接口与删除保护。

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func createPaymentContract(t *testing.T, f *fixture, title string, amount float64) string {
	t.Helper()
	resp, body := f.appRequest(t, http.MethodPost, "/app/api/v1/contracts", map[string]any{
		"year": 2026, "title": title, "party_b_id": f.partyBID,
		"amount": amount, "status": "active", "data": map[string]any{},
	}, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("create contract: %d %s", resp.StatusCode, body)
	}
	item := decodeAppItem(t, body)
	id, _ := item["id"].(string)
	return id
}

func recordPayment(t *testing.T, f *fixture, payload map[string]any) (int, map[string]any) {
	t.Helper()
	resp, body := f.appRequest(t, http.MethodPost, "/app/api/v1/payments", payload, nil)
	if resp.StatusCode != http.StatusOK {
		return resp.StatusCode, map[string]any{"raw": string(body)}
	}
	return resp.StatusCode, decodeAppItem(t, body)
}

func TestAppPaymentsFlow(t *testing.T) {
	f := newFixture(t)
	contractID := createPaymentContract(t, f, "收款接口合同", 1200)

	// 空列表：amount_total 字段仍出现且为 0（不是 omitempty）。
	emptyResp, emptyBody := f.get(t, "/app/api/v1/payments?contract_id="+contractID, false)
	if emptyResp.StatusCode != http.StatusOK {
		t.Fatalf("empty payments list: %d %s", emptyResp.StatusCode, emptyBody)
	}
	var emptyList struct {
		Items       []map[string]any `json:"items"`
		Total       int              `json:"total"`
		AmountTotal *float64         `json:"amount_total"`
	}
	if err := json.Unmarshal(emptyBody, &emptyList); err != nil || emptyList.Total != 0 ||
		len(emptyList.Items) != 0 || emptyList.AmountTotal == nil || *emptyList.AmountTotal != 0 {
		t.Fatalf("empty payments list = %s err=%v", emptyBody, err)
	}

	// 记录两笔租金收款：收据号连续。
	status, first := recordPayment(t, f, map[string]any{
		"contract_id": contractID, "direction": "in", "category": "rent",
		"paid_on": "2026-01-05", "amount": 500, "method": "现金",
	})
	if status != http.StatusOK {
		t.Fatalf("first payment = %d %+v", status, first)
	}
	if first["receipt_no"] != "SJ-01-000001" || first["contract_id"] != contractID {
		t.Fatalf("first payment item = %+v", first)
	}
	status, second := recordPayment(t, f, map[string]any{
		"contract_id": contractID, "paid_on": "2026-01-06", "amount": 300,
	})
	if status != http.StatusOK || second["receipt_no"] != "SJ-01-000002" {
		t.Fatalf("second payment = %d %+v", status, second)
	}
	if second["direction"] != "in" || second["category"] != "rent" {
		t.Fatalf("defaults not applied: %+v", second)
	}

	// 字段校验：金额必须大于 0，日期必填。
	resp, body := f.appRequest(t, http.MethodPost, "/app/api/v1/payments", map[string]any{
		"contract_id": contractID, "paid_on": "2026-01-07", "amount": 0,
	}, nil)
	if resp.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(string(body), `"field":"amount"`) {
		t.Fatalf("zero amount: %d %s", resp.StatusCode, body)
	}
	resp, body = f.appRequest(t, http.MethodPost, "/app/api/v1/payments", map[string]any{
		"contract_id": contractID, "amount": 10,
	}, nil)
	if resp.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(string(body), `"field":"paid_on"`) {
		t.Fatalf("missing date: %d %s", resp.StatusCode, body)
	}

	// 列表与单条查询，带合同号与交款人。
	resp, body = f.get(t, "/app/api/v1/payments?contract_id="+contractID, false)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("list payments: %d %s", resp.StatusCode, body)
	}
	var list struct {
		Items       []map[string]any `json:"items"`
		Total       int              `json:"total"`
		AmountTotal *float64         `json:"amount_total"`
	}
	if err := json.Unmarshal(body, &list); err != nil || list.Total != 2 || len(list.Items) != 2 ||
		list.AmountTotal == nil || *list.AmountTotal != 800 {
		t.Fatalf("list payments = %s err=%v", body, err)
	}
	// 关键词查询：收据号命中一笔。
	resp, body = f.get(t, "/app/api/v1/payments?q=SJ-01-000002", false)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"total":1`) {
		t.Fatalf("query payments: %d %s", resp.StatusCode, body)
	}
	firstID, _ := first["id"].(string)
	resp, body = f.get(t, "/app/api/v1/payments/"+firstID, false)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("get payment: %d %s", resp.StatusCode, body)
	}
	item := decodeAppItem(t, body)
	if item["contract_no"] == "" || item["party_b_name"] != "张三" {
		t.Fatalf("payment view names = %+v", item)
	}
	resp, body = f.get(t, "/app/api/v1/payments/pay_missing", false)
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("missing payment: %d %s", resp.StatusCode, body)
	}

	// 合同详情：收款摘要与收款列表（PAY-6）。
	resp, body = f.get(t, "/app/api/v1/contracts/"+contractID, false)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("contract detail: %d %s", resp.StatusCode, body)
	}
	var detail struct {
		PaymentSummary map[string]any   `json:"payment_summary"`
		Payments       []map[string]any `json:"payments"`
	}
	if err := json.Unmarshal(body, &detail); err != nil {
		t.Fatalf("decode detail: %v %s", err, body)
	}
	if detail.PaymentSummary["state"] != "partial" ||
		detail.PaymentSummary["receivable"] != 1200.0 ||
		detail.PaymentSummary["due_receivable"] != 1200.0 ||
		detail.PaymentSummary["rent_received"] != 800.0 ||
		detail.PaymentSummary["outstanding"] != 400.0 ||
		detail.PaymentSummary["prepaid"] != 0.0 ||
		detail.PaymentSummary["deposit_received"] != 0.0 {
		t.Fatalf("payment summary = %+v", detail.PaymentSummary)
	}
	if len(detail.Payments) != 2 || detail.Payments[0]["receipt_no"] != "SJ-01-000002" {
		t.Fatalf("detail payments = %+v", detail.Payments)
	}

	// 结算预览接口：应收 1200、已收 800、应补缴 400。
	resp, body = f.get(t, "/app/api/v1/contracts/"+contractID+"/settlement?terminated_on=2026-06-30", false)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("settlement: %d %s", resp.StatusCode, body)
	}
	var preview map[string]any
	if err := json.Unmarshal(body, &preview); err != nil {
		t.Fatal(err)
	}
	if preview["receivable"] != 1200.0 || preview["received"] != 800.0 ||
		preview["outstanding"] != 400.0 || preview["settled"] != false {
		t.Fatalf("settlement preview = %+v", preview)
	}
	resp, body = f.get(t, "/app/api/v1/contracts/"+contractID+"/settlement", false)
	if resp.StatusCode != http.StatusBadRequest || !strings.Contains(string(body), "invalid_termination") {
		t.Fatalf("settlement without date: %d %s", resp.StatusCode, body)
	}
}

func TestAppPaymentRefundVoidAndDeleteGuard(t *testing.T) {
	f := newFixture(t)
	contractID := createPaymentContract(t, f, "退款接口合同", 1000)
	status, original := recordPayment(t, f, map[string]any{
		"contract_id": contractID, "paid_on": "2026-01-05", "amount": 400,
	})
	if status != http.StatusOK {
		t.Fatalf("original payment = %d %+v", status, original)
	}
	originalID, _ := original["id"].(string)

	// 退款超过可退余额被拒（PAY-4）。
	resp, body := f.appRequest(t, http.MethodPost, "/app/api/v1/payments", map[string]any{
		"contract_id": contractID, "direction": "out", "category": "rent",
		"paid_on": "2026-01-08", "amount": 400.01, "related_payment_id": originalID,
	}, nil)
	if resp.StatusCode != http.StatusUnprocessableEntity ||
		!strings.Contains(string(body), "invalid_refund") {
		t.Fatalf("over-limit refund: %d %s", resp.StatusCode, body)
	}
	// 合法退款使用新的连续号码，并关联原收据。
	status, refund := recordPayment(t, f, map[string]any{
		"contract_id": contractID, "direction": "out", "category": "rent",
		"paid_on": "2026-01-09", "amount": 400, "related_payment_id": originalID,
	})
	if status != http.StatusOK || refund["receipt_no"] != "SJ-01-000002" ||
		refund["related_payment_id"] != originalID {
		t.Fatalf("refund = %d %+v", status, refund)
	}

	// 有未作废退款时原收据不能作废；作废退款后可以。
	resp, body = f.appRequest(t, http.MethodPost, "/app/api/v1/payments/"+originalID+"/void",
		map[string]any{"note": "先作废原收据"}, nil)
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("void original with refund: %d %s", resp.StatusCode, body)
	}
	refundID, _ := refund["id"].(string)
	resp, body = f.appRequest(t, http.MethodPost, "/app/api/v1/payments/"+refundID+"/void",
		map[string]any{"note": "退款作废"}, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("void refund: %d %s", resp.StatusCode, body)
	}
	resp, body = f.appRequest(t, http.MethodPost, "/app/api/v1/payments/"+originalID+"/void",
		map[string]any{"note": "原收据作废"}, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("void original: %d %s", resp.StatusCode, body)
	}
	voided := decodeAppItem(t, body)
	if voided["voided"] != true || voided["voided_label"] != "作废" || voided["void_note"] != "原收据作废" {
		t.Fatalf("voided item = %+v", voided)
	}
	// 重复作废是冲突。
	resp, body = f.appRequest(t, http.MethodPost, "/app/api/v1/payments/"+originalID+"/void",
		map[string]any{}, nil)
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("repeat void: %d %s", resp.StatusCode, body)
	}
	// 默认列表隐藏作废收据，include_voided=1 全部返回。
	resp, body = f.get(t, "/app/api/v1/payments?contract_id="+contractID, false)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"total":0`) {
		t.Fatalf("active list: %d %s", resp.StatusCode, body)
	}
	resp, body = f.get(t, "/app/api/v1/payments?contract_id="+contractID+"&include_voided=1", false)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"total":2`) {
		t.Fatalf("voided list: %d %s", resp.StatusCode, body)
	}

	// PAY-9：有收款（即使已作废）的合同不能删除；无收款的合同可以。
	resp, body = f.appRequest(t, http.MethodDelete, "/app/api/v1/contracts/"+contractID, nil, nil)
	if resp.StatusCode != http.StatusConflict || !strings.Contains(string(body), "in_use") {
		t.Fatalf("delete contract with payments: %d %s", resp.StatusCode, body)
	}
	plainID := createPaymentContract(t, f, "无收款接口合同", 100)
	resp, body = f.appRequest(t, http.MethodDelete, "/app/api/v1/contracts/"+plainID, nil, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"deleted":true`) {
		t.Fatalf("delete plain contract: %d %s", resp.StatusCode, body)
	}
}
