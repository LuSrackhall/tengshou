// 字段管理域的展示常量：与存量 app.js 的 TYPE_LABELS 逐字一致。
// 迁移只换渲染框架，不改类型标签、可选类型集合与实体名称。

import type { FieldDefinition, FieldEntity, FieldType } from "../../api/types";

/** 字段类型的中文标签（app.js TYPE_LABELS）。 */
export const FIELD_TYPE_LABELS: Record<FieldType, string> = {
  text: "文本",
  longtext: "长文本",
  number: "数字",
  money: "金额",
  date: "日期",
  select: "单选",
  bool: "是/否",
  image: "图片路径",
  party: "相对方",
  status: "状态",
};

/**
 * 新建/编辑时可选的类型（app.js 在 openFieldForm 里排除了 party/status）：
 * 这两种是内置字段专用类型，仅内置字段编辑时作为当前值展示。
 */
export const USER_FIELD_TYPES: FieldType[] = [
  "text",
  "longtext",
  "number",
  "money",
  "date",
  "select",
  "bool",
  "image",
];

export function entityLabel(entity: FieldEntity): string {
  switch (entity) {
    case "contract":
      return "合同";
    case "party":
      return "相对方";
    case "asset":
      return "资产";
  }
}

/**
 * 系统强制必填（锁定）的内置字段：字段页显式标注「系统必填·不可取消」，
 * 与用户可配必填区分显示。与后端 internal/service/fields.go 的
 * builtInRequired 保持一致。
 */
const SYSTEM_REQUIRED: Record<FieldEntity, readonly string[]> = {
  contract: ["contract_no", "year", "title", "party_b"],
  party: ["name"],
  asset: ["name"],
};

export function isSystemRequired(
  field: Pick<FieldDefinition, "entity" | "key" | "built_in">,
): boolean {
  return field.built_in && SYSTEM_REQUIRED[field.entity].includes(field.key);
}

/**
 * 建档规则必填（不是字段定义的 required）：相对方证件号在 HTTP 新建档案
 * 时由服务层 RequireIDNumber 规则要求，字段页在必填列加「新建档案必填」
 * 标注，提醒用户这里的 required 只控制编辑时的必填校验。
 */
export function isArchiveRequired(
  field: Pick<FieldDefinition, "entity" | "key">,
): boolean {
  return field.entity === "party" && field.key === "id_number";
}

/** 资产字段适用类型的中文标签；空串表示全部类型。 */
export function appliesToLabel(value: string | undefined): string {
  return value === "house" ? "房产" : "全部类型";
}
