// 收据三联 PDF 文件层断言（REQ-008 测试加固）：真实生成 PDF 文件并直接读取
// PDF 文本，验证正常 / 作废 / 退款三种收据的三联内容与打印样式。
//
// Playwright `page.pdf()` 仅 Chromium 支持：WebKit（macOS CI）显式 skip，
// Linux / Windows 的 Chromium job 真实执行。文本提取用 pdfjs-dist legacy
// build（Node，无系统 pdftotext 依赖）。Chromium 生成的 PDF 文本层会把部分
// 汉字映射为康熙部首兼容字（如 ⽅/⾦），比较前统一做 NFKC 规范化。
import { expect, test } from "./support/app-fixture";
import { startApp } from "./support/app";
import type { Page, TestInfo } from "@playwright/test";
import { trackConsoleErrors } from "./support/ui";

const API_HEADERS = { "X-Tengshou-App": "1" };

/** 本地日期 +offset 天；与后端日期口径一致。 */
function utcDay(offset: number): string {
  const date = new Date();
  date.setDate(date.getDate() + offset);
  const month = String(date.getMonth() + 1).padStart(2, "0");
  const day = String(date.getDate()).padStart(2, "0");
  return `${date.getFullYear()}-${month}-${day}`;
}

async function seedTenant(
  page: Page,
  app: { baseURL: string },
  name: string,
): Promise<string> {
  const response = await page.request.post(`${app.baseURL}/app/api/v1/parties`, {
    headers: API_HEADERS,
    data: { kind: "person", name, id_number: `PR${Date.now()}` },
  });
  expect(response.ok(), "新建相对方失败").toBeTruthy();
  const payload = (await response.json()) as { item: { id: string } };
  return payload.item.id;
}

async function seedContract(
  page: Page,
  app: { baseURL: string },
  data: Record<string, unknown>,
): Promise<{ id: string; contract_no: string }> {
  const response = await page.request.post(`${app.baseURL}/app/api/v1/contracts`, {
    headers: API_HEADERS,
    data,
  });
  expect(response.ok(), `新建合同失败：${await response.text()}`).toBeTruthy();
  const payload = (await response.json()) as {
    item: { id: string; contract_no: string };
  };
  return payload.item;
}

/** PDF 文本规范化：NFKC 兼容字归一 + 常见部首兼容字映射 + 空白折叠。 */
function normalizePdfText(text: string): string {
  // Chromium 的 PDF 文本层会把个别汉字映射为 CJK 部首补充区字符，NFKC
  // 不会分解它们（实测「人⺠币」的 ⺠ U+2EA0），按收据固定文案显式归一。
  return text
    .normalize("NFKC")
    .replace(/⺠/g, "民")
    .replace(/\s+/g, " ");
}

/** 去掉全部空白后的文本：PDF 文本层会因字距/换行在字符间插空格。 */
function compactPdfText(text: string): string {
  return normalizePdfText(text).replace(/\s+/g, "");
}

/** 统计 needle 在 haystack 中的出现次数（空白不敏感）。 */
function countOccurrences(haystack: string, needle: string): number {
  return compactPdfText(haystack).split(compactPdfText(needle)).length - 1;
}

interface ExtractedPdf {
  pages: number;
  width: number;
  height: number;
  text: string;
}

async function extractPdf(buffer: Buffer): Promise<ExtractedPdf> {
  const pdfjs = await import("pdfjs-dist/legacy/build/pdf.mjs");
  const document = await pdfjs.getDocument({
    data: new Uint8Array(buffer),
    useSystemFonts: true,
  }).promise;
  try {
    const firstPage = await document.getPage(1);
    const viewport = firstPage.getViewport({ scale: 1 });
    const content = await firstPage.getTextContent();
    const raw = content.items
      .map((item) => ("str" in item ? item.str : ""))
      .join("");
    return {
      pages: document.numPages,
      width: viewport.width,
      height: viewport.height,
      text: normalizePdfText(raw),
    };
  } finally {
    await document.destroy();
  }
}

/** 按三联标题切分 PDF 文本，并断言每个标题恰出现一次且顺序正确。 */
function splitReceiptCopies(text: string): string[] {
  const compact = compactPdfText(text);
  const labels = ["存根联（开票方留存）", "收据联（付款方收执）", "记账联（记账凭证）"];
  const positions = labels.map((label) => {
    expect(countOccurrences(text, label), `PDF 应包含且仅包含一次「${label}」`).toBe(1);
    return compact.indexOf(compactPdfText(label));
  });
  expect(positions[0]).toBeLessThan(positions[1]);
  expect(positions[1]).toBeLessThan(positions[2]);
  return [
    compact.slice(positions[0], positions[1]),
    compact.slice(positions[1], positions[2]),
    compact.slice(positions[2]),
  ];
}

/** 断言三联的每一联都包含全部给定文案。 */
function expectEveryCopyContains(text: string, needles: string[]): void {
  const copies = splitReceiptCopies(text);
  for (const [index, copy] of copies.entries()) {
    for (const needle of needles) {
      expect(
        countOccurrences(copy, needle),
        `第 ${index + 1} 联缺少「${needle}」`,
      ).toBeGreaterThan(0);
    }
  }
}

/**
 * 点击打印按钮并生成真实 PDF。
 *
 * 测试在页面加载前替换 window.print：记录调用瞬间 body 是否已有
 * printing-receipt 类（验打印态），又不触发 headless Chromium 的原生打印
 * 行为。page.pdf() 自身按打印媒体渲染，另显式 emulateMedia("print") 保证
 * @media print 样式生效。
 */
async function captureReceiptPdf(
  page: Page,
  testInfo: TestInfo,
  name: string,
): Promise<ExtractedPdf> {
  const dialog = page.locator("#receiptPrintDialog");
  await expect(dialog).toBeVisible();
  await dialog.locator("#receiptPrintBtn").click();
  const printState = await page.evaluate(
    () =>
      (
        window as unknown as {
          __receiptPrintState?: { printed: boolean; printingClass: boolean };
        }
      ).__receiptPrintState,
  );
  expect(printState?.printed, "点击打印按钮应调用 window.print()").toBe(true);
  expect(
    printState?.printingClass,
    "调用 window.print() 前 body 应已添加 printing-receipt 类",
  ).toBe(true);

  await page.evaluate(() => document.body.classList.add("printing-receipt"));
  await page.emulateMedia({ media: "print" });
  const buffer = await page.pdf({ format: "A4", printBackground: true });
  await page.emulateMedia({ media: "screen" });
  await page.evaluate(() => document.body.classList.remove("printing-receipt"));

  await testInfo.attach(`${name}.pdf`, {
    body: buffer,
    contentType: "application/pdf",
  });
  return extractPdf(buffer);
}

test.describe("收据三联 PDF 文件层断言", () => {
  // page.pdf() 仅 Chromium 提供；macOS CI 只装 WebKit，明确跳过而不是改矩阵。
  test.skip(
    ({ browserName }) => browserName !== "chromium",
    "PDF 文件层断言依赖 page.pdf()，仅 Chromium 支持（macOS CI 使用 WebKit）",
  );

  test("真实生成 PDF 并校验正常 / 作废 / 退款收据三联内容", async ({
    page,
  }, testInfo) => {
    const consoleErrors = trackConsoleErrors(page);
    // 独占数据目录：收据号从 SJ-01-000001 起。worker 级 app 夹具的数据目录
    // 会被同 worker 的前序 spec 复用，编号若被消耗，硬编码的收据号断言
    // 就会超时（2026-12-20 Windows flake 的根因）。
    const app = await startApp();
    try {
    await page.addInitScript(() => {
      const state = { printed: false, printingClass: false };
      (
        window as unknown as { __receiptPrintState: typeof state }
      ).__receiptPrintState = state;
      window.print = (): void => {
        state.printed = true;
        state.printingClass =
          document.body.classList.contains("printing-receipt");
      };
    });

    const stamp = Date.now().toString(36);
    const tenantID = await seedTenant(page, app, `E2E PDF 收据租户 ${stamp}`);
    const year = new Date().getFullYear();
    const contract = await seedContract(page, app, {
      title: `E2E PDF 收据合同 ${stamp}`,
      party_b_id: tenantID,
      year,
      status: "active",
      signed_on: utcDay(-30),
      lease_start: utcDay(-30),
      lease_end: utcDay(335),
      amount: 1200,
    });

    await page.goto(`${app.baseURL}/app/`, { waitUntil: "domcontentloaded" });
    await page.locator('#tabs button[data-tab="payments"]').click();
    await expect(page.locator("#view-payments")).toHaveClass(/active/);

    const row = (receiptNo: string) =>
      page.locator(`#paymentTable tr[data-receipt-no="${receiptNo}"]`);
    const receiptDialog = page.locator("#receiptPrintDialog");
    const closeReceipt = async (): Promise<void> => {
      await receiptDialog
        .locator(".modal-foot")
        .getByRole("button", { name: "关闭" })
        .click();
      await expect(receiptDialog).toBeHidden();
    };

    await test.step("正常收据 PDF：A4 单页、三联字段完整、无 UI 文案", async () => {
      await page.locator("#newPaymentBtn").click();
      const dialog = page.locator("#paymentFormDialog");
      await expect(dialog).toBeVisible();
      await dialog.locator("#paymentContractSearch").fill(stamp);
      await expect(dialog.locator("#paymentContractSelect")).toBeVisible();
      await dialog.locator("#paymentContractSelect").selectOption(contract.id);
      await dialog.locator("#paymentAmount").fill("800");
      await dialog.locator("#paymentMethod").selectOption("现金");
      await dialog.locator("#paymentNote").fill("首笔租金");
      await dialog.locator("#paymentSaveBtn").click();
      await expect(receiptDialog).toContainText("SJ-01-000001");

      const pdf = await captureReceiptPdf(page, testInfo, "receipt-basic");
      expect(pdf.pages, "正常收据应为 A4 单页").toBe(1);
      expect(Math.abs(pdf.width - 595), "PDF 页宽应约为 A4（595pt）").toBeLessThanOrEqual(2);
      expect(Math.abs(pdf.height - 842), "PDF 页高应约为 A4（842pt）").toBeLessThanOrEqual(2);
      expect(countOccurrences(pdf.text, "SJ-01-000001"), "收据号每联一次").toBeGreaterThanOrEqual(3);
      expectEveryCopyContains(pdf.text, [
        "收款单位（甲方）",
        "交款人（乙方）",
        "合同编号",
        contract.contract_no,
        "收款事由",
        "金额（小写）",
        "¥800.00",
        "金额（大写）",
        "人民币捌佰元整",
        "收款方式",
        "收款日期",
        "开票/收款人签章",
        "单位盖章位",
        "本收据为内部收款凭证，非财政票据、非发票。",
      ]);
      expect(countOccurrences(pdf.text, "打印收据 ·"), "打印态不应包含弹窗标题").toBe(0);
      expect(countOccurrences(pdf.text, "关闭"), "打印态不应包含弹窗按钮").toBe(0);
      await closeReceipt();
    });

    await test.step("记第二笔收款 300 元（退款原收据 SJ-01-000002）", async () => {
      await page.locator("#newPaymentBtn").click();
      const dialog = page.locator("#paymentFormDialog");
      await expect(dialog).toBeVisible();
      await dialog.locator("#paymentContractSearch").fill(stamp);
      await expect(dialog.locator("#paymentContractSelect")).toBeVisible();
      await dialog.locator("#paymentContractSelect").selectOption(contract.id);
      await dialog.locator("#paymentAmount").fill("300");
      await dialog.locator("#paymentMethod").selectOption("微信");
      await dialog.locator("#paymentSaveBtn").click();
      await expect(receiptDialog).toContainText("SJ-01-000002");
      await closeReceipt();
    });

    await test.step("作废收据 PDF：每联各一次「作废」、横幅隐藏", async () => {
      await page.locator("#paymentIncludeVoided").check();
      await expect(row("SJ-01-000001")).toBeVisible();
      page.once("dialog", (dialog) => void dialog.accept());
      await row("SJ-01-000001").getByRole("button", { name: "作废" }).click();
      await expect(row("SJ-01-000001").locator(".badge.terminated")).toHaveText("作废");
      await expect(
        row("SJ-01-000001").getByRole("button", { name: "作废" }),
      ).toHaveCount(0);

      await row("SJ-01-000001").getByRole("button", { name: "打印" }).click();
      await expect(receiptDialog).toContainText("SJ-01-000001");
      const pdf = await captureReceiptPdf(page, testInfo, "receipt-void");
      expect(pdf.pages, "作废收据应为 A4 单页").toBe(1);
      expect(countOccurrences(pdf.text, "作废"), "三联各一次「作废」").toBe(3);
      expectEveryCopyContains(pdf.text, ["作废", "SJ-01-000001"]);
      expect(
        countOccurrences(pdf.text, "本收据已作废"),
        "打印样式应隐藏作废横幅",
      ).toBe(0);
      await closeReceipt();
    });

    await test.step("退款收据 PDF：每联含退款与原收据号", async () => {
      await row("SJ-01-000002").getByRole("button", { name: "退款" }).click();
      const dialog = page.locator("#paymentFormDialog");
      await expect(dialog).toContainText("记一笔退款");
      await expect(dialog.locator("#paymentRelated option:checked")).toContainText(
        "SJ-01-000002",
      );
      await dialog.locator("#paymentAmount").fill("100");
      await dialog.locator("#paymentSaveBtn").click();
      await expect(receiptDialog).toContainText("SJ-01-000003");
      await expect(receiptDialog).toContainText("退款");
      await expect(receiptDialog).toContainText("原收据号 SJ-01-000002");

      const pdf = await captureReceiptPdf(page, testInfo, "receipt-refund");
      expect(pdf.pages, "退款收据应为 A4 单页").toBe(1);
      expect(countOccurrences(pdf.text, "SJ-01-000003"), "退款收据号每联一次").toBeGreaterThanOrEqual(3);
      expectEveryCopyContains(pdf.text, ["退款", "原收据号", "SJ-01-000002"]);
      await closeReceipt();
    });

    expect(consoleErrors, "页面不应有控制台错误").toEqual([]);
    } finally {
      await app.stop();
    }
  });
});
