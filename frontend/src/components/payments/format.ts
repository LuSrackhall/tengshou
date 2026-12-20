// 收款域共用的展示文案与格式化（列表、合同收款区块、收据打印、终止预览）。
// 口径与 Go 侧一致：收据号 SJ-<本册>-<序号>；方向 in=收款 out=退款；
// 科目 rent/deposit/other；合同收款状态 unpaid/partial/paid/overpaid。

import type {
  PaymentCategory,
  PaymentDirection,
  PaymentState,
} from "../../api/types";

export function directionLabel(direction: PaymentDirection | string): string {
  return direction === "out" ? "退款" : "收款";
}

export function categoryLabel(category: PaymentCategory | string): string {
  switch (category) {
    case "deposit":
      return "押金";
    case "other":
      return "其他";
    default:
      return "租金";
  }
}

/** 收款事由：方向 + 科目（退款另由收据打印注明原收据号）。 */
export function purposeLabel(direction: string, category: string): string {
  if (direction === "out") {
    return `退款（${categoryLabel(category)}）`;
  }
  return categoryLabel(category);
}

export function paymentStateLabel(state: PaymentState | string | undefined): string {
  switch (state) {
    case "unpaid":
      return "未收";
    case "partial":
      return "部分收";
    case "overpaid":
      return "多收应退";
    case "paid":
      return "已收齐";
    default:
      return "—";
  }
}

/** 收款状态徽标的全局 .badge 修饰类（与 app.css 的既有配色对应）。 */
export function paymentStateClass(state: PaymentState | string | undefined): string {
  switch (state) {
    case "unpaid":
      return "terminated";
    case "partial":
      return "draft";
    case "overpaid":
      return "conflict";
    case "paid":
      return "active";
    default:
      return "archived";
  }
}

/** 按显式 UTC 时间点取所在自然月首尾日（YYYY-MM-DD，含首尾）。 */
export function currentMonthRange(now: string | Date): { dateFrom: string; dateTo: string } {
  const date = typeof now === "string" ? new Date(now) : now;
  const year = date.getUTCFullYear();
  const month = date.getUTCMonth();
  const monthPart = String(month + 1).padStart(2, "0");
  const lastDay = String(new Date(Date.UTC(year, month + 1, 0)).getUTCDate()).padStart(2, "0");
  return {
    dateFrom: `${year}-${monthPart}-01`,
    dateTo: `${year}-${monthPart}-${lastDay}`,
  };
}

/** 金额小写（元，两位小数，无货币符号）：收据与表格复用。 */
export function amountText(value: number | undefined): string {
  const amount = Number(value ?? 0);
  return amount.toLocaleString("zh-CN", {
    minimumFractionDigits: 2,
    maximumFractionDigits: 2,
  });
}

/**
 * 一笔原收据的剩余可退金额（仅前端展示；服务端会再次校验）。
 * payments 为该合同的收据列表（含退款记录，作废的不计）。
 */
export function refundableAmount(
  original: { id: string; amount: number },
  payments: ReadonlyArray<{
    direction: string;
    related_payment_id?: string;
    amount: number;
    voided: boolean;
  }>,
): number {
  let refundedCents = 0;
  for (const payment of payments) {
    if (
      payment.direction === "out" &&
      payment.related_payment_id === original.id &&
      !payment.voided
    ) {
      refundedCents += Math.round(payment.amount * 100);
    }
  }
  const remaining =
    Math.round(original.amount * 100) - refundedCents;
  return Math.max(0, remaining) / 100;
}
