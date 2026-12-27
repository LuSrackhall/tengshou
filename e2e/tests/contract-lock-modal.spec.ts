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
