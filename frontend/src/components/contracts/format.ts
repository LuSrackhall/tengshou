// 合同域的展示格式化：共享函数已集中到 ui/format，这里重导出原有名字并
// 保留本域专用的单元格/占位逻辑；文案与格式不变。

import type {
  Contract,
  DocumentKind,
  DocumentStatus,
  FieldDefinition,
  Party,
} from "../../api/types";
import {
  daysRemainingText,
  daysUrgency,
  formatDynamic,
  money,
  statusLabel,
  type DaysUrgency,
} from "../../ui/format";

export { formatDynamic, money, statusLabel };

/** 相对方名称回显；找不到时按迁移前的行为返回空串。 */
export function partyName(parties: Party[], id: string | undefined): string {
  if (!id) {
    return "";
  }
  const party = parties.find((item) => item.id === id);
  return party ? party.name : "";
}

/** 生成类型标签（app.js generationKindLabel）。 */
export function generationKindLabel(kind: DocumentKind): string {
  return kind === "regenerate" ? "整改重出" : "初次生成";
}

/** 生成状态标签（app.js generationStatusLabel）。 */
export function generationStatusLabel(status: DocumentStatus): string {
  return status === "failed" ? "失败" : "成功";
}

/** 生成记录的内容版本摘要（app.js shortDigest）。 */
export function shortDigest(sha: string | undefined): string {
  return String(sha ?? "").slice(0, 12);
}

/** 台账单元格：内核列走一级字段，其余（合同类型等普通字段）读 data。 */
export interface ContractCellValue {
  text: string;
  mono?: boolean;
  money?: boolean;
  wrap?: boolean;
  /** 相对方名称：台账里允许换行，避免长名字挤掉其他列。 */
  party?: boolean;
  /** 金额由资产租金自动计算（台账里加「自动」角标）。 */
  auto?: boolean;
  badge?: string;
  /** 剩余天数（COUNT-2）的紧急度；仅在「剩余天数」列出现。 */
  days?: DaysUrgency;
}

export function contractFieldValue(
  contract: Contract,
  field: FieldDefinition,
  parties: Party[],
): ContractCellValue {
  switch (field.key) {
    case "contract_no":
      return { text: contract.contract_no, mono: true };
    case "year":
      return { text: String(contract.year || "") };
    case "title":
      return { text: contract.title, wrap: true };
    case "party_b":
      return { text: partyName(parties, contract.party_b_id) || "—", party: true };
    case "amount":
      return {
        text: money(contract.amount),
        money: true,
        auto: contract.pricing_mode === "assets",
      };
    case "signed_on":
      return { text: contract.signed_on || "—" };
    case "lease_start":
      return { text: contract.lease_start || "—" };
    case "lease_end":
      return { text: contract.lease_end || "—" };
    case "days_remaining":
      // 派生只读列（S3）：生效合同显示倒计时数值，其余显示占位符；
      // 数字按紧急度着色（正常 / 临近 / 逾期），不拼长文案。
      return {
        text: daysRemainingText(contract.days_remaining),
        days: daysUrgency(contract.days_remaining),
      };
    case "status":
      return { badge: contract.status, text: statusLabel(contract.status) };
  }
  const value = contract.data ? contract.data[field.key] : null;
  return { text: formatDynamic(field, value) };
}

/**
 * 合同表单里的模板占位提示（app.js templateHint 的 code 部分）。
 * 只有出现在模板里的合同字段才展示；其余返回空串。普通字段（合同类型等）
 * 一律走 .Data.<key> 占位。
 */
export function templateHintCode(field: FieldDefinition): string {
  if (!field.in_template || field.entity !== "contract") {
    return "";
  }
  const core: Record<string, string> = {
    contract_no: ".Contract.ContractNo",
    year: ".Contract.Year",
    title: ".Contract.Title",
    amount: ".Contract.Amount",
    signed_on: ".Contract.SignedOn",
    lease_start: ".Contract.LeaseStart",
    lease_end: ".Contract.LeaseEnd",
    status: ".Contract.Status",
  };
  if (core[field.key]) {
    return `{{${core[field.key]}}}`;
  }
  if (field.key === "party_b") {
    return "{{.PartyB.Name}}";
  }
  return `{{.Data.${field.key}}}`;
}
