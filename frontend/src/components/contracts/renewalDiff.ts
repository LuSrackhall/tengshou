// 续签差异计算（issue #193）：仅比较相对续签草稿预填值的用户/重算变化。
// 仅使用 import type，以便 e2e/tools/renewal-diff.test.mjs 直接由 node --test 载入。
import type { RenewalDraft } from "../../api/types";

export interface RenewalComparisonSnapshot {
  title: string;
  year: number;
  lease_start: string;
  lease_end: string;
  amount: number;
  deposit: number;
  assetIDs: string[];
}

export interface RenewalDiffItem {
  key: "amount" | "title" | "lease" | "deposit" | "assets";
  label: string;
  before: string;
  after: string;
}

function cents(value: number): number {
  return Math.round((Number(value) || 0) * 100);
}

function money(value: number): string {
  return `¥${(Number(value) || 0).toFixed(2)}`;
}

function assetIDsOf(draft: RenewalDraft): string[] {
  const fromInput = draft.input.assets?.map((item) => item.asset_id) ?? [];
  if (fromInput.length) {
    return fromInput;
  }
  const fromLegacy = draft.input.asset_id ?? "";
  if (fromLegacy) {
    return [fromLegacy];
  }
  return draft.source.assets?.map((item) => item.asset_id) ?? [];
}

/** 固有平移（标题年度替换、租期顺延）已体现在 draft.input 中，作为比较基线。 */
export function renewalDiffBaseline(draft: RenewalDraft): RenewalComparisonSnapshot {
  return {
    title: draft.input.title ?? "",
    year: draft.input.year ?? 0,
    lease_start: draft.input.lease_start ?? "",
    lease_end: draft.input.lease_end ?? "",
    amount: draft.source.amount ?? 0,
    deposit: draft.input.deposit ?? 0,
    assetIDs: assetIDsOf(draft),
  };
}

export function renewalDiffItems(
  draft: RenewalDraft,
  current: RenewalComparisonSnapshot,
): RenewalDiffItem[] {
  const baseline = renewalDiffBaseline(draft);
  const items: RenewalDiffItem[] = [];
  if (cents(baseline.amount) !== cents(current.amount)) {
    items.push({
      key: "amount",
      label: "合同金额",
      before: money(baseline.amount),
      after: money(current.amount),
    });
  }
  if (
    baseline.title !== current.title ||
    baseline.year !== current.year
  ) {
    items.push({
      key: "title",
      label: "合同名称/年度",
      before: `${baseline.title}（${baseline.year}）`,
      after: `${current.title}（${current.year}）`,
    });
  }
  if (
    baseline.lease_start !== current.lease_start ||
    baseline.lease_end !== current.lease_end
  ) {
    items.push({
      key: "lease",
      label: "租赁起止日",
      before: `${baseline.lease_start} ~ ${baseline.lease_end}`,
      after: `${current.lease_start} ~ ${current.lease_end}`,
    });
  }
  if (cents(baseline.deposit) !== cents(current.deposit)) {
    items.push({
      key: "deposit",
      label: "押金",
      before: money(baseline.deposit),
      after: money(current.deposit),
    });
  }
  const beforeAssets = baseline.assetIDs;
  const afterAssets = current.assetIDs ?? [];
  if (
    beforeAssets.length !== afterAssets.length ||
    beforeAssets.some((id, index) => id !== afterAssets[index])
  ) {
    items.push({
      key: "assets",
      label: "租赁资产",
      before: beforeAssets.join("、") || "无",
      after: afterAssets.join("、") || "无",
    });
  }
  return items;
}

export function renewalDiffPrompt(
  sourceContractNo: string,
  items: RenewalDiffItem[],
): string {
  const lines = items.map(
    (item, index) => `${index + 1}. ${item.label}：${item.before} → ${item.after}`,
  );
  return [
    `续签自 ${sourceContractNo} 相对预填内容有以下变化：`,
    ...lines,
    "确认按以上内容保存新合同吗？",
  ].join("\n");
}
