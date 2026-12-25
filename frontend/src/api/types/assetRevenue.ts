// 资产收益（合同口径）只读契约（WI-03 / REQ-006、REQ-008）。
//
// 来源（与 Go 侧逐字段核对）：
//   internal/model/asset_revenue.go    AssetRevenueRow
//   internal/service/asset_revenue.go  AssetRevenueSummary / AssetRevenueResult /
//                                      AssetRevenueFilterEcho
//   internal/httpapi/assetrevenueapi.go  GET /app/api/v1/asset-revenue
//
// 字段名与 Go JSON tag 完全一致；omitempty 的字段在这里是可选属性。
// 金额以整数分（total_contracted_cents）与后端格式化文本（total_contracted_text）给出。

import type { AssetLeaseStatusFilter, AssetStatusFilter } from "./requests";

/** 资产收益明细行（model.AssetRevenueRow）。 */
export interface AssetRevenueRow {
  asset_id: string;
  asset_name: string;
  total_contracted_cents: number;
  total_contracted_text: string;
  active_contract_count: number;
  has_snapshot: boolean;
  no_snapshot_only: boolean;
  snapshot_count: number;
  legacy_snapshot_count?: number;
  latest_lease_start?: string;
  latest_lease_end?: string;
  latest_contract_no?: string;
  latest_contract_id?: string;
  days_remaining?: number;
  lease_status?: string;
  expiry_state?: string;
  enabled: boolean;
  current_lease_end?: string;
  current_contract_no?: string;
}

/** 全量筛选结果上的汇总与排行（service.AssetRevenueSummary）。 */
export interface AssetRevenueSummary {
  total_contracted_cents: number;
  total_contracted_text: string;
  asset_count: number;
  has_snapshot_count: number;
  no_snapshot_count: number;
  ranking: AssetRevenueRow[];
}

/** GET /asset-revenue 的查询参数。 */
export interface AssetRevenueQuery {
  q?: string;
  asset_id?: string;
  year?: number;
  lease_start?: string;
  lease_end?: string;
  status?: AssetStatusFilter;
  lease_status?: AssetLeaseStatusFilter;
  limit?: number;
  offset?: number;
  ranking_limit?: number;
}

/** 生效筛选回显（service.AssetRevenueFilterEcho）。 */
export interface AssetRevenueFilterEcho {
  asset_id?: string;
  q?: string;
  year?: number;
  lease_start?: string;
  lease_end?: string;
  status?: string;
  lease_status?: string;
}

/** GET /asset-revenue 的响应信封（service.AssetRevenueResult）。 */
export interface AssetRevenueResponse {
  items: AssetRevenueRow[];
  total: number;
  limit: number;
  offset: number;
  summary: AssetRevenueSummary;
  filter: AssetRevenueFilterEcho;
}
