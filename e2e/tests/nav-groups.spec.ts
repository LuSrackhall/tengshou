// 顶栏导航分组（te-zw0vr）：业务 / 配置 / 系统 三组层级、新手引导移出常驻
// tab、顶栏「帮助」可再次进入。data-tab id 保持不变，既有用例继续可用。
import { startApp } from "./support/app";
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
      "工作台",
      "合同台账",
      "履约看板",
      "收款",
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

  test("全新数据自动进入新手引导，跳过 toast 指向帮助", async ({ page }) => {
    // 独占的发布形态服务：空白数据目录保证 show_guide=true；同 worker 的
    // app 夹具数据目录可能已有模板/合同，不能稳定复现首装状态。
    const app = await startApp();
    try {
      const response = await page.goto(`${app.baseURL}/app/`, {
        waitUntil: "domcontentloaded",
      });
      expect(response?.status()).toBe(200);

      // show_guide=true：bootstrap 落定后自动停在引导页，且引导不占常驻 tab。
      await expect(page.locator("#meta")).toContainText("相对方", {
        timeout: 15_000,
      });
      await expect(page.locator("#view-onboarding")).toHaveClass(/active/);
      await expect(
        page.locator('#tabs button[data-tab="onboarding"]'),
      ).toHaveCount(0);

      // 跳过：toast 指引从顶部「帮助」重新打开。
      await page.locator("#onboardSkipBtn").click();
      await expect(page.locator("#toast")).toHaveClass(/show/);
      await expect(page.locator("#toast")).toContainText("帮助");

      // 帮助入口可再次进入。
      await page.locator('#tabs button[data-tab="contracts"]').click();
      await page.locator('.help-entry[data-tab="onboarding"]').click();
      await expect(page.locator("#view-onboarding")).toHaveClass(/active/);
      await expect(page.locator(".help-entry")).toHaveClass(/active/);
    } finally {
      await app.stop();
    }
  });

  test("全部常驻 tab 可达且激活态正确", async ({ app, page }) => {
    const response = await page.goto(`${app.baseURL}/app/`, {
      waitUntil: "domcontentloaded",
    });
    expect(response?.status()).toBe(200);
    await expect(page.locator("#meta")).toContainText("相对方", {
      timeout: 15_000,
    });

    // 常驻 tab 逐一点击：对应视图与按钮都必须获得 active。
    const tabIds = [
      "home",
      "contracts",
      "dashboard",
      "payments",
      "parties",
      "assets",
      "templates",
      "fields",
      "seals",
      "changelog",
      "data",
      "settings",
    ] as const;
    for (const tabId of tabIds) {
      const button = page.locator(`#tabs button[data-tab="${tabId}"]`);
      await button.click();
      await expect(page.locator(`#view-${tabId}`)).toHaveClass(/active/);
      await expect(button).toHaveClass(/active/);
    }
  });
});
