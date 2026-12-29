// 履约看板筛选状态的纯函数模块（issue #222）：集中「已到期仍欠款」预设常量、
// 是否有生效筛选的判定与已选条件摘要，供 DashboardView 与 DashboardTable 复用。
// 阈值属于本机偏好（DASH-4），不计入筛选条件。

import type { LeaseState, PaymentState, PerformanceAction } from "../../api/types";
import { actionStateLabel, leaseStateLabel, paymentStateLabel } from "./format";

export const OVERDUE_UNPAID_LEASE: readonly LeaseState[] = ["expired", "terminated"];
export const OVERDUE_UNPAID_PAYMENT: readonly PaymentState[] = ["unpaid", "partial"];

export interface DashboardFilterState {
  year: string;
  search: string;
  activeQuery: string;
  leaseStates: readonly LeaseState[];
  paymentStates: readonly PaymentState[];
  actions: readonly PerformanceAction[];
}

export function hasDashboardActiveFilter(state: DashboardFilterState): boolean {
  return (
    state.year !== "" ||
    state.search.trim() !== "" ||
    state.activeQuery !== "" ||
    state.leaseStates.length > 0 ||
    state.paymentStates.length > 0 ||
    state.actions.length > 0
  );
}

export function dashboardActiveFilterSummary(state: DashboardFilterState): string {
  const parts: string[] = [];
  if (state.leaseStates.length > 0) {
    parts.push(`租期=${state.leaseStates.map(leaseStateLabel).join("、")}`);
  }
  if (state.paymentStates.length > 0) {
    parts.push(`收款=${state.paymentStates.map(paymentStateLabel).join("、")}`);
  }
  if (state.actions.length > 0) {
    parts.push(`待办=${state.actions.map(actionStateLabel).join("、")}`);
  }
  if (state.year !== "") {
    parts.push(`年度=${state.year}`);
  }
  if (state.activeQuery !== "") {
    parts.push(`搜索「${state.activeQuery}」`);
  }
  return parts.join(" × ");
}
