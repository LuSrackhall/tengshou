// 必填标注与新建建档规则（te-oirel）：合同表单动态字段、合同内联新建、
// 相对方 / 资产档案页共用同一套文案与规则，避免多处硬编码漂移。
//
// 服务端真相：built_in + required 的内核必填由 internal/service/fields.go
// 的 builtInRequired 维护且禁止关闭；新建相对方需要证件号由
// service.RequireIDNumber 校验，前端只做同口径提示与预校验。

import type { FieldDefinition } from "../api/types";

export interface RequiredNoteOptions {
  /** 是否新建档案/新建合同（编辑存量时证件号、合同编号不按新建规则提示）。 */
  isNew: boolean;
}

/**
 * 字段标签后的必填说明：
 *   - 合同表单新建态的合同编号 →「留空自动生成」（服务端分配，不必手填）；
 *   - 新建相对方档案的证件号 →「新建档案必填」；
 *   - 系统内核必填（built_in + required）→「系统必填·不可取消」；
 *   - 其余 required →「必填」；非必填 → 空串。
 *
 * 新建合同先于内置必填判断：合同编号是 built_in，但新建时留空即可由服务端
 * 自动分配，不能标成「不可取消」的系统必填；字段页（FieldsView）不调用本
 * 函数，contract_no 在字段页仍是 built_in + required 的系统字段。
 *
 * 新建证件号规则先于内置必填判断：证件号是 built_in，但只有新建时才必填，
 * 不能标成「不可取消」的系统必填。isNew 调用方应传入已经按建档规则抬高
 * required 的展示字段（见 PartyFormModal / InlineArchiveForm）。
 */
export function requiredNoteFor(
  field: FieldDefinition,
  options: RequiredNoteOptions,
): string {
  if (options.isNew && contractFieldAutoNumbered(field)) {
    return "留空自动生成";
  }
  if (options.isNew && partyFieldRequiredForCreate(field)) {
    return "新建档案必填";
  }
  if (field.built_in && field.required) {
    return "系统必填·不可取消";
  }
  return field.required ? "必填" : "";
}

/** 合同编号：新建合同留空时由服务端按 HT-<年>-<序号> 自动分配。 */
export function contractFieldAutoNumbered(field: FieldDefinition): boolean {
  return field.entity === "contract" && field.key === "contract_no";
}

/** 新建相对方档案时证件号必填（与服务端 service.RequireIDNumber 一致）。 */
export function partyFieldRequiredForCreate(field: FieldDefinition): boolean {
  return field.entity === "party" && field.key === "id_number";
}
