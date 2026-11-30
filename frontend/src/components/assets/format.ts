// 资产档案域的展示格式化：租赁状态与启用状态的文案、台账单元格取值。
// 与后端派生语义一致：在租/空置只展示，不在前端推断。v0.5 字段内核重划后
// 只有名称是内核列，其余字段（含地址、房号、面积、备注）都按字段定义取值。

import type { Asset, FieldDefinition, LeaseStatus } from "../../api/types";
import { formatDynamic } from "../../ui/format";

export function leaseStatusLabel(status: LeaseStatus): string {
  return status === "rented" ? "在租" : "空置";
}

export function enabledLabel(enabled: boolean): string {
  return enabled ? "启用" : "停用";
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
