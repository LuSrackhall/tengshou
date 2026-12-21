// 场景 G：空档案库首次使用——不离开合同表单完成甲方 + 乙方 + 房产三方建档
// （te-o0hlu；te-grvko 统一档案命名与空态提示；te-oirel 改为动态字段内联新建）。
//
// 验收口径（源锚点 te-oirel）：
//   - 档案模块 tab 统一为「档案」，内联新建入口按角色为「新建甲方档案 /
//     新建乙方档案 / 新建房产档案」，不再出现「快速新建」；
//   - 空档案库时甲方/乙方都显示「暂无档案，可新建一条」空态提示；
//   - 内联表单与档案页同款动态字段：必填字段直出，非必填字段收进
//     「更多字段（可选）」；必填缺失时顶部汇总条 + 字段红框；
//   - 建档后立即选中并提示可稍后到「档案」补充；
//   - 保存合同成功，档案列表出现本次新建的甲方与乙方记录、房产列表出现房产。
// 空档案库由用例自建独立服务保证：worker 级 app 夹具会被同一 worker 的其他
// spec 文件复用（数据目录共享），不能据此断言空库；本用例用 startApp() 拉起
// 独占临时数据目录的发布形态服务，结束后回收。
import { expect, test } from "./support/app-fixture";
import { startApp } from "./support/app";
import { shot, trackConsoleErrors } from "./support/ui";
import type { Locator, Page, TestInfo } from "@playwright/test";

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

async function runScenario(baseURL: string, page: Page, testInfo: TestInfo): Promise<void> {
  const stamp = Date.now().toString(36);
  const partyAName = `E2E 内联甲方 ${stamp}`;
  const partyAIDNumber = `91A${stamp}`;
  const tenantName = `E2E 内联租户 ${stamp}`;
  const tenantIDNumber = `Q${stamp}`;
  const assetName = `E2E 内联房产 ${stamp}`;
  const contractTitle = `E2E 内联建档合同 ${stamp}`;
  const toast = page.locator("#toast");

  await page.goto(`${baseURL}/app/`, { waitUntil: "domcontentloaded" });
  const dialog = await openNewContract(page);
  const partyAField = dialog.locator('.picker-field[data-key="party_a"]');
  const partyBField = dialog.locator('.picker-field[data-key="party_b"]');

  await test.step("空档案库：下拉无候选，甲方/乙方都提示可新建", async () => {
    await expect(partyAField.locator("#f_contract_party_a option")).toHaveCount(1);
    await expect(partyAField.locator("#f_contract_party_a")).toHaveValue("");
    await expect(partyAField.locator("#partyAEmptyHint")).toHaveText(
      "暂无档案，可新建一条",
    );
    await expect(partyAField.locator("#quickCreatePartyABtn")).toHaveText(
      "新建甲方档案",
    );
    await expect(partyBField.locator("#partyBEmptyHint")).toHaveText(
      "暂无档案，可新建一条",
    );
    await expect(partyBField.locator("#quickCreatePartyBtn")).toHaveText(
      "新建乙方档案",
    );
  });

  await test.step("新建甲方：动态字段必填直出，可选字段折叠，建档后立即选中", async () => {
    await partyAField.locator("#quickCreatePartyABtn").click();
    // 类型与电话都是非必填字段：默认收在「更多字段（可选）」里。
    const moreFields = partyAField.locator("#partyAMoreFields");
    await expect(moreFields.locator("summary")).toHaveText("更多字段（可选）");
    await expect(moreFields).toHaveJSProperty("open", false);
    await expect(partyAField.locator("#f_partyA_kind")).toBeHidden();
    await expect(partyAField.locator("#f_partyA_phone")).toBeHidden();
    await partyAField.locator("#f_partyA_name").fill(partyAName);

    // 证件号缺失：本地先拦，汇总条 + 红框，不发请求。
    await partyAField.getByRole("button", { name: "建档并选中" }).click();
    await expect(partyAField.locator(".form-errors")).toContainText(
      "新建档案必须填写证件号",
    );
    await expect(partyAField.locator(".field-invalid")).toContainText("证件号");

    await partyAField.locator("#f_partyA_doc_number_0").fill(partyAIDNumber);
    await moreFields.locator("summary").click();
    await expect(moreFields).toHaveJSProperty("open", true);
    await partyAField.locator("#f_partyA_kind").selectOption("单位");
    await partyAField.locator("#f_partyA_phone").fill("0571-88880000");
    await partyAField.getByRole("button", { name: "建档并选中" }).click();
    await expect(
      partyAField.locator("#f_contract_party_a option:checked"),
    ).toContainText(`${partyAName}（单位）`);
    await expect(toast).toContainText("档案已新建并选中");
    // 建档后表单内提示：公章/签名章可稍后到「档案」上传。
    await expect(partyAField.locator("#partyASealHint")).toContainText(
      "如需合同使用甲方公章/签名章，可稍后到「档案」上传",
    );
    await shot(page, testInfo, "01-内联新建甲方已选中");
  });

  await test.step("新建乙方（个人）与房产，建档后均自动选中", async () => {
    await partyBField.locator("#quickCreatePartyBtn").click();
    await partyBField.locator("#f_partyB_name").fill(tenantName);
    await partyBField.locator("#f_partyB_doc_number_0").fill(tenantIDNumber);
    await partyBField.getByRole("button", { name: "建档并选中" }).click();
    await expect(partyBField.locator(".picker-selected")).toContainText(tenantName);
    await expect(toast).toContainText("档案已新建并选中");
    // 乙方侧建档后同样提示可稍后到「档案」补充证件照/签名。
    await expect(partyBField.locator("#partyBArchiveHint")).toContainText(
      "可稍后到「档案」补充证件照/签名",
    );

    const assetField = dialog.locator('.picker-field[data-key="asset"]');
    await assetField.locator("#quickCreateAssetBtn").click();
    await assetField.locator("#f_assetInline_name").fill(assetName);
    // 自动计价合同按资产租金算金额（S2）：内联建档也要配月租才能保存。
    await assetField.locator("#f_assetInline_monthly_rent").fill("2000");
    await assetField.getByRole("button", { name: "建档并选中" }).click();
    await expect(assetField.locator(".picker-selected")).toContainText(assetName);
    await shot(page, testInfo, "02-三方档案已在表单内建好");
  });

  await test.step("保存合同成功", async () => {
    await dialog.locator("#f_contract_title").fill(contractTitle);
    await dialog.getByRole("button", { name: "保存", exact: true }).click();
    await expect(dialog).toBeHidden();
    await expect(toast).toContainText("合同已保存", { timeout: 10_000 });
    await shot(page, testInfo, "03-合同已保存");
  });

  await test.step("档案列表出现本次新建的甲方与乙方记录", async () => {
    await expect(page.locator('#tabs button[data-tab="parties"]')).toHaveText("档案");
    await page.locator('#tabs button[data-tab="parties"]').click();
    await expect(page.locator("#view-parties")).toHaveClass(/active/);
    const partyARow = page.locator(
      `#partyTable tr[data-id]:has-text("${partyAName}")`,
    );
    await expect(partyARow).toBeVisible();
    await expect(partyARow).toContainText("单位");
    await expect(partyARow).toContainText(partyAIDNumber);
    const partyBRow = page.locator(
      `#partyTable tr[data-id]:has-text("${tenantName}")`,
    );
    await expect(partyBRow).toBeVisible();
    await expect(partyBRow).toContainText(tenantIDNumber);
    await shot(page, testInfo, "04-档案列表含新建甲方与乙方");
  });

  await test.step("房产列表出现本次新建的房产记录", async () => {
    await page.locator('#tabs button[data-tab="assets"]').click();
    await expect(page.locator("#view-assets")).toHaveClass(/active/);
    await expect(
      page.locator(`#assetTable tr[data-id]:has-text("${assetName}")`),
    ).toBeVisible();
    await shot(page, testInfo, "05-房产列表含新建房产");
  });
}

test("空档案库在合同表单内新建甲方、乙方与房产并保存合同", async ({
  page,
}, testInfo) => {
  test.slow();
  const consoleErrors = trackConsoleErrors(page);
  // 独占的发布形态服务：临时数据目录默认为空，满足「空档案库」前置。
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
