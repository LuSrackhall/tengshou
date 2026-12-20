// 收款与收据（S4 / REQ-008）：记收款生成连续收据号、三联 A4 收据打印、
// 作废保留号码不复用、退款关联原收据并受可退余额约束、合同收款区块联动。
//
// 业务口径：收据号由服务端按本册连续分配（SJ-01-000001 起），不按年重置、
// 不跳号；收据不可编辑，只能作废后重开；合同收款状态只统计租金净额，
// 押金单独统计。数据经页面接口准备（与 contract-countdown 同一套路）。
import { expect, test } from "./support/app-fixture";
import type { Page } from "@playwright/test";
import { trackConsoleErrors } from "./support/ui";

const API_HEADERS = { "X-Tengshou-App": "1" };

/** UTC 日期 +offset 天；与后端日期口径一致。 */
function utcDay(offset: number): string {
  const date = new Date();
  date.setUTCDate(date.getUTCDate() + offset);
  return date.toISOString().slice(0, 10);
}

async function seedTenant(
  page: Page,
  app: { baseURL: string },
  name: string,
): Promise<string> {
  const response = await page.request.post(`${app.baseURL}/app/api/v1/parties`, {
    headers: API_HEADERS,
    data: { kind: "person", name, id_number: `PR${Date.now()}` },
  });
  expect(response.ok(), "新建相对方失败").toBeTruthy();
  const payload = (await response.json()) as { item: { id: string } };
  return payload.item.id;
}

async function bootstrapNow(page: Page, app: { baseURL: string }): Promise<string> {
  const response = await page.request.get(`${app.baseURL}/app/api/v1/bootstrap`, {
    headers: API_HEADERS,
  });
  expect(response.ok(), "读取 bootstrap 失败").toBeTruthy();
  return ((await response.json()) as { now: string }).now;
}

function monthRange(now: string): { dateFrom: string; dateTo: string } {
  const date = new Date(now);
  const year = date.getUTCFullYear();
  const month = date.getUTCMonth();
  const monthPart = String(month + 1).padStart(2, "0");
  const lastDay = String(new Date(Date.UTC(year, month + 1, 0)).getUTCDate()).padStart(2, "0");
  return {
    dateFrom: `${year}-${monthPart}-01`,
    dateTo: `${year}-${monthPart}-${lastDay}`,
  };
}

async function seedContract(
  page: Page,
  app: { baseURL: string },
  data: Record<string, unknown>,
): Promise<{ id: string; contract_no: string }> {
  const response = await page.request.post(`${app.baseURL}/app/api/v1/contracts`, {
    headers: API_HEADERS,
    data,
  });
  expect(response.ok(), `新建合同失败：${await response.text()}`).toBeTruthy();
  const payload = (await response.json()) as {
    item: { id: string; contract_no: string };
  };
  return payload.item;
}

test.describe("收款与收据", () => {
  test("连续收据号、三联打印、作废与退款、本月筛选金额合计、合同状态联动", async ({ app, page }) => {
    const consoleErrors = trackConsoleErrors(page);
    const stamp = Date.now().toString(36);
    const tenantID = await seedTenant(page, app, `E2E 收款租户 ${stamp}`);
    const year = new Date().getFullYear();
    const contract = await seedContract(page, app, {
      title: `E2E 收款合同 ${stamp}`,
      party_b_id: tenantID,
      year,
      status: "active",
      signed_on: utcDay(-30),
      lease_start: utcDay(-30),
      lease_end: utcDay(335),
      amount: 1200,
    });

    await page.goto(`${app.baseURL}/app/`, { waitUntil: "domcontentloaded" });
    await page.locator('#tabs button[data-tab="payments"]').click();
    await expect(page.locator("#view-payments")).toHaveClass(/active/);

    const row = (receiptNo: string) =>
      page.locator(`#paymentTable tr[data-receipt-no="${receiptNo}"]`);
    const receiptDialog = page.locator("#receiptPrintDialog");
    const closeReceipt = async (): Promise<void> => {
      await receiptDialog
        .locator(".modal-foot")
        .getByRole("button", { name: "关闭" })
        .click();
      await expect(receiptDialog).toBeHidden();
    };

    await test.step("记第一笔收款：服务端分配连续收据号 SJ-01-000001", async () => {
      await page.locator("#newPaymentBtn").click();
      const dialog = page.locator("#paymentFormDialog");
      await expect(dialog).toBeVisible();
      await dialog.locator("#paymentContractSearch").fill(stamp);
      await expect(dialog.locator("#paymentContractSelect")).toBeVisible();
      await dialog.locator("#paymentContractSelect").selectOption(contract.id);
      await expect(dialog.locator("#paymentContractSummary")).toContainText(
        "应收（合同）¥1,200.00",
      );
      await expect(dialog.locator("#paymentContractSummary")).toContainText(
        "到期应收 ¥1,200.00",
      );
      await expect(dialog.locator("#paymentContractSummary")).toContainText("未收");
      await dialog.locator("#paymentAmount").fill("800");
      await dialog.locator("#paymentMethod").selectOption("现金");
      await dialog.locator("#paymentNote").fill("首笔租金");
      await dialog.locator("#paymentSaveBtn").click();

      await expect(receiptDialog).toBeVisible();
      await expect(receiptDialog).toContainText("SJ-01-000001");
      // 一张 A4 三联：存根联 / 收据联 / 记账联。
      const copies = receiptDialog.locator(".receipt-copy");
      await expect(copies).toHaveCount(3);
      await expect(copies.nth(0)).toHaveAttribute("data-copy", "存根联");
      await expect(copies.nth(1)).toHaveAttribute("data-copy", "收据联");
      await expect(copies.nth(2)).toHaveAttribute("data-copy", "记账联");
      for (const copy of await copies.all()) {
        await expect(copy).toContainText("¥800.00");
        await expect(copy).toContainText("人民币捌佰元整");
        await expect(copy).toContainText(`合同编号`);
        await expect(copy).toContainText(contract.contract_no);
        await expect(copy).toContainText("本收据为内部收款凭证，非财政票据、非发票");
      }
      await closeReceipt();
      await expect(row("SJ-01-000001")).toContainText("¥800.00");
    });

    await test.step("再次记录不跳号：SJ-01-000002", async () => {
      await page.locator("#newPaymentBtn").click();
      const dialog = page.locator("#paymentFormDialog");
      await dialog.locator("#paymentContractSearch").fill(stamp);
      await expect(dialog.locator("#paymentContractSelect")).toBeVisible();
      await dialog.locator("#paymentContractSelect").selectOption(contract.id);
      await expect(dialog.locator("#paymentContractSummary")).toContainText(
        "部分收",
      );
      await dialog.locator("#paymentAmount").fill("300");
      await dialog.locator("#paymentMethod").selectOption("微信");
      await dialog.locator("#paymentSaveBtn").click();
      await expect(receiptDialog).toContainText("SJ-01-000002");
      await closeReceipt();
      await expect(row("SJ-01-000002")).toBeVisible();
    });

    await test.step("作废收据：号码保留、不复用，三联标注作废", async () => {
      // 默认列表不含作废；先打开「含作废」，作废后仍能看到该行。
      await page.locator("#paymentIncludeVoided").check();
      await expect(row("SJ-01-000001")).toBeVisible();
      page.once("dialog", (dialog) => void dialog.accept());
      await row("SJ-01-000001").getByRole("button", { name: "作废" }).click();
      // 等作废落到列表数据（按钮消失、状态徽标出现），再打印。
      await expect(row("SJ-01-000001").locator(".badge.terminated")).toHaveText("作废");
      await expect(
        row("SJ-01-000001").getByRole("button", { name: "作废" }),
      ).toHaveCount(0);

      await row("SJ-01-000001").getByRole("button", { name: "打印" }).click();
      await expect(receiptDialog).toBeVisible();
      await expect(receiptDialog).toContainText("SJ-01-000001");
      await expect(receiptDialog.locator(".receipt-void")).toHaveCount(3);
      await closeReceipt();
    });

    await test.step("退款收据：关联原收据、显示可退余额", async () => {
      await row("SJ-01-000002").getByRole("button", { name: "退款" }).click();
      const dialog = page.locator("#paymentFormDialog");
      await expect(dialog).toContainText("记一笔退款");
      // 原收据已预选：SJ-01-000002（300 元，尚未退过）。
      await expect(dialog.locator("#paymentRelated option:checked")).toContainText(
        "SJ-01-000002",
      );
      await expect(dialog).toContainText("该收据剩余可退 ¥300.00");
      await dialog.locator("#paymentAmount").fill("100");
      await dialog.locator("#paymentSaveBtn").click();
      await expect(receiptDialog).toContainText("SJ-01-000003");
      await expect(receiptDialog).toContainText("退款");
      await expect(receiptDialog).toContainText("原收据号 SJ-01-000002");
      await closeReceipt();
      await expect(row("SJ-01-000003")).toContainText("退款");
    });

    await test.step("本月快捷筛选与筛选结果金额合计", async () => {
      // 上月租金收款不计入；用另一份合同造数据，避免改变主合同的既有断言。
      // 本月现存有效收据：300 − 100（退款）= 200。
      const lastMonth = new Date();
      lastMonth.setUTCDate(1);
      lastMonth.setUTCMonth(lastMonth.getUTCMonth() - 1);
      const lastMonthContract = await seedContract(page, app, {
        title: `E2E 收款上月合同 ${stamp}`,
        party_b_id: tenantID,
        year,
        status: "active",
        lease_start: lastMonth.toISOString().slice(0, 10),
        lease_end: utcDay(335),
        amount: 700,
      });
      const response = await page.request.post(`${app.baseURL}/app/api/v1/payments`, {
        headers: API_HEADERS,
        data: {
          contract_id: lastMonthContract.id, direction: "in", category: "rent",
          paid_on: lastMonth.toISOString().slice(0, 10), amount: 700,
        },
      });
      expect(response.ok(), `上月收款 fixture 失败：${await response.text()}`).toBeTruthy();

      await page.locator('#tabs button[data-tab="payments"]').click();
      await page.locator("#paymentThisMonthBtn").click();
      const expected = monthRange(await bootstrapNow(page, app));
      await expect(page.locator("#paymentDateFrom")).toHaveValue(expected.dateFrom);
      await expect(page.locator("#paymentDateTo")).toHaveValue(expected.dateTo);
      await expect(page.locator("#paymentAmountTotal")).toHaveText("金额合计 ¥200.00");
    });

    await test.step("合同收款区块联动：应收 / 已收 / 欠款与收据列表", async () => {
      await page.locator('#tabs button[data-tab="contracts"]').click();
      await page.locator("#contractSearch").fill(stamp);
      const ledgerRow = page.locator(`#contractTable tr[data-id="${contract.id}"]`);
      await expect(ledgerRow).toBeVisible();
      await ledgerRow.click();

      const section = page.locator("#contractPayments");
      await expect(section).toBeVisible();
      const summary = section.locator("#contractPaymentSummary");
      await expect(summary).toContainText("应收（合同）¥1,200.00");
      await expect(summary).toContainText("到期应收 ¥1,200.00");
      // 租金净额 = 300 − 100；作废的 800 不计入。
      await expect(summary).toContainText("已收（租金）¥200.00");
      await expect(summary).toContainText("欠款 ¥1,000.00");
      await expect(summary).toContainText("部分收");
      const table = section.locator("#contractPaymentTable");
      await expect(table).toContainText("SJ-01-000001");
      await expect(table).toContainText("SJ-01-000002");
      await expect(table).toContainText("SJ-01-000003");
      await expect(
        table.locator('tr[data-receipt-no="SJ-01-000001"] .badge.terminated'),
      ).toHaveText("作废");
    });

    expect(consoleErrors, "页面不应有控制台错误").toEqual([]);
  });
});
