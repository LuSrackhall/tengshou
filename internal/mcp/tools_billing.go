package mcp

// 计费规则与账单（issue #105 / WI-06 / REQ-016）：8 个语义业务动词工具。
// 全部复用现有 /app/api/v1 的计费端点与服务层校验（整数分、规则快照、
// 同周期查重、作废规则），连接器只做参数检查；写操作沿用写开关与变更记录
// （actor=tengshou-mcp）。

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
)

// Tool names added by the billing batch.
const (
	toolGetBillingRules       = "tengshou_get_billing_rules"
	toolUpdateBillingRules    = "tengshou_update_billing_rules"
	toolGetContractBilling    = "tengshou_get_contract_billing"
	toolUpdateContractBilling = "tengshou_update_contract_billing"
	toolListBills             = "tengshou_list_bills"
	toolGetBill               = "tengshou_get_bill"
	toolGenerateBills         = "tengshou_generate_bills"
	toolVoidBill              = "tengshou_void_bill"
)

type billingDayToMonthArg struct {
	Enabled   *bool `json:"enabled,omitempty"`
	MonthDays *int  `json:"month_days,omitempty"`
}

// billingRulesPatch is the shared partial rule payload for the billing rule
// write tools. Nil means "not supplied" (inherit the current value).
type billingRulesPatch struct {
	Unit               *string               `json:"unit,omitempty"`
	MonthBasis         *string               `json:"month_basis,omitempty"`
	ProrateDenominator *string               `json:"prorate_denominator,omitempty"`
	Boundary           *string               `json:"boundary,omitempty"`
	DayToMonth         *billingDayToMonthArg `json:"day_to_month,omitempty"`
	DayToMonthEnabled  *bool                 `json:"day_to_month_enabled,omitempty"`
	MonthDays          *int                  `json:"month_days,omitempty"`
	TerminationProrate *bool                 `json:"termination_prorate,omitempty"`
	RateCents          *int64                `json:"rate_cents,omitempty"`
}

func (p billingRulesPatch) toMap() (map[string]any, error) {
	raw, err := json.Marshal(p)
	if err != nil {
		return nil, err
	}
	out := map[string]any{}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func billingRulesSchemaProps() map[string]any {
	return map[string]any{
		"unit":                enumProp("month", "day", "night", "计费单位：month=月租，day=日租，night=间夜；省略沿用当前值"),
		"month_basis":         enumProp("calendar", "contract", "月租口径：calendar=自然月，contract=合同月；省略沿用当前值"),
		"prorate_denominator": enumProp("actual", "30", "不足整月折算分母：actual=当月实际天数，30=固定 30 天；省略沿用当前值"),
		"boundary":            enumProp("head_only", "head_tail", "退租边界：head_only=退租当日不计（算头不算尾），head_tail=退租当日计；省略沿用当前值"),
		"day_to_month": map[string]any{
			"type":                 "object",
			"additionalProperties": false,
			"description":          "日租/间夜转月租配置：enabled 是否开启，month_days 每月天数（1～31）；省略沿用当前值",
			"properties": map[string]any{
				"enabled":    boolProp("是否开启日租/间夜转月租"),
				"month_days": intProp("日转月每月天数（1～31，默认 30）"),
			},
		},
		"day_to_month_enabled": boolProp("日转月开关（平铺写法，同 day_to_month.enabled）"),
		"month_days":           intProp("日转月每月天数（平铺写法，同 day_to_month.month_days）"),
		"termination_prorate":  boolProp("提前退租是否按规则折算（默认 true）；省略沿用当前值"),
		"rate_cents":           intProp("单价（整数分，必须为正整数；1 元 = 100 分）"),
	}
}

func billingToolDefinitions() []toolDefinition {
	return []toolDefinition{
		readTool(toolGetBillingRules, "读取全局计费规则",
			"读取全局默认计费规则：7 项可配置枚举与默认单价 rate_cents（整数分），以及来源 source（global=已保存的全局默认，builtin=未配置的内置默认）。",
			objectSchema(map[string]any{}, nil)),
		readTool(toolGetContractBilling, "读取合同生效计费规则",
			"读取一份合同的当前有效计费规则（合同级覆盖优先，否则继承全局默认）与来源（global / contract），并返回按合同字段识别的 rate_cents 预填建议 prefill_cents / prefill_found 与预填来源 prefill_state（contract_field / assets_monthly / assets_estimated / assets_unconvertible，空 = 无来源）。",
			objectSchema(map[string]any{
				"contract_id": stringProp("合同 id"),
			}, []string{"contract_id"})),
		readTool(toolListBills, "查询合同账单",
			"查询一份合同的账单列表（按周期倒序）：期次 period_index、账单号 bill_no（BZ-YYYY-NNNN）、周期起止、金额 amount_cents（整数分）、状态（generated / voided）、生成时间、明细 detail 与冻结规则快照 rule_snapshot。默认含已作废账单，include_voided=false 时只返回未作废账单。",
			objectSchema(map[string]any{
				"contract_id":    stringProp("合同 id"),
				"include_voided": boolProp("是否包含已作废账单，默认 true（与收款列表的默认相反）"),
			}, []string{"contract_id"})),
		readTool(toolGetBill, "读取账单明细",
			"读取一张账单的完整明细：逐行计算过程 detail（规则行、整月部分、折算部分、尾差调整、合计）、冻结的 rule_snapshot、账单号与状态。账单金额由计费引擎计算，不可手改。",
			objectSchema(map[string]any{
				"id": stringProp("账单 id"),
			}, []string{"id"})),
		writeTool(toolUpdateBillingRules, "更新全局计费规则",
			"保存全局默认计费规则（部分字段合并，未传字段沿用当前值）：7 项可配置枚举与默认单价 rate_cents（整数分，必须 > 0）。保存后所有未做合同级覆盖的合同立即生效。写操作以 actor=tengshou-mcp 记入变更记录。",
			objectSchema(billingRulesSchemaProps(), nil)),
		writeTool(toolUpdateContractBilling, "保存合同级计费规则覆盖",
			"保存一份合同的计费规则覆盖（继承自全局默认，部分字段合并，未传字段沿用全局默认）。保存后该合同来源变为「合同覆盖」；rate_cents 为整数分。写操作以 actor=tengshou-mcp 记入变更记录。",
			objectSchema(mergeSchemaProps(map[string]any{
				"contract_id": stringProp("合同 id"),
			}, billingRulesSchemaProps()), []string{"contract_id"})),
		readTool(toolGenerateBills, "生成合同账单",
			"按当前计费规则为一份合同生成账单：mode=whole（默认，整段一张）或 monthly（按月批量，末期吸收尾差）。可传 start / end 限定期间（YYYY-MM-DD，缺省取合同起租日与最后计费日）；rate_cents 为整数分，可覆盖本次单价；rules / rule_overrides 传本次规则覆盖；persist_rules=true 时同时保存为合同级覆盖。金额由服务端计费引擎按规则与明细计算，不接受客户端指定金额或账单号（传 amount/amount_cents/bill_no 会被拒绝）。写操作以 actor=tengshou-mcp 记入变更记录。",
			objectSchema(mergeSchemaProps(map[string]any{
				"contract_id":            stringProp("合同 id"),
				"mode":                   enumProp("whole", "monthly", "生成方式：whole=整段一张（默认），monthly=按月批量"),
				"start":                  dateProp("账单起始日 YYYY-MM-DD（可选，缺省取合同起租日）"),
				"end":                    dateProp("账单结束日 YYYY-MM-DD（可选，缺省取合同最后计费日）"),
				"rate_cents":             intProp("本次单价（整数分，> 0，可覆盖当前规则）"),
				"rules":                  map[string]any{"type": "object", "additionalProperties": true, "description": "本次生成使用的计费规则覆盖（与当前生效规则合并）"},
				"rule_overrides":         map[string]any{"type": "object", "additionalProperties": true, "description": "同 rules 的别名"},
				"persist_rules":          boolProp("生成同时把本次有效规则保存为合同级覆盖，默认 false"),
				"save_contract_override": boolProp("同 persist_rules 的别名"),
				"note":                   stringProp("账单备注（可选，最长 500 字）"),
			}, billingRulesSchemaProps()), []string{"contract_id"})),
		destructiveTool(toolVoidBill, "作废账单",
			"作废一张生成的账单：状态 generated → voided，账单号、明细与规则快照保留；同周期可重新生成新账单（新记录、新号码）。已作废账单不能重复作废。必须由用户确认后以 confirm=true 调用，否则拒绝。写操作以 actor=tengshou-mcp 记入变更记录。",
			objectSchema(map[string]any{
				"id":      stringProp("账单 id"),
				"note":    stringProp("作废原因备注（可选）"),
				"confirm": boolProp("必须显式为 true，表示用户已确认作废这张账单"),
			}, []string{"id", "confirm"})),
	}
}

// mergeSchemaProps combines two property maps for objectSchema.
func mergeSchemaProps(base, extra map[string]any) map[string]any {
	for key, value := range extra {
		base[key] = value
	}
	return base
}

type contractBillingArgs struct {
	ContractID string `json:"contract_id"`
}

func (s *Server) toolGetContractBilling(ctx context.Context, args json.RawMessage) (json.RawMessage, error) {
	var in contractBillingArgs
	if err := decodeArgs(args, &in); err != nil {
		return nil, err
	}
	id := strings.TrimSpace(in.ContractID)
	if id == "" {
		return nil, fmt.Errorf("contract_id 不能为空")
	}
	return s.api.Get(ctx, "/app/api/v1/contracts/"+url.PathEscape(id)+"/billing", nil)
}

func (s *Server) toolUpdateBillingRules(ctx context.Context, args json.RawMessage) (json.RawMessage, error) {
	var in billingRulesPatch
	if err := decodeArgs(args, &in); err != nil {
		return nil, err
	}
	payload, err := in.toMap()
	if err != nil {
		return nil, err
	}
	return s.api.Put(ctx, "/app/api/v1/settings/billing-rules", payload)
}

func (s *Server) toolUpdateContractBilling(ctx context.Context, args json.RawMessage) (json.RawMessage, error) {
	var raw struct {
		ContractID string `json:"contract_id"`
		billingRulesPatch
	}
	if err := decodeArgs(args, &raw); err != nil {
		return nil, err
	}
	id := strings.TrimSpace(raw.ContractID)
	if id == "" {
		return nil, fmt.Errorf("contract_id 不能为空")
	}
	payload, err := raw.billingRulesPatch.toMap()
	if err != nil {
		return nil, err
	}
	return s.api.Put(ctx, "/app/api/v1/contracts/"+url.PathEscape(id)+"/billing", payload)
}

type listBillsArgs struct {
	ContractID    string `json:"contract_id"`
	IncludeVoided *bool  `json:"include_voided"`
}

func (s *Server) toolListBills(ctx context.Context, args json.RawMessage) (json.RawMessage, error) {
	var in listBillsArgs
	if err := decodeArgs(args, &in); err != nil {
		return nil, err
	}
	id := strings.TrimSpace(in.ContractID)
	if id == "" {
		return nil, fmt.Errorf("contract_id 不能为空")
	}
	q := url.Values{}
	if in.IncludeVoided != nil {
		if *in.IncludeVoided {
			q.Set("include_voided", "1")
		} else {
			q.Set("include_voided", "0")
		}
	}
	return s.api.Get(ctx, "/app/api/v1/contracts/"+url.PathEscape(id)+"/bills", q)
}

type billIDArgs struct {
	ID string `json:"id"`
}

func (s *Server) toolGetBill(ctx context.Context, args json.RawMessage) (json.RawMessage, error) {
	var in billIDArgs
	if err := decodeArgs(args, &in); err != nil {
		return nil, err
	}
	id := strings.TrimSpace(in.ID)
	if id == "" {
		return nil, fmt.Errorf("id 不能为空")
	}
	return s.api.Get(ctx, "/app/api/v1/bills/"+url.PathEscape(id), nil)
}

type generateBillsArgs struct {
	ContractID           string         `json:"contract_id"`
	Mode                 string         `json:"mode"`
	Start                string         `json:"start"`
	End                  string         `json:"end"`
	RateCents            *int64         `json:"rate_cents"`
	Rules                map[string]any `json:"rules"`
	RuleOverrides        map[string]any `json:"rule_overrides"`
	PersistRules         bool           `json:"persist_rules"`
	SaveContractOverride bool           `json:"save_contract_override"`
	Note                 string         `json:"note"`
}

func (s *Server) toolGenerateBills(ctx context.Context, args json.RawMessage) (json.RawMessage, error) {
	var in generateBillsArgs
	if err := decodeArgs(args, &in); err != nil {
		return nil, err
	}
	id := strings.TrimSpace(in.ContractID)
	if id == "" {
		return nil, fmt.Errorf("contract_id 不能为空")
	}
	payload := map[string]any{}
	if mode := strings.TrimSpace(in.Mode); mode != "" {
		payload["mode"] = mode
	}
	if v := strings.TrimSpace(in.Start); v != "" {
		payload["start"] = v
	}
	if v := strings.TrimSpace(in.End); v != "" {
		payload["end"] = v
	}
	if in.RateCents != nil {
		payload["rate_cents"] = *in.RateCents
	}
	if in.Rules != nil {
		payload["rules"] = in.Rules
	}
	if in.RuleOverrides != nil {
		payload["rule_overrides"] = in.RuleOverrides
	}
	if in.PersistRules {
		payload["persist_rules"] = true
	}
	if in.SaveContractOverride {
		payload["save_contract_override"] = true
	}
	if note := strings.TrimSpace(in.Note); note != "" {
		payload["note"] = note
	}
	return s.api.Post(ctx, "/app/api/v1/contracts/"+url.PathEscape(id)+"/bills", payload)
}

func (s *Server) toolVoidBill(ctx context.Context, args json.RawMessage) (json.RawMessage, error) {
	var in struct {
		ID      string `json:"id"`
		Note    string `json:"note"`
		Confirm bool   `json:"confirm"`
	}
	if err := decodeArgs(args, &in); err != nil {
		return nil, err
	}
	id := strings.TrimSpace(in.ID)
	if id == "" {
		return nil, fmt.Errorf("id 不能为空")
	}
	if !in.Confirm {
		return nil, fmt.Errorf("作废账单是破坏性操作，需要人工确认：请让用户确认后以 confirm=true 重试")
	}
	payload := map[string]any{"note": strings.TrimSpace(in.Note)}
	return s.api.Post(ctx, "/app/api/v1/bills/"+url.PathEscape(id)+"/void", payload)
}
