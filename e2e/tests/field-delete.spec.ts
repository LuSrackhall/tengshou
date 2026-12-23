// 字段删除与字段页标注（te-kdall 评审 fix lane 补齐验收证据）。
//
// 业务含义：字段页对普通（用户自建）字段提供归档 / 恢复 / 删除；删除只移除
// 字段定义，已录入的历史值保留（确认弹窗写明这一点）。系统（内核）字段锁定：
// 显示「系统字段·锁定」，没有归档与删除入口；相对方证件号还标注
// 「新建档案必填」——它是建档规则必填，不是字段定义的 required。
//
// 本用例会新建并最终删除字段，但归档/恢复过程中会短暂改动共享数据目录里的
// 字段定义，因此用独立临时数据目录的发布形态服务（同 asset-dynamic-fields）。
import type { Locator, Page } from "@playwright/test";
import { expect, test } from "./support/app-fixture";
import { startApp } from "./support/app";
import { trackConsoleErrors } from "./support/ui";

async function runScenario(baseURL: string, page: Page): Promise<void> {
  const consoleErrors = trackConsoleErrors(page);
  const stamp = Date.now().toString(36);
  const label = `临时字段${stamp}`;

  await page.goto(`${baseURL}/app/`, { waitUntil: "domcontentloaded" });
  await expect(page.locator("#tabs")).toBeVisible();
  await page.locator('#tabs button[data-tab="fields"]').click();
  await expect(page.locator("#view-fields")).toHaveClass(/active/);

  const toast = page.locator("#toast");
  const rowFor = (text: string): Locator =>
    page.locator(
      `#view-fields tbody tr[data-id]:has(td:first-child:has-text("${text}"))`,
    );
  const entityTab = (name: string): Locator =>
    page.locator("#view-fields").getByRole("button", { name, exact: true });

  await test.step("系统字段锁定：显示「系统字段·锁定」，无归档/删除入口", async () => {
    const builtIn = rowFor("合同编号");
    await expect(builtIn).toBeVisible();
    await expect(builtIn.locator("td").first()).toContainText("系统字段·锁定");
    await expect(
      builtIn.getByRole("button", { name: "归档", exact: true }),
    ).toHaveCount(0);
    await expect(
      builtIn.getByRole("button", { name: "删除", exact: true }),
    ).toHaveCount(0);
  });

  await test.step("相对方证件号：字段页标注「新建档案必填」", async () => {
    await entityTab("相对方字段").click();
    const idNumber = rowFor("证件号");
    await expect(idNumber).toBeVisible();
    // 必填列（名称 类型 必填 …）带建档规则徽标。
    await expect(idNumber.locator("td").nth(2)).toContainText("新建档案必填");
    await entityTab("合同字段").click();
  });

  await test.step("资产下沉字段：普通字段语义，可归档与恢复", async () => {
    await entityTab("资产字段").click();
    const roomNo = rowFor("房号");
    await expect(roomNo).toBeVisible();
    await expect(roomNo.locator("td").first()).not.toContainText("系统字段·锁定");
    await expect(roomNo.locator("td").nth(2)).toHaveText("房产");
    await expect(
      roomNo.getByRole("button", { name: "归档", exact: true }),
    ).toBeVisible();
    await expect(
      roomNo.getByRole("button", { name: "删除", exact: true }),
    ).toBeVisible();

    page.once("dialog", (confirm) => void confirm.accept());
    await roomNo.getByRole("button", { name: "归档", exact: true }).click();
    await expect(toast).toContainText("字段已归档");
    await page
      .locator("#view-fields")
      .getByLabel("显示已归档", { exact: true })
      .check();
    const archivedRoom = rowFor("房号");
    await expect(archivedRoom).toContainText("已归档");
    await archivedRoom.getByRole("button", { name: "恢复", exact: true }).click();
    await expect(toast).toContainText("字段已恢复");
    await page
      .locator("#view-fields")
      .getByLabel("显示已归档", { exact: true })
      .uncheck();

    // 删除同样是普通字段语义：只删定义，历史值保留。
    const noteRow = rowFor("备注");
    await expect(noteRow).toBeVisible();
    page.once("dialog", (confirm) => void confirm.accept());
    await noteRow.getByRole("button", { name: "删除", exact: true }).click();
    await expect(toast).toContainText("字段已删除，历史值保留");
    await expect(rowFor("备注")).toHaveCount(0);
    await entityTab("合同字段").click();
  });

  await test.step("普通字段：新建 → 归档 → 恢复 → 删除", async () => {
    await page
      .locator("#view-fields")
      .getByRole("button", { name: "新建字段", exact: true })
      .click();
    const dialog = page.getByRole("dialog").filter({
      has: page.getByRole("heading", { name: "新建字段", exact: true }),
    });
    await expect(dialog).toBeVisible();
    await dialog.locator("#fieldLabel").fill(label);
    await dialog.getByRole("button", { name: "保存", exact: true }).click();
    await expect(dialog).toBeHidden();

    const row = rowFor(label);
    await expect(row).toBeVisible();
    await expect(row.locator("td").first()).not.toContainText("系统字段·锁定");
    await expect(
      row.getByRole("button", { name: "删除", exact: true }),
    ).toBeVisible();

    // 归档：确认弹窗写明从录入与 Excel 隐藏、已录数据保留。
    let confirmText = "";
    page.once("dialog", (confirm) => {
      confirmText = confirm.message();
      void confirm.accept();
    });
    await row.getByRole("button", { name: "归档", exact: true }).click();
    expect(confirmText).toContain(`确定归档字段「${label}」吗？`);
    expect(confirmText).toContain("已录数据保留");
    await expect(toast).toContainText("字段已归档");
    await expect(row).toHaveCount(0);

    // 显示已归档：行带「已归档」徽标，可恢复。
    await page
      .locator("#view-fields")
      .getByLabel("显示已归档", { exact: true })
      .check();
    const archived = rowFor(label);
    await expect(archived).toBeVisible();
    await expect(archived.locator("td").first()).toContainText("已归档");
    await archived.getByRole("button", { name: "恢复", exact: true }).click();
    await expect(toast).toContainText("字段已恢复");
    await expect(archived.locator("td").first()).not.toContainText("已归档");

    // 删除：确认弹窗写明只删定义、历史值保留、同键重建可见旧值。
    confirmText = "";
    page.once("dialog", (confirm) => {
      confirmText = confirm.message();
      void confirm.accept();
    });
    await archived.getByRole("button", { name: "删除", exact: true }).click();
    expect(confirmText).toContain(`确定删除字段「${label}」吗？`);
    expect(confirmText).toContain("只删除字段定义，已录入的历史值保留");
    expect(confirmText).toContain("以后新建同键字段会再次看到旧值");
    expect(confirmText).toContain("系统字段不能删除");
    await expect(toast).toContainText("字段已删除，历史值保留");
    await expect(rowFor(label)).toHaveCount(0);
  });

  expect(
    consoleErrors,
    `浏览器控制台出现错误：\n${consoleErrors.join("\n")}`,
  ).toEqual([]);
}

test.describe("字段删除与字段页标注", () => {
  test("普通字段可归档、恢复、删除；系统字段与证件号标注正确", async ({
    page,
  }) => {
    test.slow();
    const app = await startApp();
    try {
      await runScenario(app.baseURL, page);
    } finally {
      await app.stop();
    }
  });
});
