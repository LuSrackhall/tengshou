// 合同表单的客户端必填预校验（te-oirel）：与档案表单同样先在前端拦截，
// 服务端 422 仍会复核。只查字段定义里 required=true 的项目；合同编号在
// 新建时由服务端自动分配，不参与预校验。

import type { ApiFieldError, FieldDefinition } from "../../api/types";

export function missingContractRequiredFields(
  fields: FieldDefinition[],
  values: Record<string, string>,
  options: { create: boolean },
): ApiFieldError[] {
  const errors: ApiFieldError[] = [];
  for (const field of fields) {
    if (!field.required) {
      continue;
    }
    if (options.create && field.built_in && field.key === "contract_no") {
      continue;
    }
    if (String(values[field.key] ?? "").trim() !== "") {
      continue;
    }
    const message =
      field.key === "title" || field.key === "party_b" ? "不能为空" : "必填";
    errors.push({ field: field.key, label: field.label, message });
  }
  return errors;
}
