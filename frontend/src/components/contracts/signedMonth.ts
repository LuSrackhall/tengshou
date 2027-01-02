import type { Contract } from "../../api/types";

const SIGNED_MONTH_RE = /^\d{4}-(0[1-9]|1[0-2])$/;

/** 规范化 YYYY-MM（月份 01-12）；非法或空值返回 ""。 */
export function normalizeSignedMonth(raw: unknown): string {
  if (typeof raw !== "string") return "";
  const value = raw.trim();
  return SIGNED_MONTH_RE.test(value) ? value : "";
}

/** YYYY-MM → 「YYYY 年 M 月」（如 2025-01 → 2025 年 1 月）；非法输入返回 ""。 */
export function signedMonthLabel(raw: unknown): string {
  const month = normalizeSignedMonth(raw);
  if (!month) return "";
  return `${month.slice(0, 4)} 年 ${Number(month.slice(5, 7))} 月`;
}

/** 从全量合同 signed_on 提取去重降序的 YYYY-MM 选项。 */
export function deriveSignedMonthOptions(
  contracts: readonly Contract[],
): Array<{ value: string; label: string }> {
  const months = new Set<string>();
  for (const contract of contracts) {
    const raw = (contract.signed_on ?? "").trim();
    // 接受标准 YYYY-MM-DD（或恰好 YYYY-MM）前缀，拒绝 2026/11/22 或非日期串
    if (raw.length >= 7 && (raw.length === 7 || raw.charAt(7) === "-")) {
      const month = normalizeSignedMonth(raw.slice(0, 7));
      if (month) months.add(month);
    }
  }
  return [...months]
    .sort((a, b) => (a < b ? 1 : a > b ? -1 : 0))
    .map((value) => ({ value, label: signedMonthLabel(value) }));
}
