// 履约/收款看板契约（S5 / REQ-009 DASH-1～DASH-7）。
//
// 来源（与 Go 侧逐字段核对）：
//   internal/model/performance.go  PerformanceFilter / ContractPerformance /
//                                  PerformanceSummary / PerformanceAmounts /
//                                  PerformanceList
//   internal/service/performance.go DashboardContracts
//
// 字段名与 Go JSON tag 完全一致；omitempty 的字段在这里是可选属性。
// 三维状态全部由服务端在读取时派生、不落库：租期状态 / 收款状态（沿用 S4）/
// 待办；看板阈值只影响「即将到期」边界与颜色，不改变台账倒计时数值。

import type { PaymentState, PaymentSummary } from "./payments";
import type { Contract } from "./records";

/** 租期状态（DASH-7）：履行中 / 即将到期 / 已到期未续签 / 已终止。 */
export type LeaseState = "performing" | "expiring" | "expired" | "terminated";

/** 待办（催办）：待收款 / 待续签 / 待续签+待收款 / 无。 */
export type PerformanceAction = "collect" | "renew" | "renew_and_collect" | "none";

/** 看板一行：合同（含 days_remaining 倒计时）+ 三维状态 + 收款摘要。 */
export interface ContractPerformance {
  contract: Contract;
  tenant_name?: string;
  /** 按合同内 position 排序的资产名称；无资产时为空数组。 */
  asset_names: string[];
  lease_state: LeaseState;
  payment_state: PaymentState;
  action_state: PerformanceAction;
  /** 与合同详情同一口径的收款摘要（应收/已收/欠款/应退/押金）。 */
  payment_summary: PaymentSummary;
}

/** 汇总金额：各金额按 year/q 范围内的合同求和；在租月租金是资产档案口径。 */
export interface PerformanceAmounts {
  /** 合同应收（合同金额或终止结算额）合计。 */
  receivable: number;
  /** 到期应收（截至今日已到期部分）合计。 */
  due_receivable: number;
  received: number;
  /** 本月实收：本地当前自然月内未作废的租金净收（收款 − 退款，押金与其他不计入）。 */
  month_received: number;
  /** 欠款总额：只汇总到期未收部分。 */
  outstanding: number;
  /** 预收总额：已收超过到期但未超过合同的部分。 */
  prepaid: number;
  deposit_received: number;
  /** 在租资产月租金合计（A 月租 / B 日租×当月天数 / C 年租÷12）。 */
  rented_monthly_rent: number;
}

/** 汇总卡：三个维度在轴过滤之前按 year/q 范围计数，四个键恒存在。 */
export interface PerformanceSummary {
  lease_counts: Record<LeaseState, number>;
  payment_counts: Record<PaymentState, number>;
  action_counts: Record<PerformanceAction, number>;
  amounts: PerformanceAmounts;
}

/** 看板查询（HTTP query 形态）。多选维度用逗号分隔的状态值。 */
export interface PerformanceQuery {
  year?: number;
  q?: string;
  /** 如 "expired,terminated"。 */
  lease_states?: string;
  /** 如 "unpaid,partial"。 */
  payment_states?: string;
  /** 如 "collect,renew_and_collect"。 */
  actions?: string;
  /** 即将到期阈值（天），1～3650，默认 30。 */
  threshold?: number;
  limit?: number;
  offset?: number;
}

/** 看板响应（model.PerformanceList）。 */
export interface PerformanceList {
  items: ContractPerformance[];
  total: number;
  limit: number;
  offset: number;
  summary: PerformanceSummary;
}
