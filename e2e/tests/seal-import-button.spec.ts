// 导入公章图片按钮的可见反馈与完整选图链路（issue #243）。
// 点击 #importSealBtn 必须立即打开应用内「选择公章图片」弹窗，
// 与后续 SealImportModal 严格串行、同一时刻只有一个 role="dialog"，
// 并用 collectPanelText（用户视角评审口径）核对弹窗文本切换。
import { join } from "node:path";
import type { Page } from "@playwright/test";
import { repoRoot } from "./support/app";
import { expect, test } from "./support/app-fixture";
import { collectPanelText } from "../tools/user-view-panel-text.mjs";

declare global {
  interface Window {
    __restoreFileReader?: () => void;
  }
}

const SEAL_PATH = join(
  repoRoot(),
  "e2e",
  "fixtures",
  "contracts",
  "出租方公章.png",
);

async function openSeals(page: Page, baseURL: string): Promise<void> {
  await page.goto(`${baseURL}/app/`, { waitUntil: "domcontentloaded" });
  await expect(page.locator("#meta")).toContainText("相对方", {
    timeout: 15_000,
  });
  await page.locator('#tabs button[data-tab="seals"]').click();
  await expect(page.locator("#view-seals")).toHaveClass(/active/);
}

async function openPicker(page: Page): Promise<void> {
  await page.locator("#importSealBtn").click();
  await expect(page.locator("#sealPickerDialog")).toBeVisible();
  await expect(page.getByRole("dialog")).toHaveCount(1);
}

async function importValidSeal(
  page: Page,
  name: string,
): Promise<void> {
  await page.locator("#sealImportFileInput").setInputFiles(SEAL_PATH);
  const importDialog = page
    .getByRole("dialog")
    .filter({ has: page.getByRole("heading", { name: /导入公章图片/ }) });
  await expect(importDialog).toBeVisible();
  await expect(page.locator("#sealPickerDialog")).toBeHidden();
  await expect(page.getByRole("dialog")).toHaveCount(1);
  await importDialog.locator("#sealName").fill(name);
  await importDialog.getByRole("button", { name: "导入", exact: true }).click();
  await expect(importDialog).toBeHidden();
  await expect(page.locator("#toast.show")).toContainText("公章图片已导入");
  await expect(page.locator(`#view-seals .seal-card:has-text("${name}")`)).toBeVisible({
    timeout: 30_000,
  });
}

test.describe("导入公章图片按钮可见反馈与 E2E 门禁", () => {
  test("点击按钮后应用内弹窗可见，选文件后完成导入且全程唯一 dialog", async ({
    page,
    app,
  }) => {
    await openSeals(page, app.baseURL);
    await openPicker(page);
    const afterClick = await collectPanelText(page);
    expect(afterClick.hasDialog).toBe(true);
    expect(afterClick.text).toMatch(/^【当前弹窗】 选择公章图片/);

    // 弹窗内的可见入口可触发原生文件选择器；同时支持直接 setInputFiles。
    const chooserPromise = page.waitForEvent("filechooser");
    await page.locator('[data-action="choose-file"]').click();
    const chooser = await chooserPromise;
    await chooser.setFiles(SEAL_PATH);

    const importDialog = page
      .getByRole("dialog")
      .filter({ has: page.getByRole("heading", { name: /导入公章图片/ }) });
    await expect(importDialog).toBeVisible();
    await expect(page.locator("#sealPickerDialog")).toBeHidden();
    await expect(page.getByRole("dialog")).toHaveCount(1);
    const afterSelect = await collectPanelText(page);
    expect(afterSelect.hasDialog).toBe(true);
    expect(afterSelect.text).toMatch(/^【当前弹窗】 导入公章图片 · /);

    await importDialog.locator("#sealName").fill("按钮门禁公章");
    await importDialog.getByRole("button", { name: "导入", exact: true }).click();
    await expect(importDialog).toBeHidden();
    await expect(page.locator("#toast.show")).toContainText("公章图片已导入");
    await expect(
      page.locator('#view-seals .seal-card:has-text("按钮门禁公章")'),
    ).toBeVisible({ timeout: 30_000 });
    await expect(page.getByRole("dialog")).toHaveCount(0);
  });

  test("真实取消与关闭弹窗无脏数据、无残留 dialog，可继续重试", async ({
    page,
    app,
  }) => {
    await openSeals(page, app.baseURL);
    const initialCards = await page.locator("#view-seals .seal-card").count();
    await openPicker(page);
    // 真实取消不派发 change：直接关闭弹窗，不产生任何脏数据或提示。
    await page.locator("#sealPickerDialog").getByRole("button", { name: "关闭" }).click();
    await expect(page.locator("#sealPickerDialog")).toBeHidden();
    await expect(page.getByRole("dialog")).toHaveCount(0);
    await expect(page.locator("#view-seals .seal-card")).toHaveCount(initialCards);

    // 异常空 FileList 只走 @change 单一事件路径，给中性提示并保持弹窗打开。
    await openPicker(page);
    await page.locator("#sealImportFileInput").evaluate((input: HTMLInputElement) => {
      input.dispatchEvent(new Event("change"));
    });
    await expect(page.locator("#toast.show")).toContainText(
      "未选择图片，请重新选择 PNG / JPG 公章图片",
    );
    await expect(page.locator("#sealPickerDialog")).toBeVisible();
    await expect(page.getByRole("dialog")).toHaveCount(1);

    // 重试仍可完成导入。
    await importValidSeal(page, "取消重试公章");
    await expect(page.locator("#view-seals .seal-card")).toHaveCount(initialCards + 1);
  });

  test("超过 12MB 与非法类型均给出中文提示，弹窗保持打开且可重试", async ({
    page,
    app,
  }) => {
    await openSeals(page, app.baseURL);
    const initialCards = await page.locator("#view-seals .seal-card").count();
    await openPicker(page);
    await page.locator("#sealImportFileInput").setInputFiles({
      name: "oversize.png",
      mimeType: "image/png",
      buffer: Buffer.alloc(12 * 1024 * 1024 + 1),
    });
    await expect(page.locator("#toast.show")).toContainText(
      "公章图片文件过大，请压缩到 12MB 以内",
    );
    await expect(page.locator("#sealPickerDialog")).toBeVisible();
    await expect(page.getByRole("dialog")).toHaveCount(1);

    await page.locator("#sealImportFileInput").setInputFiles({
      name: "bad.txt",
      mimeType: "text/plain",
      buffer: Buffer.from("not-an-image"),
    });
    await expect(page.locator("#toast.show")).toContainText(
      "仅支持 PNG / JPG 公章图片",
    );
    await expect(page.locator("#sealPickerDialog")).toBeVisible();
    await expect(page.getByRole("dialog")).toHaveCount(1);
    await expect(page.locator("#view-seals .seal-card")).toHaveCount(initialCards);

    // 拖拽同样经过单一校验函数。
    await page.locator('[data-action="drop-zone"]').evaluate((zone: HTMLElement) => {
      const dataTransfer = new DataTransfer();
      dataTransfer.items.add(new File(["not-an-image"], "drop.txt", { type: "text/plain" }));
      zone.dispatchEvent(
        new DragEvent("drop", { bubbles: true, cancelable: true, dataTransfer }),
      );
    });
    await expect(page.locator("#toast.show")).toContainText(
      "仅支持 PNG / JPG 公章图片",
    );
    await expect(page.locator("#sealPickerDialog")).toBeVisible();

    await importValidSeal(page, "校验重试公章");
    await expect(page.locator("#view-seals .seal-card")).toHaveCount(initialCards + 1);
  });

  test("readFileBase64 失败替身给出中文错误提示，弹窗保持打开且可重试", async ({
    page,
    app,
  }) => {
    await openSeals(page, app.baseURL);
    const initialCards = await page.locator("#view-seals .seal-card").count();
    await openPicker(page);
    await page.evaluate(() => {
      const original = FileReader.prototype.readAsDataURL;
      FileReader.prototype.readAsDataURL = function readAsDataURL(): void {
        this.onerror?.(new ProgressEvent("error"));
      };
      window.__restoreFileReader = () => {
        FileReader.prototype.readAsDataURL = original;
      };
    });
    try {
      await page.locator("#sealImportFileInput").setInputFiles(SEAL_PATH);
      await expect(page.locator("#toast.show")).toContainText("读取文件失败");
      await expect(page.locator("#sealPickerDialog")).toBeVisible();
      await expect(page.getByRole("dialog")).toHaveCount(1);
      await expect(page.locator("#view-seals .seal-card")).toHaveCount(initialCards);
    } finally {
      await page.evaluate(() => window.__restoreFileReader?.());
    }
    await importValidSeal(page, "读取失败重试公章");
    await expect(page.locator("#view-seals .seal-card")).toHaveCount(initialCards + 1);
  });

  test("模板与 Excel 同类入口的空文件提示存在", async ({ page, app }) => {
    await openSeals(page, app.baseURL);
    // 替换图片：点替换并确认后，若异常空文件事件则给中性中文提示。
    const card = page.locator("#view-seals .seal-card").first();
    if (await card.count()) {
      page.once("dialog", (dialog) => void dialog.accept());
      await card.locator('[data-action="replace"]').click();
      await page.locator('#view-seals input[type="file"][accept="image/png,image/jpeg"]').evaluate(
        (input: HTMLInputElement) => {
          input.dispatchEvent(new Event("change"));
        },
      );
      await expect(page.locator("#toast.show")).toContainText("未选择图片，已取消替换");
    }

    await page.locator('#tabs button[data-tab="templates"]').click();
    await expect(page.locator("#view-templates")).toHaveClass(/active/);
    await page.locator('#view-templates input[type="file"][accept=".docx,.pdf"]').evaluate(
      (input: HTMLInputElement) => {
        input.dispatchEvent(new Event("change"));
      },
    );
    await expect(page.locator("#toast.show")).toContainText("未选择模板文件，已取消导入");

    await page.locator("#importFile").evaluate((input: HTMLInputElement) => {
      input.dispatchEvent(new Event("change"));
    });
    await expect(page.locator("#toast.show")).toContainText("未选择 Excel 文件，已取消导入");
  });
});
