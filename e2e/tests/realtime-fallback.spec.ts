// 场景：SSE 静默挂起时的轮询兜底与统计刷新。
//
// 业务含义：Windows 桌面壳（Wails 资产通道）无法流式传输 SSE——整段响应
// 要等 handler 返回才交给 WebView2，连接长期停在 CONNECTING，既没有 open
// 也没有 error。手机「长期码自助录入」提交后，桌面相对方列表必须仍能在数秒
// 内自动出现新档案（轮询兜底），顶栏「相对方 N 个」也要跟着刷新。
//
// 这里用 Playwright 路由把 /app/api/v1/events 永远挂起，精确复现该环境：
// 修复前不会启动轮询，列表与统计都不会更新；修复后 2.5s 看门狗接管。
import { expect, test } from "./support/app-fixture";
import { appUrl } from "./support/business-api";
import { shot, trackConsoleErrors } from "./support/ui";

const APP_HEADERS = { "X-Tengshou-App": "1" };

test.describe("SSE 挂起时的轮询兜底", () => {
  test("事件流不 open 也能自动刷新相对方列表与顶栏统计", async ({
    app,
    page,
  }, testInfo) => {
    const consoleErrors = trackConsoleErrors(page);
    let eventsRequests = 0;

    // 路由挂起：不 continue、不 fulfill，模拟 Windows 资产通道的缓冲行为。
    await page.route("**/app/api/v1/events*", () => {
      eventsRequests += 1;
      return new Promise<void>(() => {
        /* 永不完成：SSE 连接一直停在 CONNECTING */
      });
    });

    const stamp = Date.now().toString(36);
    const tenantName = `轮询兜底租户 ${stamp}`;
    const idNumber = `33010219800102${stamp.slice(-6).padEnd(6, "0")}`;

    await test.step("打开界面并等待轮询兜底接管", async () => {
      const response = await page.goto(`${app.baseURL}/app/`, {
        waitUntil: "domcontentloaded",
      });
      expect(response?.status()).toBe(200);
      await page.locator('#tabs button[data-tab="parties"]').click();
      await expect(page.locator("#view-parties")).toHaveClass(/active/);
      // SSE 被永久挂起：没有 open，也不会有 error；只有看门狗能启动轮询。
      await expect(page.locator(".live-status")).toHaveClass(/poll/, {
        timeout: 20_000,
      });
      expect(eventsRequests).toBeGreaterThan(0);
      await shot(page, testInfo, "01-SSE挂起后已降级轮询");
    });

    await test.step("写入新档案：模拟手机自助录入落库", async () => {
      const res = await page.request.post(appUrl(page, "/app/api/v1/parties"), {
        headers: APP_HEADERS,
        data: { name: tenantName, kind: "person", id_number: idNumber },
      });
      expect(res.status()).toBe(200);
    });

    await test.step("相对方列表与顶栏统计自动刷新", async () => {
      const row = page.locator(
        `#partyTable tr[data-id]:has-text("${tenantName}")`,
      );
      await expect(row).toBeVisible({ timeout: 8_000 });
      await expect(row).toContainText(idNumber);
      await expect(page.locator("#meta")).toContainText("相对方 1 个", {
        timeout: 8_000,
      });
      await expect(page.locator(".live-status")).toHaveClass(/poll/);
      await shot(page, testInfo, "02-轮询兜底已刷新列表与统计");
    });

    expect(
      consoleErrors,
      `浏览器控制台出现错误：\n${consoleErrors.join("\n")}`,
    ).toEqual([]);
  });
});
