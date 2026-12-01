// 主体证件列表的前端模型与规则（te-x3jvk）。
//
// 后端真相：internal/model/party_documents.go 的内置枚举与默认类型；
// 表单把证件编辑成 0..n 行（类型 + 号码 + 主证件），提交到 PartyInput.documents。
// 档案页、合同内联新建与自助录入按同一套默认类型与主证件规则工作。
import type {
  ApiFieldError,
  Party,
  PartyDocType,
  PartyDocument,
  PartyDocumentInput,
  PartyKind,
} from "../../api/types";

export interface PartyDocTypeOption {
  value: PartyDocType;
  label: string;
}

/** 内置证件类型（顺序与后端枚举一致）。 */
export const PARTY_DOC_TYPE_OPTIONS: PartyDocTypeOption[] = [
  { value: "id_card", label: "居民身份证" },
  { value: "credit_code", label: "统一社会信用代码" },
  { value: "passport", label: "护照" },
  { value: "hk_mo_permit", label: "港澳居民来往内地通行证" },
  { value: "tw_permit", label: "台湾居民来往大陆通行证" },
  { value: "residence_permit", label: "外国人永久居留身份证" },
  { value: "military_id", label: "军官证 / 士兵证" },
  { value: "other", label: "其他证件" },
];

/** 证件类型的中文标签；未知值原样返回（读取不丢数据）。 */
export function partyDocTypeLabel(type: string): string {
  return PARTY_DOC_TYPE_OPTIONS.find((option) => option.value === type)?.label ?? type;
}

/** 档案类型的默认证件类型：个人 → 身份证，单位 → 统一社会信用代码。 */
export function defaultPartyDocType(kind: PartyKind): PartyDocType {
  return kind === "organization" ? "credit_code" : "id_card";
}

/** 表单中的一行证件（id 保留既有证件标识；新行为空串）。 */
export interface PartyDocumentRow {
  id: string;
  type: PartyDocType;
  number: string;
  primary: boolean;
}

/** 打开表单时的证件行：新档案给一条默认类型的主证件行。 */
export function partyDocumentRows(party: Party | null, kind: PartyKind): PartyDocumentRow[] {
  if (!party) {
    return [{ id: "", type: defaultPartyDocType(kind), number: "", primary: true }];
  }
  const docs = party.documents ?? [];
  if (docs.length) {
    return docs.map((doc) => ({
      id: doc.id,
      type: doc.type,
      number: doc.number,
      primary: doc.primary,
    }));
  }
  // 迁移前构造的档案可能只有派生 id_number：按默认类型补齐一行，便于继续编辑。
  if ((party.id_number ?? "").trim() !== "") {
    return [{ id: "", type: defaultPartyDocType(party.kind), number: party.id_number ?? "", primary: true }];
  }
  return [];
}

/** 已填写号码的行（空行忽略，允许用户添加后不填）。 */
export function activeDocumentRows(rows: PartyDocumentRow[]): PartyDocumentRow[] {
  return rows.filter((row) => row.number.trim() !== "");
}

/** 主证件行：优先 primary，其次第一条已填写行。 */
export function primaryDocumentRow(rows: PartyDocumentRow[]): PartyDocumentRow | null {
  const active = activeDocumentRows(rows);
  return active.find((row) => row.primary) ?? active[0] ?? null;
}

/** 表单行 → 提交用的证件列表；保证恰好一条主证件。 */
export function collectPartyDocuments(rows: PartyDocumentRow[]): PartyDocumentInput[] {
  const active = activeDocumentRows(rows);
  const primary = primaryDocumentRow(rows);
  return active.map((row) => ({
    ...(row.id ? { id: row.id } : {}),
    type: row.type,
    number: row.number.trim(),
    primary: primary === row,
  }));
}

/** 主证件号码（同时作为兼容 id_number 提交）。 */
export function primaryDocumentNumber(rows: PartyDocumentRow[]): string {
  return primaryDocumentRow(rows)?.number.trim() ?? "";
}

/**
 * 证件列表前端预校验：新建档案至少一条；至多一条主证件；
 * 同一表单内 (类型, 号码) 不重复。服务端仍会 422/409 复核。
 */
export function missingPartyDocumentErrors(
  rows: PartyDocumentRow[],
  isNew: boolean,
): ApiFieldError[] {
  const errors: ApiFieldError[] = [];
  const active = activeDocumentRows(rows);
  if (isNew && active.length === 0) {
    errors.push({ field: "documents", label: "证件号", message: "新建档案必须填写证件号" });
  }
  if (active.filter((row) => row.primary).length > 1) {
    errors.push({ field: "documents", label: "证件号", message: "只能指定一条主证件" });
  }
  const seen = new Set<string>();
  for (const row of active) {
    const key = `${row.type}\u0000${row.number.trim()}`;
    if (seen.has(key)) {
      errors.push({ field: "documents", label: "证件号", message: "同一证件类型与号码不能重复填写" });
      break;
    }
    seen.add(key);
  }
  return errors;
}

/** 档案主证件的展示文案：类型 + 号码；无证件时退回派生 id_number。 */
export function partyPrimaryDocumentText(party: Party): string {
  const docs = party.documents ?? [];
  const primary: PartyDocument | undefined = docs.find((doc) => doc.primary) ?? docs[0];
  if (primary) {
    return `${partyDocTypeLabel(primary.type)} ${primary.number}`;
  }
  return party.id_number ?? "";
}

/** 按证件类型取号（模板候选与查重提示共用）。 */
export function partyDocumentNumber(party: Party, type: string): string {
  const docs = party.documents ?? [];
  const match = docs.find((doc) => doc.type === type && doc.primary) ?? docs.find((doc) => doc.type === type);
  return match?.number ?? "";
}
