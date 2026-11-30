// 场景：SSE 静默挂起时的轮询兜底与统计刷新。
//
// 业务含义：Windows 桌面壳（Wails 资产通道）无法流式传输 SSE——整段响应
// 要等 handler 返回才交给 WebView2，连接长期停在 CONNECTING，既没有 open
// 也没有 error。手机「长期码自助录入」提交后，桌面相对方列表必须仍能在数秒
// 内自动出现新档案（轮询兜底），顶栏「相对方 N 个」也要跟着刷新。
//
// 这里用 Playwright 路由把 /app/api/v1/events 永远挂起，精确复现该环境：
// 修复前不会启动轮询，列表与统计都不会更新；修复后 2.5s 看门狗接管。
//
// 夹具是 worker 级的：同一 worker 内的多个用例共享一个服务与数据目录，
// 且全新数据目录会让顶层在 bootstrap 落定后自动切到「新手引导」。因此：
//   1. 先等顶栏统计出现（bootstrap 已落定）再点 tab，避免点击抢在自动切页
//      前面、激活态被覆盖（重试用新 worker 时必然踩到）；
//   2. 顶栏计数断言用增量（写入前记录、写入后 +1），不假设数据目录是空的。
import { expect, test } from "./support/app-fixture";
import { appUrl } from "./support/business-api";
import { shot, trackConsoleErrors } from "./support/ui";

const APP_HEADERS = { "X-Tengshou-App": "1" };

/** 从顶栏读取「相对方 N 个」计数；bootstrap 未落定时等待其出现。 */
async function readPartyCount(page: import("@playwright/test").Page): Promise<number> {
  const meta = page.locator("#meta");
  await expect(meta).toContainText("相对方", { timeout: 15_000 });
  const match = /相对方\s*(\d+)\s*个/.exec((await meta.textContent()) ?? "");
  if (!match) {
    throw new Error(`顶栏未找到「相对方 N 个」计数：${await meta.textContent()}`);
  }
  return Number(match[1]);
}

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
      // 等 bootstrap 落定（顶栏出现统计）再点 tab：全新数据目录会自动切到
      // 新手引导，若点击抢在它前面，激活态会被随后的自动切换覆盖。
      await readPartyCount(page);
      await page.locator('#tabs button[data-tab="parties"]').click();
      await expect(page.locator("#view-parties")).toHaveClass(/active/);
      // SSE 被永久挂起：没有 open，也不会有 error；只有看门狗能启动轮询。
      await expect(page.locator(".live-status")).toHaveClass(/poll/, {
        timeout: 20_000,
      });
      expect(eventsRequests).toBeGreaterThan(0);
      await shot(page, testInfo, "01-SSE挂起后已降级轮询");
    });

    let partiesBefore = 0;
    await test.step("写入新档案：模拟手机自助录入落库", async () => {
      partiesBefore = await readPartyCount(page);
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
      await expect(page.locator("#meta")).toContainText(
        `相对方 ${partiesBefore + 1} 个`,
        { timeout: 8_000 },
      );
      await expect(page.locator(".live-status")).toHaveClass(/poll/);
      await shot(page, testInfo, "02-轮询兜底已刷新列表与统计");
    });

    expect(
      consoleErrors,
      `浏览器控制台出现错误：\n${consoleErrors.join("\n")}`,
    ).toEqual([]);
  });
});
