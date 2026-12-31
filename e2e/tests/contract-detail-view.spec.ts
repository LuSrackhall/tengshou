// 合同只读详情入口与查看/编辑边界（issue #261）：
// 台账合同编号是唯一新增详情触发，操作列与整行编辑语义零改动；
// 只读详情首屏突出编号/状态/签订日期与核心内容，无表单控件与写入操作。
import type { Locator, Page } from "@playwright/test";
import { expect, test } from "./support/app-fixture";
import type { AppHandle } from "./support/app";
import { cleanupSeededEntities } from "./support/contract-action-layout";
import { shot, trackConsoleErrors } from "./support/ui";

const API_HEADERS = { "X-Tengshou-App": "1" };
const STAMP = `detail-view-${Date.now().toString(36)}-${process.pid}`;
const SIGNED_ON = new Date().toISOString().slice(0, 10);
const NEXT_YEAR = String(Number(SIGNED_ON.slice(0, 4)) + 1);

interface ContractRecord {
  id: string;
  contract_no: string;
  title: string;
  status: string;
  year: number;
  signed_on?: string;
  lease_start?: string;
  lease_end?: string;
  amount?: number;
  deposit?: number;
  pricing_mode?: string;
  terminated_on?: string;
  termination_reason?: string;
  termination_note?: string;
}

async function postApp<T>(page: Page, app: AppHandle, path: string, data: Record<string, unknown>): Promise<T> {
  const response = await page.request.post(`${app.baseURL}${path}`, {
    headers: API_HEADERS,
    data,
  });
  expect(response.ok(), `${path}: ${await response.text()}`).toBeTruthy();
  return (await response.json()) as T;
}

async function seedParty(page: Page, app: AppHandle, name: string): Promise<{ id: string; name: string }> {
  const payload = await postApp<{ item: { id: string; name: string } }>(page, app, "/app/api/v1/parties", {
    kind: "person",
    name,
    id_number: `${STAMP}-${name}`,
  });
  return payload.item;
}

async function seedAsset(page: Page, app: AppHandle, name: string, monthlyRent: number): Promise<{ id: string; name: string }> {
  const payload = await postApp<{ item: { id: string; name: string } }>(page, app, "/app/api/v1/assets", {
    asset_type: "house",
    name,
    address: `E2E 只读详情路 ${name}`,
    room_no: "201",
    rent_scheme: "natural_month",
    monthly_rent: monthlyRent,
  });
  return payload.item;
}

async function seedContract(
  page: Page,
  app: AppHandle,
  data: Record<string, unknown>,
): Promise<ContractRecord> {
  const payload = await postApp<{ item: ContractRecord }>(page, app, "/app/api/v1/contracts", {
    data: {},
    ...data,
  });
  return payload.item;
}

function viewButton(page: Page, id: string, contractNo: string): Locator {
  return page.locator(
    `#contractTable tr[data-id="${id}"] td.mono button.contract-no-link[data-action="view"]`,
  ).filter({ hasText: contractNo });
}

function readonlyDialog(page: Page): Locator {
  return page.locator('[data-contract-detail="readonly"][role="dialog"]');
}

async function openLedger(page: Page, app: AppHandle): Promise<void> {
  await page.goto(`${app.baseURL}/app/`, { waitUntil: "domcontentloaded" });
  await page.locator('#tabs button[data-tab="contracts"]').click();
  await expect(page.locator("#view-contracts")).toHaveClass(/active/);
  await expect(page.locator("#contractTable tr[data-id]").first()).toBeVisible();
}

test.describe("合同只读详情视图", () => {
  test("合同编号进入只读详情，编辑/桥接/竞态与负向路径全守护", async ({
    app,
    page,
  }, testInfo) => {
    const consoleErrors = trackConsoleErrors(page);
    const createdContracts: string[] = [];
    const createdParties: string[] = [];
    const cleanupErrors: string[] = [];
    let first: ContractRecord | null = null;
    let second: ContractRecord | null = null;
    let terminated: ContractRecord | null = null;

    try {
      const party = await seedParty(page, app, `只读详情租户 ${STAMP}`);
      createdParties.push(party.id);
      const asset = await seedAsset(page, app, `只读详情房产 ${STAMP}`, 3200);
      const assetB = await seedAsset(page, app, `只读详情房产B ${STAMP}`, 1800);

      first = await seedContract(page, app, {
        contract_no: `DETAIL-VIEW-A-${STAMP}`,
        year: Number(SIGNED_ON.slice(0, 4)),
        title: `只读详情主合同 ${STAMP}`,
        status: "active",
        signed_on: SIGNED_ON,
        lease_start: SIGNED_ON,
        lease_end: `${NEXT_YEAR}-11-21`,
        party_b_id: party.id,
        assets: [{ asset_id: asset.id }],
        pricing_mode: "manual",
        amount: 9600,
        deposit: 3200,
      });
      createdContracts.push(first.id);

      second = await seedContract(page, app, {
        contract_no: `DETAIL-VIEW-B-${STAMP}`,
        year: Number(SIGNED_ON.slice(0, 4)),
        title: `只读详情次合同 ${STAMP}`,
        status: "active",
        signed_on: SIGNED_ON,
        lease_start: SIGNED_ON,
        lease_end: `${NEXT_YEAR}-11-21`,
        party_b_id: party.id,
        assets: [{ asset_id: assetB.id }],
        pricing_mode: "manual",
        amount: 5400,
      });
      createdContracts.push(second.id);

      terminated = await seedContract(page, app, {
        contract_no: `DETAIL-VIEW-T-${STAMP}`,
        year: Number(SIGNED_ON.slice(0, 4)),
        title: `只读详情终止合同 ${STAMP}`,
        status: "active",
        signed_on: SIGNED_ON,
        lease_start: SIGNED_ON,
        lease_end: `${NEXT_YEAR}-11-21`,
        party_b_id: party.id,
        pricing_mode: "manual",
        amount: 1200,
      });
      createdContracts.push(terminated.id);

      await openLedger(page, app);
      await expect(viewButton(page, first.id, first.contract_no)).toBeVisible();

      // 1. 合同编号入口：首屏摘要 + 只读边界 + @click.stop（不触发编辑弹窗）。
      const firstView = viewButton(page, first.id, first.contract_no);
      expect(await firstView.textContent(), "按钮文本应为合同编号").toBe(first.contract_no);
      await firstView.click();
      const detail = readonlyDialog(page);
      await expect(detail).toBeVisible();
      expect(await page.getByRole("dialog").count(), "页面应仅有一个 dialog").toBe(1);
      await expect(detail.locator(".modal-head h2")).toHaveText(`查看合同 · ${first.contract_no}`);
      const summary = detail.locator(".contract-detail-summary");
      await expect(summary).toBeVisible();
      await expect(summary).toContainText(first.contract_no);
      await expect(summary.locator(".badge.active")).toContainText("生效");
      await expect(summary).toContainText(SIGNED_ON);
      await expect(summary).toContainText(`${SIGNED_ON} ~ ${NEXT_YEAR}-11-21`);
      await expect(summary).toContainText("¥9,600.00");
      await expect(summary).toContainText("¥3,200.00");
      await expect(summary).toContainText(party.name);
      await expect(summary).toContainText(asset.name);
      await expect(detail.locator(".detail-termination"), "生效合同不渲染终止信息块").toHaveCount(0);
      await expect(page.getByRole("dialog").filter({ hasText: "编辑合同 ·" })).toHaveCount(0);

      await expect(detail.getByRole("button", { name: "保存" })).toHaveCount(0);
      await expect(detail.getByRole("button", { name: "删除" })).toHaveCount(0);
      await expect(detail.getByRole("button", { name: "终止合同" })).toHaveCount(0);
      await expect(detail.getByRole("button", { name: "续签" })).toHaveCount(0);
      await expect(detail.getByRole("button", { name: "生成 PDF" })).toHaveCount(0);
      await expect(detail.locator("input, select, textarea")).toHaveCount(0);
      await expect(detail.locator("#contractLockNotice")).toHaveCount(0);
      await expect(detail.locator("h2")).not.toContainText("编辑合同 ·");
      await shot(page, testInfo, "contract-readonly-summary");

      // 2. 非核心动态字段以只读文本展示。
      await expect(detail.locator(".detail-extra dd").first()).toBeVisible();
      expect(await detail.locator("input, select, textarea").count()).toBe(0);

      // 3. 从只读详情切换编辑态：沿用锁定编辑弹窗。
      await detail.locator('button[data-action="edit"]').click();
      const editDialog = page.getByRole("dialog").filter({
        has: page.getByRole("heading", { name: `编辑合同 · ${first.contract_no}` }),
      });
      await expect(editDialog).toBeVisible();
      await expect(editDialog).toHaveClass(/contract-locked/);
      await expect(editDialog.locator("#contractLockNotice")).toBeVisible();
      expect(await page.getByRole("dialog").count(), "切换编辑后应仅有一个 dialog").toBe(1);
      await page.keyboard.press("Escape");
      await expect(editDialog).toBeHidden();

      // 4. 操作列编辑按钮与整行点击语义保持不变，view 未混入操作列计数。
      const row = page.locator(`#contractTable tr[data-id="${first.id}"]`);
      await expect(row.locator(".actions button[data-action]")).toHaveCount(5);
      await expect(row.locator(".actions button[data-action='view']")).toHaveCount(0);
      await row.locator('.actions button[data-action="edit"]').click();
      await expect(editDialog).toBeVisible();
      await page.keyboard.press("Escape");
      await expect(editDialog).toBeHidden();
      await row.locator("td.wrap").first().click();
      await expect(editDialog).toBeVisible();
      await page.keyboard.press("Escape");
      await expect(editDialog).toBeHidden();

      // 5. Escape 仅关闭只读详情自身，不残留 dialog。
      await firstView.click();
      await expect(detail).toBeVisible();
      await page.keyboard.press("Escape");
      await expect(detail).toBeHidden();
      expect(await page.getByRole("dialog").count(), "Escape 后不应残留 dialog").toBe(0);

      // 6. getContract 失败负向路径：仅错误 toast，不残留详情也不误开编辑。
      const failPattern = `**/app/api/v1/contracts/${first.id}`;
      await page.route(failPattern, (route) =>
        route.fulfill({
          status: 500,
          contentType: "application/json",
          body: JSON.stringify({ error: { code: "internal", message: "详情服务暂不可用" } }),
        }),
      );
      await firstView.click();
      await expect(page.locator("#toast")).toContainText("详情服务暂不可用");
      await expect(detail).toHaveCount(0);
      await expect(page.getByRole("dialog").filter({ hasText: "编辑合同 ·" })).toHaveCount(0);
      await page.unroute(failPattern);

      // 7. 异步竞态：旧响应晚于新响应时 detailSeq 丢弃过期结果。
      await page.route(`**/app/api/v1/contracts/${first.id}`, async (route) => {
        try {
          await new Promise((resolve) => setTimeout(resolve, 900));
          await route.continue();
        } catch {
          // 页面卸载或 unroute 时路由可能已被释放。
        }
      });
      await viewButton(page, first.id, first.contract_no).click();
      await viewButton(page, second.id, second.contract_no).click();
      await expect(detail).toBeVisible();
      await expect(detail.locator(".contract-detail-summary")).toContainText(second.contract_no, { timeout: 10_000 });
      await expect(detail.locator(".contract-detail-summary")).not.toContainText(first.contract_no);
      await expect(detail.locator(".contract-detail-summary")).toContainText(assetB.name);
      expect(await page.getByRole("dialog").count(), "竞态期间只能有一个 dialog").toBe(1);
      await page.unroute(`**/app/api/v1/contracts/${first.id}`);
      await page.keyboard.press("Escape");
      await expect(detail).toBeHidden();

      // 8. 空资产 + terminated 兜底：先经终止 API，再断言终止信息块与空值占位。
      const termResponse = await page.request.post(
        `${app.baseURL}/app/api/v1/contracts/${terminated.id}/terminate`,
        {
          headers: API_HEADERS,
          data: { terminated_on: SIGNED_ON, reason: "提前退租", note: "E2E 只读详情终止兜底" },
        },
      );
      expect(termResponse.ok(), "终止合同失败").toBeTruthy();
      await expect(viewButton(page, terminated.id, terminated.contract_no)).toBeVisible();
      await viewButton(page, terminated.id, terminated.contract_no).click();
      const termSummary = detail.locator(".contract-detail-summary");
      await expect(termSummary).toContainText(terminated.contract_no);
      const termBlock = detail.locator(".detail-termination");
      await expect(termBlock).toContainText("E2E 只读详情终止兜底");
      // issue #273（PR-272-M1）：终止原因显示中文标签，不透出后端存储枚举值。
      await expect(termBlock).toContainText("终止原因：提前退租");
      await expect(termBlock).not.toContainText("early");
      await expect(termSummary.locator("dd").filter({ hasText: "—" }).first()).toBeVisible();
      await expect(termSummary).not.toContainText("undefined");
      await expect(termSummary).not.toContainText("¥0.00");
      await page.keyboard.press("Escape");
      await expect(detail).toBeHidden();

      // 9. 桥接派发仍打开编辑弹窗（BR-5 不静默失效）。
      await page.evaluate((contractNo) => {
        const contract = (window as unknown as { __tengshouContracts?: { currentContracts: () => Array<Record<string, unknown>> } })
          .__tengshouContracts?.currentContracts()
          .find((item) => item.contract_no === contractNo);
        if (!contract) {
          throw new Error(`bridge fixture ${contractNo} missing`);
        }
        window.dispatchEvent(
          new CustomEvent("tengshou:open-contract-form", { detail: { contract, options: {} } }),
        );
      }, first.contract_no);
      await expect(editDialog).toBeVisible();
      await page.keyboard.press("Escape");
      await expect(editDialog).toBeHidden();

      const unexpectedErrors = consoleErrors.filter(
        (message) => !message.includes("status of 500") && !message.includes("net::ERR_FAILED"),
      );
      expect(unexpectedErrors, "页面不应有控制台错误").toEqual([]);
    } finally {
      // cleanupSeededEntities 异常统一收集，不覆盖 finally 后续清理与断言。
      try {
        await cleanupSeededEntities(page, app, createdContracts, createdParties, cleanupErrors);
      } catch (error) {
        cleanupErrors.push(error instanceof Error ? error.message : String(error));
      }
      expect(cleanupErrors, "清理替身实体不应出错").toEqual([]);
    }
  });
});
