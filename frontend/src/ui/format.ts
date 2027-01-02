// 各域（变更记录、数据安全、设置、合同/相对方审计历史等）共用的展示格式化。
// 与迁移前 app.js 的同名逻辑逐字一致：只换渲染框架，不改文案与格式。

import type { ChangeLog, FieldDefinition, PartyKind } from "../api/types";

export const ENTITY_LABELS: Record<string, string> = {
  contract: "合同",
  party: "相对方",
  asset: "房产",
  field: "字段",
  seal: "公章",
  template: "模板",
  signature: "签名",
  backup: "备份",
  settings: "设置",
  import: "导入",
  migration: "迁移",
  payment: "收款",
  bill: "账单",
};

export const ACTION_LABELS: Record<string, string> = {
  create: "新建",
  update: "修改",
  delete: "删除",
  archive: "归档",
  import: "导入",
  export: "导出",
  restore: "恢复",
  generate: "生成",
};

/** MCP 写入使用的操作者标识（service.MCPActor）。 */
export const MCP_ACTOR = "tengshou-mcp";

export function isAgentActor(actor: string): boolean {
  return actor === MCP_ACTOR;
}

export function isAgentEntry(entry: ChangeLog): boolean {
  return isAgentActor(entry.actor);
}

export function actorLabel(actor: string): string {
  return isAgentActor(actor) ? "Agent（MCP）" : "人工";
}

/** 与 app.js fmtDate 一致：无效日期原样返回。 */
export function fmtDate(iso: string | undefined): string {
  if (!iso) {
    return "";
  }
  const date = new Date(iso);
  if (Number.isNaN(date.getTime())) {
    return iso;
  }
  return date.toLocaleString("zh-CN", { hour12: false });
}

// 以下展示格式化原在各域 format.ts 逐字重复，集中于此作为唯一事实源；
// 与迁移前 app.js 的同名逻辑逐字一致（不改文案与格式）。

export function statusLabel(status: string): string {
  switch (status) {
    case "active":
      return "生效";
    case "terminated":
      return "已终止";
    case "archived":
      return "归档";
    default:
      return "草稿";
  }
}

/** statusLabel 的反向映射：表单中文标签 → 机器态（.badge 配色 class）；未知标签回落 draft。 */
export function statusValueFromLabel(label: string): string {
  switch (label) {
    case "生效":
      return "active";
    case "已终止":
      return "terminated";
    case "归档":
      return "archived";
    case "草稿":
      return "draft";
    default:
      return "draft";
  }
}

/** 终止原因展示（service.TerminationReasonLabel）。 */
export function terminationReasonLabel(reason: string | undefined): string {
  switch (reason) {
    case "early":
      return "提前退租";
    case "void":
      return "作废";
    case "renewal":
      return "续签";
    case "other":
      return "其他";
    default:
      return "—";
  }
}

export function kindLabel(kind: PartyKind | string): string {
  return kind === "organization" ? "单位" : "个人";
}

export function money(value: unknown): string {
  const amount = Number(value || 0);
  return (
    "¥" +
    amount.toLocaleString("zh-CN", {
      minimumFractionDigits: 2,
      maximumFractionDigits: 2,
    })
  );
}

/** 动态字段值展示（app.js formatDynamic）。 */
export function formatDynamic(field: FieldDefinition, value: unknown): string {
  if (value === null || value === undefined || value === "") {
    return "—";
  }
  switch (field.type) {
    case "money":
      return money(value);
    case "number":
      return Number(value).toLocaleString("zh-CN", { maximumFractionDigits: 6 });
    case "bool":
      return value === true ? "是" : value === false ? "否" : String(value);
    default:
      return String(value);
  }
}

/** 剩余天数的紧急度（REQ-006 COUNT-4）：正常 / 临近（≤7 天）/ 逾期。 */
export type DaysUrgency = "normal" | "soon" | "overdue";

export function daysUrgency(days: number | undefined): DaysUrgency {
  if (days === undefined) {
    return "normal";
  }
  if (days < 0) {
    return "overdue";
  }
  if (days <= 7) {
    return "soon";
  }
  return "normal";
}

/**
 * 剩余天数数值文案（COUNT-2：365、364、……、0、-1 的数值列，不拼长句）。
 * 缺省（非生效合同 / 无到期日 / 空置资产）显示占位符。
 */
export function daysRemainingText(days: number | undefined): string {
  return days === undefined ? "—" : String(days);
}

/**
 * 字节大小的可读文案（与 Go internal/service/backup.go 的 humanSize 口径一致）：
 * 小于 1024 显示「N B」，否则按 1024 递进用 "KMGTPE" 序列保留 1 位小数。
 */
export function humanSize(bytes: number): string {
  const unit = 1024;
  if (bytes < unit) {
    return `${bytes} B`;
  }
  let div = unit;
  let exp = 0;
  for (let m = Math.floor(bytes / unit); m >= unit; m = Math.floor(m / unit)) {
    div *= unit;
    exp += 1;
  }
  exp = Math.min(exp, "KMGTPE".length - 1);
  return `${(bytes / div).toFixed(1)} ${"KMGTPE"[exp]}B`;
}
