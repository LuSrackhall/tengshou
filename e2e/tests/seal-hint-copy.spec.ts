// 公章页首屏说明与高级说明的渲染态门禁（issue #245）。
// 本地命令 + 夜间全量扩展层：用例体内独占 startApp() 临时数据目录，
// 顺序覆盖空列表首屏、高级说明默认收起与键盘展开、导入一枚公章后的已有列表。
import { join } from "node:path";
import type { Page } from "@playwright/test";
import { repoRoot, startApp } from "./support/app";
import { expect, test } from "./support/app-fixture";
import { collectPanelText } from "../tools/user-view-panel-text.mjs";

const SEAL_PATH = join(
  repoRoot(),
  "e2e",
  "fixtures",
  "contracts",
  "出租方公章.png",
);

const FORBIDDEN_HINT_TERMS = ["SHA-256", "sha256", "数据库", "文件路径", "盖章占位"];
const FORBIDDEN_PANEL_PHRASES = [
  "SHA-256 摘要",
  "不塞进数据库单元格",
  "文件路径",
  "盖章占位",
];

async function openSeals(page: Page, baseURL: string): Promise<void> {
  await page.goto(`${baseURL}/app/`, { waitUntil: "domcontentloaded" });
  await expect(page.locator("#meta")).toContainText("相对方", {
    timeout: 15_000,
  });
  await page.locator('#tabs button[data-tab="seals"]').click();
  await expect(page.locator("#view-seals")).toHaveClass(/active/);
}

/** 默认可见文本（未展开高级说明）必须保留业务化指引且不含实现短语。 */
async function expectDefaultPanelBusinessFacing(page: Page): Promise<void> {
  const panel = await collectPanelText(page);
  expect(panel.hasDialog).toBe(false);
  // collectPanelText 会按 PANEL_TEXT_LIMIT=2000 截断、异常时返回空串；
  // 长度与正向对照避免负向断言假绿。
  expect(panel.text.length).toBeLessThan(2000);
  expect(panel.text).toContain("上传公章图片");
  for (const phrase of FORBIDDEN_PANEL_PHRASES) {
    expect(panel.text).not.toContain(phrase);
  }
}

test.describe("公章页首屏说明业务化与高级说明", () => {
  test("公章页首屏说明业务化、高级说明默认收起可键盘展开，空列表与已有列表一致", async ({
    page,
  }) => {
    const app = await startApp();
    try {
      test.skip(app.dataDir === null, "外部服务模式不保证空库");
      await openSeals(page, app.baseURL);
      await expect(page.locator("#sealGrid .empty")).toBeVisible();

      // 首屏边界（空列表）。
      const hint = page.locator("#sealHint");
      await expect(hint).toBeVisible();
      await expect(hint).toContainText("上传");
      await expect(hint).toContainText("公章图片");
      await expect(hint).toContainText("模板");
      const hintText = await hint.innerText();
      for (const term of FORBIDDEN_HINT_TERMS) {
        expect(hintText).not.toContain(term);
      }

      // DOM 顺序：#view-seals .toolbar 之后、#sealSummary 之前（全仓多视图
      // 都有 class="toolbar"，必须限定在 #view-seals 作用域内）。
      const order = await page.evaluate(() => {
        const view = document.querySelector("#view-seals");
        if (!view) {
          return null;
        }
        const toolbar = view.querySelector(".toolbar");
        const hintNode = view.querySelector("#sealHint");
        const summary = view.querySelector("#sealSummary");
        if (!toolbar || !hintNode || !summary) {
          return null;
        }
        const follows = (first: Node, second: Node): boolean =>
          Boolean(
            first.compareDocumentPosition(second) &
              Node.DOCUMENT_POSITION_FOLLOWING,
          );
        return {
          hintAfterToolbar: follows(toolbar, hintNode),
          hintBeforeSummary: follows(hintNode, summary),
        };
      });
      expect(order).toEqual({ hintAfterToolbar: true, hintBeforeSummary: true });

      // 默认可见文本（空列表）。
      await expectDefaultPanelBusinessFacing(page);

      // 高级说明默认收起，可键盘展开且信息不丢失。
      const advanced = page.locator("#sealAdvanced");
      const summary = advanced.locator("summary");
      await expect(advanced).toHaveJSProperty("open", false);
      await expect(summary).toContainText("高级说明");
      await expect(summary).toContainText("公章图片");

      await summary.focus();
      await page.keyboard.press("Enter");
      await expect(advanced).toHaveJSProperty("open", true);
      await expect(advanced).toContainText("文件路径");
      await expect(advanced).toContainText("SHA-256 摘要");
      await expect(advanced).toContainText("不塞进数据库单元格");
      const expandedPanel = await collectPanelText(page);
      expect(expandedPanel.text).toContain("SHA-256 摘要");
      expect(expandedPanel.text).toContain("文件路径");

      await summary.focus();
      await page.keyboard.press("Enter");
      await expect(advanced).toHaveJSProperty("open", false);

      // 导入一枚公章进入「已有列表」状态。
      await page.locator("#importSealBtn").click();
      await expect(page.locator("#sealPickerDialog")).toBeVisible();
      await page.locator("#sealImportFileInput").setInputFiles(SEAL_PATH);
      const importDialog = page
        .getByRole("dialog")
        .filter({ has: page.getByRole("heading", { name: /导入公章图片/ }) });
      await expect(importDialog).toBeVisible();
      await importDialog.locator("#sealName").fill("文案门禁公章");
      await importDialog
        .getByRole("button", { name: "导入", exact: true })
        .click();
      await expect(importDialog).toBeHidden();
      await expect(
        page.locator('#view-seals .seal-card:has-text("文案门禁公章")'),
      ).toBeVisible({ timeout: 30_000 });

      // 已有列表边界。
      await expect(hint).toBeVisible();
      await expect(hint).toContainText("上传");
      await expect(hint).toContainText("模板");
      await expect(advanced).toHaveJSProperty("open", false);
      await expect(page.locator("#sealSummary")).toContainText("共 1 枚公章图片");
      await expectDefaultPanelBusinessFacing(page);
    } finally {
      await app.stop();
    }
  });
});
