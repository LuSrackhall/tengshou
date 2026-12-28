// 场景：多资产合同自动计价（S2 / te-f59io）。
//
// 业务含义：
//   - 一份合同可选多件房产，金额按每件资产的签约租金逐件计价后合计；
//   - 金额只读，由服务端计算（前端只展示预览，不复制计费算法）；
//   - 草稿合同保存时按资产档案当前租金重新快照：改价后重新保存即重算；
//   - 生效合同与已租房产租期重叠时按资产逐件拦截，错误指明是哪件房产。
// 只驱动发布形态的 tengshou-cli serve；数据经页面接口准备，关键路径走界面。
import { expect, test } from "./support/app-fixture";
import { shot, trackConsoleErrors } from "./support/ui";
import { expectReadonlyAutoAmount, dispatchWordsActionGuard, expectNoWordsOverride } from "./support/money-words-readonly";
import type { Locator, Page } from "@playwright/test";
import type { AppHandle } from "./support/app";

function apiHeaders(): Record<string, string> {
  return { "X-Tengshou-App": "1" };
}

interface SeededAsset {
  id: string;
  name: string;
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

async function seedAsset(
  page: Page,
  app: AppHandle,
  name: string,
  monthlyRent: number,
): Promise<SeededAsset> {
  const response = await page.request.post(`${app.baseURL}/app/api/v1/assets`, {
    headers: apiHeaders(),
    data: {
      name,
      address: `E2E 多资产路 ${name}`,
      room_no: "101",
      rent_scheme: "natural_month",
      monthly_rent: monthlyRent,
    },
  });
  expect(response.ok()).toBeTruthy();
  const payload = (await response.json()) as { item: SeededAsset };
  return payload.item;
}

async function updateAssetMonthlyRent(
  page: Page,
  app: AppHandle,
  asset: SeededAsset,
  monthlyRent: number,
): Promise<void> {
  const response = await page.request.put(
    `${app.baseURL}/app/api/v1/assets/${asset.id}`,
    {
      headers: apiHeaders(),
      data: {
        name: asset.name,
        address: `E2E 多资产路 ${asset.name}`,
        room_no: "101",
        rent_scheme: "natural_month",
        monthly_rent: monthlyRent,
      },
    },
  );
  expect(response.ok()).toBeTruthy();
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

/** 多选器保持展开可连续勾选；选中项以 ✓ 与 data-selected 标记。 */
async function chooseAsset(
  dialog: Locator,
  asset: SeededAsset,
): Promise<void> {
  const field = dialog.locator('.picker-field[data-key="asset"]');
  await field.locator("#f_contract_asset").fill(asset.name);
  const item = field.locator(`#assetPickerList button[data-asset-id="${asset.id}"]`);
  await item.click();
  await expect(item).toHaveAttribute("data-selected", "true");
  await expect(field.locator(".picker-selected")).toContainText(asset.name);
}

interface ContractDetailPayload {
  contract: {
    amount: number;
    asset_id?: string;
    pricing_mode?: string;
    data?: Record<string, unknown>;
    assets?: { asset_id: string; position: number; monthly_rent: number }[];
  };
}

test.describe("场景：多资产合同自动计价", () => {
  test("多选资产合计金额只读，草稿改价后重算，生效重叠按资产拦截", async ({
    app,
    page,
  }, testInfo) => {
    const consoleErrors = trackConsoleErrors(page);
    const stamp = Date.now().toString(36);
    const tenant = await seedParty(page, app, `E2E 多资产租户 ${stamp}`, `MA${stamp}`);
    const assetA = await seedAsset(page, app, `E2E 多资产甲 ${stamp}`, 1000);
    const assetB = await seedAsset(page, app, `E2E 多资产乙 ${stamp}`, 2500);
    const contractTitle = `E2E 多资产合同 ${stamp}`;
    // 12 个自然月：1,000.00 + 2,500.00 → 12,000.00 + 30,000.00 = 42,000.00。
    const expectedAmount = 42_000;

    await page.goto(`${app.baseURL}/app/`, { waitUntil: "domcontentloaded" });

    let contractId = "";
    await test.step("多选两件资产：小计与合计自动计算，金额只读", async () => {
      const dialog = await openNewContract(page);
      await dialog.locator("#f_contract_title").fill(contractTitle);
      await choosePartyB(dialog, tenant.name);
      await chooseAsset(dialog, assetA);
      await chooseAsset(dialog, assetB);
      await dialog.locator("#assetPickerDone").click();

      await dialog.locator("#f_contract_lease_start").fill("2027-01-01");
      await dialog.locator("#f_contract_lease_end").fill("2027-12-31");

      const summary = dialog.locator("#contractAssetSummary");
      await expect(summary).toBeVisible();
      await expect(summary).toContainText(assetA.name);
      await expect(summary).toContainText(assetB.name);
      await expect(summary).toContainText("12 个月 × 1,000.00");
      await expect(summary).toContainText("12 个月 × 2,500.00");
      await expect(dialog.locator("#contractAssetTotal")).toContainText(
        "42,000.00",
      );
      // 自动计价：金额由服务端回填且不可手填。
      await expect(dialog.locator("#f_contract_amount")).toHaveValue(
        String(expectedAmount),
      );
      await expect(dialog.locator("#f_contract_amount")).toBeDisabled();
      await expectReadonlyAutoAmount(dialog, "人民币肆万贰仟元整");
      await dispatchWordsActionGuard(dialog.locator('[data-key="amount"]'));

      await dialog.getByRole("button", { name: "保存", exact: true }).click();
      await expect(dialog).toBeHidden();

      const row = page.locator(
        `#contractTable tr[data-id]:has-text("${contractTitle}")`,
      );
      await expect(row).toBeVisible();
      contractId = (await row.getAttribute("data-id")) ?? "";
      expect(contractId).not.toBe("");
      await expect(row.locator(".badge.auto")).toHaveText("自动");

      const detailResponse = await page.request.get(
        `${app.baseURL}/app/api/v1/contracts/${contractId}`,
      );
      expect(detailResponse.ok()).toBeTruthy();
      const detail = (await detailResponse.json()) as ContractDetailPayload;
      expect(detail.contract.amount).toBe(expectedAmount);
      expect(detail.contract.pricing_mode).toBe("assets");
      expectNoWordsOverride(detail.contract);
      expect(detail.contract.asset_id).toBe(assetA.id);
      expect((detail.contract.assets ?? []).map((link) => link.asset_id)).toEqual([
        assetA.id,
        assetB.id,
      ]);
      await shot(page, testInfo, "01-多资产合同已按合计金额保存");
    });

    await test.step("草稿改价后重新打开：按资产当前租金重算", async () => {
      // 草稿保存（ASSET-3）：按档案当前租金重新快照，甲从 1,000 涨到 1,200。
      await updateAssetMonthlyRent(page, app, assetA, 1200);
      await page.reload({ waitUntil: "domcontentloaded" });
      await page.locator('#tabs button[data-tab="contracts"]').click();
      await expect(page.locator("#view-contracts")).toHaveClass(/active/);
      const row = page.locator(`#contractTable tr[data-id="${contractId}"]`);
      await expect(row).toBeVisible();
      await row.click();

      const dialog = page
        .getByRole("dialog")
        .filter({ has: page.getByRole("heading", { name: /编辑合同/ }) });
      await expect(dialog).toBeVisible();
      // 12 个月 × 1,200.00 + 12 个月 × 2,500.00 = 44,400.00。
      await expect(dialog.locator("#contractAssetTotal")).toContainText(
        "44,400.00",
      );
      await expect(dialog.locator("#f_contract_amount")).toHaveValue("44400");
      await expectReadonlyAutoAmount(dialog, "人民币肆万肆仟肆佰元整");
      await dispatchWordsActionGuard(dialog.locator('[data-key="amount"]'));
      await dialog.getByRole("button", { name: "保存", exact: true }).click();
      await expect(dialog).toBeHidden();

      const detailResponse = await page.request.get(
        `${app.baseURL}/app/api/v1/contracts/${contractId}`,
      );
      expect(detailResponse.ok()).toBeTruthy();
      const detail = (await detailResponse.json()) as ContractDetailPayload;
      expect(detail.contract.amount).toBe(44_400);
      expect(detail.contract.pricing_mode).toBe("assets");
      expectNoWordsOverride(detail.contract);
      await shot(page, testInfo, "02-草稿按最新租金重算");
    });

    await test.step("生效合同租期与已租资产重叠：逐资产拦截并指明房产", async () => {
      // 一件生效合同先占用甲：2027-06-01 → 2028-05-31。
      const occupied = await page.request.post(
        `${app.baseURL}/app/api/v1/contracts`,
        {
          headers: apiHeaders(),
          data: {
            year: 2027,
            title: `E2E 多资产占用 ${stamp}`,
            party_b_id: tenant.id,
            assets: [{ asset_id: assetA.id }],
            lease_start: "2027-06-01",
            lease_end: "2028-05-31",
            status: "active",
            data: {},
          },
        },
      );
      expect(occupied.ok()).toBeTruthy();
      const occupiedContract = ((await occupied.json()) as {
        item: { id: string; contract_no: string };
      }).item;

      const dialog = await openNewContract(page);
      await dialog.locator("#f_contract_title").fill(`E2E 多资产冲突 ${stamp}`);
      await choosePartyB(dialog, tenant.name);
      await chooseAsset(dialog, assetA);
      await chooseAsset(dialog, assetB);
      await dialog.locator("#assetPickerDone").click();
      await dialog.locator("#f_contract_lease_start").fill("2027-01-01");
      await dialog.locator("#f_contract_lease_end").fill("2027-12-31");
      await dialog.locator("#f_contract_status").selectOption("生效");
      await dialog.getByRole("button", { name: "保存", exact: true }).click();

      // 硬拦：弹窗保留，错误指明冲突资产与生效合同编号。
      await expect(dialog).toBeVisible();
      await expect(dialog.locator("#contractErrors")).toContainText(
        `资产「${assetA.name}」的租期与生效合同（编号 ${occupiedContract.contract_no}）重叠`,
      );
      await expect(dialog.locator("#contractErrors")).not.toContainText(
        `资产「${assetB.name}」`,
      );
      await shot(page, testInfo, "03-按资产拦截生效重叠");
      await dialog.getByRole("button", { name: "取消" }).click();
      await expect(dialog).toBeHidden();
    });

    // 「生效」硬拦是预期行为：浏览器会把 409 记为一条资源加载错误，
    // 这里只忽略这条，其余控制台错误仍必须为空。
    expect(
      consoleErrors.filter((text) => !text.includes("409 (Conflict)")),
      `浏览器控制台出现错误：\n${consoleErrors.join("\n")}`,
    ).toEqual([]);
  });
});
