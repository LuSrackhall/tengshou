// 生成账单弹窗 rate_cents 预填来源 E2E（issue #182）：
// A 多资产 natural_month → assets_monthly（弹窗文案 + 规则预览 + 直接生成）；
// B annual_average → assets_estimated（估算/合计口径文案）；
// C daily_to_month → assets_unconvertible（不可折算说明 + 手填兜底）。
// 每个用例独立 startApp()（fresh 全局默认 rate_cents=0），造数走 /app/api/v1。
import { expect, test } from "./support/app-fixture";
import { startApp, type AppHandle } from "./support/app";
import type { Locator, Page } from "@playwright/test";

const HEADERS = { "X-Tengshou-App": "1" };

interface RentSpec {
  scheme: "natural_month" | "annual_average" | "daily_to_month";
  monthlyRent?: number;
  dailyRent?: number;
  annualRent?: number;
}

async function api<T>(
  page: Page,
  app: AppHandle,
  method: "GET" | "POST",
  path: string,
  body?: unknown,
): Promise<T> {
  const response = await page.request.fetch(`${app.baseURL}/app/api/v1${path}`, {
    method,
    headers: HEADERS,
    data: body,
  });
  const text = await response.text();
  expect(response.ok(), `${method} ${path} 失败：${response.status()} ${text}`).toBeTruthy();
  return (text ? JSON.parse(text) : {}) as T;
}

let seedSeq = 0;

async function seedAssetsContract(
  page: Page,
  app: AppHandle,
  specs: RentSpec[],
): Promise<{ id: string; contractNo: string }> {
  const stamp = `${Date.now().toString(36)}${seedSeq++}`;
  const party = await api<{ item: { id: string } }>(page, app, "POST", "/parties", {
    kind: "person",
    name: `预填E2E租户${stamp}`,
    id_number: `YFE${stamp}`,
  });
  const assetIds: string[] = [];
  for (let i = 0; i < specs.length; i++) {
    const spec = specs[i]!;
    const payload: Record<string, unknown> = {
      name: `预填E2E房产${stamp}-${i}`,
      data: { address: "幸福路 1 号", room_no: `50${i + 1}` },
      rent_scheme: spec.scheme,
    };
    if (spec.monthlyRent !== undefined) payload.monthly_rent = spec.monthlyRent;
    if (spec.dailyRent !== undefined) payload.daily_rent = spec.dailyRent;
    if (spec.annualRent !== undefined) payload.annual_rent = spec.annualRent;
    const asset = await api<{ item: { id: string } }>(page, app, "POST", "/assets", payload);
    assetIds.push(asset.item.id);
  }
  const contract = await api<{ item: { id: string; contract_no: string } }>(
    page,
    app,
    "POST",
    "/contracts",
    {
      party_b_id: party.item.id,
      year: 2026,
      title: `预填E2E合同 ${stamp}`,
      status: "draft",
      lease_start: "2026-01-01",
      lease_end: "2026-12-31",
      assets: assetIds.map((asset_id) => ({ asset_id })),
    },
  );
  return { id: contract.item.id, contractNo: contract.item.contract_no };
}

async function openContract(
  page: Page,
  app: AppHandle,
  contractId: string,
): Promise<Locator> {
  await page.goto(`${app.baseURL}/app/`, { waitUntil: "domcontentloaded" });
  await page.locator("#tabs button[data-tab]").first().waitFor({ state: "visible" });
  await page.locator('#tabs button[data-tab="contracts"]').click();
  await expect(page.locator("#view-contracts")).toHaveClass(/active/);
  const row = page.locator(`#contractTable tr[data-id="${contractId}"]`);
  await expect(row).toBeVisible();
  await row.click();
  const dialog = page
    .getByRole("dialog")
    .filter({ has: page.getByRole("heading", { name: /编辑合同/ }) });
  await expect(dialog).toBeVisible();
  await expect(dialog.locator("#contractBills")).toBeVisible();
  return dialog;
}

interface BillList {
  items: { amount_cents: number }[];
  total: number;
}

async function listBills(
  page: Page,
  app: AppHandle,
  contractId: string,
): Promise<BillList> {
  return api<BillList>(page, app, "GET", `/contracts/${contractId}/bills`);
}

test.describe("生成账单弹窗预填来源（billing-prefill）", () => {
  test("A. 多资产 natural_month：assets_monthly 预填文案、规则预览与直接生成", async ({ page }) => {
    const app = await startApp();
    try {
      const contract = await seedAssetsContract(page, app, [
        { scheme: "natural_month", monthlyRent: 1000 },
        { scheme: "natural_month", monthlyRent: 1200 },
      ]);
      const dialog = await openContract(page, app, contract.id);
      await dialog.locator("#generateBillBtn").click();
      const gen = page.locator("#generateBillDialog");
      await expect(gen).toBeVisible();

      await expect(page.locator("#generateBillPrefillHint")).toContainText("已按资产签约月租合计预填");
      await expect(page.locator("#generateBillPrefillHint")).toContainText("¥2,200.00");
      await expect(page.locator("#generateBillRuleRateCents")).toHaveValue("2200.00");
      await expect(page.locator("#generateBillRulePreview")).toContainText("单价：¥2,200.00");
      await expect(page.locator("#generateBillRulePreview")).not.toContainText("未配置");
      await expect(gen).not.toContainText("合同未识别到租金字段");

      await page.locator("#generateBillSubmitBtn").click();
      await expect(gen).toBeHidden();
      await expect(dialog.locator("#contractBillsSummary")).toContainText("共 1 张账单");
      await expect(dialog.locator("#contractBillsSummary")).toContainText("¥26,400.00");

      const list = await listBills(page, app, contract.id);
      expect(list.total).toBe(1);
      expect(list.items[0]!.amount_cents).toBe(2640000);
    } finally {
      await app.stop();
    }
  });

  test("B. annual_average：assets_estimated 估算/合计口径文案与规则预览", async ({ page }) => {
    const app = await startApp();
    try {
      const contract = await seedAssetsContract(page, app, [
        { scheme: "annual_average", annualRent: 36000, dailyRent: 100 },
      ]);
      const dialog = await openContract(page, app, contract.id);
      await dialog.locator("#generateBillBtn").click();
      const gen = page.locator("#generateBillDialog");
      await expect(gen).toBeVisible();

      const hint = page.locator("#generateBillPrefillHint");
      await expect(hint).toContainText("资产签约租金");
      await expect(hint).toContainText("估算/合计口径");
      await expect(hint).toContainText("¥3,000.00");
      await expect(page.locator("#generateBillRuleRateCents")).toHaveValue("3000.00");
      await expect(page.locator("#generateBillRulePreview")).toContainText("单价：¥3,000.00");
      await expect(page.locator("#generateBillRulePreview")).not.toContainText("未配置");
      await expect(gen).not.toContainText("合同未识别到租金字段");
    } finally {
      await app.stop();
    }
  });

  test("C. daily_to_month：assets_unconvertible 说明与手填兜底", async ({ page }) => {
    const app = await startApp();
    try {
      const contract = await seedAssetsContract(page, app, [
        { scheme: "daily_to_month", dailyRent: 100 },
      ]);
      const dialog = await openContract(page, app, contract.id);
      await dialog.locator("#generateBillBtn").click();
      const gen = page.locator("#generateBillDialog");
      await expect(gen).toBeVisible();

      const hint = page.locator("#generateBillPrefillHint");
      await expect(hint).toContainText("日租折月");
      await expect(hint).toContainText("手填");
      await expect(gen).not.toContainText("合同未识别到租金字段");

      // 空单价直接提交：弹窗不关闭并显示既有手填校验文案。
      await page.locator("#generateBillSubmitBtn").click();
      await expect(gen).toBeVisible();
      await expect(gen.locator(".form-errors")).toContainText(
        "请填写大于 0 的计费单价（元，最多两位小数）",
      );
    } finally {
      await app.stop();
    }
  });
});
