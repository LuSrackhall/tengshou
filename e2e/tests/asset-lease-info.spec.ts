// 资产在租视图（S3 / REQ-007）：资产台账显示当前租户、当前合同编号、合同到期、
// 剩余天数、空置天数与租赁状态；支持「全部 / 在租 / 空置」筛选、按租户名称搜索与
// 在租月租金合计汇总（标准月租 / 日租折月 / 年租平摊三种方案的折算值均有断言）。
//
// 业务含义：在租/空置由存在生效合同派生，不手工维护；剩余天数 = 到期日 −
// 今天（逐日递减）；终止合同后房产恢复空置，空置天数从终止日期起算。
// 数据经页面接口准备，关键路径走界面；动态字段列数由字段定义决定，断言按
// 表头文本定位列，不依赖固定 td 下标。
import { expect, test } from "./support/app-fixture";
import type { Locator, Page } from "@playwright/test";
import { trackConsoleErrors } from "./support/ui";

const API_HEADERS = { "X-Tengshou-App": "1" };

/** 本地日期 +offset 天：与后端剩余/空置天数的「今天」口径一致。 */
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
    data: { kind: "person", name, id_number: `AL${Date.now()}` },
  });
  expect(response.ok(), "新建相对方失败").toBeTruthy();
  const payload = (await response.json()) as { item: { id: string } };
  return payload.item.id;
}

interface SeedRent {
  rent_scheme: string;
  monthly_rent?: number;
  daily_rent?: number;
  annual_rent?: number;
}

async function seedAsset(
  page: Page,
  app: { baseURL: string },
  name: string,
  rent: SeedRent = { rent_scheme: "natural_month", monthly_rent: 1500 },
): Promise<string> {
  const response = await page.request.post(`${app.baseURL}/app/api/v1/assets`, {
    headers: API_HEADERS,
    data: {
      name,
      data: { address: "E2E 在租视图路 9 号", room_no: "901" },
      ...rent,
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
): Promise<{ id: string; contract_no: string }> {
  const response = await page.request.post(`${app.baseURL}/app/api/v1/contracts`, {
    headers: API_HEADERS,
    data,
  });
  expect(response.ok(), `新建合同失败：${await response.text()}`).toBeTruthy();
  const payload = (await response.json()) as { item: { id: string; contract_no: string } };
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
    const dailyAssetName = `E2E 日租房产 ${stamp}`;
    const annualAssetName = `E2E 年租房产 ${stamp}`;
    const tenantID = await seedTenant(page, app, tenantName);
    const assetID = await seedAsset(page, app, assetName);
    // B/C 折算覆盖（ASSETVIEW-2）：日租 100（月租 = 日租 × 当月天数）与
    // 年租 36,000（月租 = 年租 ÷ 12），与 A 同租户，供租户搜索收窄后断言合计。
    const dailyAssetID = await seedAsset(page, app, dailyAssetName, {
      rent_scheme: "daily_to_month",
      daily_rent: 100,
    });
    const annualAssetID = await seedAsset(page, app, annualAssetName, {
      rent_scheme: "annual_average",
      annual_rent: 36000,
      daily_rent: 120,
    });
    const leasePeriod = {
      party_b_id: tenantID,
      year: new Date().getFullYear(),
      status: "active",
      signed_on: utcDay(-100),
      lease_start: utcDay(-100),
      lease_end: utcDay(12),
    };
    const contract = await seedContract(page, app, {
      ...leasePeriod,
      title: `E2E 在租视图合同 ${stamp}`,
      assets: [{ asset_id: assetID }],
    });
    await seedContract(page, app, {
      ...leasePeriod,
      title: `E2E 日租合同 ${stamp}`,
      assets: [{ asset_id: dailyAssetID }],
    });
    await seedContract(page, app, {
      ...leasePeriod,
      title: `E2E 年租合同 ${stamp}`,
      assets: [{ asset_id: annualAssetID }],
    });

    await page.goto(`${app.baseURL}/app/`, { waitUntil: "domcontentloaded" });
    await page.locator('#tabs button[data-tab="assets"]').click();
    await expect(page.locator("#view-assets")).toHaveClass(/active/);
    const row = page.locator(`#assetTable tbody tr[data-id]:has-text("${assetName}")`);
    await expect(row).toBeVisible();

    await test.step("在租派生：当前租户、当前合同编号、合同到期、剩余天数、空置天数", async () => {
      const tenantCell = await cellByHeader(page, row, "当前租户");
      await expect(tenantCell).toContainText(tenantName);
      await expect(tenantCell.locator(".contract-no")).toHaveText(contract.contract_no);
      await expect(await cellByHeader(page, row, "合同到期")).toHaveText(utcDay(12));
      await expect(await cellByHeader(page, row, "剩余天数")).toHaveText("12");
      await expect(await cellByHeader(page, row, "空置天数")).toHaveText("—");
      await expect(await cellByHeader(page, row, "租赁状态")).toHaveText("在租");
      // 汇总行给出在租 / 空置数量与在租资产月租金合计；数值受共享数据影响，
      // 这里只断言口径标题存在，数值在租户搜索收窄后断言。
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

    await test.step("按当前租户名称搜索资产，收窄后核对 A/B/C 三方案的月租金合计", async () => {
      await page.locator("#assetSearch").fill(tenantName);
      await expect(row).toBeVisible();
      await expect(
        page.locator(`#assetTable tbody tr[data-id]:has-text("${dailyAssetName}")`),
      ).toBeVisible();
      await expect(
        page.locator(`#assetTable tbody tr[data-id]:has-text("${annualAssetName}")`),
      ).toBeVisible();
      await expect(page.locator("#assetSummary")).toContainText(`搜索「${tenantName}」`);
      // 收窄到同一租户的三件在租资产后合计是确定值：
      // A 标准月租 1500 + B 日租 100 × 当月天数 + C 年租 36000 ÷ 12。
      const now = new Date();
      const daysThisMonth = new Date(now.getFullYear(), now.getMonth() + 1, 0).getDate();
      const expectedTotal = (1500 + 100 * daysThisMonth + 36000 / 12).toLocaleString(
        "zh-CN",
        { minimumFractionDigits: 2, maximumFractionDigits: 2 },
      );
      await expect(page.locator("#assetSummary")).toContainText(
        `在租月租金合计 ${expectedTotal} 元`,
      );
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
      const tenantCell = await cellByHeader(page, row, "当前租户");
      await expect(tenantCell).toHaveText("—");
      await expect(tenantCell.locator(".contract-no")).toHaveCount(0);
      await expect(await cellByHeader(page, row, "剩余天数")).toHaveText("—");
      await expect(await cellByHeader(page, row, "空置天数")).toHaveText("0");
    });

    expect(consoleErrors, "页面不应有控制台错误").toEqual([]);
  });
});
