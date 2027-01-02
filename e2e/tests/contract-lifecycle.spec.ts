// 场景 G：合同生命周期（te-x54oj）。
//
// 覆盖终止 → 重新出租 → 续签三条业务路径，以及到期提醒徽标：
//   - 生效合同在台账行内「终止」：终止日期 + 原因必填，终止后保留台账、
//     房产恢复空置；
//   - 终止后同一房产重新出租（新建生效合同不再被占用硬拦）；
//   - 续签合同生效时旧合同自动终止（原因=续签，终止日期=新起租日前一天；
//     起租日早于原到期日需要确认）；
//   - 生效合同租期 30 天内到期时台账标记「即将到期」，只提醒不改状态。
// 数据经页面接口准备，关键路径走界面，状态断言同时核对接口。
import { expect, test } from "./support/app-fixture";
import { shot, trackConsoleErrors } from "./support/ui";
import { expectReadonlyAutoAmount, dispatchWordsActionGuard, expectNoWordsOverride } from "./support/money-words-readonly";
import type { Locator, Page } from "@playwright/test";
import { startApp, type AppHandle } from "./support/app";

function apiHeaders(): Record<string, string> {
  return { "X-Tengshou-App": "1" };
}

/** 本地日期 +offset 天；与后端日期口径一致。 */
function localDay(offset: number): string {
  const date = new Date();
  date.setDate(date.getDate() + offset);
  const month = String(date.getMonth() + 1).padStart(2, "0");
  const day = String(date.getDate()).padStart(2, "0");
  return `${date.getFullYear()}-${month}-${day}`;
}

interface SeededContract {
  id: string;
  contract_no: string;
}

async function seedParty(page: Page, app: AppHandle, name: string, idNumber: string): Promise<{ id: string; name: string }> {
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
  monthlyRent = 1500,
): Promise<{ id: string; name: string }> {
  const response = await page.request.post(`${app.baseURL}/app/api/v1/assets`, {
    headers: apiHeaders(),
    data: {
      name,
      address: "E2E 生命周期路 7 号",
      room_no: "701",
      // 界面新建合同按资产自动计价（S2）：配月租才能保存。
      rent_scheme: "natural_month",
      monthly_rent: monthlyRent,
    },
  });
  expect(response.ok()).toBeTruthy();
  const payload = (await response.json()) as { item: { id: string; name: string } };
  return payload.item;
}

interface ContractRecord {
  id: string;
  contract_no: string;
  title: string;
  amount: number;
  year: number;
  pricing_mode?: string;
  lease_start: string;
  lease_end: string;
  status: string;
  source_contract_id?: string;
}

async function listContracts(page: Page, app: AppHandle): Promise<ContractRecord[]> {
  const response = await page.request.get(`${app.baseURL}/app/api/v1/contracts?limit=500`);
  expect(response.ok()).toBeTruthy();
  const payload = (await response.json()) as { items: ContractRecord[] };
  return payload.items;
}

async function seedContract(
  page: Page,
  app: AppHandle,
  tenantID: string,
  assetID: string,
  data: Record<string, unknown>,
): Promise<SeededContract> {
  const response = await page.request.post(`${app.baseURL}/app/api/v1/contracts`, {
    headers: apiHeaders(),
    data: { party_b_id: tenantID, asset_id: assetID, data: {}, ...data },
  });
  expect(response.ok()).toBeTruthy();
  const payload = (await response.json()) as { item: SeededContract };
  return payload.item;
}

async function assetLeaseStatus(page: Page, app: AppHandle, assetID: string): Promise<string> {
  const response = await page.request.get(`${app.baseURL}/app/api/v1/assets/${assetID}`);
  expect(response.ok()).toBeTruthy();
  const payload = (await response.json()) as { lease_status: string };
  return payload.lease_status;
}

async function contractStatus(page: Page, app: AppHandle, contractID: string): Promise<Record<string, unknown>> {
  const response = await page.request.get(`${app.baseURL}/app/api/v1/contracts/${contractID}`);
  expect(response.ok()).toBeTruthy();
  const payload = (await response.json()) as { contract: Record<string, unknown> };
  return payload.contract;
}

async function openLedger(page: Page, app: AppHandle): Promise<void> {
  await page.goto(`${app.baseURL}/app/`, { waitUntil: "domcontentloaded" });
  await page.locator('#tabs button[data-tab="contracts"]').click();
  await expect(page.locator("#view-contracts")).toHaveClass(/active/);
  await expect(page.locator("#contractTable tr[data-id]").first()).toBeVisible();
}

async function openNewContract(page: Page): Promise<Locator> {
  await page.locator("#newContractBtn").click();
  const dialog = page
    .getByRole("dialog")
    .filter({ has: page.getByRole("heading", { name: "新建合同" }) })
    .last();
  await expect(dialog).toBeVisible();
  return dialog;
}

async function choosePartyB(dialog: Locator, name: string): Promise<void> {
  const field = dialog.locator('.picker-field[data-key="party_b"]');
  await field.locator("#f_contract_party_b").fill(name);
  await field.locator(`#partyBPickerList button[data-party-id]:has-text("${name}")`).click();
  await expect(field.locator(".picker-selected")).toContainText(name);
}

async function chooseAsset(dialog: Locator, name: string): Promise<void> {
  const field = dialog.locator('.picker-field[data-key="asset"]');
  await field.locator("#f_contract_asset").fill(name);
  await field.locator(`#assetPickerList button[data-asset-id]:has-text("${name}")`).click();
  await expect(field.locator(".picker-selected")).toContainText(name);
}

test.describe("场景 G：终止 → 重新出租 → 续签", { tag: "@smoke" }, () => {
  test("行内终止释放房产，重新出租后按新起租日前一天联动终止", async ({
    app,
    page,
  }, testInfo) => {
    const consoleErrors = trackConsoleErrors(page);
    const stamp = Date.now().toString(36);
    const tenantName = `E2E 生命周期租户 ${stamp}`;
    const assetName = `E2E 生命周期房产 ${stamp}`;
    const tenant = await seedParty(page, app, tenantName, `LC${stamp}`);
    const asset = await seedAsset(page, app, assetName);
    const year = new Date().getFullYear();
    const first = await seedContract(page, app, tenant.id, asset.id, {
      year,
      title: `E2E 生命周期首合同 ${stamp}`,
      lease_start: `${year}-01-01`,
      lease_end: `${year}-12-31`,
      status: "active",
    });
    expect(await assetLeaseStatus(page, app, asset.id)).toBe("rented");

    await openLedger(page, app);
    const firstRow = page.locator(`#contractTable tr[data-id="${first.id}"]`);
    await expect(firstRow).toContainText(first.contract_no);

    await test.step("行内终止：日期与原因必填，终止后房产空置", async () => {
      await firstRow.locator('button[data-action="terminate"]').click();
      const dialog = page.locator("#terminateContractDialog");
      await expect(dialog).toBeVisible();
      await dialog.locator("#terminateContractDate").fill(`${year}-06-30`);
      await dialog.locator("#terminateContractReason").selectOption("early");
      await dialog.locator("#terminateContractNote").fill("E2E 提前退租");
      await dialog.getByRole("button", { name: "确认终止" }).click();
      await expect(dialog).toBeHidden();
      await expect(firstRow).toContainText("已终止");
      await expect
        .poll(() => assetLeaseStatus(page, app, asset.id))
        .toBe("vacant");
      await shot(page, testInfo, "01-首合同已终止");
    });

    await test.step("重新出租：重叠原租期的新生效合同可保存", async () => {
      const dialog = await openNewContract(page);
      const createBadge = dialog.locator("#contractCurrentStatusBadge");
      await expect(createBadge).toHaveCount(0);
      await dialog.locator("#f_contract_title").fill(`E2E 重新出租合同 ${stamp}`);
      await choosePartyB(dialog, tenantName);
      await chooseAsset(dialog, assetName);
      await dialog.locator("#f_contract_lease_start").fill(`${year}-07-01`);
      await dialog.locator("#f_contract_lease_end").fill(`${year + 1}-06-30`);
      await dialog.locator("#f_contract_status").selectOption("生效");
      await dialog.getByRole("button", { name: "保存", exact: true }).click();
      await expect(dialog).toBeHidden();
      await expect.poll(() => assetLeaseStatus(page, app, asset.id)).toBe("rented");
      await shot(page, testInfo, "02-重新出租成功");
    });

    // 找到重新出租的合同行（标题含标记）。
    const secondRow = page.locator(`#contractTable tr[data-id]`, {
      hasText: `E2E 重新出租合同 ${stamp}`,
    });
    await expect(secondRow).toBeVisible();
    const secondID = (await secondRow.getAttribute("data-id")) ?? "";
    expect(secondID).not.toBe("");

    await test.step("续签：起租早于原到期日需确认，确认后按新起租日前一天终止", async () => {
      await secondRow.click();
      const editDialog = page
        .getByRole("dialog")
        .filter({ has: page.getByRole("heading", { name: /编辑合同/ }) });
      await expect(editDialog).toBeVisible();
      const badge = editDialog.locator("#contractCurrentStatusBadge");
      await expect(editDialog).toHaveClass(/contract-locked/);
      await expect(badge).toBeVisible();
      await expect(badge).toHaveText("生效");
      await expect(badge).toHaveClass(/\bactive\b/);
      await expect(badge).toHaveAttribute("aria-label", "当前状态：生效");
      await editDialog.locator("#f_contract_status").selectOption("归档");
      await expect(badge).toHaveText("归档");
      await expect(badge).toHaveClass(/\barchived\b/);
      await expect(badge).toHaveAttribute("aria-label", "当前状态：归档");
      await editDialog.locator("#f_contract_status").selectOption("生效");
      await expect(badge).toHaveText("生效");
      await editDialog.getByRole("button", { name: "续签" }).click();

      const renewalDialog = page
        .getByRole("dialog")
        .filter({ has: page.getByRole("heading", { name: /续签自/ }) });
      await expect(renewalDialog).toBeVisible();
      await expect(renewalDialog.locator("#contractCurrentStatusBadge")).toHaveCount(0);
      await renewalDialog.locator("#f_contract_title").fill(`E2E 续签合同 ${stamp}`);
      await renewalDialog.locator("#f_contract_lease_start").fill(`${year + 1}-01-01`);
      await renewalDialog.locator("#f_contract_lease_end").fill(`${year + 1}-12-31`);
      await renewalDialog.locator("#f_contract_status").selectOption("生效");
      // assets 来源续签维持自动计价：金额只读，由预览按新租期回填
      // （月租 1500 × 12 个整月 = 18000）。
      await expect(renewalDialog.locator("#f_contract_amount")).toBeDisabled();
      await expect(renewalDialog.locator("#f_contract_amount")).toHaveValue("18000");
      await expectReadonlyAutoAmount(renewalDialog, "人民币壹万捌仟元整");
      await dispatchWordsActionGuard(renewalDialog.locator('[data-key="amount"]'));

      const confirmText: string[] = [];
      page.on("dialog", (dialog) => {
        confirmText.push(dialog.message());
        void dialog.accept();
      });
      await renewalDialog.getByRole("button", { name: "保存", exact: true }).click();
      await expect(renewalDialog).toBeHidden();
      await expect.poll(() => confirmText.length).toBe(2);
      const sourceNo = String((await contractStatus(page, app, secondID)).contract_no);
      expect(confirmText[0]).toContain(sourceNo);
      expect(confirmText[0]).toContain("合同名称/年度");
      expect(confirmText[1]).toContain(`${year}-12-31`);

      // 原合同按确认结果自动终止；新合同生效并占用房产。
      await expect
        .poll(async () => (await contractStatus(page, app, secondID)).status)
        .toBe("terminated");
      const closed = await contractStatus(page, app, secondID);
      expect(closed.termination_reason).toBe("renewal");
      expect(closed.terminated_on).toBe(`${year}-12-31`);
      await expect
        .poll(async () => (await contractStatus(page, app, first.id)).status)
        .toBe("terminated");
      const findRenewed = async () =>
        (await listContracts(page, app)).find((item) => item.source_contract_id === secondID);
      await expect.poll(async () => (await findRenewed()) !== undefined).toBe(true);
      const renewedID = (await findRenewed())?.id ?? "";
      expect(renewedID).not.toBe("");
      const renewed = await contractStatus(page, app, renewedID);
      expect(renewed.pricing_mode).toBe("assets");
      expect(Number(renewed.amount)).toBe(18_000);
      expectNoWordsOverride(renewed);
      await shot(page, testInfo, "03-续签联动终止原合同");
    });

    expect(
      consoleErrors,
      `浏览器控制台出现错误：\n${consoleErrors.join("\n")}`,
    ).toEqual([]);
  });


  test("租期 30 天内到期的生效合同在台账标记「即将到期」，不改状态", async ({
    page,
  }, testInfo) => {
    const consoleErrors = trackConsoleErrors(page);
    // worker 级夹具的数据目录会被同一 worker 的其他 spec 文件复用，精确计数
    // （即将到期 1 份）必须在独占临时数据目录的服务上断言。
    const app = await startApp();
    try {
      const stamp = Date.now().toString(36);
      const tenant = await seedParty(page, app, `E2E 到期租户 ${stamp}`, `EX${stamp}`);
      const asset = await seedAsset(page, app, `E2E 到期房产 ${stamp}`);
      const end = localDay(10);
      const contract = await seedContract(page, app, tenant.id, asset.id, {
        year: new Date().getFullYear(),
        title: `E2E 即将到期合同 ${stamp}`,
        lease_start: localDay(0),
        lease_end: end,
        status: "active",
      });

      await openLedger(page, app);
      const row = page.locator(`#contractTable tr[data-id="${contract.id}"]`);
      await expect(row).toContainText("即将到期");
      await expect(page.locator("#contractSummary")).toContainText("即将到期 1 份");
      // 顶栏计数同样来自 bootstrap 的 stats（REQ-002）。
      await expect(page.locator("#meta")).toContainText("即将到期 1 份");
      // 提醒不改状态。
      expect((await contractStatus(page, app, contract.id)).status).toBe("active");
      await shot(page, testInfo, "04-到期提醒徽标");

      // 控制台断言放在停服之前：停服会让页面 SSE 连接断开并记一条资源错误。
      expect(
        consoleErrors,
        `浏览器控制台出现错误：\n${consoleErrors.join("\n")}`,
      ).toEqual([]);
    } finally {
      await app.stop();
    }
  });
});

test.describe("续签默认值：手工金额单资产合同保持金额、口径与年度名称一致", { tag: "@smoke" }, () => {
  test("续签默认值：手工金额单资产合同保持金额、口径与年度名称一致", async ({
    app,
    page,
  }, testInfo) => {
    const consoleErrors = trackConsoleErrors(page);
    const stamp = Date.now().toString(36);
    const year = new Date().getFullYear();
    const prevYear = year - 1;
    const tenant = await seedParty(page, app, `E2E 续签默认值租户 ${stamp}`, `RD${stamp}`);
    const asset = await seedAsset(page, app, `E2E 续签默认值房产 ${stamp}`, 1000);
    // 手工金额单资产合同（asset_id 单值新建 → manual），口径对齐 DEMO-2025-001。
    const source = await seedContract(page, app, tenant.id, asset.id, {
      year: prevYear,
      title: `E2E 续签默认值 ${stamp}（${prevYear} 年）`,
      amount: 1000,
      lease_start: `${prevYear}-01-10`,
      lease_end: `${prevYear}-12-31`,
      status: "active",
    });

    let pricePreviewRequests = 0;
    page.on("request", (request) => {
      if (
        request.method() === "POST" &&
        request.url().includes("/contracts/price-preview")
      ) {
        pricePreviewRequests += 1;
      }
    });

    await openLedger(page, app);
    // 台账默认按当前年度过滤；先切到上一年度定位源合同（worker 数据目录跨用例复用）。
    await page.locator("#yearSelect").selectOption(String(prevYear));
    const sourceRow = page.locator(`#contractTable tr[data-id="${source.id}"]`);
    await expect(sourceRow).toBeVisible();
    await sourceRow.click();

    const editDialog = page
      .getByRole("dialog")
      .filter({ has: page.getByRole("heading", { name: /编辑合同/ }) });
    await expect(editDialog).toBeVisible();
    await editDialog.getByRole("button", { name: "续签", exact: true }).click();

    const renewalDialog = page
      .getByRole("dialog")
      .filter({ has: page.getByRole("heading", { name: /续签自/ }) });
    await expect(renewalDialog).toBeVisible();

    await test.step("手工来源：金额可编辑带出 1000 且不被预览覆盖", async () => {
      const amountField = renewalDialog.locator("#f_contract_amount");
      await expect(amountField).toBeEditable();
      await expect(amountField).toHaveValue("1000");
      // 超过 200ms 防抖仍保持 1000：没有被 price-preview 回填覆盖。
      await page.waitForTimeout(300);
      await expect(amountField).toHaveValue("1000");
    });

    await test.step("草稿默认值：标题年度、年度与租期顺延一致", async () => {
      await expect(renewalDialog.locator("#f_contract_title")).toHaveValue(
        `E2E 续签默认值 ${stamp}（${year} 年）`,
      );
      await expect(renewalDialog.locator("#f_contract_year")).toHaveValue(String(year));
      await expect(renewalDialog.locator("#f_contract_lease_start")).toHaveValue(
        `${year}-01-10`,
      );
      await expect(renewalDialog.locator("#f_contract_lease_end")).toHaveValue(
        `${year}-12-31`,
      );
    });

    await test.step("不改字段保存：生成 manual/1000 草稿并切回当前年度核对台账金额", async () => {
      await renewalDialog.getByRole("button", { name: "保存", exact: true }).click();
      // 续签保存后前端 onCreated 直接打开新合同「编辑合同」弹窗，先关闭它回到台账。
      const createdDialog = page
        .getByRole("dialog")
        .filter({ has: page.getByRole("heading", { name: /编辑合同/ }) });
      await expect(createdDialog).toBeVisible();
      await createdDialog.getByRole("button", { name: "取消", exact: true }).click();
      await expect(createdDialog).toBeHidden();

      await expect
        .poll(async () => {
          const items = await listContracts(page, app);
          return items.some((item) => item.source_contract_id === source.id);
        })
        .toBe(true);
      const renewed = (await listContracts(page, app)).find(
        (item) => item.source_contract_id === source.id,
      );
      if (!renewed) {
        throw new Error("未找到续签生成的合同");
      }
      expect(renewed.pricing_mode).toBe("manual");
      expect(renewed.amount).toBe(1000);
      expect(renewed.year).toBe(year);
      expect(renewed.title).toContain(`（${year} 年）`);
      expect(renewed.lease_start).toBe(`${year}-01-10`);
      expect(renewed.lease_end).toBe(`${year}-12-31`);
      expect(renewed.status).toBe("draft");

      await page.locator("#yearSelect").selectOption(String(year));
      const renewedRow = page.locator(`#contractTable tr[data-id="${renewed.id}"]`);
      await expect(renewedRow).toBeVisible();
      await expect(renewedRow).toContainText("1,000.00");
      await expect(renewedRow).not.toContainText("11,709.68");

      // 重新打开编辑合同，把金额改成 2000：仍为 manual，不被资产快照重算覆盖。
      await renewedRow.click();
      const reopenedDialog = page
        .getByRole("dialog")
        .filter({ has: page.getByRole("heading", { name: /编辑合同/ }) });
      await expect(reopenedDialog).toBeVisible();
      await reopenedDialog.locator("#f_contract_amount").fill("2000");
      await reopenedDialog.getByRole("button", { name: "保存", exact: true }).click();
      await expect(reopenedDialog).toBeHidden();

      await expect
        .poll(async () => (await contractStatus(page, app, renewed.id)).amount)
        .toBe(2000);
      const edited = await contractStatus(page, app, renewed.id);
      expect(edited.pricing_mode).toBe("manual");
      expect(edited.amount).toBe(2000);
      await shot(page, testInfo, "05-手工续签保留金额与口径");
    });

    expect(pricePreviewRequests, "手工续签全程不应请求 price-preview").toBe(0);
    expect(
      consoleErrors,
      `浏览器控制台出现错误：\n${consoleErrors.join("\n")}`,
    ).toEqual([]);
  });
});

test.describe("续签差异确认", () => {
  test("续签差异确认：摘要与提交一致、取消不保存、取消后重试成功、无差异不弹", async ({
    app,
    page,
  }) => {
    const stamp = Date.now().toString(36);
    const tenantName = `E2E 差异租户 ${stamp}`;
    const assetName = `E2E 差异房产 ${stamp}`;
    const year = new Date().getFullYear();
    const prevYear = year - 1;
    const tenant = await seedParty(page, app, tenantName, `DF${stamp}`);
    const asset = await seedAsset(page, app, assetName, 1000);
    const source = await seedContract(page, app, tenant.id, asset.id, {
      year: prevYear,
      title: `E2E 差异来源 ${stamp}（${prevYear} 年）`,
      amount: 1000,
      deposit: 500,
      lease_start: `${prevYear}-01-10`,
      lease_end: `${prevYear}-12-31`,
      status: "active",
    });

    await openLedger(page, app);
    await page.locator("#yearSelect").selectOption(String(prevYear));
    const sourceRow = page.locator(`#contractTable tr[data-id="${source.id}"]`);
    await expect(sourceRow).toBeVisible();
    await sourceRow.click();
    const editDialog = page
      .getByRole("dialog")
      .filter({ has: page.getByRole("heading", { name: /编辑合同/ }) });
    await expect(editDialog).toBeVisible();
    await editDialog.getByRole("button", { name: "续签", exact: true }).click();
    const renewalDialog = page
      .getByRole("dialog")
      .filter({ has: page.getByRole("heading", { name: /续签自/ }) });
    await expect(renewalDialog).toBeVisible();

    // 固有平移不算差异，直接保存不弹 confirm。
    const dialogs: string[] = [];
    page.on("dialog", (dialog) => {
      dialogs.push(dialog.message());
      void dialog.dismiss();
    });
    await renewalDialog.getByRole("button", { name: "保存", exact: true }).click();
    await expect(renewalDialog).toBeHidden();
    expect(dialogs).toEqual([]);
    await expect
      .poll(async () => (await listContracts(page, app)).some(
        (item) => item.source_contract_id === source.id,
      ))
      .toBe(true);

    // 第二份来源：打开续签后修改金额与标题，验证差异确认与取消语义。
    const source2 = await seedContract(page, app, tenant.id, asset.id, {
      year: prevYear,
      title: `E2E 差异来源二 ${stamp}（${prevYear} 年）`,
      amount: 1000,
      deposit: 500,
      lease_start: `${prevYear}-01-10`,
      lease_end: `${prevYear}-12-31`,
    });
    await page.reload({ waitUntil: "domcontentloaded" });
    await page.locator('#tabs button[data-tab="contracts"]').click();
    await page.locator("#yearSelect").selectOption(String(prevYear));
    const source2Row = page.locator(`#contractTable tr[data-id="${source2.id}"]`);
    await expect(source2Row).toBeVisible();
    await source2Row.click();
    const editDialog2 = page
      .getByRole("dialog")
      .filter({ has: page.getByRole("heading", { name: /编辑合同/ }) });
    await expect(editDialog2).toBeVisible();
    await editDialog2.getByRole("button", { name: "续签", exact: true }).click();
    const renewalDialog2 = page
      .getByRole("dialog")
      .filter({ has: page.getByRole("heading", { name: /续签自/ }) });
    await expect(renewalDialog2).toBeVisible();
    const banner = renewalDialog2.locator('[data-renewal-banner="draft"]');
    await expect(banner).toContainText("原合同 ¥1000.00 → 新合同 ¥1000.00");
    await expect(renewalDialog2.locator("#contractAmountHint")).toContainText(
      "来源合同金额 ¥1000.00",
    );

    await renewalDialog2.locator("#f_contract_amount").fill("2000");
    await renewalDialog2.locator("#f_contract_title").fill(`E2E 差异新合同 ${stamp}`);
    await expect(banner).toContainText("合同金额 ¥1000.00 → ¥2000.00");

    let posts = 0;
    let lastBody: Record<string, unknown> = {};
    page.on("request", (request) => {
      if (request.method() === "POST" && request.url().includes("/app/api/v1/contracts")) {
        posts += 1;
        lastBody = request.postDataJSON() as Record<string, unknown>;
      }
    });

    dialogs.length = 0;
    await renewalDialog2.getByRole("button", { name: "保存", exact: true }).click();
    await expect.poll(() => dialogs.length).toBe(1);
    expect(dialogs[0]).toContain(source2.contract_no);
    expect(dialogs[0]).toContain("合同金额：¥1000.00 → ¥2000.00");
    expect(dialogs[0]).toContain("合同名称/年度");
    expect(posts).toBe(0);
    await expect(renewalDialog2).toBeVisible();
    await expect(renewalDialog2.locator("#f_contract_amount")).toHaveValue("2000");

    // 第二次保存仍弹确认并成功创建，摘要 after 值 == POST 请求体。
    page.removeAllListeners("dialog");
    page.on("dialog", (dialog) => {
      dialogs.push(dialog.message());
      void dialog.accept();
    });
    await renewalDialog2.getByRole("button", { name: "保存", exact: true }).click();
    await expect(renewalDialog2).toBeHidden();
    expect(dialogs.length).toBe(2);
    expect(posts).toBe(1);
    expect(lastBody.amount).toBe(2000);
    expect(lastBody.title).toBe(`E2E 差异新合同 ${stamp}`);
    expect(lastBody.source_contract_id).toBe(source2.id);
  });
});
