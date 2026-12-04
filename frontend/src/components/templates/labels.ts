// 标定位置的绑定文案与字段下拉分组：逐条对应存量 app.js 的
// templateFieldOptionsHTML / templateSealOptionsHTML / templateBindingLabel。
import type {
  FieldDefinition,
  FieldsByEntityResponse,
  Placement,
  Seal,
} from "../../api/types";
import { PARTY_DOC_TYPE_OPTIONS, partyDocTypeLabel } from "../parties/documents";

export interface FieldOption {
  value: string;
  label: string;
}

export interface FieldOptionGroup {
  label: string;
  options: FieldOption[];
}

function pushGroup(
  groups: FieldOptionGroup[],
  label: string,
  fields: FieldDefinition[],
  prefix: string,
): void {
  const options: FieldOption[] = [];
  for (const field of fields) {
    if (field.archived) {
      continue;
    }
    // 非内置的图片字段不进模板（迁移前的过滤规则）。
    if (!field.built_in && field.type === "image") {
      continue;
    }
    const key = field.built_in
      ? `${prefix}.${field.key}`
      : `${prefix}.data.${field.key}`;
    // te-x3jvk：证件号内核字段现在是主证件的派生展示，绑定文案标「主证件」。
    const suffix =
      field.built_in && field.key === "id_number" ? "（主证件）" : "";
    options.push({ value: key, label: `${label} · ${field.label}${suffix}` });
    // 金额字段额外提供「大写」虚拟绑定（te-7c5v1）；大写只支持合同侧字段。
    if (prefix === "contract" && field.type === "money") {
      options.push({ value: `${key}.words`, label: `${label} · ${field.label}（大写）` });
    }
  }
  // te-x3jvk：甲乙双方组内提供按证件类型取号的候选，以及负责人姓名 / 证件。
  if (prefix === "party_a" || prefix === "party_b") {
    for (const doc of PARTY_DOC_TYPE_OPTIONS) {
      options.push({ value: `${prefix}.doc.${doc.value}`, label: `${label} · 证件：${doc.label}` });
    }
    options.push({ value: `${prefix}.rep.name`, label: `${label} · 负责人：姓名` });
    for (const doc of PARTY_DOC_TYPE_OPTIONS) {
      options.push({
        value: `${prefix}.rep.doc.${doc.value}`,
        label: `${label} · 负责人证件：${doc.label}`,
      });
    }
  }
  if (options.length) {
    groups.push({ label, options });
  }
}

/** 资产档案不在字段定义里：合同正文可直接引用房产占位符。 */
const ASSET_OPTIONS: FieldOption[] = [
  { value: "contract.asset_name", label: "资产 · 房产名称" },
  { value: "contract.asset_address", label: "资产 · 房产地址" },
  { value: "contract.asset_room_no", label: "资产 · 房号" },
  { value: "contract.asset_area", label: "资产 · 面积（㎡）" },
  { value: "contract.assets", label: "资产 · 资产清单" },
];

const ASSET_BINDING_LABELS: Record<string, string> = {
  "contract.asset_name": "房产名称",
  "contract.asset_address": "房产地址",
  "contract.asset_room_no": "房号",
  "contract.asset_area": "面积（㎡）",
  "contract.assets": "资产清单",
};

/** 押金是合同内核变量，不来自字段定义（te-f59io）。 */
const CONTRACT_VARIABLE_OPTIONS: FieldOption[] = [
  { value: "contract.deposit", label: "合同 · 押金" },
];

/** 字段下拉分组：合同 / 甲方 / 乙方 / 资产；顺序与 optgroup 输出一致。 */
export function fieldOptionGroups(
  fields: FieldsByEntityResponse,
): FieldOptionGroup[] {
  const groups: FieldOptionGroup[] = [];
  pushGroup(groups, "合同", fields.contract, "contract");
  const contractGroup = groups.find((group) => group.label === "合同");
  if (contractGroup) {
    contractGroup.options.push(...CONTRACT_VARIABLE_OPTIONS);
  } else {
    groups.push({ label: "合同", options: [...CONTRACT_VARIABLE_OPTIONS] });
  }
  if (ASSET_OPTIONS.length) {
    groups.push({ label: "资产", options: ASSET_OPTIONS });
  }
  pushGroup(groups, "甲方", fields.party, "party_a");
  pushGroup(groups, "乙方", fields.party, "party_b");
  return groups;
}

/** 公章下拉文案；已关联单位的追加后缀与迁移前一致。 */
export function sealOptionLabel(seal: Seal): string {
  return `${seal.name}${seal.party_id ? "（已关联单位）" : ""}`;
}

function roleLabel(prefix: string): string {
  if (prefix === "party_a") {
    return "甲方";
  }
  if (prefix === "party_b") {
    return "乙方";
  }
  return "合同";
}

/** 标定框与列表里显示的绑定文案。 */
export function bindingLabel(
  placement: Placement,
  fields: FieldsByEntityResponse,
  seals: Seal[],
): string {
  if (placement.type === "signature") {
    return `签名 · ${placement.party === "party_a" ? "甲方" : "乙方"}`;
  }
  if (placement.type === "seal") {
    if (placement.seal_mode === "seal" && placement.seal_id) {
      const seal = seals.find((item) => item.id === placement.seal_id);
      return `公章 · ${seal ? seal.name : "指定图片"}`;
    }
    const party =
      placement.party === "party_a"
        ? "（甲方）"
        : placement.party === "party_b"
          ? "（乙方）"
          : "";
    return `公章 · 合同关联/单位公章${party}`;
  }
  const key = placement.field ?? "";
  if (ASSET_BINDING_LABELS[key]) {
    return `资产 · ${ASSET_BINDING_LABELS[key]}`;
  }
  if (key === "contract.deposit") {
    return "合同 · 押金";
  }
  // te-x3jvk：证件类型化绑定与负责人绑定的显示文案。
  if (key.startsWith("party_a.") || key.startsWith("party_b.")) {
    const role = key.startsWith("party_a.") ? "甲方" : "乙方";
    const rest = key.slice("party_a.".length);
    if (rest === "rep.name") {
      return `${role} · 负责人：姓名`;
    }
    if (rest.startsWith("rep.doc.")) {
      return `${role} · 负责人证件：${partyDocTypeLabel(rest.slice("rep.doc.".length))}`;
    }
    if (rest.startsWith("doc.")) {
      return `${role} · 证件：${partyDocTypeLabel(rest.slice("doc.".length))}`;
    }
  }
  // 金额大写虚拟绑定（te-7c5v1）：文案按字段名加「（大写）」后缀。
  const isWords = key.endsWith(".words");
  const baseKey = isWords ? key.slice(0, -".words".length) : key;
  const prefix = baseKey.split(".")[0] ?? "";
  const dataKey = baseKey.includes(".data.")
    ? (baseKey.split(".data.")[1] ?? "")
    : (baseKey.split(".")[1] ?? "");
  const list = prefix === "contract" ? fields.contract : fields.party;
  const field = list.find((item) => item.key === dataKey);
  const suffix = isWords ? "（大写）" : "";
  return `${roleLabel(prefix)} · ${field ? `${field.label}${suffix}` : key}`;
}
