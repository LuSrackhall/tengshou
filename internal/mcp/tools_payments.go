package mcp

// 收款与收据（S4 / REQ-008）：收款列表、记收款 / 退款、作废收据与终止
// 结算预览。全部复用 /app/api/v1 的既有端点与服务层校验（收据号由服务端
// 分配、退款上限、作废规则），连接器只做参数检查；写操作沿用写开关与
// 变更记录（actor=tengshou-mcp）。

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
)

// Tool names added by the payments batch.
const (
	toolListPayments          = "tengshou_list_payments"
	toolRecordPayment         = "tengshou_record_payment"
	toolVoidPayment           = "tengshou_void_payment"
	toolGetContractSettlement = "tengshou_get_contract_settlement"
)

// paymentsToolDefinitions appends the payments batch to the catalog.
func paymentsToolDefinitions() []toolDefinition {
	return []toolDefinition{
		readTool(toolListPayments, "查询收款与收据",
			"查询收款 / 退款收据列表（最新在前），可按合同、科目（租金 / 押金 / 其他）、方向（收款 / 退款）、收款日期范围与关键词（收据号 / 合同号 / 租户名）筛选；默认不含作废收据，include_voided=true 时一并返回。每条含收据号 receipt_no（服务端按本册连续编号，如 SJ-01-000001）、方向、科目、日期、金额、方式、备注、作废标记与关联原收据。",
			objectSchema(map[string]any{
				"contract_id":    stringProp("合同 id；省略返回全部合同的收据"),
				"category":       enumProp("rent", "deposit", "other", "科目：租金 / 押金 / 其他；省略为全部"),
				"direction":      enumProp("in", "out", "方向：in=收款，out=退款；省略为全部"),
				"date_from":      dateProp("收款日期下限 YYYY-MM-DD（含当天）"),
				"date_to":        dateProp("收款日期上限 YYYY-MM-DD（含当天）"),
				"q":              stringProp("关键词（收据号 / 合同号 / 租户名称）"),
				"include_voided": boolProp("是否包含已作废收据，默认 false"),
				"limit":          intProp("每页条数，1～500，默认 50"),
				"offset":         intProp("偏移量，默认 0"),
			}, nil)),
		readTool(toolGetContractSettlement, "预览合同终止结算",
			"终止合同前的只读结算预览：按终止日（含当天）重新核算应收（自动计价合同按签约快照重算，手工合同取合同金额），并给出净收租金、应补缴 outstanding、应退 refund_due 与押金已收（押金单独统计，不并入应收）。与真正终止时服务端留存的结算金额口径一致。",
			objectSchema(map[string]any{
				"contract_id":   stringProp("合同 id"),
				"terminated_on": dateProp("终止日期 YYYY-MM-DD（最后占用日，含当天），不能早于起租日"),
			}, []string{"contract_id", "terminated_on"})),
		writeTool(toolRecordPayment, "记录收款 / 退款",
			"为一笔合同记录收款或退款。收据号由服务端按本册连续编号自动分配（如 SJ-01-000001），不接受客户端指定；收据开出后不可编辑，只能作废后重开。退款（direction=out）必须用 related_payment_id 关联同一合同、同科目、未作废的原收款收据，且退款金额不得超过原收据尚未退完的余额。收款方式限 现金 / 微信 / 支付宝 / 银行转账 / 其他，可留空。写操作以 actor=tengshou-mcp 记入变更记录。",
			objectSchema(map[string]any{
				"contract_id":        stringProp("收款所属合同 id"),
				"direction":          enumProp("in", "out", "方向：in=收款（默认），out=退款"),
				"category":           enumProp("rent", "deposit", "other", "科目：rent=租金（默认），deposit=押金，other=其他"),
				"paid_on":            dateProp("收款日期 YYYY-MM-DD"),
				"amount":             numberProp("金额（元），必须大于 0，保留两位小数"),
				"method":             enumProp("现金", "微信", "支付宝", "银行转账", "其他", "收款方式（选填）；不在列表内的值会被拒绝"),
				"note":               stringProp("备注（可选，最长 500 字）"),
				"related_payment_id": stringProp("退款关联的原收款收据 id（仅 direction=out 时必填）"),
			}, []string{"contract_id", "paid_on", "amount"})),
		destructiveTool(toolVoidPayment, "作废收据",
			"作废一张收款或退款收据：号码保留、不删除、不复用，收据打印显示「作废」。原收据名下还有未作废退款时需先作废退款。必须由用户确认后以 confirm=true 调用，否则拒绝。写操作以 actor=tengshou-mcp 记入变更记录。",
			objectSchema(map[string]any{
				"id":      stringProp("收据 id"),
				"note":    stringProp("作废原因备注（可选）"),
				"confirm": boolProp("必须显式为 true，表示用户已确认作废这张收据"),
			}, []string{"id", "confirm"})),
	}
}

type listPaymentsArgs struct {
	ContractID    string `json:"contract_id"`
	Category      string `json:"category"`
	Direction     string `json:"direction"`
	DateFrom      string `json:"date_from"`
	DateTo        string `json:"date_to"`
	Query         string `json:"q"`
	IncludeVoided bool   `json:"include_voided"`
	Limit         int    `json:"limit"`
	Offset        int    `json:"offset"`
}

func (s *Server) toolListPayments(ctx context.Context, args json.RawMessage) (json.RawMessage, error) {
	var in listPaymentsArgs
	if err := decodeArgs(args, &in); err != nil {
		return nil, err
	}
	q, err := listQuery(in.Query, in.Limit, in.Offset)
	if err != nil {
		return nil, err
	}
	if id := strings.TrimSpace(in.ContractID); id != "" {
		q.Set("contract_id", id)
	}
	if category := strings.TrimSpace(in.Category); category != "" {
		switch category {
		case "rent", "deposit", "other":
			q.Set("category", category)
		default:
			return nil, fmt.Errorf("category 只能是 rent / deposit / other")
		}
	}
	if direction := strings.TrimSpace(in.Direction); direction != "" {
		switch direction {
		case "in", "out":
			q.Set("direction", direction)
		default:
			return nil, fmt.Errorf("direction 只能是 in / out")
		}
	}
	if from := strings.TrimSpace(in.DateFrom); from != "" {
		q.Set("date_from", from)
	}
	if to := strings.TrimSpace(in.DateTo); to != "" {
		q.Set("date_to", to)
	}
	if in.IncludeVoided {
		q.Set("include_voided", "1")
	}
	return s.api.Get(ctx, "/app/api/v1/payments", q)
}

type recordPaymentArgs struct {
	ContractID       string  `json:"contract_id"`
	Direction        string  `json:"direction"`
	Category         string  `json:"category"`
	PaidOn           string  `json:"paid_on"`
	Amount           float64 `json:"amount"`
	Method           string  `json:"method"`
	Note             string  `json:"note"`
	RelatedPaymentID string  `json:"related_payment_id"`
}

func (s *Server) toolRecordPayment(ctx context.Context, args json.RawMessage) (json.RawMessage, error) {
	var in recordPaymentArgs
	if err := decodeArgs(args, &in); err != nil {
		return nil, err
	}
	if strings.TrimSpace(in.ContractID) == "" {
		return nil, fmt.Errorf("contract_id 不能为空")
	}
	if strings.TrimSpace(in.PaidOn) == "" {
		return nil, fmt.Errorf("paid_on 不能为空，格式应为 YYYY-MM-DD")
	}
	if !(in.Amount > 0) {
		return nil, fmt.Errorf("amount 必须大于 0")
	}
	// 枚举与金额上限交给服务层校验（错误信息与本机界面一致）。
	payload := map[string]any{
		"contract_id":        strings.TrimSpace(in.ContractID),
		"direction":          strings.TrimSpace(in.Direction),
		"category":           strings.TrimSpace(in.Category),
		"paid_on":            strings.TrimSpace(in.PaidOn),
		"amount":             in.Amount,
		"method":             strings.TrimSpace(in.Method),
		"note":               strings.TrimSpace(in.Note),
		"related_payment_id": strings.TrimSpace(in.RelatedPaymentID),
	}
	return s.api.Post(ctx, "/app/api/v1/payments", payload)
}

func (s *Server) toolVoidPayment(ctx context.Context, args json.RawMessage) (json.RawMessage, error) {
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
		return nil, fmt.Errorf("作废收据是破坏性操作，需要人工确认：请让用户确认后以 confirm=true 重试")
	}
	payload := map[string]any{"note": strings.TrimSpace(in.Note)}
	return s.api.Post(ctx, "/app/api/v1/payments/"+url.PathEscape(id)+"/void", payload)
}

type contractSettlementArgs struct {
	ContractID   string `json:"contract_id"`
	TerminatedOn string `json:"terminated_on"`
}

func (s *Server) toolGetContractSettlement(ctx context.Context, args json.RawMessage) (json.RawMessage, error) {
	var in contractSettlementArgs
	if err := decodeArgs(args, &in); err != nil {
		return nil, err
	}
	contractID := strings.TrimSpace(in.ContractID)
	if contractID == "" {
		return nil, fmt.Errorf("contract_id 不能为空")
	}
	terminatedOn := strings.TrimSpace(in.TerminatedOn)
	if terminatedOn == "" {
		return nil, fmt.Errorf("terminated_on 不能为空，格式应为 YYYY-MM-DD")
	}
	q := url.Values{}
	q.Set("terminated_on", terminatedOn)
	return s.api.Get(ctx, "/app/api/v1/contracts/"+url.PathEscape(contractID)+"/settlement", q)
}
