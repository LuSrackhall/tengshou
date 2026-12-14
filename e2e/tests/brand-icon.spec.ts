// 品牌图标（te-sn082）：顶栏 [data-brand-mark] 可见约 28px、与桌面图标/favicon
// 同源；/app/ 的 link[rel=icon] 指向独立 /app/favicon.svg（不再是内嵌 data URL），
// 该 URL 200 且为 image/svg+xml。
import { expect, test } from "./support/app-fixture";

test.describe("品牌图标", () => {
  test("顶栏标记、favicon 链接与 favicon 资源", async ({ app, page }) => {
    const response = await page.goto(`${app.baseURL}/app/`, {
      waitUntil: "domcontentloaded",
    });
    expect(response?.status()).toBe(200);

    // 等 bootstrap 落定，确保顶栏已渲染。
    await expect(page.locator("#meta")).toContainText("相对方", {
      timeout: 15_000,
    });

    const mark = page.locator("[data-brand-mark]");
    await expect(mark).toBeVisible();
    const box = await mark.boundingBox();
    expect(box, "品牌标记缺少布局盒").not.toBeNull();
    expect(box!.width).toBeGreaterThanOrEqual(20);
    expect(box!.height).toBeGreaterThanOrEqual(20);

    // 标记内联 SVG 与 favicon 同源（深绿底 + 象牙白回环笔触 + 金色落笔点）。
    const svg = mark.locator("svg");
    await expect(svg).toHaveCount(1);
    await expect(svg.locator("rect")).toHaveAttribute("fill", "#1f6f4a");
    await expect(svg.locator("circle")).toHaveAttribute("fill", "#e8c66a");

    // favicon 指向独立文件而非内嵌 data URL。
    const icon = page.locator('link[rel="icon"]');
    await expect(icon).toHaveAttribute("type", "image/svg+xml");
    await expect(icon).toHaveAttribute("href", "/app/favicon.svg");

    const favicon = await page.request.get(`${app.baseURL}/app/favicon.svg`);
    expect(favicon.status()).toBe(200);
    expect(favicon.headers()["content-type"]).toContain("image/svg+xml");
    const body = await favicon.text();
    expect(body).toContain("<svg");
    expect(body).toContain("#1f6f4a");
  });
});
