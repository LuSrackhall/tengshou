// 列表分页 E2E 造数与列表交互辅助：所有写请求走 /app/api/v1 真实接口，
// 20 路并发压缩耗时；URL 匹配统一解析 searchParams，避免编码/参数顺序误判。
import { readFile } from "node:fs/promises";
import { expect, type Page } from "@playwright/test";
import type { AppHandle } from "./app";

const API_HEADERS = { "X-Tengshou-App": "1" };
const CONCURRENCY = 20;

export function makeStamp(prefix: string): string {
  return `${prefix}${Date.now().toString(36).slice(-5)}${Math.floor(Math.random() * 1296).toString(36).padStart(2, "0")}`;
}

export function matchesListGet(
  requestUrl: string,
  method: string,
  path: string,
  query?: Record<string, string>,
): boolean {
  if (method !== "GET") return false;
  const url = new URL(requestUrl);
  if (url.pathname !== path) return false;
  if (!query) return true;
  return Object.entries(query).every(([key, value]) => {
    if (key === "q" && value === "") {
      return !url.searchParams.has("q") || url.searchParams.get("q") === "";
    }
    return url.searchParams.get(key) === value;
  });
}

async function postItem(
  page: Page,
  app: AppHandle,
  path: string,
  data: Record<string, unknown>,
): Promise<string> {
  const response = await page.request.post(`${app.baseURL}/app/api/v1${path}`, {
    headers: API_HEADERS,
    data,
  });
  expect(response.ok(), `POST ${path} 失败：${await response.text()}`).toBeTruthy();
  const payload = (await response.json()) as { item?: { id?: string } };
  return payload.item?.id ?? "";
}

export async function mapPool<T>(
  items: T[],
  worker: (item: T, index: number) => Promise<void>,
): Promise<void> {
  let cursor = 0;
  const workers = Array.from({ length: CONCURRENCY }, async () => {
    for (;;) {
      const index = cursor++;
      const item = items[index];
      if (index >= items.length || item === undefined) return;
      await worker(item, index);
    }
  });
  await Promise.all(workers);
}

export async function seedParty(
  page: Page,
  app: AppHandle,
  name: string,
  idNumber: string,
): Promise<string> {
  return postItem(page, app, "/parties", {
    kind: "person",
    name,
    id_number: idNumber,
  });
}

export async function seedContract(
  page: Page,
  app: AppHandle,
  input: { contractNo: string; partyBID: string; title?: string },
): Promise<string> {
  return postItem(page, app, "/contracts", {
    contract_no: input.contractNo,
    party_b_id: input.partyBID,
    year: 2026,
    title: input.title ?? `分页测试合同 ${input.contractNo}`,
    status: "active",
    signed_on: "2026-01-10",
    lease_start: "2026-01-15",
    lease_end: "2027-01-14",
    amount: 1200,
  });
}

export async function seedPayments(
  page: Page,
  app: AppHandle,
  contractID: string,
  count: number,
  options?: { paidOn?: string; category?: string; notePrefix?: string },
): Promise<void> {
  const indices = Array.from({ length: count }, (_, i) => i);
  await mapPool(indices, async (i) => {
    await postItem(page, app, "/payments", {
      contract_id: contractID,
      direction: "in",
      category: options?.category ?? "rent",
      paid_on: options?.paidOn ?? "2026-01-15",
      amount: 100,
      method: "银行转账",
      note: `${options?.notePrefix ?? "PG"}-${i}`,
    });
  });
}

export async function seedParties(
  page: Page,
  app: AppHandle,
  count: number,
  build: (index: number) => { name: string; idNumber: string },
): Promise<void> {
  const indices = Array.from({ length: count }, (_, i) => i);
  await mapPool(indices, async (i) => {
    const item = build(i);
    await seedParty(page, app, item.name, item.idNumber);
  });
}

export async function seedContracts(
  page: Page,
  app: AppHandle,
  partyBID: string,
  count: number,
  contractNoAt: (index: number) => string,
): Promise<void> {
  const indices = Array.from({ length: count }, (_, i) => i);
  await mapPool(indices, async (i) => {
    await seedContract(page, app, {
      contractNo: contractNoAt(i),
      partyBID,
    });
  });
}

export async function seedAssets(
  page: Page,
  app: AppHandle,
  count: number,
  nameAt: (index: number) => string,
): Promise<void> {
  const indices = Array.from({ length: count }, (_, i) => i);
  await mapPool(indices, async (i) => {
    await postItem(page, app, "/assets", { name: nameAt(i), data: {} });
  });
}

export async function gotoApp(page: Page, app: AppHandle): Promise<void> {
  await page.goto(`${app.baseURL}/app/`, { waitUntil: "domcontentloaded" });
  await page.locator("#tabs button[data-tab]").first().waitFor({ state: "visible" });
}

export async function switchToTab(page: Page, tab: string): Promise<void> {
  await page.locator(`#tabs button[data-tab="${tab}"]`).click();
  await expect(page.locator(`#view-${tab}`)).toHaveClass(/active/);
}

export async function searchList(
  page: Page,
  inputSelector: string,
  apiPath: string,
  keyword: string,
): Promise<string[]> {
  const captured: string[] = [];
  const listener = (request: { url: () => string; method: () => string }): void => {
    if (matchesListGet(request.url(), request.method(), apiPath, { q: keyword })) {
      captured.push(request.url());
    }
  };
  const responsePromise = page.waitForResponse(
    (resp) => matchesListGet(resp.url(), resp.request().method(), apiPath, { q: keyword }),
    { timeout: 30_000 },
  );
  page.on("request", listener);
  try {
    await page.locator(inputSelector).fill(keyword);
    await responsePromise;
  } finally {
    page.off("request", listener);
  }
  return captured;
}

export async function fetchTruthIDs(
  page: Page,
  app: AppHandle,
  path: string,
  query: Record<string, string>,
): Promise<Array<Record<string, unknown>>> {
  const params = new URLSearchParams(query);
  const response = await page.request.get(`${app.baseURL}/app/api/v1${path}?${params.toString()}`);
  expect(response.ok(), `GET ${path} 真值查询失败`).toBeTruthy();
  const payload = (await response.json()) as { items?: Array<Record<string, unknown>> };
  return payload.items ?? [];
}

export async function rowDataIds(page: Page, tableSelector: string): Promise<string[]> {
  const values = await page.locator(`${tableSelector} tbody tr[data-id]`).evaluateAll((rows) =>
    rows.map((row) => row.getAttribute("data-id") ?? ""),
  );
  return values;
}

export async function assertNoPageZero(page: Page, viewSelector: string): Promise<void> {
  const text = (await page.locator(viewSelector).textContent()) ?? "";
  expect(text).not.toContain("第 0 页");
  expect(text).not.toContain("第 0 /");
}

export async function expectLedgerColumnsDialogWorks(page: Page): Promise<void> {
  const button = page.locator("#contractTable thead #ledgerColumnsBtn");
  await expect(button).toBeVisible();
  await button.click();
  const dialog = page.getByRole("dialog").filter({ hasText: "台账列设置" });
  await expect(dialog).toBeVisible();
  await dialog.getByRole("button", { name: "完成" }).click();
  await expect(dialog).toBeHidden();
}

export async function seedPdfTemplate(
  page: Page,
  app: AppHandle,
  name: string,
): Promise<void> {
  const pdfBytes = await readFile(new URL("../../fixtures/template.pdf", import.meta.url));
  const response = await page.request.post(`${app.baseURL}/app/api/v1/templates/import`, {
    headers: API_HEADERS,
    data: {
      name,
      file_name: "pagination-bridge-template.pdf",
      file_base64: pdfBytes.toString("base64"),
    },
  });
  expect(response.ok(), `导入 PDF 模板失败：${await response.text()}`).toBeTruthy();
}

export function uniqueId(prefix: string, index: number): string {
  return `${prefix}${String(index).padStart(5, "0")}`;
}
