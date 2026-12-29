// settings-discovery.spec.ts 的共用 helper：API 造数、弹窗定位、字体状态
// 读取与几何小工具。所有 page.request 必传绝对地址（本仓 Playwright 配置
// 未设 use.baseURL，相对路径会抛 Invalid URL）。
import { expect, type Locator, type Page } from "@playwright/test";
import type { AppHandle } from "./app";

export const API_HEADERS = { "X-Tengshou-App": "1" };

export interface CreatedParty {
  id: string;
  name: string;
}

export interface PartySeed {
  kind: string;
  name: string;
  id_number: string;
  is_self?: boolean;
  data?: Record<string, unknown>;
}

export async function seedParty(
  page: Page,
  app: AppHandle,
  data: PartySeed,
): Promise<CreatedParty> {
  const response = await page.request.post(`${app.baseURL}/app/api/v1/parties`, {
    headers: API_HEADERS,
    data,
  });
  expect(response.ok(), `新建档案 ${data.name} 失败：HTTP ${response.status()}`).toBeTruthy();
  const payload = (await response.json()) as { item: CreatedParty };
  return payload.item;
}

/** 经 API 给档案实体建一个 in_ledger 文本字段；409 视为已存在。 */
export async function seedPartyField(
  page: Page,
  app: AppHandle,
  field: { key: string; label: string },
): Promise<void> {
  const response = await page.request.post(`${app.baseURL}/app/api/v1/fields`, {
    headers: API_HEADERS,
    data: {
      entity: "party",
      type: "text",
      key: field.key,
      label: field.label,
      in_ledger: true,
      in_template: true,
    },
  });
  expect([201, 409], `新建档案字段 ${field.key} 失败：HTTP ${response.status()}`).toContain(
    response.status(),
  );
}

export interface FontStatusPayload {
  available: boolean;
  source: string;
  source_label: string;
  path: string;
  index: number;
  name: string;
  data_fonts_dir: string;
  config_file: string;
  config_key: string;
  env_var: string;
  restart_required: boolean;
  message: string;
}

export async function fetchFontStatus(
  page: Page,
  baseURL: string,
): Promise<FontStatusPayload> {
  const response = await page.request.get(`${baseURL}/app/api/v1/settings/font`);
  expect(response.status(), "GET /app/api/v1/settings/font 应返回 200").toBe(200);
  return (await response.json()) as FontStatusPayload;
}

/** 设置页「PDF 字体」卡片根据可用态展示路径或不可用提示。 */
export async function expectPdfFontDom(
  page: Page,
  status: FontStatusPayload,
): Promise<void> {
  if (status.available) {
    await expect(page.locator("#pdfFontPath")).toHaveText(status.path);
  } else {
    await expect(page.locator("#pdfFontUnavailable")).toBeVisible();
  }
}

export function dialogByHeading(page: Page, name: string): Locator {
  return page
    .getByRole("dialog")
    .filter({ has: page.getByRole("heading", { name, exact: true }) });
}

export async function closeDialog(dialog: Locator): Promise<void> {
  await dialog.getByRole("button", { name: "取消", exact: true }).click();
  await expect(dialog).toBeHidden();
}

export async function goSettings(page: Page): Promise<void> {
  await page.locator('#tabs button[data-tab="settings"]').click();
  await expect(page.locator("#view-settings")).toHaveClass(/active/);
}

export async function goParties(page: Page): Promise<void> {
  await page.locator('#tabs button[data-tab="parties"]').click();
  await expect(page.locator("#view-parties")).toHaveClass(/active/);
}

export async function goContracts(page: Page): Promise<void> {
  await page.locator('#tabs button[data-tab="contracts"]').click();
  await expect(page.locator("#view-contracts")).toHaveClass(/active/);
}

export async function openNewContract(page: Page): Promise<Locator> {
  await goContracts(page);
  await page.locator("#newContractBtn").click();
  const dialog = dialogByHeading(page, "新建合同");
  await expect(dialog).toBeVisible();
  return dialog;
}

export async function setRememberedPartyA(
  page: Page,
  partyId: string | null,
): Promise<void> {
  await page.evaluate((id) => {
    if (id === null) {
      window.localStorage.removeItem("tengshou:contract-party-a");
    } else {
      window.localStorage.setItem("tengshou:contract-party-a", id);
    }
  }, partyId);
}

export interface Box {
  x: number;
  y: number;
  width: number;
  height: number;
}

/** 元素 box 完全落在容器可视矩形内（容差 0.5px）。 */
export function expectInside(box: Box, container: Box, label: string): void {
  expect(box.x, `${label} 左缘应在容器内`).toBeGreaterThanOrEqual(container.x - 0.5);
  expect(box.x + box.width, `${label} 右缘应在容器内`).toBeLessThanOrEqual(
    container.x + container.width + 0.5,
  );
}
