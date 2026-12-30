// 合同台账局部搜索 E2E 公共辅助（从 contract-ledger-search.spec.ts 原样迁出，
// 用于守住单文件 ≤600 行预算）：造数、打开台账、实时追赶等待与请求门控。
import { expect, type Locator, type Page } from "@playwright/test";
import type { AppHandle } from "./app";
import { gotoApp, makeStamp, matchesListGet, seedParty, switchToTab } from "./pagination-seed";

const API_HEADERS = { "X-Tengshou-App": "1" };
export const CONTRACTS_PATH = "/app/api/v1/contracts";
export const ROUTE_GLOB = "**/app/api/v1/contracts?*";

export async function fetchCurrentYear(page: Page, app: AppHandle): Promise<number> {
  const response = await page.request.get(`${app.baseURL}/app/api/v1/bootstrap`);
  expect(response.ok(), "读取 bootstrap 失败").toBeTruthy();
  const payload = (await response.json()) as { current_year?: number };
  expect(typeof payload.current_year, "bootstrap 缺少 current_year").toBe("number");
  return payload.current_year as number;
}

interface SeedContractInput {
  contractNo: string;
  partyBID: string;
  year: number;
  title?: string;
  status?: string;
}

export async function seedContractWithYear(
  page: Page,
  app: AppHandle,
  input: SeedContractInput,
): Promise<string> {
  const response = await page.request.post(`${app.baseURL}${CONTRACTS_PATH}`, {
    headers: API_HEADERS,
    data: {
      contract_no: input.contractNo, party_b_id: input.partyBID, year: input.year,
      title: input.title ?? `搜索测试合同 ${input.contractNo}`, status: input.status ?? "active",
      signed_on: `${input.year}-01-10`, lease_start: `${input.year}-01-15`,
      lease_end: `${input.year + 1}-01-14`, amount: 1200,
    },
  });
  expect(response.ok(), `POST /contracts 失败：${await response.text()}`).toBeTruthy();
  const id = ((await response.json()) as { item?: { id?: string } }).item?.id ?? "";
  expect(id, "POST /contracts 未返回合同 id").not.toBe("");
  return id;
}

export async function openSeededLedger(page: Page, app: AppHandle, anchor: Locator): Promise<void> {
  await gotoApp(page, app);
  await switchToTab(page, "contracts");
  await expect(anchor).toBeVisible();
}

/** 预置一份当年度合同（相对方名含唯一 stamp）并打开台账等锚点行可见。 */
export async function seedAnchorAndOpen(
  page: Page,
  app: AppHandle,
  prefix: string,
): Promise<{ Y: number; stamp: string; contractId: string; anchor: Locator }> {
  const Y = await fetchCurrentYear(page, app);
  const stamp = makeStamp(prefix);
  const partyId = await seedParty(page, app, `E2E 搜索租户 ${stamp}`, `${prefix}-${stamp}`);
  const contractId = await seedContractWithYear(page, app, {
    contractNo: `${prefix}-${stamp}-${Y}`, partyBID: partyId, year: Y, title: `E2E 搜索合同 ${stamp}`,
  });
  const anchor = page.locator(`#contractTable tr[data-id="${contractId}"]`);
  await openSeededLedger(page, app, anchor);
  return { Y, stamp, contractId, anchor };
}

export async function blurActiveElement(page: Page): Promise<void> {
  await page.evaluate(() => {
    const el = document.activeElement;
    if (el instanceof HTMLElement) el.blur();
  });
}

// SSE 连接成功后 realtime.ts 的追赶刷新经 scheduleReload(150) 发出无 q 的
// reload(true)；先等它落定再装请求计数器，避免误计入用例的请求数。
export async function waitRealtimeCatchUp(page: Page): Promise<void> {
  await expect(page.locator(".live-status")).toHaveClass(/sse|poll/, { timeout: 20_000 });
  await page.waitForTimeout(600);
}

export async function twoFrames(page: Page): Promise<void> {
  await page.evaluate(() => new Promise<void>((resolve) => requestAnimationFrame(() => requestAnimationFrame(() => resolve()))));
}

export interface Deferred {
  promise: Promise<void>;
  resolve: () => void;
}

export function deferred(): Deferred {
  let resolve!: () => void;
  const promise = new Promise<void>((res) => { resolve = res; });
  return { promise, resolve };
}

export interface HitAndPastFixture {
  Y: number;
  tenantName: string;
  hitId: string;
  pastId: string;
  hitRow: Locator;
  pastRow: Locator;
}

/** 预置同一租户的当年合同与往年合同各一份，返回行定位器与动态年份 Y。 */
export async function seedHitAndPastTenant(
  page: Page,
  app: AppHandle,
): Promise<HitAndPastFixture> {
  const Y = await fetchCurrentYear(page, app);
  const stamp = makeStamp("HY");
  const tenantName = `E2E 跨年提示租户 ${stamp}`;
  const partyId = await seedParty(page, app, tenantName, `HIT-${stamp}`);
  const hitId = await seedContractWithYear(page, app, {
    contractNo: `HY-${stamp}-${Y}`, partyBID: partyId, year: Y, title: `当年合同 ${stamp}`,
  });
  const pastId = await seedContractWithYear(page, app, {
    contractNo: `HY-${stamp}-${Y - 1}`, partyBID: partyId, year: Y - 1, title: `往年合同 ${stamp}`,
  });
  return {
    Y, tenantName, hitId, pastId,
    hitRow: page.locator(`#contractTable tr[data-id="${hitId}"]`),
    pastRow: page.locator(`#contractTable tr[data-id="${pastId}"]`),
  };
}

/** 点击搜索入口并真实键入关键词，等待命中指定 query 的列表 GET 返回。 */
export async function searchFromEntryAndWait(
  page: Page,
  keyword: string,
  query: Record<string, string>,
): Promise<void> {
  const responsePromise = page.waitForResponse((resp) =>
    matchesListGet(resp.url(), resp.request().method(), CONTRACTS_PATH, query),
  );
  await page.locator("#contractSearchEntry").click();
  await page.keyboard.type(keyword);
  await responsePromise;
}

/** 在搜索框填入关键词，等待命中指定 query 的列表 GET 返回。 */
export async function fillSearchAndWait(
  page: Page,
  keyword: string,
  query: Record<string, string>,
): Promise<void> {
  const responsePromise = page.waitForResponse((resp) =>
    matchesListGet(resp.url(), resp.request().method(), CONTRACTS_PATH, query),
  );
  await page.locator("#contractSearch").fill(keyword);
  await responsePromise;
}

/** 点击命中态跨年提示的「全部年度」出口，等待不带 year 参数的列表 GET。 */
export async function clickCrossYearShowAllYearsAndWait(page: Page, keyword: string): Promise<void> {
  const responsePromise = page.waitForResponse(
    (resp) =>
      matchesListGet(resp.url(), resp.request().method(), CONTRACTS_PATH, { q: keyword }) &&
      !new URL(resp.url()).searchParams.has("year"),
  );
  await page.locator("#contractCrossYearShowAllYearsBtn").click();
  await responsePromise;
}
