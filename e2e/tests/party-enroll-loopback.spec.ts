// 仅本机模式（--loopback）下自助建档入口降级与引导闭环。
// 断言入口禁用 + 请求计数 0，不使用 force click 等伪断言。
import { expect, test } from "./support/app-fixture";
import { trackConsoleErrors } from "./support/ui";

interface Bootstrap {
  allow_lan: boolean;
}

async function readBootstrap(baseURL: string): Promise<Bootstrap> {
  const response = await fetch(`${baseURL}/app/api/v1/bootstrap`, {
    headers: { "X-Tengshou-App": "1" },
  });
  expect(response.status).toBe(200);
  return (await response.json()) as Bootstrap;
}

test("仅本机模式：入口禁用、指引可见、0 请求、设置与自检一致", async ({
  app,
  page,
}) => {
  const consoleErrors = trackConsoleErrors(page);
  const bootstrap = await readBootstrap(app.baseURL);
  if (bootstrap.allow_lan !== false) {
    test.skip(true, "PLAYWRIGHT_BASE_URL 外部服务非仅本机模式");
  }

  const posts: string[] = [];
  page.on("request", (request) => {
    if (
      request.method() === "POST" &&
      (request.url().includes("/app/api/v1/enroll-sessions") ||
        request.url().includes("/app/api/v1/enroll-entry/rotate"))
    ) {
      posts.push(request.url());
    }
  });

  const response = await page.goto(`${app.baseURL}/app/`, {
    waitUntil: "domcontentloaded",
  });
  expect(response?.status()).toBe(200);
  await page.locator('#tabs button[data-tab="parties"]').click();
  await expect(page.locator("#view-parties")).toHaveClass(/active/);

  const qrBtn = page.locator("#enrollQrBtn");
  const posterBtn = page.locator("#enrollPosterBtn");
  await expect(qrBtn).toBeDisabled();
  await expect(posterBtn).toBeDisabled();
  await expect(qrBtn).toContainText("仅本机模式不可用");
  await expect(posterBtn).toContainText("仅本机模式不可用");

  const guide = page.locator("#lanModeGuide");
  await expect(guide).toBeVisible();
  for (const keyword of ["http.allow_lan", "true", "--loopback", "重启"]) {
    await expect(guide).toContainText(keyword);
  }

  // 禁用态下不打开任何无出路弹窗，也不产生自助建档 POST 请求。
  await expect(page.getByRole("dialog")).toHaveCount(0);
  expect(posts).toEqual([]);

  await guide.locator("button").click();
  await expect(page.locator('#tabs button[data-tab="settings"]')).toHaveClass(/active/);
  const panel = page.locator("#lanModePanel");
  await expect(panel).toBeVisible();
  await expect(panel).toContainText("allow_lan=false");
  for (const keyword of ["http.allow_lan", "true", "--loopback", "重启"]) {
    await expect(panel).toContainText(keyword);
  }
  await expect(panel.locator("input[type=checkbox]")).toHaveCount(0);

  // 帮助 → 新手引导 → 本机自检与设置页同口径，点击「前往『设置』」落到设置页。
  await page.locator(".help-entry[data-tab=onboarding]").click();
  const lanCheck = page.locator(".onboard-check", { hasText: "局域网扫码签名" });
  await expect(lanCheck).toBeVisible();
  await expect(lanCheck).toContainText("http.allow_lan=false");
  for (const keyword of ["自助建档", "扫码签名", "--loopback", "重启"]) {
    await expect(lanCheck).toContainText(keyword);
  }
  await lanCheck.locator('button[data-target="settings"]').click();
  await expect(page.locator('#tabs button[data-tab="settings"]')).toHaveClass(/active/);
  await expect(page.locator("#lanModePanel")).toBeVisible();

  expect(posts).toEqual([]);
  expect(consoleErrors).toEqual([]);
});
