// issue #233：设置页分组导航与信息密度收敛。
//   - 1440×900 / 1280×800 四组跳转后标题完整落在 sticky 顶栏下方（有状态三次轮询停稳判据）
//   - 分组覆盖无孤儿卡片、无重复 ID，关键控件可见可操作，#view-settings.scrollHeight < 3400px
//   - MCP 配置默认收起但未展开可复制、可展开/收起；计费边界短提示 + 完整说明折叠
//
// 约定：每个用例独占 startApp()（空闲端口 + 临时数据目录），try/finally 回收；
// test.use({ reducedMotion: "reduce" }) 写在 describe 内。
import type { Locator, Page } from "@playwright/test";
import { startApp, type AppHandle } from "./support/app";
import { expect, test } from "./support/app-fixture";

const GROUPS = [
  { id: "settings-group-contract", label: "合同与单位" },
  { id: "settings-group-billing", label: "计费与签章告知" },
  { id: "settings-group-import", label: "模板与导入" },
  { id: "settings-group-system", label: "AI 与系统" },
] as const;

const GROUP_CHILDREN: Record<string, string[]> = {
  "settings-group-contract": ["#unitPartyPanel", "#pdfFontPanel"],
  "settings-group-billing": ["#billingRulesPanel", "#archiveReuseToggle"],
  "settings-group-import": ["#converterEffective"],
  "settings-group-system": [
    "#lanModePanel",
    "#mcpPanel",
    "#mcpWriteToggle",
    "#refreshMCPStatusBtn",
    "#agentActivityToggle",
  ],
};

const REQUIRED_IDS = [
  ...Object.values(GROUP_CHILDREN).flat(),
  "#settingsGroupNav",
  "#mcpStatusSummary",
  "#view-settings",
];

/** 跨三个独立轮询间隔观测目标 <h2> 的 y，值变化即清空样本，连续三次相等才视为停稳。 */
async function expectScrollSettled(page: Page, selector: string): Promise<void> {
  // 样本与上一次读数封闭在本次调用的轮询回调闭包内，不复用过期 lastY。
  let samples: number[] = [];
  let previousY: number | null = null;
  await expect
    .poll(
      async () => {
        const box = await page.locator(selector).boundingBox();
        if (box === null) {
          throw new Error(`滚动目标不可见：${selector}`);
        }
        const y = Math.round(box.y * 10) / 10;
        if (previousY !== null && y !== previousY) {
          samples = [];
        }
        previousY = y;
        samples.push(y);
        return samples.length;
      },
      { intervals: [100, 100, 100] },
    )
    .toBe(3);
}

async function gotoSettings(page: Page, app: AppHandle): Promise<void> {
  await page.goto(`${app.baseURL}/app/`, { waitUntil: "domcontentloaded" });
  await page.locator('#tabs button[data-tab="settings"]').click();
  await expect(page.locator("#view-settings")).toHaveClass(/active/);
  await expect(page.locator("#settingsGroupNav")).toBeVisible();
}

/** 分组覆盖、无孤儿无重复 ID 与关键控件可操作断言。 */
async function expectGroupCoverage(page: Page): Promise<void> {
  for (const group of GROUPS) {
    const section = page.locator(`#${group.id}`);
    await expect(section).toHaveCount(1);
    await expect(section.locator(".settings-group-title")).toHaveText(group.label);
    for (const selector of GROUP_CHILDREN[group.id]) {
      await expect(section.locator(selector)).toHaveCount(1);
      await expect(section.locator(selector).first()).toBeVisible();
    }
  }
  await expect(page.locator("#mcpPanel #agentActivityToggle")).toHaveCount(0);
  await expect(page.locator("#agentActivityToggle").first()).toBeVisible();

  const idCheck = await page.evaluate((ids: string[]) => {
    const problems: string[] = [];
    for (const selector of ids) {
      const id = selector.slice(1);
      const matches = document.querySelectorAll(selector);
      if (matches.length !== 1) {
        problems.push(`${selector}: 数量 ${matches.length}`);
        continue;
      }
      if (id === "view-settings" || id === "settingsGroupNav") {
        continue;
      }
      const el = matches[0];
      const section = el.closest("section[id^='settings-group-']");
      if (section === null) {
        problems.push(`${selector}: 孤儿卡片（不在任何分组内）`);
      }
    }
    return problems;
  }, REQUIRED_IDS);
  expect(idCheck).toEqual([]);

  for (const selector of [
    "#billingRulesPanel",
    "#archiveReuseToggle",
    "#mcpWriteToggle",
    "#refreshMCPStatusBtn",
    "#agentActivityToggle",
    "#lanModePanel",
    "#mcpPanel",
  ]) {
    const control = page.locator(selector).first();
    await expect(control).toBeVisible();
    await expect(control).toBeEnabled();
  }
}

async function expectGroupNavAndJump(
  page: Page,
  viewportHeight: number,
): Promise<void> {
  const nav = page.locator("#settingsGroupNav");
  await expect(nav).toHaveAttribute("aria-label", "设置分组");
  await expect(nav).toContainText("按业务域快速跳转");
  const buttons = nav.locator("button[data-group-id]");
  await expect(buttons).toHaveCount(GROUPS.length);
  for (let i = 0; i < GROUPS.length; i += 1) {
    await expect(buttons.nth(i)).toHaveText(GROUPS[i].label);
    await expect(buttons.nth(i)).toHaveAttribute("data-group-id", GROUPS[i].id);
  }

  const topbarHeight = (await page.locator(".topbar").boundingBox())?.height ?? 0;
  expect(topbarHeight).toBeGreaterThan(0);

  const lastGroupId = GROUPS[GROUPS.length - 1].id;
  for (let i = 0; i < GROUPS.length; i += 1) {
    const group = GROUPS[i];
    const button = nav.locator(`button[data-group-id="${group.id}"]`);
    await button.click();
    await expect(button).toHaveAttribute("aria-current", "true");
    // 有状态三次独立轮询采样等待滚动停稳，随后再断言标题位置。
    await expectScrollSettled(page, `#${group.id} > .settings-group-title`);
    const box = await page
      .locator(`#${group.id} > .settings-group-title`)
      .boundingBox();
    expect(box).not.toBeNull();
    if (box === null) {
      throw new Error(`标题不可见：${group.id}`);
    }

    if (box.y < topbarHeight || box.y + box.height > viewportHeight) {
      // 页底钳制分支（显式标注）：仅当已到页底、导航选中态正确、该组为最底部
      // section，且末组 <h2> 仍完整位于视口内（y >= 0）时才允许；y < 0 直接失败。
      const atBottom = await page.evaluate(
        () =>
          window.scrollY >=
          document.documentElement.scrollHeight - window.innerHeight - 1,
      );
      expect(group.id, `${group.id} 标题被顶栏遮挡或超出视口`).toBe(lastGroupId);
      expect(atBottom, `${group.id} 并非页底钳制`).toBe(true);
      expect(box.y, `${group.id} 标题滚出视口上方`).toBeGreaterThanOrEqual(0);
      expect(box.y + box.height, `${group.id} 标题超出视口底部`).toBeLessThanOrEqual(
        viewportHeight,
      );
    }
  }

  const contractY = (await page.locator("#settings-group-contract").boundingBox())
    ?.y ?? 0;
  const systemY = (await page.locator("#settings-group-system").boundingBox())?.y ?? 0;
  expect(contractY).toBeLessThan(systemY);
  await expect(page.locator("#unitPartyPanel")).toBeVisible();
  await expect(page.locator("#pdfFontPanel")).toBeVisible();
}

test.describe("设置页分组导航与滚动定位", () => {
  test.use({ reducedMotion: "reduce" });

  test("A. 1440×900 四组跳转无遮挡、分组覆盖完整且高度收敛", async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    const app = await startApp();
    try {
      await gotoSettings(page, app);
      await expectGroupNavAndJump(page, 900);
      await expectGroupCoverage(page);

      const archive = page.locator("#archiveReuseToggle").first();
      const initiallyChecked = await archive.isChecked();
      await expect(page.locator("#view-settings")).toContainText("风险提示");
      await archive.evaluate((el: HTMLInputElement) => {
        el.click();
      });
      await expect(page.locator("#view-settings")).toContainText("风险提示");
      await archive.evaluate((el: HTMLInputElement) => {
        el.click();
      });
      expect(await archive.isChecked()).toBe(initiallyChecked);

      const height = await page
        .locator("#view-settings")
        .evaluate((el: HTMLElement) => el.scrollHeight);
      expect(height, `#view-settings.scrollHeight=${height}`).toBeLessThan(3400);
    } finally {
      await app.stop();
    }
  });

  test("B. 1280×800 四组跳转无遮挡、分组覆盖完整且高度收敛", async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 800 });
    const app = await startApp();
    try {
      await gotoSettings(page, app);
      await expectGroupNavAndJump(page, 800);
      await expectGroupCoverage(page);

      const height = await page
        .locator("#view-settings")
        .evaluate((el: HTMLElement) => el.scrollHeight);
      expect(height, `#view-settings.scrollHeight=${height}`).toBeLessThan(3400);
      await expect(page.locator("#billingRulesPanel")).toBeVisible();
      await expect(page.locator("#archiveReuseToggle").first()).toBeVisible();
    } finally {
      await app.stop();
    }
  });
});

test.describe("设置页信息密度收敛", () => {
  test.use({ reducedMotion: "reduce" });

  test("C. MCP 片段默认收起仍可复制、可展开/收起，计费边界短提示与详情切换", async ({
    page,
  }) => {
    const app = await startApp();
    try {
      await gotoSettings(page, app);
      await expect(page.locator("#mcpPanel")).toBeVisible();
      const items: Locator = page.locator(".mcp-access-item[data-snippet-id]");
      await expect(items).toHaveCount(3);
      for (let i = 0; i < 3; i += 1) {
        await expect(items.nth(i).locator("pre.mcp-command")).toBeHidden();
        await expect(items.nth(i).locator('button[data-action="copy"]')).toBeVisible();
      }

      const first = items.nth(0);
      const last = items.nth(2);
      await expect(first).toHaveAttribute("data-snippet-id", "workbuddy");
      await expect(last).toHaveAttribute("data-snippet-id", "dsh");

      await first.locator('button[data-action="copy"]').click();
      await expect(page.locator("#toast.show")).toContainText("已复制");

      const firstPre = first.locator("pre.mcp-command");
      const firstToggle = first.locator('button[data-action="toggle"]');
      await expect(firstToggle).toHaveAttribute("aria-expanded", "false");
      await firstToggle.click();
      await expect(firstToggle).toHaveAttribute("aria-expanded", "true");
      await expect(firstPre).toBeVisible();
      const firstText = (await firstPre.textContent()) ?? "";
      expect(firstText).toContain("mcp");
      expect(firstText).toContain("--data-dir");
      await firstToggle.click();
      await expect(firstToggle).toHaveAttribute("aria-expanded", "false");
      await expect(firstPre).toBeHidden();

      const lastPre = last.locator("pre.mcp-command");
      const lastToggle = last.locator('button[data-action="toggle"]');
      await lastToggle.click();
      await expect(lastToggle).toHaveAttribute("aria-expanded", "true");
      await expect(lastPre).toBeVisible();
      const lastText = (await lastPre.textContent()) ?? "";
      expect(lastText).toContain("- insert:");
      expect(lastText).not.toBe(firstText);
      await lastToggle.click();
      await expect(lastPre).toBeHidden();

      await expect(page.locator("#billingRuleBoundaryNotes")).toContainText("算头不算尾");
      await expect(page.locator("#billingRuleBoundaryNotes")).toContainText("1/31 → 2/28");
      await expect(page.locator("#billingRuleBoundaryDetails")).toBeHidden();
      const detailsToggle = page.locator("#billingRuleBoundaryNotesToggle");
      await detailsToggle.click();
      await expect(detailsToggle).toHaveAttribute("aria-expanded", "true");
      await expect(page.locator("#billingRuleBoundaryDetails")).toBeVisible();
      await expect(page.locator("#billingRuleBoundaryDetails")).toContainText(
        "不自动混用规则",
      );
      await expect(page.locator("#billingRuleBoundaryDetails")).toContainText("闰年");
      await detailsToggle.click();
      await expect(detailsToggle).toHaveAttribute("aria-expanded", "false");
      await expect(page.locator("#billingRuleBoundaryDetails")).toBeHidden();
    } finally {
      await app.stop();
    }
  });
});
