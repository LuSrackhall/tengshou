// 计费规则界面的共享文案与金额换算（REQ-010 / REQ-011 / REQ-015）。
// 所有金额在接口里都是整数分；界面输入按「元」展示与录入，换算只做
// 字符串解析，不引入浮点金额运算。

import type {
  BillingBoundary,
  BillingMonthBasis,
  BillingRules,
  BillingUnit,
  ProrateDenominator,
} from "../../api/types";

export const BILLING_UNIT_OPTIONS: ReadonlyArray<{
  value: BillingUnit;
  label: string;
}> = [
  { value: "month", label: "月租" },
  { value: "day", label: "日租" },
  { value: "night", label: "间夜" },
];

export const BILLING_MONTH_BASIS_OPTIONS: ReadonlyArray<{
  value: BillingMonthBasis;
  label: string;
}> = [
  { value: "calendar", label: "自然月" },
  { value: "contract", label: "合同月" },
];

export const PRORATE_DENOMINATOR_OPTIONS: ReadonlyArray<{
  value: ProrateDenominator;
  label: string;
}> = [
  { value: "actual", label: "当月实际天数" },
  { value: "30", label: "固定 30 天" },
];

export const BILLING_BOUNDARY_OPTIONS: ReadonlyArray<{
  value: BillingBoundary;
  label: string;
}> = [
  { value: "head_only", label: "算头不算尾（退租当日不计）" },
  { value: "head_tail", label: "算头算尾（退租当日计）" },
];

export function billingUnitLabel(value: string): string {
  switch (value) {
    case "day":
      return "日租";
    case "night":
      return "间夜";
    case "month":
      return "月租";
    default:
      return value || "—";
  }
}

export function billingMonthBasisLabel(value: string): string {
  return value === "contract" ? "合同月" : "自然月";
}

export function prorateDenominatorLabel(value: string): string {
  return value === "30" ? "固定 30 天" : "当月实际天数";
}

export function billingBoundaryLabel(value: string): string {
  return value === "head_tail" ? "算头算尾" : "算头不算尾";
}

/** 规则来源：界面统一标「全局默认」或「合同覆盖」。 */
export function billingSourceLabel(source: string): string {
  return source === "contract" ? "合同覆盖" : "全局默认";
}

export function billStatusLabel(status: string): string {
  return status === "voided" ? "已作废" : "已生成";
}

/** 整数分 → 展示用两位小数（不带货币符号）。 */
export function centsNumberText(cents: number): string {
  return (Number(cents || 0) / 100).toLocaleString("zh-CN", {
    minimumFractionDigits: 2,
    maximumFractionDigits: 2,
  });
}

/** 整数分 → 「¥」金额（负数带减号，尾差行可为负）。 */
export function moneyFromCents(cents: number): string {
  const sign = cents < 0 ? "-" : "";
  return `${sign}¥${centsNumberText(Math.abs(cents))}`;
}

/** 编辑框回填：整数分 → 元字符串（无千分位，两位数）。 */
export function centsToYuanInput(cents: number): string {
  return (Number(cents || 0) / 100).toFixed(2);
}

/** 元字符串 → 整数分；非法输入返回 null（由调用方给出中文提示）。 */
export function yuanInputToCents(text: string): number | null {
  const cleaned = text.trim().replace(/,/g, "");
  if (!/^(?:0|[1-9]\d*)(?:\.\d{1,2})?$/.test(cleaned)) {
    return null;
  }
  const [whole = "0", fraction = ""] = cleaned.split(".");
  const cents = Number(whole) * 100 + Number((fraction + "00").slice(0, 2));
  return Number.isSafeInteger(cents) ? cents : null;
}

/** 生效规则的一行摘要（徽标、预览与规则快照共用）。 */
export function billingRulesSummary(rules: BillingRules): string {
  const dayToMonth = rules.day_to_month.enabled
    ? `开启（${rules.day_to_month.month_days} 天/月）`
    : "关闭";
  const rate = rules.rate_cents > 0 ? `¥${centsNumberText(rules.rate_cents)}` : "未配置";
  return (
    `计费单位：${billingUnitLabel(rules.unit)}；月租口径：${billingMonthBasisLabel(rules.month_basis)}；` +
    `折算分母：${prorateDenominatorLabel(rules.prorate_denominator)}；退租边界：${billingBoundaryLabel(rules.boundary)}；` +
    `日转月：${dayToMonth}；退租折算：${rules.termination_prorate ? "开启" : "关闭"}；单价：${rate}`
  );
}

export function cloneBillingRules(rules: BillingRules): BillingRules {
  return { ...rules, day_to_month: { ...rules.day_to_month } };
}
