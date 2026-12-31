// 备份导出可定位文件信息的渲染态 E2E 守护（issue #265）。
// 本地命令 + 夜间全量扩展层（非 CI blocking）：用例体内独占 startApp()，
// 覆盖正常导出文件名/toast/最近导出区/变更记录摘要与 page.route 导出失败负路径。
import { startApp } from "./support/app";
import { expect, test } from "./support/app-fixture";

const SIZE_TEXT = /\d+(\.\d+)? [KMGTPE]?B/;

async function openDataTab(page, baseURL) {
  await page.goto(`${baseURL}/app/`, { waitUntil: "domcontentloaded" });
  await expect(page.locator("#meta")).toContainText("相对方", { timeout: 15_000 });
  await page.locator('#tabs button[data-tab="data"]').click();
  await expect(page.locator("#view-data")).toHaveClass(/active/);
}

test.describe("备份导出可定位文件信息", () => {
  test("导出后 toast 与最近导出区展示同一文件名，变更记录摘要含完整备份 ID", async ({
    page,
  }) => {
    const app = await startApp();
    try {
      await openDataTab(page, app.baseURL);
      const external = app.dataDir === null;
      const downloadPromise = page.waitForEvent("download").catch(() => null);
      await page.locator("#exportBackupBtn").click();
      const download = await downloadPromise;
      const suggested = download ? download.suggestedFilename() : "";
      if (!external) {
        expect(await download.failure()).toBeNull();
      }

      const last = page.locator("#lastBackupExport");
      await expect(last).toBeVisible();
      const visibleName = await last.locator("code").textContent();
      expect(visibleName).toMatch(
        external ? /^tengshou-backup(-\d{8}-\d{6})?\.zip$/ : /^tengshou-backup-\d{8}-\d{6}\.zip$/,
      );
      if (suggested) {
        expect(suggested).toMatch(/^tengshou-backup-\d{8}-\d{6}\.zip$/);
        expect(visibleName).toBe(suggested);
      }
      await expect(page.locator("#toast.show")).toContainText(`已下载 ${visibleName}`);
      await expect(last).toContainText("浏览器默认下载目录");
      await expect(last).toContainText("恢复时请选择该 .zip 文件");
      await expect(last).toContainText(SIZE_TEXT);
      const lastText = await last.textContent();
      expect(lastText).not.toMatch(/\/Users\/|\/tmp\/|C:\\/);

      if (external) {
        return; // 外部模式不保证独占数据目录，不断言 changelog 首条与本次导出的映射。
      }
      await page.locator('#tabs button[data-tab="changelog"]').click();
      await expect(page.locator("#view-changelog")).toHaveClass(/active/);
      const resp = await page.request.get(`${app.baseURL}/app/api/v1/changelog?limit=500`);
      expect(resp.ok()).toBe(true);
      const payload = await resp.json();
      const entry = payload.items.find(
        (item) => item.entity === "backup" && item.action === "export",
      );
      expect(entry, "backup/export 变更记录应存在").toBeTruthy();
      const summary = page.locator("#changelogList .change-card .summary", {
        hasText: `导出完整备份包（${entry.entity_id}）`,
      });
      await expect(summary.first()).toBeVisible();
      await expect(summary.first()).toContainText("个文件");
      await expect(summary.first()).toContainText("数据库 schema v");
    } finally {
      await app.stop();
    }
  });

  test("导出失败时不展示最近导出区、错误 toast 出现且按钮恢复可点击", async ({
    page,
  }) => {
    const app = await startApp();
    try {
      await page.route("**/app/api/v1/backup/export", (route) =>
        route.fulfill({
          status: 500,
          contentType: "application/json",
          body: '{"error":"导出失败"}',
        }),
      );
      await openDataTab(page, app.baseURL);
      const downloadPromise = page.waitForEvent("download", { timeout: 2000 }).catch(() => null);
      await page.locator("#exportBackupBtn").click();
      expect(await downloadPromise).toBeNull();
      await expect(page.locator("#lastBackupExport")).toHaveCount(0);
      await expect(page.locator("#toast.show.error")).toContainText("请求失败（500）", { timeout: 10_000 });
      await expect(page.locator("#exportBackupBtn")).toBeEnabled();
    } finally {
      await app.stop();
    }
  });
});
