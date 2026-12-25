// 资产档案域的展示格式化：租赁状态与启用状态的文案、台账单元格取值、
// 租金方案摘要与在租视图（S3）派生字段文案。与后端派生语义一致：在租/
// 空置、当前租户、剩余/空置天数都由后端派生，前端只展示、不推断。
// v0.5 字段内核重划后只有名称是内核列，其余字段（含地址、房号、面积、
// 备注）都按字段定义取值；租金方案与金额（S1）是内核列。

import type { Asset, AssetRevenueRow, FieldDefinition, LeaseStatus, RentScheme } from "../../api/types";
import { daysRemainingText, formatDynamic } from "../../ui/format";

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
export function hasActiveFilter(query: string, status: string, leaseStatus = ""): boolean {
  return query.trim() !== "" || status !== "" || leaseStatus !== "";
}

/** 编辑弹窗标题。 */
export function formTitle(asset: Asset | null): string {
  return asset ? `编辑房产 · ${asset.name}` : "新建房产";
}

// ---------- 在租视图（S3 / REQ-007）----------

/** 当前租户名称；空置 / 无生效合同时显示占位符。 */
export function tenantLabel(asset: Asset): string {
  return asset.current_party_b_name || "—";
}

/** 当前合同到期日；无生效合同或未填到期日时显示占位符。 */
export function leaseEndLabel(asset: Asset): string {
  return asset.current_lease_end || "—";
}

/** 剩余天数数值（后端派生）；在租且有到期日才有值。 */
export function daysRemainingLabel(asset: Asset): string {
  return daysRemainingText(asset.days_remaining);
}

/** 空置天数文案：仅空置且存在终止记录时有值，否则占位符。 */
export function vacantDaysLabel(asset: Asset): string {
  return asset.vacant_days === undefined ? "—" : String(asset.vacant_days);
}

/** 历史冲突提示：除当前合同外仍在租的合同数量（0 表示无冲突）。 */
export function extraActiveContracts(asset: Asset): number {
  return Math.max(0, (asset.active_contract_count ?? 0) - 1);
}

/**
 * 在租资产月租金合计的折算口径（ASSETVIEW-2）：标准月租按月租、日租折月
 * 按日租 × 当月实际天数、年租平摊按年租 ÷ 12。返回未取整的元数。
 */
export function monthlyRentEquivalent(asset: Asset, date: Date = new Date()): number {
  switch (asset.rent_scheme ?? "natural_month") {
    case "daily_to_month":
      return (asset.daily_rent ?? 0) * new Date(date.getFullYear(), date.getMonth() + 1, 0).getDate();
    case "annual_average":
      return (asset.annual_rent ?? 0) / 12;
    default:
      return asset.monthly_rent ?? 0;
  }
}

/** 在租资产月租金合计文案（元，两位小数 + 千分位）。 */
export function rentedMonthlyRentTotal(assets: Asset[], date: Date = new Date()): string {
  const total = assets
    .filter((asset) => asset.lease_status === "rented")
    .reduce((sum, asset) => sum + monthlyRentEquivalent(asset, date), 0);
  return amountText(Math.round(total * 100) / 100);
}

// ---------- 资产收益（合同口径）展示（WI-04）----------

/** 最近租期与来源合同号：`YYYY-MM-DD ~ YYYY-MM-DD（合同编号）`，缺失显示占位符。 */
export function assetRevenueLeaseRange(row: AssetRevenueRow): string {
  const start = row.latest_lease_start ?? "";
  const end = row.latest_lease_end ?? "";
  if (start === "" && end === "") {
    return "—";
  }
  const range = `${start || "—"} ~ ${end || "—"}`;
  return row.latest_contract_no ? `${range}（${row.latest_contract_no}）` : range;
}

/** 快照状态文案：无快照是存量回退（amount=0 非真实收益），有快照含 0 元快照。 */
export function assetRevenueSnapshotLabel(hasSnapshot: boolean): string {
  return hasSnapshot ? "有快照" : "无快照";
}

/** 在租状态文案（与资产列表 leaseStatusLabel 同义，容忍缺失值）。 */
export function assetRevenueLeaseStatusLabel(status: string | undefined): string {
  if (status === "rented") {
    return "在租";
  }
  if (status === "vacant") {
    return "空置";
  }
  return "—";
}
