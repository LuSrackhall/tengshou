package mcp

// S4.5：收款 / 收据 MCP 工具 —— 记收款生成连续收据号、作废保留号码、
// 退款关联与上限、列表筛选与终止结算预览。测试走真实 HTTP 服务与
// service 校验（与 mcp_test 的 testEnv 同一套夹具）。

import (
	"context"
	"strings"
	"testing"

	"github.com/LuSrackhall/tengshou/internal/model"
)

func TestPaymentsTools(t *testing.T) {
	env := newTestEnv(t, true)
	srv := serverFor(t, env)
	ctx := context.Background()

	// 夹具合同默认无金额、无租期；补上金额与租期以便结算预览可断言。
	contract, err := env.reader.GetContract(ctx, env.contractID)
	if err != nil {
		t.Fatal(err)
	}
	contract.Amount = 1200
	contract.LeaseStart = "2026-01-01"
	contract.LeaseEnd = "2026-12-31"
	if err := env.store.PutContract(ctx, &contract); err != nil {
		t.Fatal(err)
	}

	record := func(args map[string]any) map[string]any {
		t.Helper()
		payload := callToolJSON(t, srv, toolRecordPayment, args)
		item, _ := payload["item"].(map[string]any)
		if item == nil {
			t.Fatalf("record payment returned no item: %v", payload)
		}
		return item
	}

	first := record(map[string]any{
		"contract_id": env.contractID, "category": "rent",
		"paid_on": "2026-03-05", "amount": 800.0, "method": "微信",
	})
	if first["receipt_no"] != "SJ-01-000001" {
		t.Fatalf("first receipt_no = %v", first["receipt_no"])
	}
	firstID, _ := first["id"].(string)
	assertMCPActor(t, env.reader, model.ChangeEntityPayment, firstID)

	second := record(map[string]any{
		"contract_id": env.contractID, "category": "rent",
		"paid_on": "2026-03-06", "amount": 500.0,
	})
	if second["receipt_no"] != "SJ-01-000002" {
		t.Fatalf("second receipt_no = %v (收据号必须连续不跳号)", second["receipt_no"])
	}
	secondID, _ := second["id"].(string)

	// 作废必须确认；确认后号码保留、显示作废。
	text, isError := callTool(t, srv, toolVoidPayment, map[string]any{"id": firstID})
	if !isError || !strings.Contains(text, "confirm=true") {
		t.Fatalf("void without confirm: isError=%v text=%s", isError, text)
	}
	voided := callToolJSON(t, srv, toolVoidPayment, map[string]any{
		"id": firstID, "confirm": true, "note": "记错金额",
	})
	voidedItem, _ := voided["item"].(map[string]any)
	if voidedItem["voided"] != true || voidedItem["voided_label"] != "作废" ||
		voidedItem["receipt_no"] != "SJ-01-000001" {
		t.Fatalf("voided receipt = %v", voidedItem)
	}

	// 退款关联原收据、使用新连续号码；超出可退余额被拒绝。
	refund := record(map[string]any{
		"contract_id": env.contractID, "direction": "out", "category": "rent",
		"paid_on": "2026-04-02", "amount": 200.0, "related_payment_id": secondID,
	})
	if refund["receipt_no"] != "SJ-01-000003" {
		t.Fatalf("refund receipt_no = %v", refund["receipt_no"])
	}
	text, isError = callTool(t, srv, toolRecordPayment, map[string]any{
		"contract_id": env.contractID, "direction": "out", "category": "rent",
		"paid_on": "2026-04-03", "amount": 400.0, "related_payment_id": secondID,
	})
	if !isError || !strings.Contains(text, "可退余额") {
		t.Fatalf("over-refund: isError=%v text=%s", isError, text)
	}

	// 退款未作废前不能作废原收据。
	text, isError = callTool(t, srv, toolVoidPayment, map[string]any{
		"id": secondID, "confirm": true,
	})
	if !isError || !strings.Contains(text, "先作废退款") {
		t.Fatalf("void original with active refund: isError=%v text=%s", isError, text)
	}

	// 列表：默认不含作废；include_voided 全量；关键词可查收据号。
	list := callToolJSON(t, srv, toolListPayments, map[string]any{"contract_id": env.contractID})
	if list["total"] != float64(2) {
		t.Fatalf("list total = %v, want 2（不含作废）", list["total"])
	}
	listAll := callToolJSON(t, srv, toolListPayments, map[string]any{
		"contract_id": env.contractID, "include_voided": true,
	})
	if listAll["total"] != float64(3) {
		t.Fatalf("list total with voided = %v, want 3", listAll["total"])
	}
	search := callToolJSON(t, srv, toolListPayments, map[string]any{"q": "SJ-01-000002"})
	if search["total"] != float64(1) {
		t.Fatalf("receipt search total = %v, want 1", search["total"])
	}

	// 结算预览：手工合同应收=合同金额；净收=500-200；应补缴=900。
	settlement := callToolJSON(t, srv, toolGetContractSettlement, map[string]any{
		"contract_id": env.contractID, "terminated_on": "2026-12-31",
	})
	if settlement["receivable"] != 1200.0 || settlement["received"] != 300.0 ||
		settlement["outstanding"] != 900.0 || settlement["settled"] != false {
		t.Fatalf("settlement = %v", settlement)
	}

	// 补收 900 后结清。
	record(map[string]any{
		"contract_id": env.contractID, "category": "rent",
		"paid_on": "2026-04-10", "amount": 900.0,
	})
	settled := callToolJSON(t, srv, toolGetContractSettlement, map[string]any{
		"contract_id": env.contractID, "terminated_on": "2026-12-31",
	})
	if settled["settled"] != true || settled["outstanding"] != 0.0 {
		t.Fatalf("settled preview = %v", settled)
	}

	// 非法参数：未知字段、缺少必填、非法枚举都应在到达服务前失败。
	if text, isError := callTool(t, srv, toolRecordPayment, map[string]any{
		"contract_id": env.contractID, "paid_on": "2026-05-01", "amount": 10.0, "receipt_no": "SJ-99-000001",
	}); !isError || !strings.Contains(text, "参数错误") {
		t.Fatalf("client-supplied receipt_no: isError=%v text=%s", isError, text)
	}
	if text, isError := callTool(t, srv, toolListPayments, map[string]any{"category": "tax"}); !isError ||
		!strings.Contains(text, "category") {
		t.Fatalf("bad category: isError=%v text=%s", isError, text)
	}
	if text, isError := callTool(t, srv, toolGetContractSettlement, map[string]any{
		"contract_id": env.contractID,
	}); !isError || !strings.Contains(text, "terminated_on") {
		t.Fatalf("missing terminated_on: isError=%v text=%s", isError, text)
	}
}
