// 模板页空状态引导与顶栏 PDF 模板计数（issue #232）。
//
// 每个用例独占 startApp()（全新临时数据目录 + 空闲回环端口），在 finally
// 中回收，避免共享数据目录让「空库」前提随用例顺序漂移。
//
// 有意的测试替身边界：
// - 用例 2 用 page.route 改写真实 bootstrap 响应，构造 stats.templates=1 与
//   pdf_templates=0 的 HTML-only 形态（等价 demo 种子 1 条 html / 0 条 pdf），
//   不依赖 CJK 字体渲染示例 PDF；
// - 用例 4 用 page.request.post 直接调导入接口造数（UI 导入路径已有
//   template-assist.spec.ts 等覆盖），聚焦不刷新页面的实时刷新与计数口径。
import { readFile } from "node:fs/promises";
import { join } from "node:path";
import { repoRoot, startApp } from "./support/app";
import { expect, test } from "./support/app-fixture";
import { appUrl } from "./support/business-api";

test.describe("模板页空状态引导与顶栏模板计数", () => {
  test("空库：顶栏计数与模板页空状态引导、两个入口", async ({ page }) => {
    const app = await startApp();
    try {
      const response = await page.goto(`${app.baseURL}/app/`, {
        waitUntil: "domcontentloaded",
      });
      expect(response?.status()).toBe(200);

      const meta = page.locator("#meta");
      await expect(meta).toContainText("相对方", { timeout: 15_000 });
      await expect(meta).toContainText("模板 0 版");

      await page.locator('#tabs button[data-tab="templates"]').click();
      await expect(page.locator("#view-templates")).toHaveClass(/active/);
      await expect(page.locator("#templateSummary")).toContainText(
        "共 0 个模板 · 0 个版本",
      );

      const guide = page.locator("[data-template-empty-guide]");
      await expect(guide).toBeVisible();
      await expect(guide).toContainText(
        "默认单位名称来自『相对方』里标记为本方的档案",
      );
      await expect(guide).toContainText("请导入 Word/PDF 模板");
      await expect(page.locator("#templateEmptyGoPartiesBtn")).toBeVisible();
      await expect(page.locator("#templateEmptyImportBtn")).toBeVisible();

      // 入口一：跳「档案」（相对方）。
      await page.locator("#templateEmptyGoPartiesBtn").click();
      await expect(page.locator("#view-parties")).toHaveClass(/active/);

      // 入口二：复用既有 triggerImport()，弹出文件选择器。
      await page.locator('#tabs button[data-tab="templates"]').click();
      await expect(page.locator("#view-templates")).toHaveClass(/active/);
      const chooserPromise = page.waitForEvent("filechooser");
      await page.locator("#templateEmptyImportBtn").click();
      const chooser = await chooserPromise;
      await chooser.setFiles(join(repoRoot(), "e2e", "fixtures", "template.pdf"));
    } finally {
      await app.stop();
    }
  });

  test("HTML-only 种子形态：顶栏读 pdf_templates 而非 stats.templates", async ({ page }) => {
    const app = await startApp();
    try {
      // 改写 bootstrap 响应，让 stats.templates 与 pdf_templates 刻意不等。
      await page.route("**/app/api/v1/bootstrap", async (route) => {
        const resp = await route.fetch();
        const json = (await resp.json()) as {
          stats?: Record<string, unknown>;
          [key: string]: unknown;
        };
        await route.fulfill({
          response: resp,
          json: {
            ...json,
            stats: { ...json.stats, templates: 1 },
            pdf_templates: 0,
          },
        });
      });

      const response = await page.goto(`${app.baseURL}/app/`, {
        waitUntil: "domcontentloaded",
      });
      expect(response?.status()).toBe(200);

      const meta = page.locator("#meta");
      await expect(meta).toContainText("相对方", { timeout: 15_000 });
      await expect(meta).toContainText("模板 0 版");
      await expect(meta).not.toContainText("模板 1 版");

      await page.locator('#tabs button[data-tab="templates"]').click();
      await expect(page.locator("#view-templates")).toHaveClass(/active/);
      await expect(page.locator("#templateSummary")).toContainText(
        "共 0 个模板 · 0 个版本",
      );
      await expect(page.locator("[data-template-empty-guide]")).toBeVisible();
    } finally {
      await app.stop();
    }
  });

  test("有搜索词无匹配：不展示默认单位名引导", async ({ page }) => {
    const app = await startApp();
    try {
      await page.goto(`${app.baseURL}/app/`, {
        waitUntil: "domcontentloaded",
      });
      await expect(page.locator("#meta")).toContainText("相对方", {
        timeout: 15_000,
      });

      await page.locator('#tabs button[data-tab="templates"]').click();
      await expect(page.locator("#view-templates")).toHaveClass(/active/);
      await expect(page.locator("[data-template-empty-guide]")).toBeVisible();

      await page.locator("#templateSearch").fill("不存在");
      await expect(page.locator("#templateSummary")).toContainText(
        "搜索「不存在」",
      );
      await expect(page.locator("#templateEmptyGuide")).toHaveCount(0);
      await expect(page.locator("#templateTable td.empty")).toContainText(
        "还没有 PDF 模板",
      );
    } finally {
      await app.stop();
    }
  });

  test("导入 PDF 模板后顶栏与模板页计数一致（实时刷新，不 reload）", async ({ page }) => {
    const app = await startApp();
    try {
      const response = await page.goto(`${app.baseURL}/app/`, {
        waitUntil: "domcontentloaded",
      });
      expect(response?.status()).toBe(200);

      const meta = page.locator("#meta");
      await expect(meta).toContainText("相对方", { timeout: 15_000 });
      await expect(page.locator(".live-status")).toHaveClass(/sse|poll/, {
        timeout: 20_000,
      });
      // 等 SSE onopen 的追赶刷新（350ms 调度）落定，避免掩盖导入事件未送达。
      await page.waitForTimeout(600);

      const pdfBytes = await readFile(
        join(repoRoot(), "e2e", "fixtures", "template.pdf"),
      );
      const importRes = await page.request.post(
        appUrl(page, "/app/api/v1/templates/import"),
        {
          headers: { "X-Tengshou-App": "1" },
          data: {
            name: "空状态引导测试模板",
            file_name: "template.pdf",
            file_base64: pdfBytes.toString("base64"),
          },
        },
      );
      expect(
        importRes.ok(),
        `导入 PDF 模板失败：${await importRes.text()}`,
      ).toBeTruthy();

      // 不调用 page.reload()：等待 data-changed → 350ms → bootstrap 重取。
      await expect(meta).toContainText("模板 1 版", { timeout: 15_000 });

      await page.locator('#tabs button[data-tab="templates"]').click();
      await expect(page.locator("#view-templates")).toHaveClass(/active/);
      await expect(page.locator("#templateSummary")).toContainText(
        "共 1 个模板 · 1 个版本",
      );
      await expect(page.locator("#templateEmptyGuide")).toHaveCount(0);

      // 次要契约断言（全部实时断言之后）：bootstrap 与列表 total 同口径。
      const bootstrapRes = await page.request.get(
        appUrl(page, "/app/api/v1/bootstrap"),
      );
      const listRes = await page.request.get(
        appUrl(page, "/app/api/v1/templates?kind=pdf&limit=500"),
      );
      const bootstrapJson = (await bootstrapRes.json()) as {
        pdf_templates?: number;
      };
      const listJson = (await listRes.json()) as { total?: number };
      expect(bootstrapJson.pdf_templates).toBe(listJson.total);

      await page.reload({ waitUntil: "domcontentloaded" });
      await expect(meta).toContainText("相对方", { timeout: 15_000 });
      await expect(meta).toContainText("模板 1 版");
    } finally {
      await app.stop();
    }
  });
});
