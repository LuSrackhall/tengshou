// 转换器预检与选择（te-yyv8d）：场景 C 的「确认 Word → PDF 转换器可用」步骤。
//
// 产品默认跟随系统 .docx 默认程序；多个可用且无法跟随时会进入「待用户选择」
// （selection_required），此时验收脚本按用户路径在设置里保存一次选择。CI 只装
// LibreOffice，固定走「唯一可用」，不应出现待选择。
import type { Page } from "@playwright/test";

export interface ConverterItem {
  name?: string;
  label?: string;
  available?: boolean;
  detail?: string;
}

export interface ConverterDefaultApp {
  kind?: string;
  name?: string;
  detail?: string;
}

/** GET /converters 与 /settings/converter 的响应子集。 */
export interface ConverterSelectionPayload {
  items?: ConverterItem[];
  available?: string[];
  configured?: string;
  effective?: string;
  effective_label?: string;
  source?: string;
  selection_required?: boolean;
  default_app?: ConverterDefaultApp;
  message?: string;
}

/** 读取转换器选择结果（不写配置）。 */
export async function readConverterSelection(
  page: Page,
  baseURL: string,
): Promise<ConverterSelectionPayload> {
  const response = await page.request.get(`${baseURL}/app/api/v1/converters`);
  if (!response.ok()) {
    throw new Error(
      `读取转换器状态失败：HTTP ${response.status()} ${await response.text()}`,
    );
  }
  return (await response.json()) as ConverterSelectionPayload;
}

/** 保存转换器选择，返回刷新后的选择结果（含 effective / selection_required）。 */
export async function saveConverterMode(
  page: Page,
  baseURL: string,
  mode: string,
): Promise<ConverterSelectionPayload> {
  const response = await page.request.post(
    `${baseURL}/app/api/v1/settings/converter`,
    { headers: { "X-Tengshou-App": "1" }, data: { mode } },
  );
  if (!response.ok()) {
    throw new Error(
      `保存转换器选择失败：HTTP ${response.status()} ${await response.text()}`,
    );
  }
  return (await response.json()) as ConverterSelectionPayload;
}

/** 如实描述转换器 API 的返回。Word / WPS 的 available 来自真实 COM 注册探测
 * （Windows 上解析 Word.Application / KWPS.Application 的 LocalServer32），
 * LibreOffice 来自可执行文件探测；不可用时附带原因。 */
export function describeConverters(items: ConverterItem[]): string {
  return items
    .map((item) => {
      const label = item.label ?? item.name ?? "未知转换器";
      if (!item.available) {
        return `${label}：不可用${item.detail ? `（${item.detail}）` : ""}`;
      }
      return `${label}：可用${item.detail ? `（${item.detail}）` : ""}`;
    })
    .join("；");
}

/** 系统默认 .docx 程序的可读描述（unknown 时带原因）。 */
export function describeDefaultApp(app: ConverterDefaultApp | undefined): string {
  if (!app || !app.kind || app.kind === "unknown") {
    return `未知${app?.detail ? `（${app.detail}）` : ""}`;
  }
  return `${app.name ?? app.kind}${app.detail ? `（${app.detail}）` : ""}`;
}

/** 模板详情的 converter 字段 → 报告里的中文名称。 */
export function converterNameLabel(name: string): string {
  switch (name) {
    case "word":
      return "Microsoft Word";
    case "wps":
      return "WPS Office";
    case "libreoffice":
      return "LibreOffice";
    case "pdf":
      return "PDF 直接导入";
    default:
      return name || "未知";
  }
}
