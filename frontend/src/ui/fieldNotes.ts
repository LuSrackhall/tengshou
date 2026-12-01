// 必填标注与新建建档规则（te-oirel）：合同表单动态字段、合同内联新建、
// 相对方 / 资产档案页共用同一套文案与规则，避免多处硬编码漂移。
//
// 服务端真相：built_in + required 的内核必填由 internal/service/fields.go
// 的 builtInRequired 维护且禁止关闭；新建相对方需要证件号由
// service.RequireIDNumber 校验，前端只做同口径提示与预校验。

import type { FieldDefinition } from "../api/types";

export interface RequiredNoteOptions {
  /** 是否新建档案（编辑存量档案时证件号不按建档规则必填）。 */
  isNew: boolean;
}

/**
 * 字段标签后的必填说明：
 *   - 新建相对方档案的证件号 →「新建档案必填」；
 *   - 系统内核必填（built_in + required）→「系统必填·不可取消」；
 *   - 其余 required →「必填」；非必填 → 空串。
 *
 * 新建证件号规则先于内置必填判断：证件号是 built_in，但只有新建时才必填，
 * 不能标成「不可取消」的系统必填。isNew 调用方应传入已经按建档规则抬高
 * required 的展示字段（见 PartyFormModal / InlineArchiveForm）。
 */
export function requiredNoteFor(
  field: FieldDefinition,
  options: RequiredNoteOptions,
): string {
  if (options.isNew && partyFieldRequiredForCreate(field)) {
    return "新建档案必填";
  }
  if (field.built_in && field.required) {
    return "系统必填·不可取消";
  }
  return field.required ? "必填" : "";
}

/** 新建相对方档案时证件号必填（与服务端 service.RequireIDNumber 一致）。 */
export function partyFieldRequiredForCreate(field: FieldDefinition): boolean {
  return field.entity === "party" && field.key === "id_number";
}
