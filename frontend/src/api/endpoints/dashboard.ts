// 履约/收款看板端点（S5）：
//
//   GET /dashboard/contracts   三维状态、汇总卡与金额（REQ-009 DASH-1～DASH-7）

import { get, type RequestOptions } from "../client";
import type { PerformanceList, PerformanceQuery } from "../types";

/** GET /dashboard/contracts：按租期/收款/待办三维筛选的合同履约列表。 */
export function getPerformanceDashboard(
  query: PerformanceQuery = {},
  options: RequestOptions = {},
): Promise<PerformanceList> {
  return get("/dashboard/contracts", { ...options, query });
}
