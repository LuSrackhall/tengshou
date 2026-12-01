// 档案「本方」标记（te-piwjf）：统一档案里区分我方主体（通常作为合同甲方）。
//
// 验收口径（源锚点 te-piwjf）：
//   - 档案页新建时勾选「本方档案」→ 列表名称后显示「本方」徽标；
//   - 编辑既有档案回显勾选状态，取消勾选后徽标消失；
//   - 合同表单甲方候选把本方档案置顶并加【本方】标记，默认选中本方档案；
//   - 取消本方标记后默认甲方回落到第一个单位档案。
// 空档案库由用例自建独立服务保证：worker 级 app 夹具会被同一 worker 的其他
// spec 文件复用（数据目录共享），无法据此断言候选顺序；本用例用 startApp()
// 拉起独占临时数据目录的发布形态服务，结束后回收。
import { expect, test } from "./support/app-fixture";
import { startApp } from "./support/app";
import { shot, trackConsoleErrors } from "./support/ui";
import type { Locator, Page, TestInfo } from "@playwright/test";

async function createOrganization(
  page: Page,
  name: string,
  idNumber: string,
  self: boolean,
): Promise<{ row: Locator; id: string }> {
  await page.locator("#newPartyBtn").click();
  const dialog = page
    .getByRole("dialog")
    .filter({ has: page.getByRole("heading", { name: "新建相对方", exact: true }) });
  await expect(dialog).toBeVisible();
  // 新建默认不勾选本方；只有明确设置时才勾上。
  await expect(dialog.locator("#f_party_is_self")).not.toBeChecked();
  await dialog.locator("#f_party_kind").selectOption("单位");
  await dialog.locator("#f_party_name").fill(name);
  await dialog.locator("#f_party_doc_number_0").fill(idNumber);
  if (self) {
    await dialog.locator("#f_party_is_self").check();
    await expect(dialog.locator("#f_party_is_self")).toBeChecked();
  }
  await dialog.getByRole("button", { name: "保存", exact: true }).click();
  await expect(dialog).toBeHidden();
  const row = page.locator(`#partyTable tr[data-id]:has-text("${name}")`);
  await expect(row).toBeVisible();
  const id = (await row.getAttribute("data-id")) ?? "";
  expect(id).not.toBe("");
  return { row, id };
}

async function openNewContract(page: Page): Promise<Locator> {
  await page.locator('#tabs button[data-tab="contracts"]').click();
  await expect(page.locator("#view-contracts")).toHaveClass(/active/);
  await page.locator("#newContractBtn").click();
  const dialog = page
    .getByRole("dialog")
    .filter({ has: page.getByRole("heading", { name: "新建合同" }) });
  await expect(dialog).toBeVisible();
  return dialog;
}

async function closeContract(dialog: Locator): Promise<void> {
  await dialog.getByRole("button", { name: "取消", exact: true }).click();
  await expect(dialog).toBeHidden();
}

async function runScenario(baseURL: string, page: Page, testInfo: TestInfo): Promise<void> {
  const stamp = Date.now().toString(36);
  // 名称决定档案列表顺序：普通单位排在前面，用于验证「本方置顶」不是按名称排序。
  const plainName = `00 E2E 普通单位 ${stamp}`;
  const selfName = `ZZ E2E 本方单位 ${stamp}`;

  await page.goto(`${baseURL}/app/`, { waitUntil: "domcontentloaded" });
  await page.locator('#tabs button[data-tab="parties"]').click();
  await expect(page.locator("#view-parties")).toHaveClass(/active/);

  const plain = await createOrganization(page, plainName, `P${stamp}`, false);
  await expect(plain.row.locator(".badge.self")).toHaveCount(0);
  const self = await createOrganization(page, selfName, `S${stamp}`, true);
  await expect(self.row.locator(".badge.self")).toHaveText("本方");
  await shot(page, testInfo, "01-档案列表本方徽标");

  await test.step("编辑既有档案回显本方勾选", async () => {
    await self.row.click();
    const dialog = page
      .getByRole("dialog")
      .filter({
        has: page.getByRole("heading", { name: `编辑相对方 · ${selfName}` }),
      });
    await expect(dialog).toBeVisible();
    await expect(dialog.locator("#f_party_is_self")).toBeChecked();
    await dialog.getByRole("button", { name: "取消", exact: true }).click();
    await expect(dialog).toBeHidden();
  });

  await test.step("合同表单甲方候选本方置顶、带标记并默认选中", async () => {
    const dialog = await openNewContract(page);
    const select = dialog.locator("#f_contract_party_a");
    const options = select.locator("option");
    await expect(options).toHaveCount(3);
    await expect(options.nth(1)).toContainText("【本方】");
    await expect(options.nth(1)).toContainText(selfName);
    await expect(options.nth(2)).not.toContainText("【本方】");
    await expect(options.nth(2)).toContainText(plainName);
    await expect(select).toHaveValue(self.id);
    await shot(page, testInfo, "02-甲方候选本方置顶");
    await closeContract(dialog);
  });

  await test.step("取消本方勾选后徽标消失，默认甲方回落第一个单位", async () => {
    await page.locator('#tabs button[data-tab="parties"]').click();
    await expect(page.locator("#view-parties")).toHaveClass(/active/);
    await self.row.click();
    const dialog = page
      .getByRole("dialog")
      .filter({
        has: page.getByRole("heading", { name: `编辑相对方 · ${selfName}` }),
      });
    await expect(dialog).toBeVisible();
    await dialog.locator("#f_party_is_self").uncheck();
    await dialog.getByRole("button", { name: "保存", exact: true }).click();
    await expect(dialog).toBeHidden();
    await expect(self.row.locator(".badge.self")).toHaveCount(0);
    await expect(plain.row.locator(".badge.self")).toHaveCount(0);
    await shot(page, testInfo, "03-取消本方勾选");

    // 清掉「记住上次甲方」后再开合同表单，验证纯默认规则。
    await page.evaluate(() => window.localStorage.removeItem("tengshou:contract-party-a"));
    const contractDialog = await openNewContract(page);
    await expect(contractDialog.locator("#f_contract_party_a")).toHaveValue(plain.id);
    await closeContract(contractDialog);
  });
}

test("档案本方标记：列表徽标、编辑回显与合同甲方默认带出", async ({
  page,
}, testInfo) => {
  const consoleErrors = trackConsoleErrors(page);
  // 独占的发布形态服务：临时数据目录默认为空，候选顺序可断言。
  const app = await startApp();
  try {
    await runScenario(app.baseURL, page, testInfo);
    // 控制台断言放在停服之前：停服会让页面 SSE 连接断开并记一条资源错误。
    expect(
      consoleErrors,
      `浏览器控制台出现错误：\n${consoleErrors.join("\n")}`,
    ).toEqual([]);
  } finally {
    await app.stop();
  }
});
