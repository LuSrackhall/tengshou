// 合同台账列设置（te-iuns4）：12 个租赁动态字段在台账里默认不建列，只显示
// 关键列（合同编号/年度/合同名称/合同类型/相对方/金额/签订日期/租赁起租日/
// 租赁到期日/剩余天数/状态），1440 宽屏无横向溢出；「列设置」勾选动态列即时出现、
// 刷新后保持；「恢复默认」清掉本机偏好后动态列消失。未勾选的字段仍在合同
// 编辑表单中（模板与「导出台账」同理由服务端字段定义驱动，导出全部字段）。
// 只驱动发布形态 tengshou-cli serve；数据经页面接口准备，断言走界面。
import type { Locator, Page } from "@playwright/test";
import { readFileSync } from "node:fs";
import { expect, test } from "./support/app-fixture";
import type { AppHandle } from "./support/app";
import { shot, trackConsoleErrors } from "./support/ui";
import { matchesListGet } from "./support/pagination-seed";
import {
  assertActionButtonsVisible,
  assertGearInsideThead,
  cleanupSeededEntities,
  resetViewportAndScroll,
} from "./support/contract-action-layout";

const API_HEADERS = { "X-Tengshou-App": "1" };
const STORAGE_KEY = "tengshou.contractLedgerColumns";

/** 本地日期 +offset 天；与后端日期口径一致。 */
function localDay(offset: number): string {
  const date = new Date();
  date.setDate(date.getDate() + offset);
  const month = String(date.getMonth() + 1).padStart(2, "0");
  const day = String(date.getDate()).padStart(2, "0");
  return `${date.getFullYear()}-${month}-${day}`;
}

// 与合同表单分组用例一致的 12 个租赁业务字段：默认都不进台账列。
const RENTAL_FIELDS: Array<{ key: string; label: string }> = [
  { key: "rent_free_days", label: "免租期（天）" },
  { key: "renewal_mode", label: "续租方式" },
  { key: "early_exit_terms", label: "提前退租条款" },
  { key: "monthly_rent", label: "月租金（元）" },
  { key: "deposit_amount", label: "押金金额（元）" },
  { key: "rent_pay_mode", label: "租金支付方式" },
  { key: "property_fee_owner", label: "物业费承担方" },
  { key: "penalty_rate", label: "违约金比例" },
  { key: "utility_settlement", label: "水电费结算方式" },
  { key: "house_area", label: "房屋面积" },
  { key: "house_floor", label: "所在楼层" },
  { key: "inventory_note", label: "物品清单备注" },
];

// 默认关键列（与台账列设置的默认勾选一致）。
const KEY_COLUMNS: Array<{ key: string; label: string }> = [
  { key: "contract_no", label: "合同编号" },
  { key: "year", label: "年度" },
  { key: "title", label: "合同名称" },
  { key: "type", label: "合同类型" },
  { key: "party_b", label: "相对方" },
  { key: "amount", label: "金额（元）" },
  { key: "signed_on", label: "签订日期" },
  { key: "lease_start", label: "租赁起租日" },
  { key: "lease_end", label: "租赁到期日" },
  { key: "days_remaining", label: "剩余天数" },
  { key: "status", label: "状态" },
];

/** 同一 worker 的合同表单分组用例使用同一组字段键（共享服务与数据目录）。 */
async function existingFieldKeys(page: Page, app: AppHandle): Promise<Set<string>> {
  const response = await page.request.get(
    `${app.baseURL}/app/api/v1/fields?entity=contract&archived=1`,
    { headers: API_HEADERS },
  );
  expect(response.ok(), "读取合同字段列表失败").toBeTruthy();
  const payload = (await response.json()) as { items?: Array<{ key: string }> };
  return new Set((payload.items ?? []).map((field) => field.key));
}

async function seedField(
  page: Page,
  app: AppHandle,
  field: { key: string; label: string },
  existing: Set<string>,
): Promise<void> {
  if (existing.has(field.key)) {
    // 字段已存在（另一用例先建过）时直接复用，避免重复建字段 409 让套件
    // 结果依赖用例调度顺序；本用例只依赖这些字段存在且默认不进台账列。
    return;
  }
  const response = await page.request.post(`${app.baseURL}/app/api/v1/fields`, {
    headers: API_HEADERS,
    data: { entity: "contract", type: "text", key: field.key, label: field.label },
  });
  expect(response.ok(), `新建字段 ${field.label} 失败`).toBeTruthy();
  existing.add(field.key);
}

async function seedParty(
  page: Page,
  app: AppHandle,
  name: string,
  idNumber?: string,
): Promise<{ id: string; name: string }> {
  const response = await page.request.post(`${app.baseURL}/app/api/v1/parties`, {
    headers: API_HEADERS,
    data: { kind: "person", name, id_number: idNumber ?? `LC${name}` },
  });
  expect(response.ok(), `新建相对方 ${name} 失败`).toBeTruthy();
  const payload = (await response.json()) as { item: { id: string; name: string } };
  return payload.item;
}

async function seedContract(
  page: Page,
  app: AppHandle,
  data: Record<string, unknown>,
): Promise<{ id: string }> {
  const response = await page.request.post(`${app.baseURL}/app/api/v1/contracts`, {
    headers: API_HEADERS,
    data,
  });
  expect(response.ok(), "新建合同失败").toBeTruthy();
  const payload = (await response.json()) as { item: { id: string } };
  return payload.item;
}

function header(page: Page, label: string): Locator {
  return page.getByRole("columnheader", { name: label, exact: true });
}

async function openLedger(page: Page, app: AppHandle): Promise<void> {
  await page.goto(`${app.baseURL}/app/`, { waitUntil: "domcontentloaded" });
  await page.locator('#tabs button[data-tab="contracts"]').click();
  await expect(page.locator("#view-contracts")).toHaveClass(/active/);
  await expect(page.locator("#contractTable tr[data-id]").first()).toBeVisible();
}

async function openColumnSettings(page: Page): Promise<Locator> {
  await page.locator("#contractTable thead #ledgerColumnsBtn").click();
  const dialog = page
    .getByRole("dialog")
    .filter({ has: page.getByRole("heading", { name: "台账列设置" }) });
  await expect(dialog).toBeVisible();
  // issue #164：弹窗说明必须点明「导出台账」导出全部字段，不能只说「不影响」。
  const hint = dialog.locator("#ledgerColumnsHint");
  await expect(hint).toContainText("仅影响台账页面显示");
  await expect(hint).toContainText("导出台账");
  await expect(hint).toContainText("导出全部字段");
  return dialog;
}

async function tableOverflow(page: Page): Promise<number> {
  return await page
    .locator("#view-contracts .table-wrap")
    .evaluate((element) => element.scrollWidth - element.clientWidth);
}

test.describe("合同台账列设置", () => {
  test("默认关键列无横向溢出，勾选动态列持久化，恢复默认后隐藏", async ({
    app,
    page,
  }, testInfo) => {
    const consoleErrors = trackConsoleErrors(page);
    const stamp = Date.now().toString(36);
    const existingFields = await existingFieldKeys(page, app);
    for (const field of RENTAL_FIELDS) {
      await seedField(page, app, field, existingFields);
    }
    const tenantName = `E2E 列设置租户 ${stamp}`;
    const tenant = await seedParty(page, app, tenantName);
    const year = new Date().getFullYear();
    const createdContracts: string[] = [];
    const createdPartyIds: string[] = [];
    const cleanupErrors: string[] = [];
    try {
      const contract = await seedContract(page, app, {
        party_b_id: tenant.id,
        year,
        title: `E2E 列设置合同 ${stamp}`,
        status: "active",
        signed_on: `${year}-01-05`,
        lease_start: `${year}-02-01`,
        lease_end: `${year + 1}-01-31`,
        amount: 4200,
        data: { type: "租赁", monthly_rent: "3500", house_area: "89.5" },
      });
      createdContracts.push(contract.id);
      // 30 天内到期的合同：状态列带「即将到期」徽标，默认布局仍不能横向溢出。
      // 守护（issue #277）：expiring 租期必须同为相对今天的日期（禁止写死固定月日），起租日恒早于到期日。
      const specSource = readFileSync(testInfo.file, "utf8");
      expect(specSource, "expiring 夹具租期必须使用相对今天的日期，禁止写死固定月日").toMatch(
        /const expiring = await seedContract\(page, app, \{(?:(?!\}\);)[\s\S])*?lease_start: localDay\(-30\),\s*lease_end: localDay\(10\),/,
      );
      expect(localDay(-30) < localDay(10), "expiring 夹具起租日必须早于到期日").toBe(true);
      const expiring = await seedContract(page, app, {
        party_b_id: tenant.id,
        year,
        title: `E2E 列设置到期合同 ${stamp}`,
        status: "active",
        signed_on: `${year}-01-05`,
        lease_start: localDay(-30),
        lease_end: localDay(10),
        amount: 2800,
        data: { type: "租赁", monthly_rent: "2800" },
      });
      createdContracts.push(expiring.id);

      await openLedger(page, app);

      await test.step("列设置入口在表头最右侧可发现", async () => {
        const settingsBtn = page.locator("#contractTable thead #ledgerColumnsBtn");
        await expect(settingsBtn).toHaveCount(1);
        await expect(settingsBtn).toBeVisible();
        await expect(settingsBtn.locator("svg")).toHaveCount(1);
        await expect(settingsBtn).toHaveAttribute("aria-label", "列设置");
        await expect(settingsBtn).toHaveAttribute("title", "列设置");
        await expect(
          page.locator("#contractTable thead th:last-child #ledgerColumnsBtn"),
        ).toHaveCount(1);
        await expect(page.locator(".ledger-meta #ledgerColumnsBtn")).toHaveCount(0);
        await assertGearInsideThead(page, "列设置入口在表头最右侧可发现");
      });

      await test.step("12 个租赁字段下默认只显示关键列", async () => {
        for (const column of KEY_COLUMNS) {
          await expect(header(page, column.label), `缺少关键列 ${column.label}`).toBeVisible();
        }
        await expect(header(page, "月租金（元）")).toHaveCount(0);
        await expect(header(page, "房屋面积")).toHaveCount(0);
        // 生效日期/到期日期字段已在 v17 字段内核重划中删除，台账与列设置
        // 里都不应再出现。
        await expect(header(page, "生效日期")).toHaveCount(0);
        // 到期徽标行为不变：默认状态列仍显示「即将到期」。
        await expect(
          page.locator(`#contractTable tr[data-id="${expiring.id}"] td.status-cell`),
        ).toContainText("即将到期");
        await shot(page, testInfo, "01-默认关键列");
      });

      await test.step("默认台账与页面均无横向溢出", async () => {
        // worker 与其它 spec 共享服务与数据目录：先收窄到本用例自己的两份
        // 合同，列宽只由本用例的数据决定（其它 spec 的合同标题/租户名更长，
        // 会把默认列撑宽，与本断言的目标无关）。pending 文案不含「搜索「」，
        // 故先显式等过滤响应并等结果收窄为 2 行再测横向溢出。
        const filterResponse = page.waitForResponse((resp) =>
          matchesListGet(resp.url(), resp.request().method(), "/app/api/v1/contracts", { q: stamp }),
        );
        await page.locator("#contractSearch").fill(stamp);
        await filterResponse;
        await expect(page.locator("#contractTable tr[data-id]")).toHaveCount(2);
        await expect(page.locator("#contractSummary")).toContainText(
          `搜索「${stamp}」`,
        );
        await expect(
          page.locator(`#contractTable tr[data-id="${contract.id}"]`),
        ).toBeVisible();
        expect(await tableOverflow(page), "台账表格超出容器宽度").toBeLessThanOrEqual(1);
        const pageOverflow = await page.evaluate(
          () => document.documentElement.scrollWidth - document.documentElement.clientWidth,
        );
        expect(pageOverflow, "页面出现横向滚动").toBeLessThanOrEqual(0);
      });

      await test.step("勾选月租金后列立即出现并持久化", async () => {
        const dialog = await openColumnSettings(page);
        await expect(dialog.locator('[data-column-key="monthly_rent"]')).not.toBeChecked();
        // v17 删除了生效/到期字段定义，列设置里不应再有对应勾选项。
        await expect(dialog.locator('[data-column-key="valid_from"]')).toHaveCount(0);
        await expect(dialog.locator('[data-column-key="valid_to"]')).toHaveCount(0);
        for (const column of KEY_COLUMNS) {
          await expect(
            dialog.locator(`[data-column-key="${column.key}"]`),
            `默认应勾选 ${column.label}`,
          ).toBeChecked();
        }
        await dialog.locator('[data-column-key="monthly_rent"]').check();
        await expect(header(page, "月租金（元）")).toBeVisible();
        await expect(
          page.locator(`#contractTable tr[data-id="${contract.id}"] td`, { hasText: "3500" }).first(),
        ).toBeVisible();
        await shot(page, testInfo, "02-勾选月租金");
        await dialog.getByRole("button", { name: "完成" }).click();
        await expect(dialog).toBeHidden();
        const stored = await page.evaluate(
          (key) => window.localStorage.getItem(key),
          STORAGE_KEY,
        );
        expect(stored ?? "").toContain("monthly_rent");
      });

      await test.step("刷新后勾选的列仍显示", async () => {
        await page.reload({ waitUntil: "domcontentloaded" });
        await page.locator('#tabs button[data-tab="contracts"]').click();
        await expect(page.locator("#contractTable tr[data-id]").first()).toBeVisible();
        await expect(header(page, "月租金（元）")).toBeVisible();
        await expect(header(page, "合同编号")).toBeVisible();
      });

      await test.step("恢复默认后动态列消失且本机偏好清空", async () => {
        const dialog = await openColumnSettings(page);
        await expect(dialog.locator('[data-column-key="monthly_rent"]')).toBeChecked();
        await dialog.locator("#restoreLedgerColumnsBtn").click();
        await expect(header(page, "月租金（元）")).toHaveCount(0);
        await expect(dialog.locator('[data-column-key="monthly_rent"]')).not.toBeChecked();
        for (const column of KEY_COLUMNS) {
          await expect(dialog.locator(`[data-column-key="${column.key}"]`)).toBeChecked();
        }
        await shot(page, testInfo, "03-恢复默认");
        await dialog.getByRole("button", { name: "完成" }).click();
        await expect(dialog).toBeHidden();
        const stored = await page.evaluate(
          (key) => window.localStorage.getItem(key),
          STORAGE_KEY,
        );
        expect(stored).toBeNull();
        // 与首个溢出断言同口径：刷新已清空搜索，重新收窄到本用例数据再测。
        const filterResponse = page.waitForResponse((resp) =>
          matchesListGet(resp.url(), resp.request().method(), "/app/api/v1/contracts", { q: stamp }),
        );
        await page.locator("#contractSearch").fill(stamp);
        await filterResponse;
        await expect(page.locator("#contractTable tr[data-id]")).toHaveCount(2);
        await expect(page.locator("#contractSummary")).toContainText(
          `搜索「${stamp}」`,
        );
        // 隐藏列后点「导出台账」：请求只带筛选参数、不带列参数（导出全部字段）。
        const exportReqPromise = page.waitForRequest((req) =>
          req.url().includes("/app/api/v1/excel/ledger"),
        );
        const exportDownloadPromise = page.waitForEvent("download");
        await page.locator("#exportLedgerBtn").click();
        const exportReq = await exportReqPromise;
        await exportDownloadPromise;
        const exportParams = new URL(exportReq.url()).searchParams;
        for (const key of exportParams.keys()) {
          expect(["year", "status", "q"]).toContain(key);
        }
        expect(exportParams.get("q")).toBe(stamp);
        expect(await tableOverflow(page), "恢复默认后台账仍应无横向溢出").toBeLessThanOrEqual(1);
      });

      await test.step("至少保留一列：最后一列不可取消", async () => {
        const dialog = await openColumnSettings(page);
        const keyCheckboxes = KEY_COLUMNS.map((column) =>
          dialog.locator(`[data-column-key="${column.key}"]`),
        );
        // 取消除合同编号外的其余关键列后，台账只剩合同编号一列。
        for (const checkbox of keyCheckboxes.slice(1)) {
          await checkbox.uncheck();
        }
        await expect(header(page, "合同编号")).toBeVisible();
        await expect(header(page, "状态")).toHaveCount(0);
        // 取消最后一列被拦下：复选框保持勾选并提示「至少保留一列」。
        // 用 click 而非 uncheck：uncheck 会断言控件变为未勾选，而守卫会恢复勾选。
        await keyCheckboxes[0]!.click();
        await expect(dialog.locator(".ledger-column-hint")).toHaveText("至少保留一列");
        await expect(keyCheckboxes[0]!).toBeChecked();
        await dialog.locator("#restoreLedgerColumnsBtn").click();
        for (const column of KEY_COLUMNS) {
          await expect(dialog.locator(`[data-column-key="${column.key}"]`)).toBeChecked();
        }
        await dialog.getByRole("button", { name: "完成" }).click();
        await expect(dialog).toBeHidden();
      });

      await test.step("未勾选的字段仍在合同编辑表单中", async () => {
        await page.locator(`#contractTable tr[data-id="${contract.id}"]`).click();
        const dialog = page
          .getByRole("dialog")
          .filter({ has: page.getByRole("heading", { name: /^编辑合同/ }) });
        await expect(dialog).toBeVisible();
        await expect(dialog.locator('[data-key="monthly_rent"]')).toBeVisible();
        await expect(dialog.locator('[data-key="house_area"]')).toBeVisible();
        await page.keyboard.press("Escape");
        await expect(dialog).toBeHidden();
      });

      await test.step("关键词搜索与状态筛选无回归", async () => {
        await page.locator("#contractSearch").fill(stamp);
        await expect(page.locator("#contractSummary")).toContainText(`搜索「${stamp}」`);
        await expect(page.locator("#contractTable tr[data-id]")).toHaveCount(2);
        await page.locator("#statusFilter").selectOption("draft");
        await expect(page.locator("#contractSummary")).toContainText("状态：草稿");
        await expect(page.locator("#contractTable tr[data-id]")).toHaveCount(0);
        await page.locator("#statusFilter").selectOption("active");
        await expect(page.locator("#contractTable tr[data-id]")).toHaveCount(2);
        await page.locator("#contractSearch").fill("");
        await page.locator("#statusFilter").selectOption("");
        await expect(page.locator("#contractSummary")).not.toContainText("搜索");
      });

      await test.step("批量勾选与批量生成入口无回归", async () => {
        const batchButton = page.locator("#batchGenerateBtn");
        await expect(batchButton).toBeDisabled();
        await page.locator(`input[data-select="${contract.id}"]`).check();
        await expect(batchButton).toBeEnabled();
        await expect(batchButton).toHaveText("批量生成 PDF（1）");
        const visibleRows = await page.locator("#contractTable tr[data-id]").count();
        await page.locator("#contractSelectAll").check();
        await expect(batchButton).toHaveText(`批量生成 PDF（${visibleRows}）`);
        await page.locator("#contractSelectAll").uncheck();
        await expect(batchButton).toBeDisabled();
      });

      await test.step("窄视口下操作列按钮不半裁切，滚动后删除可点击", async () => {
        await page.locator("#contractSearch").fill(stamp);
        await expect(page.locator("#contractSummary")).toContainText(`搜索「${stamp}」`);
        const longParty = await seedParty(
          page,
          app,
          `E2E 长名称租户 ${stamp} ${"长".repeat(60)}`,
          `LC-LONG-${stamp}`,
        );
        createdPartyIds.push(longParty.id);
        const tempDraft = await seedContract(page, app, {
          party_b_id: tenant.id,
          year,
          title: `E2E 列设置临时草稿 ${stamp}`,
          status: "draft",
          signed_on: `${year}-01-05`,
          amount: 1500,
          data: { type: "租赁" },
        });
        createdContracts.push(tempDraft.id);
        const stressDraft = await seedContract(page, app, {
          party_b_id: longParty.id,
          year,
          title: `E2E 列设置压力合同 ${stamp} ${"长".repeat(80)}`,
          status: "draft",
          signed_on: `${year}-01-05`,
          amount: 9900,
          data: { type: "租赁" },
        });
        createdContracts.push(stressDraft.id);
        for (const id of [tempDraft.id, stressDraft.id]) {
          await expect(page.locator(`#contractTable tr[data-id="${id}"]`)).toBeVisible();
        }
        await expect(page.locator("#contractTable tr[data-id]")).toHaveCount(4);
        await expect(page.locator("#contractSummary")).toContainText(`搜索「${stamp}」`);

        const rowIds = [contract.id, expiring.id, tempDraft.id, stressDraft.id];
        const wrap = page.locator("#view-contracts .table-wrap");
        for (const width of [1440, 1280]) {
          await page.setViewportSize({ width, height: 960 });
          await assertActionButtonsVisible(page, rowIds, `default ${width}`, []);
        }
        for (const width of [1152, 1024, 900]) {
          await page.setViewportSize({ width, height: 960 });
          const overflow = await wrap.evaluate((element) => element.scrollWidth - element.clientWidth);
          expect(overflow, `${width} 默认列缺少横向滚动余量`).toBeGreaterThan(0);
          await assertActionButtonsVisible(page, rowIds, `default ${width}`, ["start", "end"]);
        }

        await page.setViewportSize({ width: 900, height: 960 });
        await wrap.evaluate((element) => { element.scrollLeft = 0; });
        const dialog = await openColumnSettings(page);
        await dialog.locator('[data-column-key="monthly_rent"]').check();
        await dialog.getByRole("button", { name: "完成" }).click();
        await expect(dialog).toBeHidden();
        await expect(header(page, "月租金（元）")).toBeVisible();
        for (const width of [1440, 1280, 1152, 1024, 900]) {
          await page.setViewportSize({ width, height: 960 });
          await assertActionButtonsVisible(page, rowIds, `dynamic ${width}`, ["start", "end"]);
        }

        await page.setViewportSize({ width: 900, height: 960 });
        await wrap.evaluate((element) => { element.scrollLeft = 0; });
        const restoreDialog = await openColumnSettings(page);
        await restoreDialog.locator("#restoreLedgerColumnsBtn").click();
        await expect(header(page, "月租金（元）")).toHaveCount(0);
        await restoreDialog.getByRole("button", { name: "完成" }).click();
        await expect(restoreDialog).toBeHidden();

        for (const id of [tempDraft.id, stressDraft.id]) {
          const response = await page.request.delete(`${app.baseURL}/app/api/v1/contracts/${id}`, {
            headers: API_HEADERS,
          });
          expect(response.ok(), `删除临时合同 ${id} 失败`).toBeTruthy();
          const index = createdContracts.indexOf(id);
          if (index >= 0) {
            createdContracts.splice(index, 1);
          }
        }
        for (const id of [tempDraft.id, stressDraft.id]) {
          await expect(page.locator(`#contractTable tr[data-id="${id}"]`)).toHaveCount(0);
        }
        await expect(page.locator("#contractTable tr[data-id]")).toHaveCount(2);
        await expect(page.locator("#contractSummary")).toContainText(`搜索「${stamp}」`);
        await expect(page.locator(`#contractTable tr[data-id="${contract.id}"]`)).toBeVisible();
        await expect(page.locator(`#contractTable tr[data-id="${expiring.id}"]`)).toBeVisible();

        // 仅删本步骤新建的长名相对方；两份全程种子合同与既有 tenant 保持不动。
        await cleanupSeededEntities(page, app, [], createdPartyIds);
        await resetViewportAndScroll(page);
      });

      await test.step("行删除仍可从台账完成", async () => {
        page.once("dialog", (dialog) => dialog.accept());
        const row = page.locator(`#contractTable tr[data-id="${expiring.id}"]`);
        await row.locator('button[data-action="delete"]').click();
        await expect(row).toHaveCount(0);
        await expect(page.locator("#toast")).toContainText("合同已删除");
        const index = createdContracts.indexOf(expiring.id);
        if (index >= 0) {
          createdContracts.splice(index, 1);
        }
      });

      expect(consoleErrors, consoleErrors.join("\n")).toEqual([]);
    } finally {
      // 同一 worker 内的后续用例共享服务与数据：清掉本次新建的合同，避免
      // 影响合同生命周期场景的「共 N 份 / 即将到期 N 份」精确计数。
      // 固定先合同后相对方，404 容忍且不短路，防止二次错误掩盖原断言异常。
      await cleanupSeededEntities(page, app, createdContracts, createdPartyIds, cleanupErrors);
    }
  });
});

test("窄视口下操作列按钮不半裁切且删除可点击 @smoke", async ({ app, page }) => {
  const smokeStamp = `sm${Date.now().toString(36)}`;
  const createdContracts: string[] = [];
  const createdPartyIds: string[] = [];
  const cleanupErrors: string[] = [];
  try {
    const existingFields = await existingFieldKeys(page, app);
    for (const field of RENTAL_FIELDS) {
      await seedField(page, app, field, existingFields);
    }
    const partiesResponse = await page.request.get(`${app.baseURL}/app/api/v1/parties`, {
      headers: API_HEADERS,
    });
    expect(partiesResponse.ok(), "读取既有相对方失败").toBeTruthy();
    const parties = (await partiesResponse.json()) as Array<{ id: string }> | null;
    let partyBId = parties?.[0]?.id;
    if (!partyBId) {
      const party = await seedParty(page, app, `E2E 冒烟租户 ${smokeStamp}`, `LC-SMOKE-${smokeStamp}`);
      partyBId = party.id;
      createdPartyIds.push(party.id);
    }
    const year = new Date().getFullYear();
    const active = await seedContract(page, app, {
      party_b_id: partyBId,
      year,
      title: `E2E 冒烟生效合同 ${smokeStamp}`,
      status: "active",
      signed_on: `${year}-01-05`,
      lease_start: `${year}-02-01`,
      lease_end: `${year + 1}-01-31`,
      amount: 4200,
      data: { type: "租赁", monthly_rent: "3500" },
    });
    createdContracts.push(active.id);
    const draft = await seedContract(page, app, {
      party_b_id: partyBId,
      year,
      title: `E2E 冒烟草稿合同 ${smokeStamp}`,
      status: "draft",
      signed_on: `${year}-01-05`,
      amount: 1500,
      data: { type: "租赁" },
    });
    createdContracts.push(draft.id);

    await openLedger(page, app);
    await page.locator("#contractSearch").fill(smokeStamp);
    await expect(page.locator("#contractSummary")).toContainText(`搜索「${smokeStamp}」`);
    await expect(page.locator("#contractTable tr[data-id]")).toHaveCount(2);

    const rowIds = [active.id, draft.id];
    const wrap = page.locator("#view-contracts .table-wrap");
    for (const width of [900, 1024]) {
      await page.setViewportSize({ width, height: 960 });
      await assertActionButtonsVisible(page, rowIds, `smoke default ${width}`, ["start", "end"]);
    }

    await page.setViewportSize({ width: 900, height: 960 });
    await wrap.evaluate((element) => { element.scrollLeft = 0; });
    const dialog = await openColumnSettings(page);
    await dialog.locator('[data-column-key="monthly_rent"]').check();
    await dialog.getByRole("button", { name: "完成" }).click();
    await expect(dialog).toBeHidden();
    await expect(header(page, "月租金（元）")).toBeVisible();
    await assertActionButtonsVisible(page, rowIds, "smoke dynamic 900", ["start", "end"]);

    const restoreDialog = await openColumnSettings(page);
    await restoreDialog.locator("#restoreLedgerColumnsBtn").click();
    await expect(header(page, "月租金（元）")).toHaveCount(0);
    await restoreDialog.getByRole("button", { name: "完成" }).click();
    await expect(restoreDialog).toBeHidden();
  } finally {
    try {
      const dialog = await openColumnSettings(page);
      await dialog.locator("#restoreLedgerColumnsBtn").click();
      await expect(header(page, "月租金（元）")).toHaveCount(0);
      await dialog.getByRole("button", { name: "完成" }).click();
      await expect(dialog).toBeHidden();
    } catch {
      // 默认列已恢复或界面未进入台账时无需重复恢复。
    }
    await page.locator("#contractSearch").fill("");
    await resetViewportAndScroll(page);
    await cleanupSeededEntities(page, app, createdContracts, createdPartyIds, cleanupErrors);
  }
});
