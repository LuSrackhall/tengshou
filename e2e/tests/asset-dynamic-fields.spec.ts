// 资产档案字段架构（te-1b28c / te-pqv67）：类型 + 动态字段，必填用户可配。
//
// 业务含义：资产目前只有房产，字段全部由字段定义驱动——只有名称是内核字段
// （系统必填锁定），地址、房号、面积、备注是普通字段（房产专属/通用），
// 与用户新增的字段一样存 data。用户在「字段」页为资产新增字段（可选适用
// 类型）后，新建/编辑房产时表单自动出现对应输入项；其余字段的必填由用户
// 配置，前端先拦截、服务端 422 复核。
//
// 本用例会创建全局必填的资产字段，会影响同库后续的资产建档；worker 级 app
// 夹具会被同一 worker 的其他 spec 文件复用（数据目录共享），因此用
// startApp() 拉起独占临时数据目录的发布形态服务，结束后回收。
import type { Locator, Page } from "@playwright/test";
import { expect, test } from "./support/app-fixture";
import { startApp } from "./support/app";
import { trackConsoleErrors } from "./support/ui";

/** 从顶栏读取「字段 N 个」计数；bootstrap 未落定时等待其出现。 */
async function readFieldCount(page: Page): Promise<number> {
  const meta = page.locator("#meta");
  await expect(meta).toContainText("字段", { timeout: 15_000 });
  const text = (await meta.textContent()) ?? "";
  const match = /字段\s*(\d+)\s*个/.exec(text);
  if (!match) {
    throw new Error(`顶栏未找到「字段 N 个」计数：${text}`);
  }
  return Number(match[1]);
}

async function runScenario(baseURL: string, page: Page): Promise<void> {
  const consoleErrors = trackConsoleErrors(page);
  const stamp = Date.now().toString(36);
  const directionLabel = `Direction ${stamp}`;
  const decorLabel = `Decor ${stamp}`;
  const directionKey = `direction_${stamp}`;
  const decorKey = `decor_${stamp}`;
  const assetName = `动态字段房产-${stamp}`;
  let fieldsBefore = 0;

  await page.goto(`${baseURL}/app/`, { waitUntil: "domcontentloaded" });
  await expect(page.locator("#tabs")).toBeVisible();
  await page.locator('#tabs button[data-tab="fields"]').click();
  await expect(page.locator("#view-fields")).toHaveClass(/active/);

  const assetTab = page
    .locator("#view-fields")
    .getByRole("button", { name: "资产字段", exact: true });

  await test.step("资产字段页：内核字段与系统必填标注", async () => {
    await assetTab.click();
    // 资产默认字段（名称/房号/地址/面积/备注）由迁移种入；v0.5 起只有名称
    // 是内核字段并锁定必填，其余四个已下沉为普通字段。
    const nameRow = page.locator(
      '#view-fields tbody tr[data-id]:has(td:first-child:text-matches("^名称"))',
    );
    await expect(nameRow).toBeVisible();
    await expect(nameRow.locator("td").nth(3)).toContainText("系统必填·不可取消");
    await expect(nameRow.locator("td").nth(0)).toContainText("系统字段·锁定");
    const roomRow = page.locator(
      '#view-fields tbody tr[data-id]:has(td:first-child:text-matches("^房号"))',
    );
    await expect(roomRow).toBeVisible();
    await expect(roomRow.locator("td").nth(2)).toHaveText("房产");
    await expect(roomRow).not.toContainText("系统字段·锁定");
    // 资产字段多一列「适用类型」，不展示台账/模板列。
    const headers = page.locator("#view-fields thead th");
    await expect(headers.filter({ hasText: /^适用类型$/ })).toHaveCount(1);
    await expect(headers.filter({ hasText: /^台账$/ })).toHaveCount(0);
    await expect(headers.filter({ hasText: /^模板$/ })).toHaveCount(0);

    await nameRow.click();
    const editDialog = page
      .getByRole("dialog")
      .filter({ has: page.getByRole("heading", { name: "编辑字段 · 名称", exact: true }) });
    await expect(editDialog).toBeVisible();
    await expect(editDialog.locator("#fieldRequired")).toBeDisabled();
    await expect(editDialog.getByText("系统必填·不可取消")).toBeVisible();
    await editDialog.getByRole("button", { name: "取消", exact: true }).click();
    await expect(editDialog).toBeHidden();
  });

  const newFieldButton = page
    .locator("#view-fields")
    .getByRole("button", { name: "新建字段", exact: true });

  async function openCreateField(): Promise<Locator> {
    await newFieldButton.click();
    const dialog = page
      .getByRole("dialog")
      .filter({ has: page.getByRole("heading", { name: "新建字段", exact: true }) });
    await expect(dialog).toBeVisible();
    return dialog;
  }

  async function fieldRow(label: string): Promise<Locator> {
    const row = page.locator(
      `#view-fields tbody tr[data-id]:has(td:first-child:text-is("${label}"))`,
    );
    await expect(row).toBeVisible();
    return row;
  }

  await test.step("新建资产字段：必填 + 房产专属", async () => {
    fieldsBefore = await readFieldCount(page);
    const dialog = await openCreateField();
    await dialog.locator("#fieldLabel").fill(directionLabel);
    await dialog.locator("#fieldRequired").check();
    await dialog.locator("#fieldAppliesTo").selectOption("house");
    await dialog.getByRole("button", { name: "保存", exact: true }).click();
    await expect(dialog).toBeHidden();

    const row = await fieldRow(directionLabel);
    await expect(row.locator("td").nth(2)).toHaveText("房产");
    await expect(row.locator("td").nth(3)).toContainText("是");
    await expect(page.locator("#view-fields .summary")).toContainText("资产字段 6 个");
    await expect(page.locator("#toast")).toContainText("字段已保存");
    await expect(page.locator("#meta")).toContainText(`字段 ${fieldsBefore + 1} 个`, {
      timeout: 8_000,
    });
    await expect(
      page.locator("#meta > span", { hasText: /字段\s*\d+\s*个/ }),
    ).toHaveAttribute("title", /全部实体未归档字段总数/);
    if (fieldsBefore + 1 !== 6) {
      await expect(page.locator("#meta")).not.toContainText("资产字段");
    }
  });

  await test.step("新建资产字段：全部类型 + 单选选项", async () => {
    const dialog = await openCreateField();
    await dialog.locator("#fieldLabel").fill(decorLabel);
    await dialog.locator("#fieldType").selectOption("select");
    await dialog.locator("#fieldOptions").fill("精装\n简装");
    // 默认适用类型是「全部类型」，不改。
    await expect(dialog.locator("#fieldAppliesTo")).toHaveValue("");
    await expect(dialog.locator("#fieldAppliesTo option")).toHaveText([
      "全部类型",
      "房产",
    ]);
    const appliesHelp = dialog.locator("#fieldAppliesTo").locator("xpath=following-sibling::span[contains(@class, 'help')]");
    await expect(appliesHelp).toContainText("选择「全部类型」即不限定资产类型");
    await expect(appliesHelp).toContainText("「房产」专属字段只在房产表单出现");
    await expect(appliesHelp).not.toContainText("留空表示");
    await dialog.getByRole("button", { name: "保存", exact: true }).click();
    await expect(dialog).toBeHidden();

    const row = await fieldRow(decorLabel);
    await expect(row.locator("td").nth(2)).toHaveText("全部类型");
    await expect(row.locator("td").nth(3)).toContainText("否");
    await expect(page.locator("#meta")).toContainText(`字段 ${fieldsBefore + 2} 个`, {
      timeout: 8_000,
    });
  });

  await page.locator('#tabs button[data-tab="assets"]').click();
  await expect(page.locator("#view-assets")).toHaveClass(/active/);
  const row = page.locator(
    `#assetTable tbody tr[data-id]:has(td:first-child:text-is("${assetName}"))`,
  );

  await test.step("新建房产：动态字段渲染，必填前端拦截", async () => {
    await page.locator("#newAssetBtn").click();
    const dialog = page
      .getByRole("dialog")
      .filter({ has: page.getByRole("heading", { name: "新建房产", exact: true }) });
    await expect(dialog).toBeVisible();
    await expect(dialog.locator(`#f_asset_${directionKey}`)).toBeVisible();
    await expect(dialog.locator(`#f_asset_${decorKey}`)).toBeVisible();

    await dialog.locator("#f_asset_name").fill(assetName);
    await dialog.locator("#f_asset_address").fill("幸福路 9 号");
    await dialog.locator("#f_asset_area_sqm").fill("66.5");
    await dialog.getByRole("button", { name: "保存", exact: true }).click();
    await expect(dialog.locator("#assetErrors")).toContainText(
      `${directionLabel}：必填`,
    );
    await expect(dialog).toBeVisible();

    await dialog.locator(`#f_asset_${directionKey}`).fill("朝南");
    await dialog.locator(`#f_asset_${decorKey}`).selectOption("精装");
    await dialog.getByRole("button", { name: "保存", exact: true }).click();
    await expect(dialog).toBeHidden();
    await expect(row).toBeVisible();
  });

  await test.step("编辑回显：自定义字段值来自 data；可修改与清除", async () => {
    await row.click();
    const dialog = page
      .getByRole("dialog")
      .filter({ has: page.getByRole("heading", { name: /编辑房产/ }) });
    await expect(dialog).toBeVisible();
    await expect(dialog.locator(`#f_asset_${directionKey}`)).toHaveValue("朝南");
    await expect(dialog.locator(`#f_asset_${decorKey}`)).toHaveValue("精装");

    await dialog.locator(`#f_asset_${directionKey}`).fill("朝北");
    await dialog.locator(`#f_asset_${decorKey}`).selectOption("");
    await dialog.getByRole("button", { name: "保存", exact: true }).click();
    await expect(dialog).toBeHidden();

    // 重新加载页面，确保回显读取的是服务端保存后的 data。
    await page.reload({ waitUntil: "domcontentloaded" });
    await page.locator('#tabs button[data-tab="assets"]').click();
    await expect(page.locator("#view-assets")).toHaveClass(/active/);
    await expect(row).toBeVisible();
    await row.click();
    const reopened = page
      .getByRole("dialog")
      .filter({ has: page.getByRole("heading", { name: /编辑房产/ }) });
    await expect(reopened.locator(`#f_asset_${directionKey}`)).toHaveValue("朝北");
    await expect(reopened.locator(`#f_asset_${decorKey}`)).toHaveValue("");
    await reopened.getByRole("button", { name: "取消", exact: true }).click();
    await expect(reopened).toBeHidden();
  });

  expect(
    consoleErrors,
    `浏览器控制台出现错误：\n${consoleErrors.join("\n")}`,
  ).toEqual([]);
}

test.describe("资产动态字段", () => {
  test("定义资产字段后，房产表单动态渲染并支持必填、回显与清除", async ({
    page,
  }) => {
    test.slow();
    // 独占的发布形态服务：临时数据目录默认为空，且不会污染同 worker 其他 spec。
    const app = await startApp();
    try {
      await runScenario(app.baseURL, page);
    } finally {
      await app.stop();
    }
  });
});
