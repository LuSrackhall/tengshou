// 合同只读详情的摘要指标（issue #261）：由详情权威 Contract 与关联档案派生，
// 契约类型仍由 api/types 给出；空值统一显示「—」，绝不渲染 undefined/NaN/¥0.00。
import type { Contract, ContractDetail, FieldDefinition, Party } from "../../api/types";
import { money, statusLabel } from "./format";

const CORE_KEYS = new Set([
  "contract_no",
  "title",
  "status",
  "signed_on",
  "lease_start",
  "lease_end",
  "amount",
  "pricing_mode",
  "deposit",
  "party_a_id",
  "party_b_id",
  "expiry_state",
  "terminated_on",
  "termination_reason",
  "termination_note",
]);

export interface DetailSummary {
  display: Contract;
  statusText: string;
  signedOn: string;
  title: string;
  leaseText: string;
  amountText: string;
  amountAuto: boolean;
  partyAName: string;
  partyBName: string;
  assetNames: string[];
  assetText: string;
  depositText: string;
  expiryText: string;
  extraFields: FieldDefinition[];
}

export function buildDetailSummary(
  contract: Contract,
  detail: ContractDetail | null,
  fields: FieldDefinition[],
  parties: Party[],
): DetailSummary {
  const display = detail?.contract ?? contract;
  const assetNames: string[] = [];
  for (const asset of detail?.assets ?? []) {
    if (asset.name) {
      assetNames.push(asset.name);
    }
  }
  if (!assetNames.length && detail?.asset?.name) {
    assetNames.push(detail.asset.name);
  }
  if (!assetNames.length) {
    for (const link of display.assets ?? []) {
      const name = link.asset_name || link.asset?.name || "";
      if (name) {
        assetNames.push(name);
      }
    }
  }
  return {
    display,
    statusText: statusLabel(display.status),
    signedOn: display.signed_on || "—",
    title: display.title || "—",
    leaseText: `${display.lease_start || "—"} ~ ${display.lease_end || "—"}`,
    amountText: display.amount == null ? "—" : money(display.amount),
    amountAuto: display.pricing_mode === "assets",
    partyAName: detail?.party_a?.name || "—",
    partyBName:
      detail?.party_b?.name ||
      parties.find((party) => party.id === display.party_b_id)?.name ||
      "—",
    assetNames,
    assetText: assetNames.length ? assetNames.join("、") : "—",
    depositText: display.deposit == null ? "—" : money(display.deposit),
    expiryText:
      display.expiry_state === "expired"
        ? "已到期未续签"
        : display.expiry_state === "expiring"
          ? "即将到期"
          : "",
    extraFields: fields.filter(
      (field) =>
        !CORE_KEYS.has(field.key) &&
        field.entity === "contract" &&
        (field.in_template || field.key !== ""),
    ),
  };
}
