// 已签订合同编辑弹窗锁定态（issue #191）：灰化只读视觉、零变更保存语义、
// 允许的状态前进、金额大写与资产小计残余观察。不依赖 demo 种子，自建全部数据。
import { expect, test, type Page } from "./support/app-fixture";
import { trackConsoleErrors } from "./support/ui";
import type { AppHandle } from "./support/app";

const API_HEADERS = { "X-Tengshou-App": "1" };
const STAMP = Date.now().toString(36);

interface CreatedContract {
  id: string;
  contract_no: string;
  title: string;
  status: string;
  updated_at: string;
}

interface ChangeEntry {
  action: string;
  changes: Array<{ field: string }>;
}

async function postApp<T>(page: Page, app: AppHandle, path: string, data: Record<string, unknown>): Promise<T> {
  const response = await page.request.post(`${app.baseURL}${path}`, {
    headers: API_HEADERS,
    data,
  });
  expect(response.ok(), `${path}: ${await response.text()}`).toBeTruthy();
  return (await response.json()) as T;
}

async function seedTenant(page: Page, app: AppHandle, name: string): Promise<string> {
  const payload = await postApp<{ item: { id: string } }>(page, app, "/app/api/v1/parties", {
    kind: "person", name, id_number: `LOCK-${STAMP}-${name}`,
  });
  return payload.item.id;
}

async function seedAsset(page: Page, app: AppHandle, name: string, monthlyRent: number): Promise<string> {
  const payload = await postApp<{ item: { id: string } }>(page, app, "/app/api/v1/assets", {
    asset_type: "house", name, rent_scheme: "natural_month", monthly_rent: monthlyRent,
  });
  return payload.item.id;
}

async function seedContract(
  page: Page,
  app: AppHandle,
  data: Record<string, unknown>,
): Promise<CreatedContract> {
  const payload = await postApp<{ item: CreatedContract }>(page, app, "/app/api/v1/contracts", {
    year: 2026,
    lease_start: "2026-01-01",
    lease_end: "2026-12-31",
    data: {},
    ...data,
  });
  return payload.item;
}

async function changelog(page: Page, app: AppHandle, id: string): Promise<ChangeEntry[]> {
  const response = await page.request.get(
    `${app.baseURL}/app/api/v1/changelog?entity=contract&entity_id=${id}`,
  );
  expect(response.ok()).toBeTruthy();
  const payload = (await response.json()) as { items: ChangeEntry[] };
  return payload.items;
}

function updateCount(items: ChangeEntry[]): number {
  for (const item of items) {
    if (item.action === "update") {
      expect(item.changes.length, "不应出现 changes=0 的幽灵审计").toBeGreaterThan(0);
    }
  }
  return items.filter((item) => item.action === "update").length;
}

async function showEdit(page: Page, app: AppHandle, contract: CreatedContract) {
  await page.goto(`${app.baseURL}/app/`, { waitUntil: "domcontentloaded" });
  await page.locator('#tabs button[data-tab="contracts"]').click();
  await expect(page.locator("#view-contracts")).toHaveClass(/active/);
  await page.locator("#contractTable").getByText(contract.contract_no).first().waitFor();
  await page.locator(`#contractTable tr:has-text("${contract.contract_no}")`).first().click();
  const dialog = page
    .getByRole("dialog")
    .filter({ has: page.getByRole("heading", { name: `编辑合同 · ${contract.contract_no}` }) });
  await expect(dialog).toBeVisible();
  return dialog;
}

async function openEdit(page: Page, app: AppHandle, contract: CreatedContract) {
  const dialog = await showEdit(page, app, contract);
  await expect(dialog).toHaveClass(/contract-locked/);
  return dialog;
}

function cssColor(value: string): string {
  return value.replace(/\s+/g, "").replace(/rgba?\(/, "rgb(");
}

test("锁定态灰化只读、零变更不发 PUT，合法状态前进与残余观察一致", async ({ app, page }) => {
  const consoleErrors = trackConsoleErrors(page);
  const tenantID = await seedTenant(page, app, `锁定态租户 ${STAMP}`);
  const assetManual = await seedAsset(page, app, `锁定手工房产 ${STAMP}`, 2000);
  const assetAuto = await seedAsset(page, app, `锁定自动房产 ${STAMP}`, 2500);

  // O-3：确认 seed 中存在 bool 字段，没有则经 fields 接口建立。
  const fieldsResponse = await page.request.get(`${app.baseURL}/app/api/v1/fields?entity=contract`);
  expect(fieldsResponse.ok()).toBeTruthy();
  const fieldsPayload = (await fieldsResponse.json()) as { items?: Array<{ key: string; type: string }> };
  const boolFields = (fieldsPayload.items ?? []).filter((item) => item.type === "bool");
  if (boolFields.length === 0) {
    await postApp(page, app, "/app/api/v1/fields", {
      entity: "contract", key: `bool_lock_${STAMP}`, label: "锁定布尔项", type: "bool",
    });
  }
  const boolSelector = boolFields.length > 0
    ? `#f_contract_${boolFields[0].key}`
    : `#f_contract_bool_lock_${STAMP}`;

  const manual = await seedContract(page, app, {
    title: `锁定手工合同 ${STAMP}`,
    status: "active",
    party_b_id: tenantID,
    assets: [{ asset_id: assetManual }],
    pricing_mode: "manual",
    amount: 1000,
    deposit: 0,
  });
  const auto = await seedContract(page, app, {
    title: `锁定自动合同 ${STAMP}`,
    status: "active",
    party_b_id: tenantID,
    assets: [{ asset_id: assetAuto }],
    pricing_mode: "assets",
  });
  const terminated = await seedContract(page, app, {
    title: `锁定已终止合同 ${STAMP}`,
    status: "active",
    party_b_id: tenantID,
    amount: 800,
  });
  const terminatedPut = await page.request.post(
    `${app.baseURL}/app/api/v1/contracts/${terminated.id}/terminate`,
    {
      headers: API_HEADERS,
      data: { terminated_on: "2026-06-01", reason: "提前退租", note: "" },
    },
  );
  expect(terminatedPut.ok(), await terminatedPut.text()).toBeTruthy();
  const archived = await seedContract(page, app, {
    title: `锁定归档合同 ${STAMP}`,
    status: "archived",
    party_b_id: tenantID,
    amount: 800,
  });
  const draft = await seedContract(page, app, {
    title: `可编辑草稿合同 ${STAMP}`,
    status: "draft",
    party_b_id: tenantID,
    amount: 900,
  });

  await test.step("只读视觉：锁定容器类、最终 computedStyle 与可编辑基线明显不同", async () => {
    const dialog = await openEdit(page, app, manual);
    await expect(dialog).toHaveClass(/contract-locked/);
    await expect(dialog.locator("#contractLockNotice")).toBeVisible();

    const lockedTitle = dialog.locator("#f_contract_title");
    const statusSelect = dialog.locator("#f_contract_status");
    await expect(lockedTitle).toBeDisabled();
    await expect(statusSelect).toBeEnabled();
    const lockedStyle = await lockedTitle.evaluate((el) => {
      const s = getComputedStyle(el);
      return { background: s.backgroundColor, border: s.borderTopColor, color: s.color, cursor: s.cursor, opacity: s.opacity };
    });
    expect(lockedStyle.cursor).toBe("not-allowed");
    expect(lockedStyle.opacity).toBe("1");

    await dialog.getByRole("button", { name: "取消" }).click();
    const draftDialog = await showEdit(page, app, draft);
    await expect(draftDialog).not.toHaveClass(/contract-locked/);
    const editableStyle = await draftDialog.locator("#f_contract_title").evaluate((el) => {
      const s = getComputedStyle(el);
      return { background: s.backgroundColor, border: s.borderTopColor, color: s.color };
    });
    expect(cssColor(lockedStyle.background)).not.toBe(cssColor(editableStyle.background));
    expect(cssColor(lockedStyle.border)).not.toBe(cssColor(editableStyle.border));
    expect(cssColor(lockedStyle.color)).not.toBe(cssColor(editableStyle.color));
    await draftDialog.getByRole("button", { name: "取消" }).click();
  });

  await test.step("无 dirty：保存按钮缺席、零 PUT、零幽灵审计、updated_at 不变", async () => {
    const dialog = await openEdit(page, app, manual);
    const puts: string[] = [];
    page.on("request", (req) => {
      if (req.method() === "PUT" && req.url().includes(`/app/api/v1/contracts/${manual.id}`)) {
        puts.push(req.url());
      }
    });
    await expect(dialog.getByRole("button", { name: "保存" })).toHaveCount(0);
    await expect(dialog.locator("#contractErrors")).toBeEmpty();
    await expect(dialog.getByRole("button", { name: "续签" })).toBeVisible();
    await expect(dialog.locator("#openTerminateContractBtn")).toBeVisible();
    await expect(dialog.getByRole("button", { name: "删除" })).toBeVisible();

    const beforeLogs = updateCount(await changelog(page, app, manual.id));
    await dialog.getByRole("button", { name: "取消" }).click();

    const after = await page.request.get(`${app.baseURL}/app/api/v1/contracts/${manual.id}`);
    const detail = (await after.json()) as { contract: CreatedContract };
    expect(detail.contract.updated_at).toBe(manual.updated_at);
    expect(updateCount(await changelog(page, app, manual.id))).toBe(beforeLogs);
    expect(puts).toEqual([]);
  });

  await test.step("合法生命周期 dirty：状态前进到归档后保存，仅记 status 审计", async () => {
    const dialog = await openEdit(page, app, manual);
    const statusOptions = await dialog.locator("#f_contract_status option")
      .evaluateAll((options) => options.map((o) => (o as HTMLOptionElement).value));
    expect(statusOptions).toEqual(["生效", "归档"]);
    await expect(dialog.getByRole("button", { name: "保存" })).toHaveCount(0);
    await dialog.locator("#f_contract_status").selectOption("归档");
    await page.evaluate(() => {
      const el = document.querySelector("#f_contract_status") as HTMLSelectElement;
      console.log("BROWSER status=", el.value, "selectedIndex=", el.selectedIndex,
        "options=", Array.from(el.options).map((o) => o.value));
    });
    {
      const info = await dialog.evaluate((el) => ({
        rootClass: el.className,
        status: (el.querySelector("#f_contract_status") as HTMLSelectElement | null)?.value,
        buttons: Array.from(el.querySelectorAll(".modal-foot button")).map((b) => b.textContent),
      }));
      }
    await expect(dialog.locator("#contractErrors")).toBeEmpty();
    await expect(dialog.getByRole("button", { name: "保存" })).toBeVisible();

    const beforeUpdateLogs = updateCount(await changelog(page, app, manual.id));
    await dialog.getByRole("button", { name: "保存" }).click();
    await expect(dialog).not.toBeVisible();

    const items = await changelog(page, app, manual.id);
    expect(updateCount(items)).toBe(beforeUpdateLogs + 1);
    const latest = items.find((item) => item.action === "update");
    expect(latest?.changes.map((c) => c.field)).toEqual(["status"]);
  });

  await test.step("金额大写禁用、下拉空项缺席与资产小计口径", async () => {
    const dialog = await openEdit(page, app, auto);
    const wordsButtons = dialog.locator(".money-words button.link");
    const buttonCount = await wordsButtons.count();
    expect(buttonCount).toBeGreaterThan(0);
    for (let i = 0; i < buttonCount; i++) {
      await expect(wordsButtons.nth(i)).toBeDisabled();
    }
    await expect(dialog.locator("#f_contract_status option[value='']")).toHaveCount(0);
    await expect(dialog.locator(`${boolSelector} option[value='']`)).toHaveCount(0);
    await expect(dialog.locator("#contractAssetSummary")).toBeVisible();
    await expect(dialog.locator("#contractAssetTotal")).toBeVisible();
    await expect(dialog.locator("#contractAssetTotal")).not.toHaveText("¥0.00");
    await dialog.getByRole("button", { name: "取消" }).click();

    const manualDialog = await openEdit(page, app, manual);
    await expect(manualDialog.locator(".asset-subtotal")).toHaveCount(0);
    await expect(manualDialog.locator(".money-words button.link").first()).toBeDisabled();
    await manualDialog.locator("#f_contract_amount").evaluate((el) => {
      const input = el as HTMLInputElement;
      input.value = "9999";
      input.dispatchEvent(new Event("input", { bubbles: true }));
    });
    await expect(manualDialog.getByRole("button", { name: "保存" })).toHaveCount(0);
    const directContent = await page.request.put(
      `${app.baseURL}/app/api/v1/contracts/${manual.id}`,
      {
        headers: API_HEADERS,
        data: {
          id: manual.id, year: 2026, title: "程序化内容改动", status: "archived",
          party_b_id: tenantID, amount: 9999,
          assets: [{ asset_id: assetManual }], pricing_mode: "manual",
        },
      },
    );
    expect(directContent.status()).toBe(409);
    expect(await directContent.text()).toContain("immutable_content");
    await manualDialog.getByRole("button", { name: "取消" }).click();
  });

  await test.step("非生效锁定态：无终止入口，状态选项正确，续签/取消/删除保留", async () => {
    for (const [contract, expectedOptions] of [
      [terminated, ["已终止", "归档"]],
      [archived, ["归档"]],
    ] as const) {
      const dialog = await openEdit(page, app, contract);
      await expect(dialog).toHaveClass(/contract-locked/);
      await expect(dialog.locator("#openTerminateContractBtn")).toHaveCount(0);
      await expect(dialog.getByRole("button", { name: "续签" })).toBeVisible();
      await expect(dialog.getByRole("button", { name: "取消" })).toBeVisible();
      await expect(dialog.getByRole("button", { name: "删除" })).toBeVisible();
      const options = await dialog.locator("#f_contract_status option")
        .evaluateAll((list) => list.map((o) => (o as HTMLOptionElement).value));
      expect(options).toEqual(expectedOptions);
      await expect(dialog.getByRole("button", { name: "保存" })).toHaveCount(0);
      await dialog.getByRole("button", { name: "取消" }).click();
    }
  });

  await test.step("终止入口与直调 PUT 改内容 409 immutable_content", async () => {
    const dialog = await openEdit(page, app, auto);
    await expect(dialog.locator("#openTerminateContractBtn")).toBeVisible();
    await dialog.locator("#openTerminateContractBtn").click();
    await expect(page.locator("#terminateContractDialog")).toBeVisible();
    await page.locator("#terminateContractDialog").getByRole("button", { name: "取消" }).click();

    const direct = await page.request.put(`${app.baseURL}/app/api/v1/contracts/${auto.id}`, {
      headers: API_HEADERS,
      data: {
        id: auto.id, year: 2026, title: "直改标题", status: "active",
        party_b_id: tenantID, lease_start: "2026-01-01", lease_end: "2026-12-31",
        assets: [{ asset_id: assetAuto }], pricing_mode: "assets",
      },
    });
    expect(direct.status()).toBe(409);
    expect(await direct.text()).toContain("immutable_content");
  });

  expect(consoleErrors).toEqual([]);
});

test("编辑弹窗头部当前状态徽标：首屏、同步与锁定态", async ({ app, page }) => {
  const consoleErrors = trackConsoleErrors(page);
  const suffix = `B${Date.now().toString(36)}`;
  const y = new Date().getFullYear();
  const lease = { year: y, lease_start: `${y}-01-01`, lease_end: `${y}-12-31` };
  const openEditAcrossYears = async (target: CreatedContract) => {
    await page.goto(`${app.baseURL}/app/`, { waitUntil: "domcontentloaded" });
    await page.locator('#tabs button[data-tab="contracts"]').click();
    await expect(page.locator("#view-contracts")).toHaveClass(/active/);
    await expect(page.locator("#yearSelect")).not.toHaveValue("");
    await page.locator("#yearSelect").selectOption("");
    // 必须等默认年度 reload(false) 切换为「全部年度」完成后再找行，否则旧年度表格会覆盖或点不到
    await expect(page.locator("#contractSummary")).toContainText("全部年度 · 共 ");
    const row = page.locator(`#contractTable tr[data-id="${target.id}"]`);
    await expect(row).toBeVisible();
    await row.click();
    const dialog = page
      .getByRole("dialog")
      .filter({ has: page.getByRole("heading", { name: `编辑合同 · ${target.contract_no}` }) });
    await expect(dialog).toBeVisible();
    return dialog;
  };

  const tenantID = await seedTenant(page, app, `徽标租户${suffix}`);
  const activeContract = await seedContract(page, app, {
    ...lease,
    title: `徽标生效合同${suffix}`,
    status: "active",
    party_b_id: tenantID,
    amount: 1000,
  });
  const draftContract = await seedContract(page, app, {
    ...lease,
    title: `徽标草稿合同${suffix}`,
    status: "draft",
    party_b_id: tenantID,
    amount: 900,
  });
  const archivedContract = await seedContract(page, app, {
    ...lease,
    title: `徽标归档合同${suffix}`,
    status: "archived",
    party_b_id: tenantID,
    amount: 800,
  });
  const terminatedBase = await seedContract(page, app, {
    ...lease,
    title: `徽标终止合同${suffix}`,
    status: "active",
    party_b_id: tenantID,
    amount: 850,
  });
  const terminatedRes = await page.request.post(
    `${app.baseURL}/app/api/v1/contracts/${terminatedBase.id}/terminate`,
    { headers: API_HEADERS, data: { terminated_on: `${y}-06-01`, reason: "提前退租", note: "" } },
  );
  expect(terminatedRes.ok(), await terminatedRes.text()).toBeTruthy();

  await test.step("生效锁定合同首屏：徽标与标题并列显示「生效」与 active 配色", async () => {
    const dialog = await openEditAcrossYears(activeContract);
    await expect(dialog).toHaveClass(/contract-locked/);
    await expect(dialog.locator("#contractLockNotice")).toBeVisible();
    const badge = dialog.locator("#contractCurrentStatusBadge");
    await expect(badge).toBeVisible();
    await expect(badge).toHaveText("生效");
    await expect(badge).toHaveAttribute("aria-label", "当前状态：生效");
    await expect(badge).toHaveClass(/\bactive\b/);
    await expect(
      dialog.getByRole("heading", { name: `编辑合同 · ${activeContract.contract_no}` }),
    ).toBeVisible();
    await dialog.getByRole("button", { name: "取消" }).click();
    await expect(dialog).toBeHidden();
  });

  await test.step("锁定态改状态徽标即时同步；取消关闭不保存，重开恢复已保存「生效」", async () => {
    const dialog = await openEditAcrossYears(activeContract);
    const badge = dialog.locator("#contractCurrentStatusBadge");
    await dialog.locator("#f_contract_status").selectOption("归档");
    await expect(badge).toHaveText("归档");
    await expect(badge).toHaveAttribute("aria-label", "当前状态：归档");
    await expect(badge).toHaveClass(/\barchived\b/);
    await expect(dialog.locator("#f_contract_status")).toHaveValue("归档");
    await dialog.getByRole("button", { name: "取消" }).click();
    await expect(dialog).toBeHidden();

    const reopened = await openEditAcrossYears(activeContract);
    const reopenedBadge = reopened.locator("#contractCurrentStatusBadge");
    await expect(reopenedBadge).toHaveText("生效");
    await expect(reopenedBadge).toHaveClass(/\bactive\b/);
    await expect(reopenedBadge).toHaveAttribute("aria-label", "当前状态：生效");
    await reopened.getByRole("button", { name: "取消" }).click();
    await expect(reopened).toBeHidden();
  });

  await test.step("四态文案与配色：已终止 / 归档 / 草稿（含非锁定态同步）", async () => {
    const terminatedDialog = await openEditAcrossYears(terminatedBase);
    await expect(terminatedDialog).toHaveClass(/contract-locked/);
    await expect(terminatedDialog.locator("#contractLockNotice")).toBeVisible();
    const terminatedBadge = terminatedDialog.locator("#contractCurrentStatusBadge");
    await expect(terminatedBadge).toHaveText("已终止");
    await expect(terminatedBadge).toHaveClass(/\bterminated\b/);
    await expect(terminatedBadge).toHaveAttribute("aria-label", "当前状态：已终止");
    await terminatedDialog.getByRole("button", { name: "取消" }).click();
    await expect(terminatedDialog).toBeHidden();

    const archivedDialog = await openEditAcrossYears(archivedContract);
    const archivedBadge = archivedDialog.locator("#contractCurrentStatusBadge");
    await expect(archivedBadge).toHaveText("归档");
    await expect(archivedBadge).toHaveClass(/\barchived\b/);
    await expect(archivedBadge).toHaveAttribute("aria-label", "当前状态：归档");
    await archivedDialog.getByRole("button", { name: "取消" }).click();
    await expect(archivedDialog).toBeHidden();

    const draftDialog = await openEditAcrossYears(draftContract);
    await expect(draftDialog).not.toHaveClass(/contract-locked/);
    const draftBadge = draftDialog.locator("#contractCurrentStatusBadge");
    await expect(draftBadge).toHaveText("草稿");
    await expect(draftBadge).toHaveClass(/\bdraft\b/);
    await expect(draftBadge).toHaveAttribute("aria-label", "当前状态：草稿");
    await draftDialog.locator("#f_contract_status").selectOption("生效");
    await expect(draftBadge).toHaveText("生效");
    await expect(draftBadge).toHaveClass(/\bactive\b/);
    await expect(draftBadge).toHaveAttribute("aria-label", "当前状态：生效");
    await draftDialog.getByRole("button", { name: "取消" }).click();
    await expect(draftDialog).toBeHidden();
  });

  await test.step("新建态不显示徽标且状态默认值仍为「草稿」", async () => {
    await page.locator("#newContractBtn").click();
    const createDialog = page.getByRole("dialog").filter({
      has: page.getByRole("heading", { name: "新建合同", exact: true }),
    });
    await expect(createDialog).toBeVisible();
    await expect(createDialog.locator("#contractCurrentStatusBadge")).toHaveCount(0);
    await expect(createDialog.locator("#f_contract_status")).toHaveValue("草稿");
    await createDialog.getByRole("button", { name: "取消" }).click();
    await expect(createDialog).toBeHidden();
  });

  expect(consoleErrors).toEqual([]);
});
