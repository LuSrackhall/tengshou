// 场景：资产三种月租方案的界面组合（S1 测试加固 / te-tfbxa）。
//
// 业务含义：
//   - 资产档案表单默认「标准月租」；切到日租折月 / 年租平摊只改显示，
//     已填的月/日/年金额原样保留并随保存落库；
//   - 台账「租金」列按当前方案展示「方案 + 金额」摘要（两位小数 + 千分位）；
//   - 合同按每件资产的签约方案逐件自动计价：标准月租整年 = 12 个月、
//     日租折月 = 实际天数（整年 365 天）、年租平摊整年 = 1 年；
//     金额只读，由服务端预览回填，保存后台账详情与预览一致；
//   - 方案所需金额为 0 时，计价预览报错并指明资产与「请先在资产档案中
//     补填」，生效保存被服务端拦下；
//   - 合同弹窗内联新建资产同样支持三方案切换，返回合同后按新方案计价。
// 只驱动发布形态的 tengshou-cli serve；档案数据经页面接口准备，关键路径走界面。
import { expect, test } from "./support/app-fixture";
import { shot, trackConsoleErrors } from "./support/ui";
import type { Locator, Page } from "@playwright/test";
import type { AppHandle } from "./support/app";

function apiHeaders(): Record<string, string> {
  return { "X-Tengshou-App": "1" };
}

interface SeededAsset {
  id: string;
  name: string;
}

async function seedAsset(
  page: Page,
  app: AppHandle,
  data: Record<string, unknown>,
): Promise<SeededAsset> {
  const response = await page.request.post(`${app.baseURL}/app/api/v1/assets`, {
    headers: apiHeaders(),
    data,
  });
  expect(response.ok()).toBeTruthy();
  const payload = (await response.json()) as { item: SeededAsset };
  return payload.item;
}

async function seedParty(
  page: Page,
  app: AppHandle,
  name: string,
  idNumber: string,
): Promise<{ id: string; name: string }> {
  const response = await page.request.post(`${app.baseURL}/app/api/v1/parties`, {
    headers: apiHeaders(),
    data: { kind: "person", name, id_number: idNumber },
  });
  expect(response.ok()).toBeTruthy();
  const payload = (await response.json()) as { item: { id: string; name: string } };
  return payload.item;
}

function assetRow(page: Page, name: string): Locator {
  return page.locator(
    `#assetTable tbody tr[data-id]:has(td:first-child:text-is("${name}"))`,
  );
}

/** 台账「租金」列位置由表头解析，避免依赖默认字段顺序。 */
async function rentColumnIndex(page: Page): Promise<number> {
  const headers = page.locator("#assetTable thead th");
  const count = await headers.count();
  for (let index = 0; index < count; index += 1) {
    if ((await headers.nth(index).innerText()).trim() === "租金") {
      return index;
    }
  }
  throw new Error("资产台账没有「租金」列");
}

async function openNewAsset(page: Page): Promise<Locator> {
  await page.locator("#newAssetBtn").click();
  const dialog = page
    .getByRole("dialog")
    .filter({ has: page.getByRole("heading", { name: "新建房产", exact: true }) });
  await expect(dialog).toBeVisible();
  return dialog;
}

async function openAssetEditor(page: Page, name: string): Promise<Locator> {
  await assetRow(page, name).click();
  const dialog = page
    .getByRole("dialog")
    .filter({ has: page.getByRole("heading", { name: `编辑房产 · ${name}`, exact: true }) });
  await expect(dialog).toBeVisible();
  return dialog;
}

async function saveAsset(dialog: Locator): Promise<void> {
  await dialog.getByRole("button", { name: "保存", exact: true }).click();
  await expect(dialog).toBeHidden();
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

async function choosePartyB(dialog: Locator, name: string): Promise<void> {
  const field = dialog.locator('.picker-field[data-key="party_b"]');
  await field.locator("#f_contract_party_b").fill(name);
  await field
    .locator(`#partyBPickerList button[data-party-id]:has-text("${name}")`)
    .click();
  await expect(field.locator(".picker-selected")).toContainText(name);
}

/** 多选器保持展开可连续勾选；点已选项再次点击即取消。 */
async function toggleAsset(
  dialog: Locator,
  asset: SeededAsset,
  selected: boolean,
): Promise<void> {
  const field = dialog.locator('.picker-field[data-key="asset"]');
  await field.locator("#f_contract_asset").fill(asset.name);
  const item = field.locator(`#assetPickerList button[data-asset-id="${asset.id}"]`);
  await item.click();
  await expect(item).toHaveAttribute("data-selected", selected ? "true" : "false");
}

interface ContractDetailPayload {
  contract: {
    amount: number;
    asset_id?: string;
    pricing_mode?: string;
    assets?: {
      asset_id: string;
      position: number;
      rent_scheme: string;
      monthly_rent?: number;
      daily_rent?: number;
      annual_rent?: number;
      amount?: number;
    }[];
  };
}

async function contractIdByTitle(page: Page, title: string): Promise<string> {
  const row = page.locator(`#contractTable tr[data-id]:has-text("${title}")`);
  await expect(row).toBeVisible();
  const id = (await row.getAttribute("data-id")) ?? "";
  expect(id).not.toBe("");
  return id;
}

async function getContractDetail(
  page: Page,
  app: AppHandle,
  contractId: string,
): Promise<ContractDetailPayload> {
  const response = await page.request.get(
    `${app.baseURL}/app/api/v1/contracts/${contractId}`,
  );
  expect(response.ok()).toBeTruthy();
  return (await response.json()) as ContractDetailPayload;
}

test.describe("场景：资产三种月租方案", () => {
  test("表单切换、台账摘要、合同自动计价与缺金额拦截", async ({
    app,
    page,
  }, testInfo) => {
    const consoleErrors = trackConsoleErrors(page);
    const stamp = Date.now().toString(36);
    const tenant = await seedParty(page, app, `E2E 三方案租户 ${stamp}`, `RS${stamp}`);
    // 缺金额档案（S1→S2 组合）：三种方案分别缺少计费所需金额，服务端
    // 允许先建档（0 元）但自动计价时必须报错指明资产。
    const zeroMonthly = await seedAsset(page, app, {
      name: `E2E 缺月租 ${stamp}`,
      rent_scheme: "natural_month",
    });
    const zeroDaily = await seedAsset(page, app, {
      name: `E2E 缺日租 ${stamp}`,
      rent_scheme: "daily_to_month",
    });
    const zeroAnnualDaily = await seedAsset(page, app, {
      name: `E2E 缺年租日租 ${stamp}`,
      rent_scheme: "annual_average",
      annual_rent: 36000,
    });

    const nameStandard = `E2E 标准月租 ${stamp}`;
    const nameDaily = `E2E 日租折月 ${stamp}`;
    const nameAnnual = `E2E 年租平摊 ${stamp}`;
    let standard: SeededAsset = { id: "", name: nameStandard };
    let daily: SeededAsset = { id: "", name: nameDaily };
    let annual: SeededAsset = { id: "", name: nameAnnual };

    await page.goto(`${app.baseURL}/app/`, { waitUntil: "domcontentloaded" });
    await expect(page.locator("#tabs")).toBeVisible();
    await page.locator('#tabs button[data-tab="assets"]').click();
    await expect(page.locator("#view-assets")).toHaveClass(/active/);
    const rentIndex = await rentColumnIndex(page);

    await test.step("新建房产：三方案切换只改显示，已填金额保留", async () => {
      const dialog = await openNewAsset(page);
      await dialog.locator("#f_asset_name").fill(nameStandard);
      // 默认标准月租：只有月租金输入可见。
      await expect(dialog.locator("#f_asset_rent_scheme_natural_month")).toBeChecked();
      await expect(dialog.locator("#f_asset_monthly_rent")).toBeVisible();
      await expect(dialog.locator("#f_asset_daily_rent")).toBeHidden();
      await expect(dialog.locator("#f_asset_annual_rent")).toBeHidden();
      await dialog.locator("#f_asset_monthly_rent").fill("3000");

      // 切日租折月：只显示日租金，已填月租金不进 DOM。
      await dialog.locator("#f_asset_rent_scheme_daily_to_month").check();
      await expect(dialog.locator("#f_asset_daily_rent")).toBeVisible();
      await expect(dialog.locator("#f_asset_monthly_rent")).toBeHidden();
      await expect(dialog.locator("#f_asset_annual_rent")).toBeHidden();
      await dialog.locator("#f_asset_daily_rent").fill("100");

      // 切年租平摊：年租金 + 日租金双输入，日租金保留。
      await dialog.locator("#f_asset_rent_scheme_annual_average").check();
      await expect(dialog.locator("#f_asset_annual_rent")).toBeVisible();
      await expect(dialog.locator("#f_asset_daily_rent")).toHaveValue("100");
      await dialog.locator("#f_asset_annual_rent").fill("36000");

      // 切回标准月租：月租金仍是 3000（切换方案保留已填金额）。
      await dialog.locator("#f_asset_rent_scheme_natural_month").check();
      await expect(dialog.locator("#f_asset_monthly_rent")).toHaveValue("3000");
      await expect(dialog.locator("#f_asset_daily_rent")).toBeHidden();
      await expect(dialog.locator("#f_asset_annual_rent")).toBeHidden();
      await shot(page, testInfo, "01-资产表单三方案切换");

      await saveAsset(dialog);
      const row = assetRow(page, nameStandard);
      await expect(row).toBeVisible();
      await expect(row.locator("td").nth(rentIndex)).toHaveText("标准月租 3,000.00 元");
      standard = { id: (await row.getAttribute("data-id")) ?? "", name: nameStandard };
      expect(standard.id).not.toBe("");
    });

    await test.step("再建两件：日租折月与年租平摊的台账摘要精确匹配", async () => {
      const dailyDialog = await openNewAsset(page);
      await dailyDialog.locator("#f_asset_name").fill(nameDaily);
      await dailyDialog.locator("#f_asset_rent_scheme_daily_to_month").check();
      await dailyDialog.locator("#f_asset_daily_rent").fill("100");
      await saveAsset(dailyDialog);
      const dailyRow = assetRow(page, nameDaily);
      await expect(dailyRow).toBeVisible();
      await expect(dailyRow.locator("td").nth(rentIndex)).toHaveText(
        "日租折月 100.00 元/天",
      );
      daily = { id: (await dailyRow.getAttribute("data-id")) ?? "", name: nameDaily };

      const annualDialog = await openNewAsset(page);
      await annualDialog.locator("#f_asset_name").fill(nameAnnual);
      await annualDialog.locator("#f_asset_rent_scheme_annual_average").check();
      await annualDialog.locator("#f_asset_annual_rent").fill("36000");
      await annualDialog.locator("#f_asset_daily_rent").fill("100");
      await saveAsset(annualDialog);
      const annualRow = assetRow(page, nameAnnual);
      await expect(annualRow).toBeVisible();
      await expect(annualRow.locator("td").nth(rentIndex)).toHaveText(
        "年租平摊 36,000.00 元/年 + 100.00 元/天",
      );
      annual = { id: (await annualRow.getAttribute("data-id")) ?? "", name: nameAnnual };
      expect(daily.id).not.toBe("");
      expect(annual.id).not.toBe("");
      await shot(page, testInfo, "02-台账三方案租金摘要");
    });

    await test.step("编辑回填：方案单选与对应金额一致", async () => {
      const standardDialog = await openAssetEditor(page, nameStandard);
      await expect(
        standardDialog.locator("#f_asset_rent_scheme_natural_month"),
      ).toBeChecked();
      await expect(standardDialog.locator("#f_asset_monthly_rent")).toHaveValue("3000");
      await standardDialog.getByRole("button", { name: "取消", exact: true }).click();
      await expect(standardDialog).toBeHidden();

      const dailyDialog = await openAssetEditor(page, nameDaily);
      await expect(
        dailyDialog.locator("#f_asset_rent_scheme_daily_to_month"),
      ).toBeChecked();
      await expect(dailyDialog.locator("#f_asset_daily_rent")).toHaveValue("100");
      await dailyDialog.getByRole("button", { name: "取消", exact: true }).click();
      await expect(dailyDialog).toBeHidden();

      const annualDialog = await openAssetEditor(page, nameAnnual);
      await expect(
        annualDialog.locator("#f_asset_rent_scheme_annual_average"),
      ).toBeChecked();
      await expect(annualDialog.locator("#f_asset_annual_rent")).toHaveValue("36000");
      await expect(annualDialog.locator("#f_asset_daily_rent")).toHaveValue("100");
      await annualDialog.getByRole("button", { name: "取消", exact: true }).click();
      await expect(annualDialog).toBeHidden();
    });

    await test.step("改方案保存：台账摘要随之更新，切回后金额保留", async () => {
      // 年租平摊 → 日租折月：日租金 100 保留，台账摘要变为日租口径。
      const toDaily = await openAssetEditor(page, nameAnnual);
      await toDaily.locator("#f_asset_rent_scheme_daily_to_month").check();
      await expect(toDaily.locator("#f_asset_daily_rent")).toHaveValue("100");
      await saveAsset(toDaily);
      await expect(assetRow(page, nameAnnual).locator("td").nth(rentIndex)).toHaveText(
        "日租折月 100.00 元/天",
      );

      // 再切回年租平摊：年租金 36000 与日租金 100 都保留。
      const backToAnnual = await openAssetEditor(page, nameAnnual);
      await expect(
        backToAnnual.locator("#f_asset_rent_scheme_daily_to_month"),
      ).toBeChecked();
      await backToAnnual.locator("#f_asset_rent_scheme_annual_average").check();
      await expect(backToAnnual.locator("#f_asset_annual_rent")).toHaveValue("36000");
      await expect(backToAnnual.locator("#f_asset_daily_rent")).toHaveValue("100");
      await saveAsset(backToAnnual);
      await expect(assetRow(page, nameAnnual).locator("td").nth(rentIndex)).toHaveText(
        "年租平摊 36,000.00 元/年 + 100.00 元/天",
      );
    });

    const contractTitle = `E2E 三方案合同 ${stamp}`;

    await test.step("合同自动计价：整年三方案组合，金额只读且保存一致", async () => {
      const dialog = await openNewContract(page);
      await dialog.locator("#f_contract_title").fill(contractTitle);
      await choosePartyB(dialog, tenant.name);
      await toggleAsset(dialog, standard, true);
      await toggleAsset(dialog, daily, true);
      await toggleAsset(dialog, annual, true);
      await dialog.locator("#assetPickerDone").click();
      // 整年租期：2027-01-01 → 2027-12-31（标准月租 12 个月、日租 365 天、
      // 年租平摊 1 年，口径以 internal/service/billing.go 为准）。
      await dialog.locator("#f_contract_lease_start").fill("2027-01-01");
      await dialog.locator("#f_contract_lease_end").fill("2027-12-31");

      const summary = dialog.locator("#contractAssetSummary");
      await expect(summary).toBeVisible();
      // 小计行签约租金沿用金额控件的 ¥ 前缀（rentText 用 money()），
      // 与台账 rentSummary 的「标准月租 3,000.00 元」文案不同属正常。
      const standardRow = summary.locator(`tr[data-asset-id="${standard.id}"]`);
      await expect(standardRow).toContainText("标准月租 ¥3,000.00 元");
      await expect(standardRow).toContainText("12 个月 × 3,000.00");
      await expect(standardRow.locator("td.money")).toContainText("¥36,000.00");

      const dailyRow = summary.locator(`tr[data-asset-id="${daily.id}"]`);
      await expect(dailyRow).toContainText("日租折月 ¥100.00 元/天");
      await expect(dailyRow).toContainText("365 天 × 100.00");
      await expect(dailyRow.locator("td.money")).toContainText("¥36,500.00");

      const annualRow = summary.locator(`tr[data-asset-id="${annual.id}"]`);
      await expect(annualRow).toContainText("年租平摊 ¥36,000.00 元/年");
      await expect(annualRow).toContainText("1 年 × 36,000.00");
      await expect(annualRow.locator("td.money")).toContainText("¥36,000.00");

      // 36,000.00 + 36,500.00 + 36,000.00 = 108,500.00。
      await expect(dialog.locator("#contractAssetTotal")).toContainText("108,500.00");
      await expect(dialog.locator("#f_contract_amount")).toHaveValue("108500");
      await expect(dialog.locator("#f_contract_amount")).toBeDisabled();
      await shot(page, testInfo, "03-合同三方案自动计价");

      await dialog.getByRole("button", { name: "保存", exact: true }).click();
      await expect(dialog).toBeHidden();
      await expect(page.locator("#toast")).toContainText("合同已保存");

      const contractId = await contractIdByTitle(page, contractTitle);
      const detail = await getContractDetail(page, app, contractId);
      expect(detail.contract.amount).toBe(108_500);
      expect(detail.contract.pricing_mode).toBe("assets");
      const links = detail.contract.assets ?? [];
      expect(links.map((link) => link.asset_id)).toEqual([
        standard.id,
        daily.id,
        annual.id,
      ]);
      expect(links.map((link) => link.rent_scheme)).toEqual([
        "natural_month",
        "daily_to_month",
        "annual_average",
      ]);
      expect(links.map((link) => link.amount)).toEqual([36000, 36500, 36000]);
    });

    await test.step("缺金额：逐件预览报错，生效保存被拦", async () => {
      const dialog = await openNewContract(page);
      await dialog.locator("#f_contract_title").fill(`E2E 缺金额合同 ${stamp}`);
      await choosePartyB(dialog, tenant.name);
      const hint = dialog.locator("#contractAmountHint");

      // 三种方案分别缺少所需金额：错误必须指明资产并提示到档案补填。
      const cases: { asset: SeededAsset; message: string }[] = [
        {
          asset: zeroMonthly,
          message: "未配置月租金（标准月租方案要求月租金大于 0），请先在资产档案中补填",
        },
        {
          asset: zeroDaily,
          message: "未配置日租金（日租折月方案要求日租金大于 0），请先在资产档案中补填",
        },
        {
          asset: zeroAnnualDaily,
          message:
            "未配置日租金（年租平摊方案要求日租金大于 0，用于残月折算），请先在资产档案中补填",
        },
      ];
      for (const item of cases) {
        await toggleAsset(dialog, item.asset, true);
        await expect(hint).toContainText(
          `金额无法计算：资产「${item.asset.name}」${item.message}`,
        );
        await toggleAsset(dialog, item.asset, false);
        await expect(hint).not.toContainText("金额无法计算");
      }
      await shot(page, testInfo, "04-缺金额计价预览报错");

      // 三件缺金额资产一起选中并以「生效」保存：服务端按资产逐件拦截。
      for (const item of cases) {
        await toggleAsset(dialog, item.asset, true);
      }
      await dialog.locator("#f_contract_lease_start").fill("2027-01-01");
      await dialog.locator("#f_contract_lease_end").fill("2027-12-31");
      await dialog.locator("#f_contract_status").selectOption("生效");
      await dialog.getByRole("button", { name: "保存", exact: true }).click();

      await expect(dialog).toBeVisible();
      await expect(dialog.locator("#contractErrors")).toContainText(
        `资产「${zeroMonthly.name}」未配置月租金`,
      );
      await expect(dialog.locator("#contractErrors")).toContainText(
        "请先在资产档案中补填",
      );
      await shot(page, testInfo, "05-缺金额生效保存被拦");
      await dialog.getByRole("button", { name: "取消", exact: true }).click();
      await expect(dialog).toBeHidden();
    });

    await test.step("合同内联建档：切换方案保存后按新方案计价", async () => {
      const dialog = await openNewContract(page);
      const inlineTitle = `E2E 内联方案合同 ${stamp}`;
      const nameInline = `E2E 内联日租 ${stamp}`;
      await dialog.locator("#f_contract_title").fill(inlineTitle);
      await choosePartyB(dialog, tenant.name);

      const assetField = dialog.locator('.picker-field[data-key="asset"]');
      await assetField.locator("#quickCreateAssetBtn").click();
      await assetField.locator("#f_assetInline_name").fill(nameInline);
      // 内联表单与档案页共用 AssetRentFields：切日租折月后只填日租金。
      await assetField.locator("#f_assetInline_rent_scheme_daily_to_month").check();
      await expect(assetField.locator("#f_assetInline_monthly_rent")).toBeHidden();
      await assetField.locator("#f_assetInline_daily_rent").fill("200");
      await assetField.getByRole("button", { name: "建档并选中" }).click();
      await expect(assetField.locator(".picker-selected")).toContainText(nameInline);

      await dialog.locator("#f_contract_lease_start").fill("2027-01-01");
      await dialog.locator("#f_contract_lease_end").fill("2027-12-31");
      const inlineRow = dialog.locator(
        `#contractAssetSummary tr:has-text("${nameInline}")`,
      );
      await expect(inlineRow).toContainText("日租折月 ¥200.00 元/天");
      await expect(inlineRow).toContainText("365 天 × 200.00");
      await expect(inlineRow.locator("td.money")).toContainText("¥73,000.00");
      await expect(dialog.locator("#contractAssetTotal")).toContainText("73,000.00");
      await expect(dialog.locator("#f_contract_amount")).toHaveValue("73000");
      await shot(page, testInfo, "06-内联建档按日租方案计价");

      await dialog.getByRole("button", { name: "保存", exact: true }).click();
      await expect(dialog).toBeHidden();

      const contractId = await contractIdByTitle(page, inlineTitle);
      const detail = await getContractDetail(page, app, contractId);
      expect(detail.contract.amount).toBe(73_000);
      const links = detail.contract.assets ?? [];
      expect(links).toHaveLength(1);
      expect(links[0]?.rent_scheme).toBe("daily_to_month");
      expect(links[0]?.daily_rent).toBe(200);
    });

    // 缺金额预览与生效保存是业务预期内的 422：浏览器会记为资源加载错误，
    // 这里只忽略这一条，其余控制台错误仍必须为空。
    const unexpectedErrors = consoleErrors.filter(
      (text) => !text.includes("status of 422"),
    );
    expect(
      unexpectedErrors,
      `浏览器控制台出现错误：\n${unexpectedErrors.join("\n")}`,
    ).toEqual([]);
  });
});
