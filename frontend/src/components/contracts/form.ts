// 合同表单的取值与提交，逐条对应存量 app.js 的
// contractControlValue / collectContractInput / openContractCreateForm 的 seed 构造：
//   - 控件值统一按字符串处理（input / textarea / select 的 value 语义）；
//   - 新建时内置「年度」取当前年度、「状态」默认草稿；
//   - 续签草稿：带出原合同值，编号/日期/状态重置（REUSE-7 语义不变）；
//   - 提交：内核字段直接映射到一级字段，其余普通字段（合同类型等）进 data，
//     空串照旧提交。

import type {
  ContractInput,
  ContractPricingMode,
  FieldDefinition,
  RenewalDraft,
  TerminationReason,
} from "../../api/types";
import { statusLabel } from "./format";
import { moneyWordsKey } from "./moneyWords";

/** 表单初值与提交所需的合同片段；Contract 与续签草稿都满足。 */
export interface ContractSeed {
  contract_no?: string;
  year?: number;
  title?: string;
  party_a_id?: string;
  party_b_id?: string;
  asset_id?: string;
  /** 合同资产关联（S2）；编辑时用于带出已选资产。 */
  assets?: Array<{ asset_id: string }>;
  template_id?: string;
  amount?: number;
  /** 押金（元，S2）；不进入合同金额。 */
  deposit?: number;
  /** 计价方式（S2）：manual 手工金额 / assets 按资产自动计价。 */
  pricing_mode?: ContractPricingMode;
  signed_on?: string;
  lease_start?: string;
  lease_end?: string;
  status?: string;
  terminated_on?: string;
  termination_reason?: string;
  termination_note?: string;
  data?: Record<string, unknown>;
}

/** 续签草稿 → 新建表单的 seed（与 app.js openContractCreateForm 一致）。 */
export function renewalSeed(draft: RenewalDraft): ContractSeed {
  const input = draft.input;
  return {
    contract_no: "",
    year: input.year,
    title: input.title,
    party_a_id: input.party_a_id ?? "",
    party_b_id: input.party_b_id ?? "",
    asset_id: input.asset_id ?? "",
    // S2.6：续签带出全部资产与押金；租期与签订日期由服务端按上年顺延/
    // 今天预填，打开后可改。
    assets: input.assets ?? [],
    deposit: input.deposit ?? 0,
    template_id: input.template_id ?? "",
    amount: input.amount ?? 0,
    signed_on: input.signed_on ?? "",
    lease_start: input.lease_start ?? "",
    lease_end: input.lease_end ?? "",
    status: "draft",
    data: input.data ?? {},
  };
}

/** 存储值（bool 为 true/false）转成 select 能匹配的「是 / 否」。 */
function rawToControlValue(field: FieldDefinition, value: unknown): string {
  if (value === null || value === undefined) {
    return "";
  }
  if (field.type === "bool") {
    if (value === true || value === "是") {
      return "是";
    }
    if (value === false || value === "否") {
      return "否";
    }
    return "";
  }
  return String(value);
}

/** 编辑/新建时的控件初始值（app.js contractControlValue）。 */
export function contractControlValue(
  field: FieldDefinition,
  seed: ContractSeed | null,
  partyBName: string,
  currentYear: number | null,
): string {
  if (!seed) {
    if (field.built_in) {
      if (field.key === "year") {
        return currentYear === null ? "" : String(currentYear);
      }
      if (field.key === "status") {
        return "草稿";
      }
      if (field.key === "party_b") {
        return partyBName || "";
      }
      return field.default_value ?? "";
    }
    return field.default_value ?? "";
  }
  switch (field.key) {
    case "contract_no":
      return seed.contract_no ?? "";
    case "year":
      return seed.year === undefined ? "" : String(seed.year);
    case "title":
      return seed.title ?? "";
    case "party_b":
      return partyBName || "";
    case "amount":
      // 与迁移前 contract.amount || "" 一致：0 也回填空串（审计 RR-1）。
      return seed.amount ? String(seed.amount) : "";
    case "signed_on":
      return seed.signed_on ?? "";
    case "lease_start":
      return seed.lease_start ?? "";
    case "lease_end":
      return seed.lease_end ?? "";
    case "status":
      return statusLabel(seed.status ?? "");
  }
  return rawToControlValue(field, seed.data ? seed.data[field.key] : undefined);
}

/** 打开表单时补充尚无值的字段；已有输入保持不变。 */
export function syncContractValues(
  values: Record<string, string>,
  fields: FieldDefinition[],
  seed: ContractSeed | null,
  partyBName: string,
  currentYear: number | null,
): void {
  for (const field of fields) {
    if (!(field.key in values)) {
      values[field.key] = contractControlValue(field, seed, partyBName, currentYear);
    }
  }
}

/**
 * 金额字段的大写覆盖值初始化（te-7c5v1）：编辑/续签时从 seed.data 的保留键
 * 带出，新建时为空串（自动大写）。与字段值共用 values，提交时一并写回。
 */
export function syncWordsValues(
  values: Record<string, string>,
  fields: FieldDefinition[],
  seed: ContractSeed | null,
): void {
  for (const field of fields) {
    if (field.type !== "money") {
      continue;
    }
    const key = moneyWordsKey(field.key);
    if (key in values) {
      continue;
    }
    const raw = seed?.data ? seed.data[key] : undefined;
    values[key] = raw === null || raw === undefined ? "" : String(raw);
  }
}

/** collectContractInput 的选档/终止扩展：非字段定义驱动的值在这里汇入。 */
export interface ContractInputExtras {
  partyAID: string;
  partyBID: string;
  partyBName: string;
  /** 已选资产（按选择顺序，S2）；第一件作为 asset_id 兼容镜像。 */
  assetIDs: string[];
  /** 兼容单值入口（旧调用方）；assetIDs 为空时回退。 */
  assetID?: string;
  /** 押金（元，S2）；0 为默认。 */
  deposit: number;
  /** 新建合同的计价口径（续签提交来源口径）；undefined 时不发送该字段。 */
  pricingMode?: ContractPricingMode;
  terminatedOn?: string;
  terminationReason?: string;
  terminationNote?: string;
  renewalTerminationConfirm?: boolean;
}

/**
 * 表单值转 ContractInput（app.js collectContractInput）。
 * party_a_id 取合同表单的「甲方（本方）」下拉，为空时回退 seed；
 * template_id 沿用 seed；party_b 名称与档案一致时才回填 party_b_id。
 */
export function collectContractInput(
  fields: FieldDefinition[],
  values: Record<string, string>,
  seed: ContractSeed | null,
  extras: ContractInputExtras,
): ContractInput {
  const firstAssetID = extras.assetIDs[0] ?? extras.assetID ?? seed?.asset_id ?? "";
  const input: ContractInput = {
    data: {},
    party_a_id: extras.partyAID || seed?.party_a_id || "",
    asset_id: firstAssetID,
    assets: extras.assetIDs.map((id) => ({ asset_id: id })),
    deposit: Number.isFinite(extras.deposit) && extras.deposit > 0 ? extras.deposit : 0,
    template_id: seed?.template_id ?? "",
    year: 0,
    title: "",
  };
  const data: Record<string, unknown> = {};
  for (const field of fields) {
    const value = (values[field.key] ?? "").trim();
    if (field.type === "money") {
      // 金额字段始终提交大写覆盖键（te-7c5v1）：空串表示恢复自动大写，
      // 由服务端删除保留键；保留键不是字段定义，不新增台账列。
      data[moneyWordsKey(field.key)] = (values[moneyWordsKey(field.key)] ?? "").trim();
    }
    if (!field.built_in) {
      data[field.key] = value;
      continue;
    }
    switch (field.key) {
      case "contract_no":
        input.contract_no = value;
        break;
      case "year":
        input.year = Number(value) || 0;
        break;
      case "title":
        input.title = value;
        break;
      case "party_b":
        input.party_b = value;
        break;
      case "amount":
        input.amount = Number(value) || 0;
        break;
      case "signed_on":
        input.signed_on = value;
        break;
      case "lease_start":
        input.lease_start = value;
        break;
      case "lease_end":
        input.lease_end = value;
        break;
      case "status":
        input.status = value as ContractInput["status"];
        break;
    }
  }
  input.data = data;
  if (extras.partyBID && input.party_b && input.party_b === extras.partyBName) {
    input.party_b_id = extras.partyBID;
  }
  if (extras.terminatedOn !== undefined) {
    input.terminated_on = extras.terminatedOn.trim();
  }
  if (extras.terminationReason !== undefined) {
    input.termination_reason = extras.terminationReason
      ? (extras.terminationReason as TerminationReason)
      : undefined;
  }
  if (extras.terminationNote !== undefined) {
    input.termination_note = extras.terminationNote.trim();
  }
  if (extras.renewalTerminationConfirm) {
    input.renewal_termination_confirm = true;
  }
  if (extras.pricingMode !== undefined) {
    input.pricing_mode = extras.pricingMode;
  }
  return input;
}
