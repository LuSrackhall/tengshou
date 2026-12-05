// 履约看板（S5）的展示格式化：三维状态的中文短标签、徽标配色与倒计时
// 颜色。颜色按紧急程度渐进（DASH-5）：逾期/欠款红色，临近到期/部分收
// 橙色，正常绿色或中性；倒计时数字本身着色，状态用短徽标，不拼长句。

import type { LeaseState, PerformanceAction } from "../../api/types";
import type { PaymentState } from "../../api/types";
import { daysUrgency } from "../../ui/format";

/** 徽标/卡片色调（与 app.css 的 .perf-badge 修饰类一一对应）。 */
export type Tone = "ok" | "warn" | "attention" | "danger" | "muted";

export const LEASE_STATES: readonly LeaseState[] = [
  "performing",
  "expiring",
  "expired",
  "terminated",
];

export const PAYMENT_STATES: readonly PaymentState[] = [
  "unpaid",
  "partial",
  "paid",
  "overpaid",
];

export const PERFORMANCE_ACTIONS: readonly PerformanceAction[] = [
  "collect",
  "renew",
  "renew_and_collect",
  "none",
];

const LEASE_LABELS: Record<LeaseState, string> = {
  performing: "履行中",
  expiring: "即将到期",
  expired: "已到期未续签",
  terminated: "已终止",
};

const PAYMENT_LABELS: Record<PaymentState, string> = {
  unpaid: "未收",
  partial: "部分收",
  paid: "已收齐",
  overpaid: "多收应退",
};

const ACTION_LABELS: Record<PerformanceAction, string> = {
  collect: "待收款",
  renew: "待续签",
  renew_and_collect: "待续签+待收款",
  none: "无",
};

export function leaseStateLabel(state: LeaseState): string {
  return LEASE_LABELS[state] ?? state;
}

export function paymentStateLabel(state: PaymentState): string {
  return PAYMENT_LABELS[state] ?? state;
}

export function actionStateLabel(action: PerformanceAction): string {
  return ACTION_LABELS[action] ?? action;
}

/** 租期状态色调：即将到期=橙色临期，已到期未续签=红色逾期，已终止=中性。 */
export function leaseStateTone(state: LeaseState): Tone {
  switch (state) {
    case "expiring":
      return "attention";
    case "expired":
      return "danger";
    case "terminated":
      return "muted";
    default:
      return "ok";
  }
}

/** 收款状态色调：未收/多收应退=红色，部分收=橙色，已收齐=绿色。 */
export function paymentStateTone(state: PaymentState): Tone {
  switch (state) {
    case "unpaid":
    case "overpaid":
      return "danger";
    case "partial":
      return "warn";
    default:
      return "ok";
  }
}

/** 待办色调：需要收钱/续签=红色，只待续签=橙色，无=中性。 */
export function actionStateTone(action: PerformanceAction): Tone {
  switch (action) {
    case "collect":
    case "renew_and_collect":
      return "danger";
    case "renew":
      return "attention";
    default:
      return "muted";
  }
}

/** 倒计时颜色档（阈值可调）：逾期 → soon（≤7 天）→ attention（≤阈值）→ 正常。 */
export type DaysTone = "overdue" | "soon" | "attention" | "normal";

export function daysTone(days: number | undefined, threshold: number): DaysTone {
  if (days === undefined) {
    return "normal";
  }
  const urgency = daysUrgency(days);
  if (urgency !== "normal") {
    return urgency; // overdue / soon
  }
  return days <= threshold ? "attention" : "normal";
}

/** 剩余天数数值（不拼长句）；无倒计时（非生效合同/无到期日）显示占位符。 */
export function dashboardDaysText(days: number | undefined): string {
  return days === undefined ? "—" : String(days);
}

/** 租期文案：起租日 ~ 到期日；缺日期时用占位符。 */
export function leaseRangeText(leaseStart: string | undefined, leaseEnd: string | undefined): string {
  const start = leaseStart || "—";
  const end = leaseEnd || "—";
  return `${start} ~ ${end}`;
}

/** 资产列文案：多件资产用顿号连接；无资产合同显示占位符。 */
export function assetNamesText(names: readonly string[]): string {
  return names.length ? names.join("、") : "—";
}
