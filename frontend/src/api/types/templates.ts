// 模板管理与生成响应的契约（HTTP 包装层）。
//
// 来源（与 Go 侧逐字段核对）：
//   internal/service/onboarding.go   TemplateCheckIssue / TemplateCheck
//   internal/service/templates.go    TemplateImportResult / TemplatePreviewResult /
//                                    TemplateRenderResult
//   internal/doctopdf/convert.go     Availability（转换程序可用性）
//   internal/doctopdf/defaultapp.go  DefaultApp（系统默认 .docx 程序分类）
//   internal/doctopdf/selection.go   Selection / converter.mode 生效规则
//   internal/httpapi/convertersapi.go GET /converters 与 /settings/converter 包装
//   internal/httpapi/templateapi.go  import / mapping / preview / generate 的响应包装

import type { CheckStatus } from "./common";
import type { OutputDocument, OverlayWarning } from "./documents";
import type { Template, TemplateUsage } from "./records";

// ---------- 模板占位检查 ----------

/** 模板检查问题的严重程度：error 阻断试生成，warn 仅提示。 */
export type TemplateCheckSeverity = Extract<CheckStatus, "warn" | "error">;

export interface TemplateCheckIssue {
  code: string;
  severity: TemplateCheckSeverity;
  placement_id?: string;
  field?: string;
  message: string;
  action: string;
}

/** PDF 模板标定结果与当前字段目录的只读校验（service.TemplateCheck）。 */
export interface TemplateCheck {
  template_id: string;
  name: string;
  version: number;
  placement_count: number;
  field_placements: number;
  signature_placements: number;
  seal_placements: number;
  issues: TemplateCheckIssue[];
  ok: boolean;
}

/**
 * 公章/签名框与字段框重叠超过阈值的提醒（service.PlacementOverlap）。
 * a 是公章/签名位置 id，b 是字段位置 id；保存不阻断。
 */
export interface PlacementOverlap {
  page: number;
  a: string;
  b: string;
  /** 交集面积 / 较小框面积，0–1。 */
  ratio: number;
  message: string;
}

// ---------- 导入 / 保存模板 ----------

/**
 * 导入模板或保存标定后的返回（TemplateImportResult 的 HTTP 包装）。
 * warnings 是面向用户的文本提示（例如转换器降级、字段缺失）。
 */
export interface TemplateMutationResponse {
  item: Template;
  usage: TemplateUsage;
  warnings: string[];
  /** 保存标定时发现的公章/签名框与字段框重叠提醒；只提示，不影响保存。 */
  overlaps?: PlacementOverlap[];
}

// ---------- 预览 ----------

/** 预览渲染结果；PDF 本体以 base64 返回，不落库。 */
export interface TemplatePreviewResponse {
  pdf_base64: string;
  preview_sha256: string;
  warnings: OverlayWarning[];
  page_count: number;
  sample: boolean;
  /** 样例预览时为空串。 */
  contract_id: string;
}

// ---------- 生成 ----------

/** 单份生成成功后的返回（TemplateRenderResult 的 HTTP 包装）。 */
export interface TemplateGenerateResponse {
  item: OutputDocument;
  usage: TemplateUsage;
  warnings: OverlayWarning[];
}

// ---------- 转换程序 ----------

/** 一种 Word→PDF 转换程序的可用性（doctopdf.Availability）。 */
export interface ConverterAvailability {
  name: string;
  label: string;
  available: boolean;
  detail?: string;
  hint?: string;
}

/**
 * 系统默认 .docx 程序的分类结果（doctopdf.DefaultApp）。仅 Windows 会解析
 * UserChoice → ProgId → CLSID → LocalServer32；其他平台恒为 unknown。
 */
export interface ConverterDefaultApp {
  kind: "word" | "wps" | "libreoffice" | "unknown";
  /** 显示名；known 时为 Microsoft Word / WPS Office / LibreOffice。 */
  name: string;
  prog_id?: string;
  /** 解析到的可执行文件路径。 */
  path?: string;
  /** unknown 时的原因说明。 */
  detail?: string;
}

/** 选择来源：系统默认 / 手动指定 / 唯一可用；未生效时为空串。 */
export type ConverterSelectionSource =
  | "system_default"
  | "manual"
  | "only_available"
  | "";

/**
 * GET /converters 与 GET/PUT/POST /settings/converter 的响应
 * （doctopdf.Selection 的 HTTP 包装）。
 */
export interface ConverterSelection {
  /** 三个转换程序的完整可用性列表。 */
  items: ConverterAvailability[];
  /** items 中 available=true 的机器名子集。 */
  available: string[];
  default_app: ConverterDefaultApp;
  /** 持久化模式：auto | word | wps | libreoffice。 */
  configured: string;
  /** 当前生效的转换器机器名；待选择或没有可用程序时为空串。 */
  effective: string;
  effective_label?: string;
  source: ConverterSelectionSource;
  /** true = 多个可用转换器且没有系统默认可跟随，导入前必须先选择。 */
  selection_required: boolean;
  /** 给用户看的一句说明（将使用谁 / 为什么 / 下一步）。 */
  message?: string;
}

/** PUT/POST /settings/converter 的请求体。 */
export interface ConverterSettingsInput {
  mode: string;
}
