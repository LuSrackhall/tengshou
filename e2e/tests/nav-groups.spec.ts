// 顶栏导航分组（te-zw0vr）：业务 / 配置 / 系统 三组层级、新手引导移出常驻
// tab、顶栏「帮助」可再次进入。data-tab id 保持不变，既有用例继续可用。
import { expect, test } from "./support/app-fixture";

test.describe("顶栏导航分组", () => {
  test("三组标签与帮助入口", async ({ app, page }) => {
    const response = await page.goto(`${app.baseURL}/app/`, {
      waitUntil: "domcontentloaded",
    });
    expect(response?.status()).toBe(200);

    const tabs = page.locator("#tabs");
    await expect(tabs).toBeVisible();
    // 等 bootstrap 落定：全新数据目录会自动切到新手引导，避免点击抢在
    // 自动切换前面被覆盖（与 realtime-fallback 用例同一处理）。
    await expect(page.locator("#meta")).toContainText("相对方", {
      timeout: 15_000,
    });

    const groups = tabs.locator(".tab-group");
    await expect(groups).toHaveCount(3);
    await expect(groups.nth(0)).toContainText("业务");
    await expect(groups.nth(1)).toContainText("配置");
    await expect(groups.nth(2)).toContainText("系统");

    await expect(groups.nth(0).locator("button")).toHaveText([
      "合同台账",
      "档案",
      "资产档案",
    ]);
    await expect(groups.nth(1).locator("button")).toHaveText([
      "模板",
      "字段",
      "公章",
    ]);
    await expect(groups.nth(2).locator("button")).toHaveText([
      "变更记录",
      "数据安全",
      "设置",
    ]);

    // 新手引导不再占常驻 tab；帮助入口随时可重新进入。
    await expect(tabs.locator('button[data-tab="onboarding"]')).toHaveCount(0);
    await page.locator('#tabs button[data-tab="contracts"]').click();
    await expect(page.locator("#view-contracts")).toHaveClass(/active/);
    await page.locator('.help-entry[data-tab="onboarding"]').click();
    await expect(page.locator("#view-onboarding")).toHaveClass(/active/);
    await expect(page.locator(".help-entry")).toHaveClass(/active/);

    // 资产档案 tab 仍用原 data-tab id，标签已更名。
    await page.locator('#tabs button[data-tab="assets"]').click();
    await expect(page.locator("#view-assets")).toHaveClass(/active/);
    await expect(
      page.locator('#tabs button[data-tab="assets"]'),
    ).toHaveText("资产档案");
  });
});
