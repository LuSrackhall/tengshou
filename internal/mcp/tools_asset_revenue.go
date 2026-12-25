package mcp

// 资产收益明细（合同口径）只读 MCP 语义业务动词（WI-05 / REQ-009）：
// tengshou_list_asset_revenue 转调 /app/api/v1/asset-revenue，与 UI 同口径。

import (
	"context"
	"encoding/json"
	"net/url"
	"strconv"
	"strings"
)

const toolListAssetRevenue = "tengshou_list_asset_revenue"

func assetRevenueToolDefinitions() []toolDefinition {
	return []toolDefinition{
		readTool(toolListAssetRevenue, "查询资产收益明细（合同口径）",
			"按资产聚合 contract_assets.amount 签约应收快照，口径为合同口径累计签约应收（不含实收、欠款、押金与账单），返回累计签约应收（整数分与元文本）、当前在租合同数、最近租期与来源合同号、无快照标记，支持 q/asset_id/year/lease_start/lease_end/status/lease_status 筛选与排行。",
			objectSchema(map[string]any{
				"q":             stringProp("资产/合同关键词：匹配资产名称/地址/房号/在租租户或合同编号/标题/相对方名称（可选）"),
				"asset_id":      stringProp("精确资产 ID 筛选（可选）"),
				"year":          intProp("合同年度，1～9999 整数，省略表示不限年度（可选）"),
				"lease_start":   dateProp("租期区间起始日 YYYY-MM-DD（可选，与租期有交集即计入）"),
				"lease_end":     dateProp("租期区间结束日 YYYY-MM-DD（可选，与租期有交集即计入）"),
				"status":        enumProp("enabled", "disabled", "资产启用状态筛选：enabled=启用，disabled=停用；省略为全部"),
				"lease_status":  enumProp("rented", "vacant", "资产租赁状态筛选：rented=在租，vacant=空置；省略为全部"),
				"limit":         intProp("明细返回条数，默认 50，最大 500（可选）"),
				"offset":        intProp("明细分页偏移量，非负整数，默认 0（可选）"),
				"ranking_limit": intProp("排行列表最多返回条数，默认 50，最大 500（可选）"),
			}, nil)),
	}
}

type listAssetRevenueArgs struct {
	Query        string `json:"q"`
	AssetID      string `json:"asset_id"`
	Year         *int   `json:"year"`
	LeaseStart   string `json:"lease_start"`
	LeaseEnd     string `json:"lease_end"`
	Status       string `json:"status"`
	LeaseStatus  string `json:"lease_status"`
	Limit        *int   `json:"limit"`
	Offset       *int   `json:"offset"`
	RankingLimit *int   `json:"ranking_limit"`
}

func (s *Server) toolListAssetRevenue(ctx context.Context, args json.RawMessage) (json.RawMessage, error) {
	var in listAssetRevenueArgs
	if err := decodeArgs(args, &in); err != nil {
		return nil, err
	}
	q := url.Values{}
	if v := strings.TrimSpace(in.Query); v != "" {
		q.Set("q", v)
	}
	if v := strings.TrimSpace(in.AssetID); v != "" {
		q.Set("asset_id", v)
	}
	if in.Year != nil {
		q.Set("year", strconv.Itoa(*in.Year))
	}
	if v := strings.TrimSpace(in.LeaseStart); v != "" {
		q.Set("lease_start", v)
	}
	if v := strings.TrimSpace(in.LeaseEnd); v != "" {
		q.Set("lease_end", v)
	}
	if v := strings.TrimSpace(in.Status); v != "" {
		q.Set("status", v)
	}
	if v := strings.TrimSpace(in.LeaseStatus); v != "" {
		q.Set("lease_status", v)
	}
	if in.Limit != nil {
		q.Set("limit", strconv.Itoa(*in.Limit))
	}
	if in.Offset != nil {
		q.Set("offset", strconv.Itoa(*in.Offset))
	}
	if in.RankingLimit != nil {
		q.Set("ranking_limit", strconv.Itoa(*in.RankingLimit))
	}
	return s.api.Get(ctx, "/app/api/v1/asset-revenue", q)
}
