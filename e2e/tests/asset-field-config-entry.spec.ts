// 资产档案 → 资产字段配置直达入口（issue #258）。
//
// 业务含义：资产档案页工具栏「字段配置」次要按钮（#assetFieldConfigBtn）
// 跳转到「字段」页并直接选中「资产字段」页签；之后从顶栏「配置 → 字段」
// 默认入口进入时回到「合同字段」，不残留预定位状态。
// 本 spec 保持只读导航；若后续加入建字段/改数据步骤，改用 startApp() 独占数据目录。
import { expect, test } from "./support/app-fixture";
import { trackConsoleErrors } from "./support/ui";

test.describe("资产档案字段配置直达入口", () => {
  test("资产档案页「字段配置」直达资产字段页签，顶栏默认入口回到合同字段", async ({
    app,
    page,
  }) => {
    const consoleErrors = trackConsoleErrors(page);
    await page.goto(`${app.baseURL}/app/`, { waitUntil: "domcontentloaded" });
    await expect(page.locator("#tabs")).toBeVisible();
    // 等 bootstrap 落定：全新数据目录会自动切到新手引导，避免点击抢在
    // 自动切换前面被覆盖（与 nav-groups / realtime-fallback 用例同一处理）。
    await expect(page.locator("#meta")).toContainText("相对方", {
      timeout: 15_000,
    });

    const viewFields = page.locator("#view-fields");
    const entityTab = (name: string) =>
      viewFields.getByRole("button", { name, exact: true });

    await test.step("资产档案页：字段配置次要按钮可直达，既有工具栏锚点保留", async () => {
      await page.locator('#tabs button[data-tab="assets"]').click();
      await expect(page.locator("#view-assets")).toHaveClass(/active/);
      await expect(page.getByRole("button", { name: "字段配置", exact: true })).toBeVisible();
      const configBtn = page.locator("#assetFieldConfigBtn");
      await expect(configBtn).toBeVisible();
      await expect(configBtn).toHaveText("字段配置");
      await expect(configBtn).not.toHaveClass(/\bprimary\b/);
      await expect(page.locator("#assetSearch")).toBeVisible();
      await expect(page.locator("#assetStatusFilter")).toBeVisible();
      await expect(page.locator("#assetLeaseStatusFilter")).toBeVisible();
      await expect(page.locator("#newAssetBtn")).toBeVisible();
    });

    await test.step("点击字段配置：进入字段页并直接选中「资产字段」页签", async () => {
      await page.locator("#assetFieldConfigBtn").click();
      await expect(viewFields).toHaveClass(/active/);
      await expect(page.locator("#fieldEntityAssetTab")).toHaveClass(/active/);
      await expect(entityTab("资产字段")).toHaveClass(/active/);
      await expect(entityTab("合同字段")).not.toHaveClass(/active/);
      // 资产字段列结构：含「适用类型」列，不展示合同/相对方的台账、模板列。
      const headers = viewFields.locator("thead th");
      await expect(headers.filter({ hasText: /^适用类型$/ })).toHaveCount(1);
      await expect(headers.filter({ hasText: /^台账$/ })).toHaveCount(0);
      await expect(headers.filter({ hasText: /^模板$/ })).toHaveCount(0);
      await expect(viewFields.locator(".summary")).toContainText(/资产字段 \d+ 个/);
    });

    await test.step("同页再点顶栏「字段」：回到默认「合同字段」", async () => {
      await page.locator('#tabs button[data-tab="fields"]').click();
      await expect(viewFields).toHaveClass(/active/);
      await expect(page.locator("#fieldEntityContractTab")).toHaveClass(/active/);
      await expect(entityTab("合同字段")).toHaveClass(/active/);
      await expect(entityTab("资产字段")).not.toHaveClass(/active/);
      const headers = viewFields.locator("thead th");
      await expect(headers.filter({ hasText: /^适用类型$/ })).toHaveCount(0);
      await expect(headers.filter({ hasText: /^台账$/ })).toHaveCount(1);
      await expect(viewFields.locator(".summary")).toContainText(/合同字段 \d+ 个/);
    });

    await test.step("离开后重复直达与顶栏默认入口均保持正确页签", async () => {
      await page.locator('#tabs button[data-tab="assets"]').click();
      await expect(page.locator("#view-assets")).toHaveClass(/active/);
      await page.locator("#assetFieldConfigBtn").click();
      await expect(viewFields).toHaveClass(/active/);
      await expect(entityTab("资产字段")).toHaveClass(/active/);

      await page.locator('#tabs button[data-tab="assets"]').click();
      await expect(page.locator("#view-assets")).toHaveClass(/active/);
      await page.locator('#tabs button[data-tab="fields"]').click();
      await expect(viewFields).toHaveClass(/active/);
      await expect(entityTab("合同字段")).toHaveClass(/active/);
    });

    expect(
      consoleErrors,
      `浏览器控制台出现错误：\n${consoleErrors.join("\n")}`,
    ).toEqual([]);
  });
});
