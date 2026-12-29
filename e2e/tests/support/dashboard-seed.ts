// 履约看板 e2e 共用夹具（issue #222）：从 performance-dashboard.spec.ts 原样
// 迁出的种子 API helper，以及筛选反馈/空态/核心冒烟用例共用的定位与造数 helper。
import { expect } from "./app-fixture";
import type { Locator, Page } from "@playwright/test";

export const API_HEADERS = { "X-Tengshou-App": "1" };

/** 本地日期 +offset 天；与后端日期派生口径一致。 */
export function utcDay(offset: number): string {
  const date = new Date();
  date.setDate(date.getDate() + offset);
  const month = String(date.getMonth() + 1).padStart(2, "0");
  const day = String(date.getDate()).padStart(2, "0");
  return `${date.getFullYear()}-${month}-${day}`;
}

export async function seedTenant(page: Page, app: { baseURL: string }, name: string): Promise<string> {
  const response = await page.request.post(`${app.baseURL}/app/api/v1/parties`, {
    headers: API_HEADERS,
    data: { kind: "person", name, id_number: `DB${Date.now()}` },
  });
  expect(response.ok(), "新建相对方失败").toBeTruthy();
  const payload = (await response.json()) as { item: { id: string } };
  return payload.item.id;
}

export async function seedAsset(
  page: Page,
  app: { baseURL: string },
  name: string,
  monthlyRent: number,
): Promise<{ id: string }> {
  const response = await page.request.post(`${app.baseURL}/app/api/v1/assets`, {
    headers: API_HEADERS,
    data: {
      name,
      address: `E2E 到期路 ${name}`,
      room_no: "101",
      rent_scheme: "natural_month",
      monthly_rent: monthlyRent,
    },
  });
  expect(response.ok(), `新建资产失败：${await response.text()}`).toBeTruthy();
  const payload = (await response.json()) as { item: { id: string } };
  return payload.item;
}

export interface SeededContract {
  id: string;
  contract_no: string;
}

export async function seedContract(
  page: Page,
  app: { baseURL: string },
  data: Record<string, unknown>,
): Promise<SeededContract> {
  const response = await page.request.post(`${app.baseURL}/app/api/v1/contracts`, {
    headers: API_HEADERS,
    data,
  });
  expect(response.ok(), `新建合同失败：${await response.text()}`).toBeTruthy();
  const payload = (await response.json()) as { item: SeededContract };
  return payload.item;
}

export async function seedPayment(
  page: Page,
  app: { baseURL: string },
  contractID: string,
  amount: number,
): Promise<void> {
  const response = await page.request.post(`${app.baseURL}/app/api/v1/payments`, {
    headers: API_HEADERS,
    data: {
      contract_id: contractID,
      direction: "in",
      category: "rent",
      paid_on: utcDay(0),
      amount,
    },
  });
  expect(response.ok(), `记收款失败：${await response.text()}`).toBeTruthy();
}

export function row(page: Page, id: string): Locator {
  return page.locator(`#dashboardTable tr[data-id="${id}"]`);
}

export function summaryCard(page: Page, group: string, key: string): Locator {
  return page.locator(`#dashboardSummary [data-group="${group}"] button[data-${group}-state="${key}"]`);
}

export async function openDashboard(page: Page, app: { baseURL: string }): Promise<void> {
  await page.goto(`${app.baseURL}/app/`, { waitUntil: "domcontentloaded" });
  // 等 bootstrap 落定（全新数据目录会自动切到新手引导，避免点击被覆盖）。
  await expect(page.locator("#meta")).toContainText("相对方", { timeout: 15_000 });
  await page.locator('#tabs button[data-tab="dashboard"]').click();
  await expect(page.locator("#view-dashboard")).toHaveClass(/active/);
  await expect(page.locator("#dashboardTable")).toBeVisible();
}

/** 筛选反馈/空态/冒烟用例共用的看板定位器。 */
export interface DashboardControls {
  presetButton: Locator;
  resetButton: Locator;
  activeFilters: Locator;
  emptyCell: Locator;
  filterHint: Locator;
  yearSelect: Locator;
  searchInput: Locator;
}

export function dashboardControls(page: Page): DashboardControls {
  return {
    presetButton: page.locator("#dashboardPresetOverdue"),
    resetButton: page.locator("#dashboardResetFilters"),
    activeFilters: page.locator("#dashboardActiveFilters"),
    emptyCell: page.locator("#dashboardTable td.empty"),
    filterHint: page.locator("#dashboardFilterHint"),
    yearSelect: page.locator("#dashboardYear"),
    searchInput: page.locator("#dashboardSearch"),
  };
}

/** 断言「已到期仍欠款」预设写入的四张状态卡的 aria-pressed 状态。 */
export async function expectPresetCardsPressed(page: Page, pressed: boolean): Promise<void> {
  const cards = [
    ["lease", "expired"],
    ["lease", "terminated"],
    ["payment", "unpaid"],
    ["payment", "partial"],
  ] as const;
  for (const [group, key] of cards) {
    await expect(summaryCard(page, group, key)).toHaveAttribute("aria-pressed", String(pressed));
  }
}

/** 设置「即将到期阈值」并失焦提交（写入 localStorage）。 */
export async function setDashboardThreshold(page: Page, value: string): Promise<void> {
  const input = page.locator("#dashboardThreshold");
  await input.fill(value);
  await input.press("Tab");
}

/** 阈值保持断言：输入框值与本机 localStorage 都不被筛选重置改动（DASH-4）。 */
export async function expectThresholdKept(page: Page, expected = "7"): Promise<void> {
  await expect(page.locator("#dashboardThreshold")).toHaveValue(expected);
  expect(await page.evaluate(() => localStorage.getItem("tengshou.dashboardThresholdDays"))).toBe(expected);
}

export interface FilterFixtures {
  expiredPartial: SeededContract;
  expiringPaid: SeededContract;
  terminatedDebt: SeededContract;
  prevExpiredPaid: SeededContract;
  currentYear: number;
  previousYear: number;
}

/**
 * 筛选反馈四份夹具：
 * A expiredPartial（今年，已到期+部分收）、B expiringPaid（今年，即将到期+已收齐）、
 * C terminatedDebt（今年，已终止+未收，已终止合同）、D prevExpiredPaid（上一年，已到期+已收齐）。
 */
export async function seedFilterFixtures(
  page: Page,
  app: { baseURL: string },
): Promise<FilterFixtures> {
  const stamp = Date.now().toString(36);
  const tenantID = await seedTenant(page, app, `E2E 筛选租户 ${stamp}`);
  const currentYear = new Date().getFullYear();
  const previousYear = currentYear - 1;
  const base = { party_b_id: tenantID, status: "active", data: {} };

  const expiredPartial = await seedContract(page, app, {
    ...base,
    year: currentYear,
    title: `E2E 筛选·已到期部分收 ${stamp}`,
    amount: 1000,
    lease_end: utcDay(-10),
  });
  await seedPayment(page, app, expiredPartial.id, 400);

  const expiringPaid = await seedContract(page, app, {
    ...base,
    year: currentYear,
    title: `E2E 筛选·即将到期已收齐 ${stamp}`,
    amount: 800,
    lease_end: utcDay(10),
  });
  await seedPayment(page, app, expiringPaid.id, 800);

  const terminatedDebt = await seedContract(page, app, {
    ...base,
    year: currentYear,
    title: `E2E 筛选·已终止欠款 ${stamp}`,
    amount: 600,
  });
  const terminate = await page.request.post(
    `${app.baseURL}/app/api/v1/contracts/${terminatedDebt.id}/terminate`,
    { headers: API_HEADERS, data: { terminated_on: utcDay(0), reason: "early" } },
  );
  expect(terminate.ok(), `终止合同失败：${await terminate.text()}`).toBeTruthy();

  const prevExpiredPaid = await seedContract(page, app, {
    ...base,
    year: previousYear,
    title: `E2E 筛选·上年已到期已收齐 ${stamp}`,
    amount: 500,
    lease_end: utcDay(-10),
  });
  await seedPayment(page, app, prevExpiredPaid.id, 500);

  return {
    expiredPartial,
    expiringPaid,
    terminatedDebt,
    prevExpiredPaid,
    currentYear,
    previousYear,
  };
}
