// 资产在租视图（S3 / REQ-007）：资产台账显示当前租户、合同到期、剩余天数、
// 空置天数与租赁状态；支持「全部 / 在租 / 空置」筛选、按租户名称搜索与
// 在租月租金合计汇总。
//
// 业务含义：在租/空置由存在生效合同派生，不手工维护；剩余天数 = 到期日 −
// 今天（逐日递减）；终止合同后房产恢复空置，空置天数从终止日期起算。
// 数据经页面接口准备，关键路径走界面；动态字段列数由字段定义决定，断言按
// 表头文本定位列，不依赖固定 td 下标。
import { expect, test } from "./support/app-fixture";
import type { Locator, Page } from "@playwright/test";
import { trackConsoleErrors } from "./support/ui";

const API_HEADERS = { "X-Tengshou-App": "1" };

/** UTC 日期 +offset 天：与后端剩余/空置天数的「今天」口径一致。 */
function utcDay(offset: number): string {
  const date = new Date();
  date.setUTCDate(date.getUTCDate() + offset);
  return date.toISOString().slice(0, 10);
}

async function seedTenant(page: Page, app: { baseURL: string }, name: string): Promise<string> {
  const response = await page.request.post(`${app.baseURL}/app/api/v1/parties`, {
    headers: API_HEADERS,
    data: { kind: "person", name, id_number: `AL${Date.now()}` },
  });
  expect(response.ok(), "新建相对方失败").toBeTruthy();
  const payload = (await response.json()) as { item: { id: string } };
  return payload.item.id;
}

async function seedAsset(page: Page, app: { baseURL: string }, name: string): Promise<string> {
  const response = await page.request.post(`${app.baseURL}/app/api/v1/assets`, {
    headers: API_HEADERS,
    data: {
      name,
      data: { address: "E2E 在租视图路 9 号", room_no: "901" },
      rent_scheme: "natural_month",
      monthly_rent: 1500,
    },
  });
  expect(response.ok(), "新建资产失败").toBeTruthy();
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

/** 按表头文本定位单元格：资产台账的动态字段列数由字段定义决定。 */
async function cellByHeader(page: Page, row: Locator, label: string): Promise<Locator> {
  const headers = page.locator("#assetTable thead th");
  const count = await headers.count();
  for (let index = 0; index < count; index += 1) {
    const text = (await headers.nth(index).textContent())?.trim();
    if (text === label) {
      return row.locator("td").nth(index);
    }
  }
  throw new Error(`资产台账缺少列「${label}」`);
}

test.describe("资产在租视图", () => {
  test("当前租户/到期/剩余/空置派生正确，筛选与租户搜索可用", async ({ app, page }) => {
    const consoleErrors = trackConsoleErrors(page);
    const stamp = Date.now().toString(36);
    const tenantName = `E2E 在租租户 ${stamp}`;
    const assetName = `E2E 在租房产 ${stamp}`;
    const tenantID = await seedTenant(page, app, tenantName);
    const assetID = await seedAsset(page, app, assetName);
    const contract = await seedContract(page, app, {
      party_b_id: tenantID,
      year: new Date().getFullYear(),
      title: `E2E 在租视图合同 ${stamp}`,
      status: "active",
      signed_on: utcDay(-100),
      lease_start: utcDay(-100),
      lease_end: utcDay(12),
      assets: [{ asset_id: assetID }],
    });

    await page.goto(`${app.baseURL}/app/`, { waitUntil: "domcontentloaded" });
    await page.locator('#tabs button[data-tab="assets"]').click();
    await expect(page.locator("#view-assets")).toHaveClass(/active/);
    const row = page.locator(`#assetTable tbody tr[data-id]:has-text("${assetName}")`);
    await expect(row).toBeVisible();

    await test.step("在租派生：当前租户、合同到期、剩余天数、空置天数", async () => {
      await expect(await cellByHeader(page, row, "当前租户")).toContainText(tenantName);
      await expect(await cellByHeader(page, row, "合同到期")).toHaveText(utcDay(12));
      await expect(await cellByHeader(page, row, "剩余天数")).toHaveText("12");
      await expect(await cellByHeader(page, row, "空置天数")).toHaveText("—");
      await expect(await cellByHeader(page, row, "租赁状态")).toHaveText("在租");
      // 汇总行给出在租 / 空置数量与在租资产月租金合计（数值受共享数据影响，
      // 只断言口径标题存在）。
      await expect(page.locator("#assetSummary")).toContainText("在租月租金合计");
    });

    await test.step("租赁状态筛选：在租 / 空置可叠加", async () => {
      const filter = page.locator("#assetLeaseStatusFilter");
      await filter.selectOption("vacant");
      await expect(row).toBeHidden();
      await expect(page.locator("#assetSummary")).toContainText("仅空置");
      await filter.selectOption("rented");
      await expect(row).toBeVisible();
      await expect(page.locator("#assetSummary")).toContainText("仅在租");
      await filter.selectOption("");
      await expect(row).toBeVisible();
    });

    await test.step("按当前租户名称搜索资产", async () => {
      await page.locator("#assetSearch").fill(tenantName);
      await expect(row).toBeVisible();
      await expect(page.locator("#assetSummary")).toContainText(`搜索「${tenantName}」`);
      await page.locator("#assetSearch").fill("");
      await expect(row).toBeVisible();
    });

    await test.step("终止合同后恢复空置，空置天数从终止日期起算", async () => {
      const response = await page.request.post(
        `${app.baseURL}/app/api/v1/contracts/${contract.id}/terminate`,
        { headers: API_HEADERS, data: { terminated_on: utcDay(0), reason: "early" } },
      );
      expect(response.ok(), `终止合同失败：${await response.text()}`).toBeTruthy();
      await page.reload({ waitUntil: "domcontentloaded" });
      await page.locator('#tabs button[data-tab="assets"]').click();
      await expect(row).toBeVisible();
      await expect(await cellByHeader(page, row, "租赁状态")).toHaveText("空置");
      await expect(await cellByHeader(page, row, "当前租户")).toHaveText("—");
      await expect(await cellByHeader(page, row, "剩余天数")).toHaveText("—");
      await expect(await cellByHeader(page, row, "空置天数")).toHaveText("0");
    });

    expect(consoleErrors, "页面不应有控制台错误").toEqual([]);
  });
});
