// 合同来源提示与自动金额明细的边界/负向 E2E（issue #158 / plan §5.2）。
//
// 覆盖编辑态与手工计价不显示来源提示、多资产来源逐条连接、非自然月/残月
// 使用服务端 formula（不反推月数）、草稿完整度随输入更新、改/清空到期日
// 退场。每个用例独占 startApp()（独立临时数据目录），全新空白数据下固定
// 完整度计数成立；数据经页面接口预置，关键路径走界面。
import type { Locator, Page } from "@playwright/test";
import { expect, test } from "./support/app-fixture";
import { startApp } from "./support/app";
import { trackConsoleErrors } from "./support/ui";

const APP_HEADERS = { "X-Tengshou-App": "1" };

interface SeededRecord {
  id: string;
  name: string;
}

async function seedParty(
  page: Page,
  baseURL: string,
  name: string,
  idNumber: string,
): Promise<SeededRecord> {
  const response = await page.request.post(`${baseURL}/app/api/v1/parties`, {
    headers: APP_HEADERS,
    data: { kind: "person", name, id_number: idNumber },
  });
  expect(response.ok(), `新建相对方 ${name} 失败`).toBeTruthy();
  const payload = (await response.json()) as { item: SeededRecord };
  return payload.item;
}

async function seedAsset(
  page: Page,
  baseURL: string,
  data: Record<string, unknown>,
): Promise<SeededRecord> {
  const response = await page.request.post(`${baseURL}/app/api/v1/assets`, {
    headers: APP_HEADERS,
    data,
  });
  expect(response.ok(), `新建资产 ${String(data.name)} 失败`).toBeTruthy();
  const payload = (await response.json()) as { item: SeededRecord };
  return payload.item;
}

/** TR4-1 落定等待：bootstrap 完成（自动切页已发生）→ contracts tab → fields 已加载。 */
async function settleAndOpenContracts(page: Page, baseURL: string): Promise<void> {
  await page.goto(`${baseURL}/app/`, { waitUntil: "domcontentloaded" });
  await expect(page.locator("#meta")).toContainText("相对方", { timeout: 15_000 });
  await page.locator('#tabs button[data-tab="contracts"]').click();
  await expect(page.locator("#view-contracts")).toHaveClass(/active/);
  await expect(page.locator("#contractSummary")).toContainText(/共 \d+ 份/);
}

async function openNewContract(page: Page): Promise<Locator> {
  await page.locator("#newContractBtn").click();
  const dialog = page
    .getByRole("dialog")
    .filter({ has: page.getByRole("heading", { name: "新建合同" }) });
  await expect(dialog).toBeVisible();
  return dialog;
}

async function choosePartyB(dialog: Locator, name: string): Promise<void> {
  await dialog.locator("#f_contract_party_b").fill(name);
  await dialog
    .locator(`#partyBPickerList button[data-party-id]:has-text("${name}")`)
    .click();
}

async function chooseAsset(dialog: Locator, asset: SeededRecord): Promise<void> {
  await dialog.locator("#f_contract_asset").fill(asset.name);
  await dialog.locator(`#assetPickerList button[data-asset-id="${asset.id}"]`).click();
}

async function saveContract(dialog: Locator): Promise<void> {
  await dialog.getByRole("button", { name: "保存", exact: true }).click();
  await expect(dialog).toBeHidden();
}

function localIso(date: Date): string {
  return `${date.getFullYear()}-${String(date.getMonth() + 1).padStart(2, "0")}-${String(
    date.getDate(),
  ).padStart(2, "0")}`;
}

test.describe("合同来源提示边界", () => {
  test("编辑态与手工计价不显示来源提示", async ({ page }) => {
    const consoleErrors = trackConsoleErrors(page);
    const app = await startApp();
    try {
      const stamp = Date.now().toString(36);
      const party = await seedParty(page, app.baseURL, `E2E 手工租户 ${stamp}`, `SH${stamp}`);
      const title = `E2E 手工合同 ${stamp}`;
      const created = await page.request.post(`${app.baseURL}/app/api/v1/contracts`, {
        headers: APP_HEADERS,
        data: { title, party_b_id: party.id, amount: 500 },
      });
      expect(created.ok(), `新建手工合同失败：${created.status()}`).toBeTruthy();

      await settleAndOpenContracts(page, app.baseURL);
      const row = page.locator(`#contractTable tr[data-id]:has-text("${title}")`);
      await expect(row).toBeVisible();
      await expect(row.locator(".badge.auto")).toHaveCount(0);

      await row.locator('button[data-action="edit"]').click();
      const editDialog = page
        .getByRole("dialog")
        .filter({ has: page.getByRole("heading", { name: /编辑合同/ }) });
      await expect(editDialog).toBeVisible();
      await expect(editDialog.locator("#contractLeaseDefaultHint")).toHaveCount(0);
      await expect(editDialog.locator("#contractDraftCompleteness")).toHaveCount(0);
      await expect(editDialog.locator('[data-source-kind="default"]')).toHaveCount(0);
      await expect(editDialog.locator("#contractAmountSource")).toHaveCount(0);
      await editDialog.getByRole("button", { name: "取消", exact: true }).click();
      await expect(editDialog).toBeHidden();

      const dialog = await openNewContract(page);
      await expect(dialog.locator("#contractAmountSource")).toHaveCount(0);
      await dialog.getByRole("button", { name: "取消", exact: true }).click();
      await expect(dialog).toBeHidden();

      expect(consoleErrors, `浏览器控制台出现错误：\n${consoleErrors.join("\n")}`).toEqual([]);
    } finally {
      await app.stop();
    }
  });

  test("多资产来源逐条连接", async ({ page }) => {
    const consoleErrors = trackConsoleErrors(page);
    const app = await startApp();
    try {
      const stamp = Date.now().toString(36);
      const party = await seedParty(page, app.baseURL, `E2E 多资产租户 ${stamp}`, `ML${stamp}`);
      const assetA = await seedAsset(page, app.baseURL, {
        name: `E2E 提示甲 ${stamp}`,
        rent_scheme: "natural_month",
        monthly_rent: 1000,
      });
      const assetB = await seedAsset(page, app.baseURL, {
        name: `E2E 提示乙 ${stamp}`,
        rent_scheme: "natural_month",
        monthly_rent: 2500,
      });
      const title = `E2E 多资产提示合同 ${stamp}`;
      const sourceText = `${assetA.name} 月租 1,000.00 × 12 个月 = ¥12,000.00；${assetB.name} 月租 2,500.00 × 12 个月 = ¥30,000.00`;

      await settleAndOpenContracts(page, app.baseURL);
      const dialog = await openNewContract(page);
      await dialog.locator("#f_contract_lease_start").fill("2027-01-01");
      await dialog.locator("#f_contract_lease_end").fill("2027-12-31");
      await dialog.locator("#f_contract_title").fill(title);
      await choosePartyB(dialog, party.name);
      await chooseAsset(dialog, assetA);
      await chooseAsset(dialog, assetB);
      await dialog.locator("#assetPickerDone").click();

      await expect(dialog.locator("#contractAmountSource")).toHaveText(`自动来源：${sourceText}`);
      await saveContract(dialog);

      const row = page.locator(`#contractTable tr[data-id]:has-text("${title}")`);
      await expect(row).toBeVisible();
      const badge = row.locator(".badge.auto");
      await expect(badge).toHaveText("自动");
      await expect(badge).toHaveAttribute("title", sourceText);

      expect(consoleErrors, `浏览器控制台出现错误：\n${consoleErrors.join("\n")}`).toEqual([]);
    } finally {
      await app.stop();
    }
  });

  test("非自然月/残月使用服务端 formula，不反推月数", async ({ page }) => {
    test.slow();
    const consoleErrors = trackConsoleErrors(page);
    const app = await startApp();
    try {
      const stamp = Date.now().toString(36);
      const party = await seedParty(page, app.baseURL, `E2E 公式租户 ${stamp}`, `FM${stamp}`);
      const residualAsset = await seedAsset(page, app.baseURL, {
        name: `E2E 提示残月 ${stamp}`,
        rent_scheme: "natural_month",
        monthly_rent: 1000,
      });
      const dailyAsset = await seedAsset(page, app.baseURL, {
        name: `E2E 提示日租 ${stamp}`,
        rent_scheme: "daily_to_month",
        daily_rent: 150,
      });
      const noLeaseAsset = await seedAsset(page, app.baseURL, {
        name: `E2E 缺租期房产 ${stamp}`,
        rent_scheme: "natural_month",
        monthly_rent: 1000,
      });

      await settleAndOpenContracts(page, app.baseURL);

      await test.step("自然月残月走服务端 formula 原文", async () => {
        const title = `E2E 残月合同 ${stamp}`;
        const expected = `${residualAsset.name} 12 个月 × 1,000.00 + 17/31 × 1,000.00 = ¥12,548.39`;
        const dialog = await openNewContract(page);
        await dialog.locator("#f_contract_title").fill(title);
        await choosePartyB(dialog, party.name);
        await dialog.locator("#f_contract_lease_start").fill("2027-01-01");
        await dialog.locator("#f_contract_lease_end").fill("2028-01-17");
        await chooseAsset(dialog, residualAsset);
        await dialog.locator("#assetPickerDone").click();

        const source = dialog.locator("#contractAmountSource");
        await expect(source).toHaveText(`自动来源：${expected}`);
        await expect(source).not.toContainText("13 个月");
        await expect(source).not.toContainText("× 12 个月 =");
        await saveContract(dialog);

        const row = page.locator(`#contractTable tr[data-id]:has-text("${title}")`);
        await expect(row).toBeVisible();
        await expect(row.locator(".badge.auto")).toHaveAttribute("title", expected);
      });

      await test.step("日租折月走服务端 formula 原文", async () => {
        const title = `E2E 日租合同 ${stamp}`;
        const expected = `${dailyAsset.name} 365 天 × 150.00 = ¥54,750.00`;
        const dialog = await openNewContract(page);
        await dialog.locator("#f_contract_title").fill(title);
        await choosePartyB(dialog, party.name);
        await dialog.locator("#f_contract_lease_start").fill("2027-01-01");
        await dialog.locator("#f_contract_lease_end").fill("2027-12-31");
        await chooseAsset(dialog, dailyAsset);
        await dialog.locator("#assetPickerDone").click();

        await expect(dialog.locator("#contractAmountSource")).toHaveText(`自动来源：${expected}`);
        await saveContract(dialog);

        const row = page.locator(`#contractTable tr[data-id]:has-text("${title}")`);
        await expect(row).toBeVisible();
        await expect(row.locator(".badge.auto")).toHaveAttribute("title", expected);
      });

      await test.step("缺租期草稿不显示来源，台账回退静态 title", async () => {
        const title = `E2E 缺租期合同 ${stamp}`;
        const dialog = await openNewContract(page);
        await dialog.locator("#f_contract_title").fill(title);
        await choosePartyB(dialog, party.name);
        await dialog.locator("#f_contract_lease_start").fill("");
        await dialog.locator("#f_contract_lease_end").fill("");
        await chooseAsset(dialog, noLeaseAsset);
        await dialog.locator("#assetPickerDone").click();

        await expect(dialog.locator("#contractAmountHint")).toHaveText("待补全租期后计算");
        await expect(dialog.locator("#contractAmountSource")).toHaveCount(0);
        await saveContract(dialog);

        const row = page.locator(`#contractTable tr[data-id]:has-text("${title}")`);
        await expect(row).toBeVisible();
        const badge = row.locator(".badge.auto");
        await expect(badge).toHaveCount(1);
        await expect(badge).toHaveAttribute("title", "金额由资产租金自动计算");
      });

      expect(consoleErrors, `浏览器控制台出现错误：\n${consoleErrors.join("\n")}`).toEqual([]);
    } finally {
      await app.stop();
    }
  });

  test("草稿完整度随输入更新", async ({ page }) => {
    const consoleErrors = trackConsoleErrors(page);
    const app = await startApp();
    try {
      const stamp = Date.now().toString(36);
      const party = await seedParty(page, app.baseURL, `E2E 完整度租户 ${stamp}`, `WC${stamp}`);
      const asset = await seedAsset(page, app.baseURL, {
        name: `E2E 完整度房产 ${stamp}`,
        rent_scheme: "natural_month",
        monthly_rent: 1000,
      });

      await settleAndOpenContracts(page, app.baseURL);
      const dialog = await openNewContract(page);
      const completeness = dialog.locator("#contractDraftCompleteness");
      await expect(completeness).toHaveText("草稿完整度：必填 1/3 已填 · 3 项选填可后补");

      await dialog.locator("#f_contract_title").fill(`E2E 完整度合同 ${stamp}`);
      await expect(completeness).toHaveText("草稿完整度：必填 2/3 已填 · 3 项选填可后补");

      await choosePartyB(dialog, party.name);
      await expect(completeness).toHaveText("草稿完整度：必填 3/3 已填 · 3 项选填可后补");

      await dialog.locator("#f_contract_signed_on").fill("2026-12-23");
      await dialog.locator("#f_contract_type").fill("住宅租赁");
      await expect(completeness).toHaveText("草稿完整度：必填 3/3 已填 · 1 项选填可后补");

      await chooseAsset(dialog, asset);
      await dialog.locator("#assetPickerDone").click();
      await expect(dialog.locator("#f_contract_amount")).toHaveValue("12000");
      await expect(completeness).toHaveText("草稿完整度：必填 3/3 已填 · 0 项选填可后补");
      await dialog.getByRole("button", { name: "取消", exact: true }).click();
      await expect(dialog).toBeHidden();

      expect(consoleErrors, `浏览器控制台出现错误：\n${consoleErrors.join("\n")}`).toEqual([]);
    } finally {
      await app.stop();
    }
  });

  test("改/清空到期日同样退场", async ({ page }) => {
    const consoleErrors = trackConsoleErrors(page);
    const app = await startApp();
    try {
      const now = new Date();
      const oneYearLater = new Date(now.getFullYear() + 1, now.getMonth(), now.getDate());
      oneYearLater.setDate(oneYearLater.getDate() - 1);
      const expectedLeaseEnd = localIso(oneYearLater);
      const otherEnd = expectedLeaseEnd === "2030-06-30" ? "2030-07-01" : "2030-06-30";

      await settleAndOpenContracts(page, app.baseURL);
      let dialog = await openNewContract(page);
      await expect(dialog.locator("#contractLeaseDefaultHint")).toHaveCount(1);
      await expect(dialog.locator('[data-source-kind="default"]')).toHaveCount(3);

      await dialog.locator("#f_contract_lease_end").fill(otherEnd);
      await expect(dialog.locator("#f_contract_lease_end")).toHaveValue(otherEnd);
      await expect(dialog.locator("#contractLeaseDefaultHint")).toHaveCount(0);
      await expect(dialog.locator('[data-source-kind="default"]')).toHaveCount(0);
      await dialog.getByRole("button", { name: "取消", exact: true }).click();
      await expect(dialog).toBeHidden();

      dialog = await openNewContract(page);
      await expect(dialog.locator("#contractLeaseDefaultHint")).toHaveCount(1);
      await dialog.locator("#f_contract_lease_end").fill("");
      await expect(dialog.locator("#f_contract_lease_end")).toHaveValue("");
      await expect(dialog.locator("#contractLeaseDefaultHint")).toHaveCount(0);
      await expect(dialog.locator('[data-source-kind="default"]')).toHaveCount(0);

      await dialog.locator("#f_contract_lease_start").fill("");
      await expect(dialog.locator("#f_contract_lease_start")).toHaveValue("");
      await expect(dialog.locator("#f_contract_lease_end")).toHaveValue("");
      await expect(dialog.locator("#contractLeaseDefaultHint")).toHaveCount(0);
      await expect(dialog.locator('[data-source-kind="default"]')).toHaveCount(0);
      await dialog.getByRole("button", { name: "取消", exact: true }).click();
      await expect(dialog).toBeHidden();

      expect(consoleErrors, `浏览器控制台出现错误：\n${consoleErrors.join("\n")}`).toEqual([]);
    } finally {
      await app.stop();
    }
  });

  test("issue #161 原始步骤：四类来源提示任一缺席即报警（test_hardening）", async ({ page }) => {
    const consoleErrors = trackConsoleErrors(page);
    const app = await startApp();
    try {
      const stamp = Date.now().toString(36);
      const party = await seedParty(page, app.baseURL, `E2E 来源租户 ${stamp}`, `SH${stamp}`);
      const asset = await seedAsset(page, app.baseURL, {
        name: `E2E 来源房产 ${stamp}`,
        rent_scheme: "natural_month",
        monthly_rent: 1000,
      });
      const title = `E2E 来源合同 ${stamp}`;
      const sourceText = `${asset.name} 月租 1,000.00 × 12 个月 = ¥12,000.00`;
      const now = new Date();
      const oneYearLater = new Date(now.getFullYear() + 1, now.getMonth(), now.getDate());
      oneYearLater.setDate(oneYearLater.getDate() - 1);
      const expectedLeaseEnd = localIso(oneYearLater);

      await settleAndOpenContracts(page, app.baseURL);
      const dialog = await openNewContract(page);

      await test.step("填合同名称：默认租期、草稿完整度与非必填说明", async () => {
        await dialog.locator("#f_contract_title").fill(title);
        await expect(dialog.locator("#f_contract_lease_start")).toHaveValue(localIso(now));
        await expect(dialog.locator("#f_contract_lease_end")).toHaveValue(expectedLeaseEnd);
        await expect(
          dialog.locator("#contractLeaseDefaultHint"),
          "缺失「租期默认一年」提示",
        ).toHaveText("租期默认一年：起租日默认今天，到期日默认一年后前一天（可改）");
        await expect(
          dialog.locator('[data-key="lease_start"] [data-source-kind="default"]'),
          "缺失起租日「默认一年」徽标",
        ).toHaveText("默认一年");
        await expect(
          dialog.locator('[data-key="lease_end"] [data-source-kind="default"]'),
          "缺失到期日「默认一年」徽标",
        ).toHaveText("默认一年");
        await expect(
          dialog.locator("#contractDraftCompleteness"),
          "缺失草稿完整度说明",
        ).toHaveText("草稿完整度：必填 2/3 已填 · 3 项选填可后补");
        await expect(
          dialog.locator('[data-key="type"] [data-source-kind="optional"]'),
          "缺失合同类型「非必填 / 可后补」说明",
        ).toHaveText("非必填 / 可后补");
        await expect(
          dialog.locator('[data-key="signed_on"] [data-source-kind="optional"]'),
          "缺失签订日期「非必填 / 可后补」说明",
        ).toHaveText("非必填 / 可后补");
      });

      await test.step("点选乙方与资产：自动金额来源可见", async () => {
        await choosePartyB(dialog, party.name);
        await expect(
          dialog.locator("#contractDraftCompleteness"),
          "缺失草稿完整度说明",
        ).toHaveText("草稿完整度：必填 3/3 已填 · 3 项选填可后补");
        await chooseAsset(dialog, asset);
        await dialog.locator("#assetPickerDone").click();
        await expect(
          dialog.locator("#contractAmountSource"),
          "缺失「自动来源：…」金额来源说明",
        ).toHaveText(`自动来源：${sourceText}`);
        await expect(dialog.locator("#f_contract_amount")).toHaveValue("12000");
      });

      await test.step("保存后台账「自动」角标给出同源明细", async () => {
        await saveContract(dialog);
        const row = page.locator(`#contractTable tr[data-id]:has-text("${title}")`);
        await expect(row).toBeVisible();
        await expect(row).toContainText("¥12,000.00");
        const badge = row.locator(".badge.auto");
        await expect(badge, "缺失台账金额「自动」角标").toHaveText("自动");
        await expect(
          badge,
          "缺失台账「自动」角标来源明细",
        ).toHaveAttribute("title", sourceText);
      });

      expect(consoleErrors, `浏览器控制台出现错误：\n${consoleErrors.join("\n")}`).toEqual([]);
    } finally {
      await app.stop();
    }
  });
});
