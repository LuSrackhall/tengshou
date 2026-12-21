// 场景 I：档案内联新建与字段配置一致化（te-oirel）。
//
// 业务含义：字段页给相对方/资产/合同配置的「必填/非必填」必须在合同表单的
// 内联新建（甲方/乙方/房产）与档案页同样生效；内联表单与档案页使用同一套
// 动态字段：必填直出并标「必填」，非必填默认收在「更多字段（可选）」；
// 校验失败统一为顶部汇总条 + 字段红框 + 自动滚动定位第一个错误；选中已有
// 档案可展开「查看档案信息」只读查看完整字段值。
//
// 用例通过接口给三个实体各建一个必填自定义字段（字段页本身由 field-* 用例
// 覆盖），并用 startApp() 拉起独占临时数据目录的发布形态服务，避免全局必填
// 字段污染同 worker 的其他 spec。
import type { Locator, Page, TestInfo } from "@playwright/test";
import { expect, test } from "./support/app-fixture";
import { startApp } from "./support/app";
import { shot, trackConsoleErrors } from "./support/ui";

interface FieldSeed {
  entity: "party" | "asset" | "contract";
  key: string;
  label: string;
  required: boolean;
  applies_to?: string;
  group?: string;
}

async function createField(page: Page, baseURL: string, seed: FieldSeed): Promise<void> {
  const response = await page.request.post(`${baseURL}/app/api/v1/fields`, {
    headers: { "X-Tengshou-App": "1" },
    data: { type: "text", in_ledger: true, in_template: true, ...seed },
  });
  expect(response.ok(), `新建字段 ${seed.label} 失败`).toBeTruthy();
}

interface SeededParty {
  id: string;
  name: string;
}

async function seedParty(
  page: Page,
  baseURL: string,
  name: string,
  idNumber: string,
  data: Record<string, string>,
): Promise<SeededParty> {
  const response = await page.request.post(`${baseURL}/app/api/v1/parties`, {
    headers: { "X-Tengshou-App": "1" },
    data: { kind: "person", name, id_number: idNumber, data },
  });
  expect(response.ok()).toBeTruthy();
  const payload = (await response.json()) as { item: SeededParty };
  return payload.item;
}

/** 断言元素已滚动进 .modal-body 的可视区域（滚动定位验收）。 */
async function expectInModalView(target: Locator): Promise<void> {
  await expect
    .poll(async () =>
      target.evaluate((element) => {
        const body = element.closest(".modal-body");
        if (!body) {
          return false;
        }
        const rect = element.getBoundingClientRect();
        const view = body.getBoundingClientRect();
        return rect.top >= view.top - 1 && rect.bottom <= view.bottom + 1;
      }),
    )
    .toBe(true);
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

async function runScenario(baseURL: string, page: Page, testInfo: TestInfo): Promise<void> {
  const stamp = Date.now().toString(36);
  const partyReqKey = `e2e_party_req_${stamp}`;
  const partyReqLabel = `相对方必填-${stamp}`;
  const partyOptKey = `e2e_party_opt_${stamp}`;
  const partyOptLabel = `相对方可选-${stamp}`;
  const assetReqKey = `e2e_asset_req_${stamp}`;
  const assetReqLabel = `资产必填-${stamp}`;
  const assetOptKey = `e2e_asset_opt_${stamp}`;
  const assetOptLabel = `资产可选-${stamp}`;
  const contractReqKey = `e2e_contract_req_${stamp}`;
  const contractReqLabel = `合同必填-${stamp}`;
  const seededName = `E2E 已有档案 ${stamp}`;
  const seededOptional = `已有可选值-${stamp}`;
  const partyAName = `E2E 内联甲方 ${stamp}`;
  const partyBName = `E2E 内联乙方 ${stamp}`;
  const assetName = `E2E 内联房产 ${stamp}`;

  await createField(page, baseURL, {
    entity: "party",
    key: partyReqKey,
    label: partyReqLabel,
    required: true,
  });
  await createField(page, baseURL, {
    entity: "party",
    key: partyOptKey,
    label: partyOptLabel,
    required: false,
  });
  await createField(page, baseURL, {
    entity: "asset",
    key: assetReqKey,
    label: assetReqLabel,
    required: true,
    applies_to: "house",
  });
  await createField(page, baseURL, {
    entity: "asset",
    key: assetOptKey,
    label: assetOptLabel,
    required: false,
  });
  await createField(page, baseURL, {
    entity: "contract",
    key: contractReqKey,
    label: contractReqLabel,
    required: true,
    group: "其他约定",
  });
  await seedParty(page, baseURL, seededName, `SEED${stamp}`, {
    phone: "13900001111",
    [partyReqKey]: "已有必填值",
    [partyOptKey]: seededOptional,
  });

  await page.goto(`${baseURL}/app/`, { waitUntil: "domcontentloaded" });
  const dialog = await openNewContract(page);
  const partyAField = dialog.locator('.picker-field[data-key="party_a"]');
  const partyBField = dialog.locator('.picker-field[data-key="party_b"]');
  const assetField = dialog.locator('.picker-field[data-key="asset"]');

  await test.step("选中已有档案：查看档案信息展示全部字段值", async () => {
    await partyBField.locator("#f_contract_party_b").fill(seededName);
    await partyBField
      .locator(`#partyBPickerList button[data-party-id]:has-text("${seededName}")`)
      .click();
    await expect(partyBField.locator(".picker-selected")).toContainText(seededName);
    await partyBField.locator("#partyBInfo > summary").click();
    await expect(partyBField.locator("#partyBInfo")).toContainText(partyReqLabel);
    await expect(partyBField.locator("#partyBInfo")).toContainText("已有必填值");
    await expect(partyBField.locator("#partyBInfo")).toContainText(partyOptLabel);
    await expect(partyBField.locator("#partyBInfo")).toContainText(seededOptional);
    await expect(partyBField.locator("#partyBInfo")).toContainText("13900001111");
    await shot(page, testInfo, "01-已有档案完整信息");
    await partyBField.getByRole("button", { name: "更换" }).click();
  });

  await test.step("内联新建甲方：必填直出、可选折叠、缺必填红框+滚动", async () => {
    await partyAField.locator("#quickCreatePartyABtn").click();
    const nameLabel = partyAField.locator('label[for="f_partyA_name"]');
    await expect(nameLabel).toContainText("系统必填·不可取消");
    const docLabel = partyAField.locator(".doc-editor > label").first();
    await expect(docLabel).toContainText("证件列表");
    await expect(docLabel.locator(".req")).toBeVisible();
    const reqLabel = partyAField.locator(`label[for="f_partyA_${partyReqKey}"]`);
    await expect(reqLabel).toContainText(partyReqLabel);
    await expect(reqLabel).toContainText("必填");
    // 非必填字段默认收在「更多字段（可选）」。
    const more = partyAField.locator("#partyAMoreFields");
    await expect(more.locator("summary")).toHaveText("更多字段（可选）");
    await expect(more).toHaveJSProperty("open", false);
    await expect(partyAField.locator(`#f_partyA_${partyOptKey}`)).toBeHidden();

    // 只填名称：汇总条列出证件号与自定义必填字段。
    await partyAField.locator("#f_partyA_name").fill(partyAName);
    await partyAField.getByRole("button", { name: "建档并选中" }).click();
    await expect(partyAField.locator(".form-errors")).toContainText(
      "证件号：新建档案必须填写证件号",
    );
    await expect(partyAField.locator(".form-errors")).toContainText(
      `${partyReqLabel}：必填`,
    );
    await expect(partyAField.locator(`[data-key="${partyReqKey}"]`)).toHaveClass(
      /field-invalid/,
    );

    // 补齐名称/证件号后只剩自定义必填：验证自动滚动定位。
    await partyAField.locator("#f_partyA_doc_number_0").fill(`A${stamp}`);
    await partyAField.getByRole("button", { name: "建档并选中" }).click();
    await expect(partyAField.locator(".form-errors")).toContainText(
      `${partyReqLabel}：必填`,
    );
    await expectInModalView(partyAField.locator(`[data-key="${partyReqKey}"]`));

    await partyAField.locator(`#f_partyA_${partyReqKey}`).fill("甲方必填值");
    await more.locator("summary").click();
    await expect(more).toHaveJSProperty("open", true);
    await partyAField.locator("#f_partyA_kind").selectOption("单位");
    await partyAField.locator(`#f_partyA_${partyOptKey}`).fill("甲方可选值");
    await partyAField.getByRole("button", { name: "建档并选中" }).click();
    await expect(
      partyAField.locator("#f_contract_party_a option:checked"),
    ).toContainText(`${partyAName}（单位）`);
    await expect(partyAField.locator("#partyASealHint")).toBeVisible();
    await partyAField.locator("#partyAInfo > summary").click();
    await expect(partyAField.locator("#partyAInfo")).toContainText("甲方可选值");
    await shot(page, testInfo, "02-内联甲方已建档");
  });

  await test.step("内联新建乙方与房产：动态必填同样生效", async () => {
    await partyBField.locator("#quickCreatePartyBtn").click();
    await expect(
      partyBField.locator(`label[for="f_partyB_${partyReqKey}"]`),
    ).toContainText("必填");
    await partyBField.locator("#f_partyB_name").fill(partyBName);
    await partyBField.locator("#f_partyB_doc_number_0").fill(`B${stamp}`);
    await partyBField.locator(`#f_partyB_${partyReqKey}`).fill("乙方必填值");
    await partyBField.locator("#partyBMoreFields > summary").click();
    await partyBField.locator(`#f_partyB_${partyOptKey}`).fill("乙方可选值");
    await partyBField.getByRole("button", { name: "建档并选中" }).click();
    await expect(partyBField.locator(".picker-selected")).toContainText(partyBName);
    await partyBField.locator("#partyBInfo > summary").click();
    await expect(partyBField.locator("#partyBInfo")).toContainText("乙方可选值");

    await expect(assetField.locator("#quickCreateAssetBtn")).toHaveText("新建房产档案");
    await assetField.locator("#quickCreateAssetBtn").click();
    await expect(
      assetField.locator(`label[for="f_assetInline_${assetReqKey}"]`),
    ).toContainText(assetReqLabel);
    await expect(assetField.locator(`#f_assetInline_${assetOptKey}`)).toBeHidden();
    await assetField.locator("#f_assetInline_name").fill(assetName);
    await assetField.getByRole("button", { name: "建档并选中" }).click();
    await expect(assetField.locator(".form-errors")).toContainText(
      `${assetReqLabel}：必填`,
    );
    await expectInModalView(assetField.locator(`[data-key="${assetReqKey}"]`));
    await assetField.locator(`#f_assetInline_${assetReqKey}`).fill("房产必填值");
    await assetField.locator("#assetInlineMoreFields > summary").click();
    await assetField.locator(`#f_assetInline_${assetOptKey}`).fill("房产可选值");
    // 自动计价合同按资产租金算金额（S2）：内联建档也要配月租才能保存合同。
    await assetField.locator("#f_assetInline_monthly_rent").fill("800");
    await assetField.getByRole("button", { name: "建档并选中" }).click();
    await expect(assetField.locator(".picker-selected")).toContainText(assetName);
    await assetField.locator("#assetInfo > summary").click();
    await expect(assetField.locator("#assetInfo")).toContainText("房产可选值");
    await shot(page, testInfo, "03-三方内联建档完成");
  });

  await test.step("合同自身必填字段：汇总条+红框+滚动，补填后保存", async () => {
    await expect(
      dialog.locator(`label[for="f_contract_${contractReqKey}"] .req-note`),
    ).toHaveText("必填");
    await dialog.locator("#f_contract_title").fill(`E2E 内联合同 ${stamp}`);
    await dialog.getByRole("button", { name: "保存", exact: true }).click();
    await expect(dialog.locator("#contractErrors")).toContainText(
      `${contractReqLabel}：必填`,
    );
    await expect(dialog.locator(`[data-key="${contractReqKey}"]`)).toHaveClass(
      /field-invalid/,
    );
    await expectInModalView(dialog.locator(`[data-key="${contractReqKey}"]`));
    await dialog.locator(`#f_contract_${contractReqKey}`).fill("合同必填值");
    await dialog.getByRole("button", { name: "保存", exact: true }).click();
    await expect(dialog).toBeHidden();
    await expect(page.locator("#toast")).toContainText("合同已保存");
    await shot(page, testInfo, "04-合同已保存");
  });

  await test.step("档案页新建相对方：同一必填配置与定位提示", async () => {
    await page.locator('#tabs button[data-tab="parties"]').click();
    await expect(page.locator("#view-parties")).toHaveClass(/active/);
    await page.locator("#newPartyBtn").click();
    const partyDialog = page
      .getByRole("dialog")
      .filter({ has: page.getByRole("heading", { name: "新建相对方", exact: true }) });
    await expect(partyDialog).toBeVisible();
    await expect(partyDialog.locator(`label[for="f_party_${partyReqKey}"]`)).toContainText(
      partyReqLabel,
    );
    // 相对方档案页的自定义必填字段同样标注「必填」（与内联新建对齐）。
    await expect(
      partyDialog.locator(`label[for="f_party_${partyReqKey}"] .req-note`),
    ).toHaveText("必填");
    await partyDialog.locator("#f_party_name").fill(`E2E 档案相对方 ${stamp}`);
    await partyDialog.locator("#f_party_doc_number_0").fill(`P${stamp}`);
    await partyDialog.getByRole("button", { name: "保存", exact: true }).click();
    await expect(partyDialog.locator("#partyErrors")).toContainText(`${partyReqLabel}：必填`);
    await expect(partyDialog.locator(`[data-key="${partyReqKey}"]`)).toHaveClass(/field-invalid/);
    await expectInModalView(partyDialog.locator(`[data-key="${partyReqKey}"]`));
    await partyDialog.locator(`#f_party_${partyReqKey}`).fill("档案必填值");
    await partyDialog.getByRole("button", { name: "保存", exact: true }).click();
    await expect(partyDialog).toBeHidden();
    await shot(page, testInfo, "05-档案页相对方必填一致");
  });

  await test.step("档案页新建房产：房产专属必填字段同样生效", async () => {
    await page.locator('#tabs button[data-tab="assets"]').click();
    await expect(page.locator("#view-assets")).toHaveClass(/active/);
    await page.locator("#newAssetBtn").click();
    const assetDialog = page
      .getByRole("dialog")
      .filter({ has: page.getByRole("heading", { name: "新建房产", exact: true }) });
    await expect(assetDialog).toBeVisible();
    await expect(assetDialog.locator(`#f_asset_${assetReqKey}`)).toBeVisible();
    await assetDialog.locator("#f_asset_name").fill(`E2E 档案房产 ${stamp}`);
    await assetDialog.getByRole("button", { name: "保存", exact: true }).click();
    await expect(assetDialog.locator("#assetErrors")).toContainText(`${assetReqLabel}：必填`);
    await expect(assetDialog.locator(`[data-key="${assetReqKey}"]`)).toHaveClass(/field-invalid/);
    await expectInModalView(assetDialog.locator(`[data-key="${assetReqKey}"]`));
    await assetDialog.locator(`#f_asset_${assetReqKey}`).fill("档案房产必填值");
    await assetDialog.getByRole("button", { name: "保存", exact: true }).click();
    await expect(assetDialog).toBeHidden();
    await shot(page, testInfo, "06-档案页房产必填一致");
  });
}

test("内联新建与档案页按字段配置一致，校验汇总+红框+滚动定位", async ({
  page,
}, testInfo) => {
  test.slow();
  const consoleErrors = trackConsoleErrors(page);
  const app = await startApp();
  try {
    await runScenario(app.baseURL, page, testInfo);
    expect(
      consoleErrors,
      `浏览器控制台出现错误：\n${consoleErrors.join("\n")}`,
    ).toEqual([]);
  } finally {
    await app.stop();
  }
});
