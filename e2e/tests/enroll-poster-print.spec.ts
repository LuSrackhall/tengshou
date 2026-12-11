// 自助录入海报打印态样式回归（te-eyigj）：打印时 toast 必须隐藏、海报保留，
// 回到屏幕媒体后 toast 正常显示。参考 receipt-pdf.spec.ts 的 addInitScript
// 手法：替换 window.print，记录调用瞬间 body 已带 printing-poster 类。
// 海报功能仅在局域网模式可用，沿用 business-fixture 的 allowLan 启动。
import { expect, test } from "./support/business-fixture";
import { trackConsoleErrors } from "./support/ui";

test.describe("自助录入海报打印样式", () => {
  test("打印态隐藏 toast 且保留海报，屏幕态 toast 恢复显示", async ({
    app,
    page,
  }) => {
    const consoleErrors = trackConsoleErrors(page);
    await page.addInitScript(() => {
      const state = { printed: false, printingClass: false };
      (
        window as unknown as { __posterPrintState: typeof state }
      ).__posterPrintState = state;
      window.print = (): void => {
        state.printed = true;
        state.printingClass =
          document.body.classList.contains("printing-poster");
      };
    });

    await page.goto(`${app.baseURL}/app/`, { waitUntil: "domcontentloaded" });
    await expect(page.locator("#tabs")).toBeVisible();
    await page.locator('#tabs button[data-tab="parties"]').click();
    await expect(page.locator("#view-parties")).toHaveClass(/active/);
    await page.locator("#enrollPosterBtn").click();
    const dialog = page.getByRole("dialog").filter({
      has: page.getByRole("heading", { name: "自助录入海报（可打印）" }),
    });
    await expect(dialog).toBeVisible();
    await expect(dialog.locator(".poster-url code")).toContainText("/enroll/", {
      timeout: 15_000,
    });

    // 换码触发可见 toast；随后打印时该 toast 仍在显示窗口内。
    page.once("dialog", (confirm) => confirm.accept());
    await dialog.locator("#posterRotateBtn").click();
    const toast = page.locator("#toast");
    await expect(toast).toHaveClass(/show/);
    await expect(toast).toHaveText("已生成固定录入入口；可直接打印海报");

    // 点击「打印海报」：window.print 被替换，只记录调用瞬间的打印态。
    await dialog.locator("#posterPrintBtn").click();
    const printState = await page.evaluate(
      () =>
        (
          window as unknown as {
            __posterPrintState?: {
              printed: boolean;
              printingClass: boolean;
            };
          }
        ).__posterPrintState,
    );
    expect(printState?.printed, "点击打印海报应调用 window.print()").toBe(true);
    expect(
      printState?.printingClass,
      "调用 window.print() 前 body 应已添加 printing-poster 类",
    ).toBe(true);

    // 打印媒体：toast 隐藏，海报宿主与海报内容保留。
    await page.emulateMedia({ media: "print" });
    await expect(toast).toHaveCSS("display", "none");
    await expect(page.locator("#enrollPosterHost")).not.toHaveCSS(
      "display",
      "none",
    );
    await expect(page.locator("#enrollPosterSheet")).toBeVisible();

    // 回到屏幕媒体：打印规则不误伤屏幕态，toast 恢复显示。
    await page.emulateMedia({ media: "screen" });
    await expect(toast).not.toHaveCSS("display", "none");
    await expect(toast).toHaveCSS("opacity", "1");

    // 清理打印类（window.print 被替换后 afterprint 清理不会触发）。
    await page.evaluate(() =>
      document.body.classList.remove("printing-poster"),
    );
    await dialog.locator(".modal-head button.close").click();
    await expect(dialog).toBeHidden();

    expect(
      consoleErrors,
      `浏览器控制台出现错误：\n${consoleErrors.join("\n")}`,
    ).toEqual([]);
  });
});
