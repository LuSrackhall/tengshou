package mcp

// WI-06：计费规则与账单 MCP 工具 —— 规则读取/更新、合同级覆盖继承、
// 账单生成（整段 / 按月）、明细与规则快照、作废重生成。测试走与
// mcp_test 同一套真实 HTTP 服务夹具与 service 校验。

import (
	"context"
	"strings"
	"testing"

	"github.com/LuSrackhall/tengshou/internal/model"
)

func TestBillingTools(t *testing.T) {
	env := newTestEnv(t, true)
	srv := serverFor(t, env)
	ctx := context.Background()

	contract, err := env.reader.GetContract(ctx, env.contractID)
	if err != nil {
		t.Fatal(err)
	}
	contract.LeaseStart = "2026-01-01"
	contract.LeaseEnd = "2026-12-31"
	if err := env.store.PutContract(ctx, &contract); err != nil {
		t.Fatal(err)
	}

	// 未配置全局默认时 source=builtin，默认规则符合内置口径。
	initial := callToolJSON(t, srv, toolGetBillingRules, map[string]any{})
	if initial["source"] != "builtin" {
		t.Fatalf("initial billing source = %v", initial["source"])
	}
	initialRules, _ := initial["rules"].(map[string]any)
	if initialRules["unit"] != "month" || initialRules["month_basis"] != "calendar" ||
		initialRules["prorate_denominator"] != "actual" || initialRules["boundary"] != "head_only" ||
		initialRules["termination_prorate"] != true || initialRules["rate_cents"] != float64(0) {
		t.Fatalf("initial billing rules = %v", initialRules)
	}

	// 更新全局规则：部分字段合并。
	updated := callToolJSON(t, srv, toolUpdateBillingRules, map[string]any{
		"unit": "month", "month_basis": "calendar", "prorate_denominator": "actual",
		"boundary": "head_only", "termination_prorate": true, "rate_cents": 300000,
	})
	if updated["source"] != "global" {
		t.Fatalf("updated billing source = %v", updated["source"])
	}
	updatedRules, _ := updated["rules"].(map[string]any)
	if updatedRules["rate_cents"] != float64(300000) {
		t.Fatalf("updated rate_cents = %v", updatedRules["rate_cents"])
	}

	// 合同生效规则先继承全局；合同级覆盖只改一个字段，其余继承全局。
	view := callToolJSON(t, srv, toolGetContractBilling, map[string]any{"contract_id": env.contractID})
	if view["source"] != "global" || view["prefill_found"] != true || view["prefill_cents"] != float64(120000) {
		t.Fatalf("contract billing view = %v", view)
	}
	override := callToolJSON(t, srv, toolUpdateContractBilling, map[string]any{
		"contract_id": env.contractID, "month_basis": "contract",
	})
	if override["source"] != "contract" {
		t.Fatalf("contract override source = %v", override["source"])
	}
	overrideRules, _ := override["rules"].(map[string]any)
	if overrideRules["month_basis"] != "contract" || overrideRules["unit"] != "month" ||
		overrideRules["rate_cents"] != float64(300000) {
		t.Fatalf("contract override rules = %v", overrideRules)
	}

	// 账单列表初始为空；整段生成 1 张。
	empty := callToolJSON(t, srv, toolListBills, map[string]any{"contract_id": env.contractID})
	if empty["total"] != float64(0) {
		t.Fatalf("empty bills total = %v", empty["total"])
	}
	generated := callToolJSON(t, srv, toolGenerateBills, map[string]any{
		"contract_id": env.contractID, "mode": "whole",
	})
	if generated["total"] != float64(1) {
		t.Fatalf("whole generated total = %v", generated["total"])
	}
	items, _ := generated["items"].([]any)
	bill, _ := items[0].(map[string]any)
	billID, _ := bill["id"].(string)
	if bill["amount_cents"] != float64(3600000) || bill["status"] != "generated" ||
		bill["period_start"] != "2026-01-01" || bill["period_end"] != "2026-12-31" {
		t.Fatalf("whole bill = %v", bill)
	}
	detail, _ := bill["detail"].([]any)
	if len(detail) < 2 {
		t.Fatalf("bill detail lines = %v", detail)
	}
	firstLine, _ := detail[0].(map[string]any)
	if firstLine["kind"] != "rule" || !strings.Contains(firstLine["label"].(string), "月租") {
		t.Fatalf("rule detail line = %v", firstLine)
	}

	got := callToolJSON(t, srv, toolGetBill, map[string]any{"id": billID})
	item, _ := got["item"].(map[string]any)
	if item["id"] != billID || item["amount_cents"] != float64(3600000) {
		t.Fatalf("get bill = %v", got)
	}

	// 作废必须确认；确认后状态 voided，默认列表仍包含，include_voided=false 不含。
	text, isError := callTool(t, srv, toolVoidBill, map[string]any{"id": billID})
	if !isError || !strings.Contains(text, "confirm=true") {
		t.Fatalf("void without confirm: isError=%v text=%s", isError, text)
	}
	voided := callToolJSON(t, srv, toolVoidBill, map[string]any{"id": billID, "confirm": true, "note": "重算"})
	voidedItem, _ := voided["item"].(map[string]any)
	if voidedItem["status"] != "voided" {
		t.Fatalf("voided bill = %v", voidedItem)
	}
	all := callToolJSON(t, srv, toolListBills, map[string]any{"contract_id": env.contractID})
	active := callToolJSON(t, srv, toolListBills, map[string]any{"contract_id": env.contractID, "include_voided": false})
	if all["total"] != float64(1) || active["total"] != float64(0) {
		t.Fatalf("list after void: all=%v active=%v", all["total"], active["total"])
	}

	// 作废后同周期可重新生成，新记录新号码。
	regen := callToolJSON(t, srv, toolGenerateBills, map[string]any{"contract_id": env.contractID, "mode": "whole"})
	regenItems, _ := regen["items"].([]any)
	regenBill, _ := regenItems[0].(map[string]any)
	if regen["total"] != float64(1) || regenBill["id"] == billID || regenBill["bill_no"] == bill["bill_no"] {
		t.Fatalf("regenerated bill = %v", regenBill)
	}

	// 按月批量：新合同 2026-01-01..2026-03-03，1000 分/月 → 3 期。
	monthlyContract := &model.Contract{
		Year: 2026, Title: "MCP 按月合同", ContractNo: "HT-2026-0002",
		PartyAID: env.partyAID, PartyBID: env.partyBID, TemplateID: env.templateID,
		Status: model.ContractActive, Data: map[string]any{},
		LeaseStart: "2026-01-01", LeaseEnd: "2026-03-03",
	}
	if err := env.store.PutContract(ctx, monthlyContract); err != nil {
		t.Fatal(err)
	}
	monthly := callToolJSON(t, srv, toolGenerateBills, map[string]any{
		"contract_id": monthlyContract.ID, "mode": "monthly", "rate_cents": 1000,
	})
	if monthly["total"] != float64(3) {
		t.Fatalf("monthly total = %v", monthly["total"])
	}
	monthlyItems, _ := monthly["items"].([]any)
	sum := float64(0)
	for _, raw := range monthlyItems {
		itemMap, _ := raw.(map[string]any)
		sum += itemMap["amount_cents"].(float64)
	}
	if sum != float64(2097) {
		t.Fatalf("monthly sum = %v, want 2097 (1000+1000+97 分)", sum)
	}

	// 非法参数：未知字段、缺少必填、客户端指定金额都应在到达服务前失败。
	if text, isError := callTool(t, srv, toolGetContractBilling, map[string]any{}); !isError ||
		!strings.Contains(text, "contract_id") {
		t.Fatalf("missing contract_id: isError=%v text=%s", isError, text)
	}
	if text, isError := callTool(t, srv, toolGenerateBills, map[string]any{
		"contract_id": env.contractID, "amount_cents": 1,
	}); !isError || !strings.Contains(text, "参数错误") {
		t.Fatalf("client amount field: isError=%v text=%s", isError, text)
	}
	if text, isError := callTool(t, srv, toolUpdateBillingRules, map[string]any{"bogus": 1}); !isError ||
		!strings.Contains(text, "参数错误") {
		t.Fatalf("unknown field: isError=%v text=%s", isError, text)
	}
}
