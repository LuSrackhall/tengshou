// issue #246 公章 ↔ 模板 ↔ 标定双向引导 E2E 门禁。
//
// 本地命令 + 夜间全量扩展层（不进 smoke 白名单）：每个用例独占 startApp()
// 的临时数据目录与空闲回环端口，不依赖外网或固定端口，finally 中回收。
//
// 有意的测试替身边界：用例 4/5/6 用 POST /app/api/v1/templates/import 直接
// 调导入接口造 PDF 模板（UI 导入路径已由 template-assist.spec.ts /
// template-calibrate-drag.spec.ts 覆盖，参照 template-empty-guide.spec.ts
// 的边界声明风格）。
import { readFile } from "node:fs/promises";
import { join } from "node:path";
import type { Page } from "@playwright/test";
import { repoRoot, startApp } from "./support/app";
import { expect, test } from "./support/app-fixture";
import { appUrl } from "./support/business-api";
import { collectPanelText } from "../tools/user-view-panel-text.mjs";

const SEAL_PATH = join(
  repoRoot(),
  "e2e",
  "fixtures",
  "contracts",
  "出租方公章.png",
);
const TEMPLATE_PDF_PATH = join(repoRoot(), "e2e", "fixtures", "template.pdf");
const FORBIDDEN_TERMS = [
  "盖章占位",
  "SHA-256 摘要",
  "不塞进数据库单元格",
  "文件路径",
  "SHA-256",
  "sha256",
  "数据库",
];

async function openApp(page: Page, baseURL: string): Promise<void> {
  const response = await page.goto(`${baseURL}/app/`, {
    waitUntil: "domcontentloaded",
  });
  expect(response?.status()).toBe(200);
  await expect(page.locator("#meta")).toContainText("相对方", {
    timeout: 15_000,
  });
}

async function openSeals(page: Page): Promise<void> {
  await page.locator('#tabs button[data-tab="seals"]').click();
  await expect(page.locator("#view-seals")).toHaveClass(/active/);
}

async function importTemplateViaApi(page: Page, name: string): Promise<void> {
  await expect(page.locator(".live-status")).toHaveClass(/sse|poll/, {
    timeout: 20_000,
  });
  // 等 SSE onopen 的追赶刷新（350ms 调度）落定，避免掩盖导入事件未送达。
  await page.waitForTimeout(600);
  const pdfBytes = await readFile(TEMPLATE_PDF_PATH);
  const importRes = await page.request.post(
    appUrl(page, "/app/api/v1/templates/import"),
    {
      headers: { "X-Tengshou-App": "1" },
      data: {
        name,
        file_name: "template.pdf",
        file_base64: pdfBytes.toString("base64"),
      },
    },
  );
  expect(
    importRes.ok(),
    `导入 PDF 模板失败：${await importRes.text()}`,
  ).toBeTruthy();
  await expect(page.locator("#meta")).toContainText("模板 1 版", {
    timeout: 15_000,
  });
}

async function openFirstTemplateEditor(page: Page): Promise<void> {
  await page.locator('#tabs button[data-tab="templates"]').click();
  await expect(page.locator("#view-templates")).toHaveClass(/active/);
  const firstRow = page.locator("#templateTable tr[data-id]").first();
  await expect(firstRow).toBeVisible();
  await firstRow.click();
  await expect(page.locator("#tplCloseBtn")).toBeVisible();
  // 等 PDF 第 1 页尺寸加载完成，否则点「添加位置」会先报页未加载而不是校验错误。
  await expect(page.locator('.tpl-page[data-page="1"]')).toBeVisible();
}

async function importSealViaUi(page: Page, name: string): Promise<void> {
  await page.locator("#importSealBtn").click();
  await expect(page.locator("#sealPickerDialog")).toBeVisible();
  await page.locator("#sealImportFileInput").setInputFiles(SEAL_PATH);
  const importDialog = page
    .getByRole("dialog")
    .filter({ has: page.getByRole("heading", { name: /导入公章图片/ }) });
  await expect(importDialog).toBeVisible();
  await importDialog.locator("#sealName").fill(name);
  await importDialog.getByRole("button", { name: "导入", exact: true }).click();
  await expect(importDialog).toBeHidden();
  await expect(
    page.locator(`#view-seals .seal-card:has-text("${name}")`),
  ).toBeVisible({ timeout: 30_000 });
}

test.describe("公章 ↔ 模板 ↔ 标定双向引导", () => {
  test("公章页「下一步」入口：空列表可见并进入模板页", async ({ page }) => {
    const app = await startApp();
    try {
      test.skip(app.dataDir === null, "外部服务模式不保证空库");
      await openApp(page, app.baseURL);
      await openSeals(page);
      await expect(page.locator("#sealGrid .empty")).toBeVisible();

      await expect(page.locator("#sealNextStep")).toBeVisible();
      const nextBtn = page.locator("#sealNextTemplatesBtn");
      await expect(nextBtn).toBeVisible();
      const buttonText = await nextBtn.innerText();
      for (const token of ["下一步", "模板", "盖章位置"]) {
        expect(buttonText).toContain(token);
      }
      for (const term of FORBIDDEN_TERMS) {
        expect(buttonText).not.toContain(term);
      }

      const panel = await collectPanelText(page);
      expect(panel.hasDialog).toBe(false);
      expect(panel.text.length).toBeLessThan(2000);
      expect(panel.text).toContain("下一步：到「模板」标定盖章位置");

      await nextBtn.click();
      await expect(page.locator("#view-templates")).toHaveClass(/active/);
    } finally {
      await app.stop();
    }
  });

  test("导入公章后：toast 保留既有文案并带下一步后缀，下一步入口仍进模板页", async ({
    page,
  }) => {
    const app = await startApp();
    try {
      test.skip(app.dataDir === null, "外部服务模式不保证空库");
      await openApp(page, app.baseURL);
      await openSeals(page);

      await page.locator("#importSealBtn").click();
      await expect(page.locator("#sealPickerDialog")).toBeVisible();
      await page.locator("#sealImportFileInput").setInputFiles(SEAL_PATH);
      const importDialog = page
        .getByRole("dialog")
        .filter({ has: page.getByRole("heading", { name: /导入公章图片/ }) });
      await expect(importDialog).toBeVisible();
      await importDialog.locator("#sealName").fill("引导门禁公章");
      await importDialog
        .getByRole("button", { name: "导入", exact: true })
        .click();
      await expect(importDialog).toBeHidden();

      const toast = page.locator("#toast.show");
      await expect(toast).toContainText("公章图片已导入");
      await expect(toast).toContainText("下一步");
      await expect(
        page.locator('#view-seals .seal-card:has-text("引导门禁公章")'),
      ).toBeVisible({ timeout: 30_000 });

      const nextBtn = page.locator("#sealNextTemplatesBtn");
      await expect(nextBtn).toBeVisible();
      await nextBtn.click();
      await expect(page.locator("#view-templates")).toHaveClass(/active/);
    } finally {
      await app.stop();
    }
  });

  test("模板页空态引导：公章入口进入公章页，既有入口保持", async ({
    page,
  }) => {
    const app = await startApp();
    try {
      test.skip(app.dataDir === null, "外部服务模式不保证空库");
      await openApp(page, app.baseURL);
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
      await expect(guide).toContainText("先上传公章图片");

      const goSealsBtn = page.locator("#templateEmptyGoSealsBtn");
      await expect(goSealsBtn).toBeVisible();
      await expect(page.locator("#templateEmptyGoPartiesBtn")).toBeVisible();
      await expect(page.locator("#templateEmptyImportBtn")).toBeVisible();
      await expect(goSealsBtn).toContainText("公章");

      await goSealsBtn.click();
      await expect(page.locator("#view-seals")).toHaveClass(/active/);
      await expect(page.locator("#sealGrid .empty")).toBeVisible();

      await page.locator('#tabs button[data-tab="templates"]').click();
      await expect(page.locator("#view-templates")).toHaveClass(/active/);
      await page.locator("#templateEmptyGoPartiesBtn").click();
      await expect(page.locator("#view-parties")).toHaveClass(/active/);
    } finally {
      await app.stop();
    }
  });

  test("标定编辑器无公章图片：显示去上传公章图片入口、校验保留、未脏时点击进入公章页", async ({
    page,
  }) => {
    const app = await startApp();
    try {
      test.skip(app.dataDir === null, "外部服务模式不保证空库");
      await openApp(page, app.baseURL);
      await importTemplateViaApi(page, "引导测试模板");
      await openFirstTemplateEditor(page);

      await page.locator("#tplAddKind").selectOption("seal");
      await page.locator("#tplAddSealMode").selectOption("seal");
      await expect(page.locator("#tplAddSeal")).toBeVisible();
      await expect(page.locator("#tplAddSeal")).toContainText(
        "（还没有公章图片）",
      );
      await expect(page.locator("#tplGoUploadSealBtn")).toBeVisible();

      await page.locator("#tplAddPlace").click();
      await expect(page.locator("#toast.show")).toContainText(
        "请先选择或导入公章图片",
      );
      await expect(
        page.locator("#tplPlacementList .tpl-list-item"),
      ).toHaveCount(0);

      await page.locator("#tplGoUploadSealBtn").click();
      await expect(page.locator("#view-seals")).toHaveClass(/active/);
      await expect(page.locator("#tplCloseBtn")).toHaveCount(0);
      await expect(page.getByRole("dialog")).toHaveCount(0);
    } finally {
      await app.stop();
    }
  });

  test("标定编辑器脏状态：取消留在编辑器，确认后关闭并进入公章页", async ({
    page,
  }) => {
    const app = await startApp();
    try {
      test.skip(app.dataDir === null, "外部服务模式不保证空库");
      await openApp(page, app.baseURL);
      await importTemplateViaApi(page, "脏状态引导测试模板");
      await openFirstTemplateEditor(page);

      // 勾选「字段值白底遮盖」→ markDirty()，不依赖字段绑定或 PDF 页加载。
      await page.locator("#tplMaskFieldValues").check();
      await page.locator("#tplAddKind").selectOption("seal");
      await page.locator("#tplAddSealMode").selectOption("seal");
      const goUpload = page.locator("#tplGoUploadSealBtn");
      await expect(goUpload).toBeVisible();

      // 取消分支：留在编辑器，不切 tab。
      let cancelMessage = "";
      page.once("dialog", (dialog) => {
        cancelMessage = dialog.message();
        void dialog.dismiss();
      });
      await goUpload.click();
      expect(cancelMessage).toContain("未保存");
      expect(cancelMessage).toContain("公章图片");
      await expect(page.locator("#tplCloseBtn")).toBeVisible();
      await expect(page.locator("#view-templates")).toHaveClass(/active/);
      await expect(page.locator("#view-seals")).not.toHaveClass(/active/);

      // 确认分支：关闭编辑器并进入公章页。
      page.once("dialog", (dialog) => {
        void dialog.accept();
      });
      await goUpload.click();
      await expect(page.locator("#tplCloseBtn")).toHaveCount(0);
      await expect(page.locator("#view-seals")).toHaveClass(/active/);
      await expect(page.getByRole("dialog")).toHaveCount(0);
    } finally {
      await app.stop();
    }
  });

  test("已有公章时：不渲染去上传入口，下拉正常列出并可选公章添加位置", async ({
    page,
  }) => {
    const app = await startApp();
    try {
      test.skip(app.dataDir === null, "外部服务模式不保证空库");
      await openApp(page, app.baseURL);
      await importTemplateViaApi(page, "已有公章引导测试模板");
      await openSeals(page);
      await expect(page.locator("#sealGrid .empty")).toBeVisible();
      await importSealViaUi(page, "已有公章门禁");

      await page.locator('#tabs button[data-tab="templates"]').click();
      await expect(page.locator("#view-templates")).toHaveClass(/active/);
      const firstRow = page.locator("#templateTable tr[data-id]").first();
      await expect(firstRow).toBeVisible();
      await firstRow.click();
      await expect(page.locator("#tplCloseBtn")).toBeVisible();
      await expect(page.locator('.tpl-page[data-page="1"]')).toBeVisible();

      await page.locator("#tplAddKind").selectOption("seal");
      await page.locator("#tplAddSealMode").selectOption("seal");
      // 先等 listSeals() 落定、公章选项出现，再做负向断言，避免首帧闪现造成假绿。
      await expect(page.locator("#tplAddSeal")).toContainText("已有公章门禁");
      await expect(page.locator("#tplGoUploadSealBtn")).toHaveCount(0);

      const sealOption = page
        .locator("#tplAddSeal option")
        .filter({ hasText: "已有公章门禁" })
        .first();
      const sealValue = await sealOption.getAttribute("value");
      expect(sealValue, "公章选项应带非空 value").toBeTruthy();
      await page.locator("#tplAddSeal").selectOption(sealValue ?? "");
      await page.locator("#tplAddPlace").click();
      await expect(
        page.locator("#tplPlacementList .tpl-list-item"),
      ).toHaveCount(1);
    } finally {
      await app.stop();
    }
  });
});
