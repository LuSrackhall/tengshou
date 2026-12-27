// 已签订合同的允许脏判定：仅状态前进与终止三件套可提交；任何内容字段
// 差异都不提供保存入口（服务端 LIFE-5 会返回 409 immutable_content）。

import type { Contract, FieldDefinition } from "../../api/types";
import { statusLabel } from "../../ui/format";
import { contractControlValue, type ContractSeed } from "./form";
import { moneyWordsKey } from "./moneyWords";

const STATUS_FORWARD: Record<string, string[]> = {
  draft: ["草稿", "生效", "归档"],
  active: ["生效", "归档"],
  terminated: ["已终止", "归档"],
  archived: ["归档"],
};

export interface AllowedLifecycleDirtyOptions {
  contract: Contract | null;
  fields: FieldDefinition[];
  /** 初始化后的表单值快照（watcher 生效前的基线）。 */
  baseline: Record<string, string>;
  values: Record<string, string>;
  partyAID: string;
  partyBID: string;
  assetIDs: string[];
  deposit: number;
  terminatedOn: string;
  terminationReason: string;
  terminationNote: string;
}

function scalarDiff(baseline: Record<string, string>, values: Record<string, string>): boolean {
  for (const [key, before] of Object.entries(baseline)) {
    if (key === "status") {
      continue;
    }
    if (String(values[key] ?? "") !== before) {
      return true;
    }
  }
  return false;
}

export function hasAllowedLifecycleDirty(options: AllowedLifecycleDirtyOptions): boolean {
  const contract = options.contract;
  if (!contract || contract.status === "draft") {
    return false;
  }
  const { baseline, values, fields } = options;

  // 内容字段全量比对（含金额大写保留键），避免提供必然 409 的保存入口。
  if (scalarDiff(baseline, values)) {
    return false;
  }
  for (const field of fields) {
    if (field.type !== "money") {
      continue;
    }
    const wordsKey = moneyWordsKey(field.key);
    if (String(values[wordsKey] ?? "") !== String(baseline[wordsKey] ?? "")) {
      return false;
    }
  }
  if (
    options.partyAID !== (contract.party_a_id ?? "") ||
    options.partyBID !== (contract.party_b_id ?? "") ||
    options.deposit !== (contract.deposit ?? 0) ||
    options.assetIDs.join(",") !== (contract.assets ?? []).map((item) => item.asset_id).join(",")
  ) {
    return false;
  }

  const forward = STATUS_FORWARD[contract.status] ?? [];
  const currentLabel = statusLabel(contract.status);
  const nextLabel = String(values.status ?? "").trim();
  if (nextLabel !== currentLabel && forward.includes(nextLabel)) {
    return true;
  }
  return (
    options.terminatedOn !== (contract.terminated_on ?? "") ||
    options.terminationReason !== (contract.termination_reason ?? "") ||
    options.terminationNote !== (contract.termination_note ?? "")
  );
}

/** 初始化后的表单值快照；供 hasAllowedLifecycleDirty 作为基线。 */
export function snapshotContractValues(
  fields: FieldDefinition[],
  seed: ContractSeed | null,
  partyBName: string,
  currentYear: number | null,
  values: Record<string, string>,
): Record<string, string> {
  const snapshot: Record<string, string> = {};
  for (const field of fields) {
    snapshot[field.key] = contractControlValue(field, seed, partyBName, currentYear);
    if (field.type === "money") {
      const wordsKey = moneyWordsKey(field.key);
      const raw = seed?.data ? seed.data[wordsKey] : undefined;
      snapshot[wordsKey] = raw === null || raw === undefined ? "" : String(raw);
    }
  }
  return { ...snapshot, ...values };
}
