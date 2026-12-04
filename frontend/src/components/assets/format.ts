// 资产档案域的展示格式化：租赁状态与启用状态的文案、台账单元格取值、
// 租金方案摘要。与后端派生语义一致：在租/空置只展示，不在前端推断。
// v0.5 字段内核重划后只有名称是内核列，其余字段（含地址、房号、面积、
// 备注）都按字段定义取值；租金方案与金额（S1）是内核列。

import type { Asset, FieldDefinition, LeaseStatus, RentScheme } from "../../api/types";
import { formatDynamic } from "../../ui/format";

export function leaseStatusLabel(status: LeaseStatus): string {
  return status === "rented" ? "在租" : "空置";
}

export function enabledLabel(enabled: boolean): string {
  return enabled ? "启用" : "停用";
}

export const RENT_SCHEME_LABELS: Record<RentScheme, string> = {
  natural_month: "标准月租",
  daily_to_month: "日租折月",
  annual_average: "年租平摊",
};

/** 租金方案中文名；缺省（旧数据）按标准月租。 */
export function rentSchemeLabel(scheme: RentScheme | undefined): string {
  return RENT_SCHEME_LABELS[scheme ?? "natural_month"] ?? RENT_SCHEME_LABELS.natural_month;
}

/** 金额展示：两位小数 + 千分位（与后端变更记录 formatMoneyValue 同口径）。 */
function amountText(value: number | undefined): string {
  return Number(value || 0).toLocaleString("zh-CN", {
    minimumFractionDigits: 2,
    maximumFractionDigits: 2,
  });
}

/** 台账 / 选择器的租金摘要：当前方案 + 对应金额。 */
export function rentSummary(asset: Asset): string {
  switch (asset.rent_scheme ?? "natural_month") {
    case "daily_to_month":
      return `${RENT_SCHEME_LABELS.daily_to_month} ${amountText(asset.daily_rent)} 元/天`;
    case "annual_average":
      return `${RENT_SCHEME_LABELS.annual_average} ${amountText(asset.annual_rent)} 元/年 + ${amountText(asset.daily_rent)} 元/天`;
    default:
      return `${RENT_SCHEME_LABELS.natural_month} ${amountText(asset.monthly_rent)} 元`;
  }
}

/** 台账单元格值：名称走内核列，其余字段（地址、房号、面积、备注等）读 data。 */
export function assetFieldValue(asset: Asset, field: FieldDefinition): string {
  if (field.key === "name" && field.built_in) {
    return asset.name;
  }
  const value = asset.data ? asset.data[field.key] : null;
  return formatDynamic(field, value);
}

/** 是否命中的当前搜索/筛选（供空态文案区分「还没有」与「没有匹配」）。 */
export function hasActiveFilter(query: string, status: string): boolean {
  return query.trim() !== "" || status !== "";
}

/** 编辑弹窗标题。 */
export function formTitle(asset: Asset | null): string {
  return asset ? `编辑房产 · ${asset.name}` : "新建房产";
}
