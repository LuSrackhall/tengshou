// 资产收益（合同口径）只读端点：GET /asset-revenue。

import { get, type RequestOptions } from "../client";
import type { AssetRevenueQuery, AssetRevenueResponse } from "../types";

/** GET /asset-revenue：资产收益明细、汇总与排行（只读）。 */
export function listAssetRevenue(
  query: AssetRevenueQuery = {},
  options: RequestOptions = {},
): Promise<AssetRevenueResponse> {
  return get("/asset-revenue", { ...options, query });
}
