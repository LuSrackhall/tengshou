// 工作台首页（te-lqcvu）：默认落地页（#view-home）、业务组首位「工作台」、
// 两个主按钮、核心数字与 getPerformanceDashboard summary 一致、空数据起步
// 指引、待办点击打开对应合同。
import { startApp } from "./support/app";
import { expect, test } from "./support/app-fixture";
import type { Page } from "@playwright/test";
import { trackConsoleErrors } from "./support/ui";

const API_HEADERS = { "X-Tengshou-App": "1" };

/** 本地日期 +offset 天；与后端日期口径一致。 */
function utcDay(offset: number): string {
  const date = new Date();
  date.setDate(date.getDate() + offset);
  const month = String(date.getMonth() + 1).padStart(2, "0");
  const day = String(date.getDate()).padStart(2, "0");
  return `${date.getFullYear()}-${month}-${day}`;
}

function moneyText(value: number): string {
  return (
    "¥" +
    value.toLocaleString("zh-CN", {
      minimumFractionDigits: 2,
      maximumFractionDigits: 2,
    })
  );
}

async function seedTenant(page: Page, app: { baseURL: string }, name: string): Promise<string> {
  const response = await page.request.post(`${app.baseURL}/app/api/v1/parties`, {
    headers: API_HEADERS,
    data: { kind: "person", name, id_number: `WB${Date.now()}` },
  });
  expect(response.ok(), "新建相对方失败").toBeTruthy();
  return ((await response.json()) as { item: { id: string } }).item.id;
}

async function seedAsset(
  page: Page,
  app: { baseURL: string },
  name: string,
  monthlyRent: number,
): Promise<{ id: string; name: string }> {
  const response = await page.request.post(`${app.baseURL}/app/api/v1/assets`, {
    headers: API_HEADERS,
    data: {
      name,
      address: `E2E 工作台路 ${name}`,
      room_no: "101",
      rent_scheme: "natural_month",
      monthly_rent: monthlyRent,
    },
  });
  expect(response.ok(), `新建资产失败：${await response.text()}`).toBeTruthy();
  return ((await response.json()) as { item: { id: string; name: string } }).item;
}

interface SeededContract {
  id: string;
  contract_no: string;
}

async function seedContract(
  page: Page,
  app: { baseURL: string },
  data: Record<string, unknown>,
): Promise<SeededContract> {
  const response = await page.request.post(`${app.baseURL}/app/api/v1/contracts`, {
    headers: API_HEADERS,
    data,
  });
  expect(response.ok(), `新建合同失败：${await response.text()}`).toBeTruthy();
  return ((await response.json()) as { item: SeededContract }).item;
}

async function seedPayment(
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

interface DashboardSummaryPayload {
  summary: {
    action_counts: Record<string, number>;
    amounts: Record<string, number>;
  };
}

test.describe("工作台首页", { tag: "@smoke" }, () => {
  test("默认落地工作台：业务组首位、两个主按钮、核心数字对 summary、待办点击", async ({ page }) => {
    const app = await startApp();
    try {
      const consoleErrors = trackConsoleErrors(page);
      const stamp = Date.now().toString(36);
      const tenantID = await seedTenant(page, app, `E2E 工作台租户 ${stamp}`);
      const assetA = await seedAsset(page, app, `E2E 工作台在租房 ${stamp}`, 3000);
      await seedAsset(page, app, `E2E 工作台空置房 ${stamp}`, 2000);
      const year = new Date().getFullYear();
      const base = { party_b_id: tenantID, year, status: "active", data: {} };

      const expiredPartial = await seedContract(page, app, {
        ...base,
        title: `E2E 工作台·已到期部分收 ${stamp}`,
        amount: 1000,
        lease_end: utcDay(-10),
      });
      await seedPayment(page, app, expiredPartial.id, 400);

      const expiringPaid = await seedContract(page, app, {
        ...base,
        title: `E2E 工作台·即将到期已收齐 ${stamp}`,
        amount: 800,
        lease_end: utcDay(10),
      });
      await seedPayment(page, app, expiringPaid.id, 800);

      const expiringPartial = await seedContract(page, app, {
        ...base,
        title: `E2E 工作台·即将到期部分收 ${stamp}`,
        amount: 600,
        lease_end: utcDay(5),
      });
      await seedPayment(page, app, expiringPartial.id, 100);

      // 在租房产：生效合同挂到资产上，listAssets 的 lease_status 派生为 rented。
      await seedContract(page, app, {
        ...base,
        title: `E2E 工作台·在租房产合同 ${stamp}`,
        lease_start: utcDay(-30),
        lease_end: utcDay(30),
        assets: [{ asset_id: assetA.id }],
      });

      const boardResponse = await page.request.get(
        `${app.baseURL}/app/api/v1/dashboard/contracts?limit=500`,
        { headers: API_HEADERS },
      );
      expect(boardResponse.ok()).toBeTruthy();
      const board = (await boardResponse.json()) as DashboardSummaryPayload;
      const summary = board.summary;

      await page.goto(`${app.baseURL}/app/`, { waitUntil: "domcontentloaded" });
      await expect(page.locator("#meta")).toContainText("相对方", { timeout: 15_000 });

      await test.step("默认落在 #view-home，home tab 在业务组首位", async () => {
        await expect(page.locator("#view-home")).toHaveClass(/active/);
        await expect(page.locator("#view-contracts")).not.toHaveClass(/active/);
        const firstTab = page.locator("#tabs .tab-group").first().locator("button").first();
        await expect(firstTab).toHaveText("工作台");
        await expect(firstTab).toHaveAttribute("data-tab", "home");
      });

      await test.step("两个主按钮打开既有表单", async () => {
        await expect(page.locator("#homeNewContractBtn")).toBeVisible();
        await expect(page.locator("#homeNewPaymentBtn")).toBeVisible();
        await expect(page.locator("#homeNewContractBtn .home-main-btn-sub")).toHaveText("录入一份新合同");
        await expect(page.locator("#homeNewContractBtn")).not.toContainText("从模板");

        await page.locator("#homeNewContractBtn").click();
        const contractDialog = page
          .getByRole("dialog")
          .filter({ has: page.getByRole("heading", { name: "新建合同" }) });
        await expect(contractDialog).toBeVisible();
        await contractDialog.locator(".modal-head .close").click();
        await expect(contractDialog).toBeHidden();
        await expect(page.locator("#view-contracts")).toHaveClass(/active/);

        await page.locator('#tabs button[data-tab="home"]').click();
        await expect(page.locator("#view-home")).toHaveClass(/active/);

        await page.locator("#homeNewPaymentBtn").click();
        const paymentDialog = page.locator("#paymentFormDialog");
        await expect(paymentDialog).toBeVisible();
        await expect(paymentDialog.locator(".modal-head h2")).toHaveText("记一笔收款");
        await paymentDialog.locator(".modal-head .close").click();
        await expect(paymentDialog).toBeHidden();
        await expect(page.locator("#view-payments")).toHaveClass(/active/);

        await page.locator('#tabs button[data-tab="home"]').click();
        await expect(page.locator("#view-home")).toHaveClass(/active/);
      });

      await test.step("核心数字与 getPerformanceDashboard summary 一致", async () => {
        expect(summary.amounts.month_received).toBe(1300);
        const kpi = (key: string) => page.locator(`[data-home-kpi="${key}"] .home-kpi-value`);
        await expect(kpi("due-receivable")).toHaveText(moneyText(summary.amounts.due_receivable));
        await expect(kpi("received")).toHaveText(moneyText(summary.amounts.received));
        await expect(kpi("month-received")).toHaveText("¥1,300.00");
        await expect(kpi("outstanding")).toHaveText(moneyText(summary.amounts.outstanding));
        await expect(kpi("collect")).toHaveText(String(summary.action_counts.collect ?? 0));
        await expect(kpi("renew")).toHaveText(String(summary.action_counts.renew ?? 0));
        await expect(kpi("renew-and-collect")).toHaveText(
          String(summary.action_counts.renew_and_collect ?? 0),
        );
        await expect(page.locator(".home-kpis")).toContainText("到期应收");
        await expect(page.locator(".home-kpis")).toContainText("已收");
        await expect(page.locator(".home-kpis")).toContainText("本月实收");
        await expect(page.locator(".home-kpis")).toContainText("欠款");
        await expect(page.locator(".home-kpis")).toContainText("待收");
        await expect(page.locator(".home-kpis")).toContainText("待续签");
        await expect(page.locator(".home-kpis")).toContainText("即将到期");
        await expect(page.locator(".home-kpis")).toContainText("已到期未续签");
      });

      await test.step("资产现状统计来自资产列表 lease_status", async () => {
        const assetsResponse = await page.request.get(
          `${app.baseURL}/app/api/v1/assets?limit=500`,
          { headers: API_HEADERS },
        );
        const assetsPayload = (await assetsResponse.json()) as {
          items: Array<{ lease_status: string }>;
        };
        const rented = assetsPayload.items.filter((a) => a.lease_status === "rented").length;
        const vacant = assetsPayload.items.filter((a) => a.lease_status === "vacant").length;
        await expect(page.locator('[data-home-asset-stat="rented"] strong')).toHaveText(String(rented));
        await expect(page.locator('[data-home-asset-stat="vacant"] strong')).toHaveText(String(vacant));
        await expect(page.locator('[data-home-asset-stat="rented-monthly-rent"] strong')).toHaveText(
          moneyText(summary.amounts.rented_monthly_rent),
        );
        await expect(page.locator("[data-home-expiring-asset]").first()).toBeVisible();
      });

      await test.step("常用页签快捷入口切到对应 tab", async () => {
        for (const tab of ["contracts", "dashboard", "payments", "assets"] as const) {
          await page.locator(`[data-home-quick="${tab}"]`).click();
          await expect(page.locator(`#view-${tab}`)).toHaveClass(/active/);
          await page.locator('#tabs button[data-tab="home"]').click();
          await expect(page.locator("#view-home")).toHaveClass(/active/);
        }
      });

      await test.step("今日待办点击打开对应合同", async () => {
        const todo = page.locator("[data-home-todo]").first();
        await expect(todo).toBeVisible();
        await todo.click();
        await expect(page.locator("#view-contracts")).toHaveClass(/active/);
        const dialog = page
          .getByRole("dialog")
          .filter({ has: page.getByRole("heading", { name: /编辑合同/ }) });
        await expect(dialog).toBeVisible();
        await dialog.locator(".modal-head .close").click();
        await expect(dialog).toBeHidden();
      });

      expect(consoleErrors, "页面不应有控制台错误").toEqual([]);
    } finally {
      await app.stop();
    }
  });

  test("空数据：全新目录先进新手引导，工作台显示起步指引", async ({ page }) => {
    const app = await startApp();
    try {
      const consoleErrors = trackConsoleErrors(page);
      await page.goto(`${app.baseURL}/app/`, { waitUntil: "domcontentloaded" });
      await expect(page.locator("#meta")).toContainText("相对方", { timeout: 15_000 });
      await expect(page.locator("#view-onboarding")).toHaveClass(/active/);

      await page.locator("#onboardSkipBtn").click();
      await page.locator('#tabs button[data-tab="home"]').click();
      await expect(page.locator("#view-home")).toHaveClass(/active/);

      const guide = page.locator("[data-home-empty-guide]");
      await expect(guide).toBeVisible();
      await expect(guide).toContainText("从新手引导开始");
      await expect(guide).toContainText("新建第一份合同");
      await expect(page.locator("[data-home-kpi]")).toHaveCount(0);

      await page.locator("#homeStartGuideBtn").click();
      await expect(page.locator("#view-onboarding")).toHaveClass(/active/);

      await page.locator('#tabs button[data-tab="home"]').click();
      await page.locator("#homeFirstContractBtn").click();
      await expect(page.locator("#view-contracts")).toHaveClass(/active/);
      const dialog = page
        .getByRole("dialog")
        .filter({ has: page.getByRole("heading", { name: "新建合同" }) });
      await expect(dialog).toBeVisible();

      expect(consoleErrors, "页面不应有控制台错误").toEqual([]);
    } finally {
      await app.stop();
    }
  });
});
