// 合同表单与台账的来源提示口径（issue #158）：默认租期、自动金额来源、
// 非必填说明与草稿完整度。纯 TS（仅有 import type），Node 24 可直接单测；
// 文案与格式是唯一来源，UI 组件只做渲染，不做月数反推或重复拼串。

import type {
  Contract,
  ContractPricePreviewItem,
  FieldDefinition,
} from "../../api/types";

export const LEASE_DEFAULT_TEXT = "默认一年";
export const LEASE_DEFAULT_HINT =
  "租期默认一年：起租日默认今天，到期日默认一年后前一天（可改）";
export const OPTIONAL_FIELD_NOTE = "非必填 / 可后补";

/** 无 ¥ 的千分位金额（两位小数），如 1,000.00。 */
export function plainMoney(value: number | string | null | undefined): string {
  return Number(value || 0).toLocaleString("zh-CN", {
    minimumFractionDigits: 2,
    maximumFractionDigits: 2,
  });
}

function moneySymbol(value: number | string | null | undefined): string {
  return `¥${plainMoney(value)}`;
}

export interface SourceLineInput {
  name: string;
  scheme: string;
  monthlyRent: number;
  months: number;
  partialDays: number;
  amount: number;
  formula: string;
}

/**
 * 单条金额来源行（唯一规则，前端不做任何除法/月数反推）：
 *   - amount <= 0 → 空串；
 *   - 自然月（含空方案）且月租 > 0、完整月数 > 0、无残月 → 月租 × 月数；
 *   - 否则用服务端 formula 原文；都没有 → 空串。
 */
export function sourceLine(input: SourceLineInput): string {
  const amount = Number(input.amount || 0);
  if (!(amount > 0)) {
    return "";
  }
  const name = (input.name || "").trim() || "资产";
  const scheme = input.scheme || "";
  const monthlyRent = Number(input.monthlyRent || 0);
  const months = Number(input.months || 0);
  const partialDays = Number(input.partialDays || 0);
  if (
    (scheme === "" || scheme === "natural_month") &&
    monthlyRent > 0 &&
    months > 0 &&
    partialDays === 0
  ) {
    return `${name} 月租 ${plainMoney(monthlyRent)} × ${months} 个月 = ${moneySymbol(amount)}`;
  }
  const formula = input.formula || "";
  if (formula.trim() !== "") {
    return `${name} ${formula} = ${moneySymbol(amount)}`;
  }
  return "";
}

/** 计价预览项（/contracts/price-preview）的来源行。 */
export function amountSourceText(item: ContractPricePreviewItem): string {
  return sourceLine({
    name: item.asset_name || item.asset_id || "",
    scheme: item.rent_scheme ?? "",
    monthlyRent: item.monthly_rent ?? 0,
    months: item.months ?? 0,
    partialDays: item.partial_days ?? 0,
    amount: item.amount ?? 0,
    formula: item.formula ?? "",
  });
}

/** 多件资产的来源文本：非空行用「；」连接，无有效行返回空串。 */
export function amountSourceSummary(items: ContractPricePreviewItem[]): string {
  return (items ?? [])
    .map((item) => amountSourceText(item))
    .filter((line) => line !== "")
    .join("；");
}

/**
 * 台账合同（app 列表附带只读展示字段）的自动金额来源。
 * 服务端展示字段带 omitempty：整年自然月 link 的 JSON 里没有 partial_days
 * 键，必须显式兜底 0，否则 undefined === 0 为 false 会误落 formula 分支。
 */
export function contractAmountSource(contract: Contract): string {
  if (contract.pricing_mode !== "assets") {
    return "";
  }
  const links = contract.assets ?? [];
  if (links.length === 0) {
    return "";
  }
  return links
    .map((link) =>
      sourceLine({
        name: link.asset_name || link.asset_id || "",
        scheme: link.rent_scheme ?? "",
        monthlyRent: link.monthly_rent ?? 0,
        months: link.months ?? 0,
        partialDays: link.partial_days ?? 0,
        amount: link.amount ?? 0,
        formula: link.formula ?? "",
      }),
    )
    .filter((line) => line !== "")
    .join("；");
}

/** 非必填且当前为空 →「非必填 / 可后补」，否则空串。 */
export function optionalFieldNote(field: FieldDefinition, value: string): string {
  return !field.required && String(value ?? "").trim() === ""
    ? OPTIONAL_FIELD_NOTE
    : "";
}

/** 新建表单顶部草稿完整度：必填已填数与空选填数。 */
export function draftCompleteness(
  fields: FieldDefinition[],
  values: Record<string, string>,
): string {
  const required = fields.filter(
    (field) => field.required && !(field.built_in && field.key === "contract_no"),
  );
  const filled = required.filter(
    (field) => String(values[field.key] ?? "").trim() !== "",
  ).length;
  const optionalEmpty = fields.filter(
    (field) => !field.required && String(values[field.key] ?? "").trim() === "",
  ).length;
  return `草稿完整度：必填 ${filled}/${required.length} 已填 · ${optionalEmpty} 项选填可后补`;
}
