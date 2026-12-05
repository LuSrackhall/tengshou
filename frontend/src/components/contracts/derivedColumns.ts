// 合同台账的派生列（S3 / REQ-006 COUNT-2）：「剩余天数」不是字段定义，而是
// 服务端按租期派生的只读数值列（生效合同 = 到期日 − 今天，逐日递减）。
// 为让它参与「列设置」的本机可见性偏好（默认勾选、用户可自行隐藏），这里
// 合成一个 FieldDefinition 形状的列描述，插在「租赁到期日」之后；单元格
// 由 format.ts 的 contractFieldValue 特判渲染，表单/模板/Excel 均不使用。

import type { FieldDefinition } from "../../api/types";

export const DAYS_REMAINING_KEY = "days_remaining";

const DAYS_REMAINING_COLUMN: FieldDefinition = {
  id: "derived_days_remaining",
  entity: "contract",
  key: DAYS_REMAINING_KEY,
  label: "剩余天数",
  type: "number",
  required: false,
  options: [],
  in_ledger: true,
  in_template: false,
  built_in: false,
  archived: false,
  sort_order: 75,
  note: "只读：生效合同的租赁到期日 − 今天；到期当天为 0，已过期为负数",
  created_at: "",
  updated_at: "",
};

/** 把派生列并入台账字段：紧跟「租赁到期日」，缺该列时追加在末尾。 */
export function withDerivedLedgerFields(fields: FieldDefinition[]): FieldDefinition[] {
  if (fields.some((field) => field.key === DAYS_REMAINING_KEY)) {
    return fields;
  }
  const leaseEndIndex = fields.findIndex((field) => field.key === "lease_end");
  if (leaseEndIndex === -1) {
    return [...fields, DAYS_REMAINING_COLUMN];
  }
  return [
    ...fields.slice(0, leaseEndIndex + 1),
    DAYS_REMAINING_COLUMN,
    ...fields.slice(leaseEndIndex + 1),
  ];
}
