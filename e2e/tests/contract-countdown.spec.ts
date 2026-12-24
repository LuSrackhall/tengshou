// 合同倒计时（S3 / REQ-006）：合同台账新增一直可见的「剩余天数」数值列。
//
// 业务含义：剩余天数 = 租赁到期日 − 今天（到期当天为 0，已过期为负数），
// 逐日递减、按紧急程度着色；状态徽标保持短标签，不拼接「剩 N 天」长句；
// 草稿/无到期日显示占位符。列设置默认勾选该派生列，用户可自行隐藏。
// 倒计时按本地日历日计算（与后端派生口径一致），数据经页面接口准备。
import { expect, test } from "./support/app-fixture";
import type { Locator, Page } from "@playwright/test";
import { trackConsoleErrors } from "./support/ui";

const API_HEADERS = { "X-Tengshou-App": "1" };

/** 本地日期 +offset 天：与后端 deriveDaysRemaining 的「今天」口径一致。 */
function utcDay(offset: number): string {
  const date = new Date();
  date.setDate(date.getDate() + offset);
  const month = String(date.getMonth() + 1).padStart(2, "0");
  const day = String(date.getDate()).padStart(2, "0");
  return `${date.getFullYear()}-${month}-${day}`;
}

async function seedTenant(page: Page, app: { baseURL: string }, name: string): Promise<string> {
  const response = await page.request.post(`${app.baseURL}/app/api/v1/parties`, {
    headers: API_HEADERS,
    data: { kind: "person", name, id_number: `CD${Date.now()}` },
  });
  expect(response.ok(), "新建相对方失败").toBeTruthy();
  const payload = (await response.json()) as { item: { id: string } };
  return payload.item.id;
}

async function seedContract(
  page: Page,
  app: { baseURL: string },
  data: Record<string, unknown>,
): Promise<{ id: string }> {
  const response = await page.request.post(`${app.baseURL}/app/api/v1/contracts`, {
    headers: API_HEADERS,
    data,
  });
  expect(response.ok(), `新建合同失败：${await response.text()}`).toBeTruthy();
  const payload = (await response.json()) as { item: { id: string } };
  return payload.item;
}

function header(page: Page, label: string): Locator {
  return page.getByRole("columnheader", { name: label, exact: true });
}

test.describe("合同倒计时", () => {
  test("剩余天数数值列一直可见、按紧急度着色，列设置可隐藏", async ({ app, page }) => {
    const consoleErrors = trackConsoleErrors(page);
    const stamp = Date.now().toString(36);
    const tenantID = await seedTenant(page, app, `E2E 倒计时租户 ${stamp}`);
    const year = new Date().getFullYear();
    const base = {
      party_b_id: tenantID,
      year,
      status: "active",
      signed_on: utcDay(-300),
      lease_start: utcDay(-300),
    };
    const far = await seedContract(page, app, {
      ...base, title: `E2E 倒计时远期 ${stamp}`, lease_end: utcDay(30),
    });
    const dueToday = await seedContract(page, app, {
      ...base, title: `E2E 倒计时今天 ${stamp}`, lease_end: utcDay(0),
    });
    const overdue = await seedContract(page, app, {
      ...base, title: `E2E 倒计时逾期 ${stamp}`, lease_end: utcDay(-1),
    });
    const draft = await seedContract(page, app, {
      ...base, status: "draft", title: `E2E 倒计时草稿 ${stamp}`, lease_end: utcDay(5),
    });

    await page.goto(`${app.baseURL}/app/`, { waitUntil: "domcontentloaded" });
    await page.locator('#tabs button[data-tab="contracts"]').click();
    await expect(page.locator("#view-contracts")).toHaveClass(/active/);

    const row = (id: string): Locator => page.locator(`#contractTable tr[data-id="${id}"]`);

    await test.step("默认关键列含剩余天数，逐日倒计时为数值", async () => {
      await expect(header(page, "剩余天数")).toBeVisible();
      // 关键词收窄到本用例合同，避免并行数据干扰。
      await page.locator("#contractSearch").fill(stamp);
      await expect(page.locator("#contractSummary")).toContainText(`搜索「${stamp}」`);
      await expect(row(far.id).locator("td.days-remaining")).toHaveText("30");
      await expect(row(dueToday.id).locator("td.days-remaining")).toHaveText("0");
      await expect(row(overdue.id).locator("td.days-remaining")).toHaveText("-1");
      // 草稿不显示倒计时（派生规则：仅生效合同且有到期日）。
      await expect(row(draft.id).locator("td.days-remaining")).toHaveText("—");
    });

    await test.step("数字按紧急度着色：正常 / 临近 / 逾期", async () => {
      await expect(row(far.id).locator("td.days-remaining")).not.toHaveClass(/soon|overdue/);
      await expect(row(dueToday.id).locator("td.days-remaining")).toHaveClass(/soon/);
      await expect(row(overdue.id).locator("td.days-remaining")).toHaveClass(/overdue/);
      // 状态徽标保持短标签：到期提醒仍在状态列，倒计时只在数值列。
      await expect(row(overdue.id).locator("td.status-cell")).toContainText("已到期未续签");
      await expect(row(dueToday.id).locator("td.status-cell")).toContainText("即将到期");
    });

    await test.step("列设置默认勾选，可自行隐藏再恢复", async () => {
      await page.locator("#contractTable thead #ledgerColumnsBtn").click();
      const dialog = page
        .getByRole("dialog")
        .filter({ has: page.getByRole("heading", { name: "台账列设置" }) });
      await expect(dialog).toBeVisible();
      const checkbox = dialog.locator('[data-column-key="days_remaining"]');
      await expect(checkbox).toBeChecked();
      await checkbox.uncheck();
      await dialog.getByRole("button", { name: "完成" }).click();
      await expect(dialog).toBeHidden();
      await expect(header(page, "剩余天数")).toHaveCount(0);
      // 恢复默认后派生列回到默认勾选。
      await page.locator("#contractTable thead #ledgerColumnsBtn").click();
      await dialog.locator("#restoreLedgerColumnsBtn").click();
      await expect(checkbox).toBeChecked();
      await dialog.getByRole("button", { name: "完成" }).click();
      await expect(header(page, "剩余天数")).toBeVisible();
    });

    expect(consoleErrors, "页面不应有控制台错误").toEqual([]);
  });
});
