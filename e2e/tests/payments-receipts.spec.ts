// 收款与收据（S4 / REQ-008）：记收款生成连续收据号、三联 A4 收据打印、
// 作废保留号码不复用、退款关联原收据并受可退余额约束、合同收款区块联动。
//
// 业务口径：收据号由服务端按本册连续分配（SJ-01-000001 起），不按年重置、
// 不跳号；收据不可编辑，只能作废后重开；合同收款状态只统计租金净额，
// 押金单独统计。数据经页面接口准备（与 contract-countdown 同一套路）。
import { expect, test } from "./support/app-fixture";
import type { Page } from "@playwright/test";
import { startApp } from "./support/app";
import { trackConsoleErrors } from "./support/ui";

const API_HEADERS = { "X-Tengshou-App": "1" };

/** 本地日期 +offset 天；与后端日期口径一致（页面 todayISO 的收款日期默认值也用它）。 */
function localDay(offset: number): string {
  const date = new Date();
  date.setDate(date.getDate() + offset);
  const month = String(date.getMonth() + 1).padStart(2, "0");
  const day = String(date.getDate()).padStart(2, "0");
  return `${date.getFullYear()}-${month}-${day}`;
}

/** 本地当前自然月首尾日期（YYYY-MM-DD）；与 localDay 同一本地时基。 */
function localMonthRange(): { dateFrom: string; dateTo: string } {
  const now = new Date();
  const year = now.getFullYear();
  const month = now.getMonth() + 1;
  const lastDay = new Date(year, month, 0).getDate();
  const mm = String(month).padStart(2, "0");
  return {
    dateFrom: `${year}-${mm}-01`,
    dateTo: `${year}-${mm}-${String(lastDay).padStart(2, "0")}`,
  };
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

test.describe("收款与收据", { tag: "@smoke" }, () => {
  test("连续收据号、三联打印、作废与退款、合同状态联动", async ({ app, page }) => {
    const consoleErrors = trackConsoleErrors(page);
    const stamp = Date.now().toString(36);
    const tenantID = await seedTenant(page, app, `E2E 收款租户 ${stamp}`);
    const year = new Date().getFullYear();
    const contract = await seedContract(page, app, {
      title: `E2E 收款合同 ${stamp}`,
      party_b_id: tenantID,
      year,
      status: "active",
      signed_on: localDay(-30),
      lease_start: localDay(-30),
      lease_end: localDay(335),
      amount: 1200,
    });

    await page.goto(`${app.baseURL}/app/`, { waitUntil: "domcontentloaded" });
    await page.locator('#tabs button[data-tab="payments"]').click();
    await expect(page.locator("#view-payments")).toHaveClass(/active/);
    await expect(page.locator("#paymentSummary")).toHaveText("共 0 张收据 · 金额合计 ¥0.00");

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
      await expect(page.locator("#paymentSummary")).toHaveText("共 1 张收据 · 金额合计 ¥800.00");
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
      await expect(page.locator("#paymentSummary")).toHaveText("共 2 张收据 · 金额合计 ¥1,100.00");
    });

    await test.step("作废收据：号码保留、不复用，三联标注作废", async () => {
      // 默认列表不含作废；先打开「含作废」，作废后仍能看到该行。
      await page.locator("#paymentIncludeVoided").check();
      await expect(page.locator("#paymentSummary")).toHaveText(
        "共 2 张收据 · 金额合计 ¥1,100.00 · 含作废",
      );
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
      await expect(page.locator("#paymentSummary")).toHaveText(
        "共 3 张收据 · 金额合计 ¥1,000.00 · 含作废",
      );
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

    await test.step("收款页筛选摘要：笔数与金额合计随筛选联动", async () => {
      // 合同详情弹窗仍开着，先关闭再回收款页。
      await page.getByRole("dialog").getByRole("button", { name: "关闭" }).click();
      await expect(page.getByRole("dialog")).toBeHidden();
      await page.locator('#tabs button[data-tab="payments"]').click();
      await expect(page.locator("#view-payments")).toHaveClass(/active/);
      await expect(page.locator("#paymentSummary")).toHaveText(
        "共 3 张收据 · 金额合计 ¥1,000.00 · 含作废",
      );

      await page.locator("#paymentIncludeVoided").uncheck();
      await expect(page.locator("#paymentSummary")).toHaveText(
        "共 2 张收据 · 金额合计 ¥200.00",
      );
      await page.locator("#paymentIncludeVoided").check();
      await expect(page.locator("#paymentSummary")).toHaveText(
        "共 3 张收据 · 金额合计 ¥1,000.00 · 含作废",
      );
      await page.locator("#paymentIncludeVoided").uncheck();
      await expect(page.locator("#paymentSummary")).toHaveText(
        "共 2 张收据 · 金额合计 ¥200.00",
      );

      await page.locator("#paymentCategoryFilter").selectOption("rent");
      await expect(page.locator("#paymentSummary")).toHaveText(
        "共 2 张收据 · 金额合计 ¥200.00 · 科目：租金",
      );
      await page.locator("#paymentCategoryFilter").selectOption("deposit");
      await expect(page.locator("#paymentSummary")).toHaveText(
        "共 0 张收据 · 金额合计 ¥0.00 · 科目：押金",
      );
      await page.locator("#paymentCategoryFilter").selectOption("other");
      await expect(page.locator("#paymentSummary")).toHaveText(
        "共 0 张收据 · 金额合计 ¥0.00 · 科目：其他",
      );
      await page.locator("#paymentCategoryFilter").selectOption("");
      await expect(page.locator("#paymentSummary")).toHaveText(
        "共 2 张收据 · 金额合计 ¥200.00",
      );

      await page.locator("#paymentDirectionFilter").selectOption("in");
      await expect(page.locator("#paymentSummary")).toHaveText(
        "共 1 张收据 · 金额合计 ¥300.00 · 仅收款",
      );
      await page.locator("#paymentDirectionFilter").selectOption("out");
      await expect(page.locator("#paymentSummary")).toHaveText(
        "共 1 张收据 · 金额合计 ¥-100.00 · 仅退款",
      );
      await page.locator("#paymentDirectionFilter").selectOption("");
      await expect(page.locator("#paymentSummary")).toHaveText(
        "共 2 张收据 · 金额合计 ¥200.00",
      );

      const today = localDay(0);
      await page.locator("#paymentDateFrom").fill(today);
      await page.locator("#paymentDateTo").fill(today);
      await expect(page.locator("#paymentSummary")).toHaveText(
        "共 2 张收据 · 金额合计 ¥200.00",
      );
      await page.locator("#paymentDateTo").fill(localDay(-1));
      await expect(page.locator("#paymentSummary")).toHaveText(
        "共 0 张收据 · 金额合计 ¥0.00",
      );
      await page.locator("#paymentDateTo").fill(today);
      await page.locator("#paymentDateFrom").fill(localDay(1));
      await expect(page.locator("#paymentSummary")).toHaveText(
        "共 0 张收据 · 金额合计 ¥0.00",
      );
      await page.locator("#paymentDateFrom").fill("");
      await page.locator("#paymentDateTo").fill("");
      await expect(page.locator("#paymentSummary")).toHaveText(
        "共 2 张收据 · 金额合计 ¥200.00",
      );
    });

    await test.step("本月快捷筛选：本地当前自然月首尾日期与金额合计联动", async () => {
      const range = localMonthRange();
      const [listResponse] = await Promise.all([
        page.waitForResponse((response) => {
          const url = response.url();
          return (
            url.includes("/app/api/v1/payments?") &&
            url.includes(`date_from=${range.dateFrom}`) &&
            url.includes(`date_to=${range.dateTo}`)
          );
        }),
        page.locator("#paymentThisMonthBtn").click(),
      ]);
      expect(listResponse.ok()).toBeTruthy();
      await expect(page.locator("#paymentDateFrom")).toHaveValue(range.dateFrom);
      await expect(page.locator("#paymentDateTo")).toHaveValue(range.dateTo);
      await expect(page.locator("#paymentSummary")).toHaveText(
        "共 2 张收据 · 金额合计 ¥200.00",
      );
      // 与收款列表接口既有的 amount_total 合计一致（300 收款 − 100 退款，作废 800 不计）。
      const payload = (await listResponse.json()) as { total: number; amount_total: number };
      expect(payload.total).toBe(2);
      expect(payload.amount_total).toBe(200);
    });

    expect(consoleErrors, "页面不应有控制台错误").toEqual([]);
  });
});

// 固定时钟 + 非 UTC 时区：锁定「本月」快捷筛选按浏览器本地自然月而非 UTC 月
// （2026-12-01 00:30 Asia/Shanghai 在 UTC 仍是 2026-11-30）。timezoneId 只写在
// 这个新建的顶层 describe 内，避免作用于既有主用例的浏览器时区。
test.describe("收款页本月快捷筛选（固定时钟 · Asia/Shanghai）", { tag: "@smoke" }, () => {
  test.use({ timezoneId: "Asia/Shanghai" });

  test("月初凌晨按本地自然月填入当月首尾日期", async ({ page }) => {
    const app = await startApp();
    try {
      await page.clock.setFixedTime(new Date("2026-12-01T00:30:00+08:00"));
      await page.goto(`${app.baseURL}/app/`, { waitUntil: "domcontentloaded" });
      await expect(page.locator("#meta")).toContainText("相对方", { timeout: 15_000 });
      await page.locator('#tabs button[data-tab="payments"]').click();
      await expect(page.locator("#view-payments")).toHaveClass(/active/);
      await page.locator("#paymentThisMonthBtn").click();
      await expect(page.locator("#paymentDateFrom")).toHaveValue("2026-12-01");
      await expect(page.locator("#paymentDateTo")).toHaveValue("2026-12-31");
    } finally {
      await app.stop();
    }
  });
});
