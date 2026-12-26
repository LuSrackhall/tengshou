// 列表分页与低容量截断提示 E2E 回归（WI-06 / REQ-008、AC-1～AC-6）。
// 全部高频分页用真实 API 造数 + 后端 API 真值对照；仅低容量提示（模板/公章）
// 用 page.route 最小改写验证 total 与 items.length 的条件渲染。
// 所有分页定位器均限定在目标 #view-xxx 内，避免常驻挂载视图之间 strict mode 冲突。
import type { Page } from "@playwright/test";
import { expect, test } from "./support/app-fixture";
import { trackConsoleErrors } from "./support/ui";
import {
  assertNoPageZero,
  expectLedgerColumnsDialogWorks,
  fetchTruthIDs,
  gotoApp,
  makeStamp,
  matchesListGet,
  rowDataIds,
  searchList,
  seedAssets,
  seedContract,
  seedContracts,
  seedParties,
  seedParty,
  seedPayments,
  seedPdfTemplate,
  switchToTab,
  uniqueId,
} from "./support/pagination-seed";

const PAY_TABLE = "#paymentTable";
const CONTRACT_TABLE = "#contractTable";
const TINY_PNG = Buffer.from(
  "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==",
  "base64",
);

function pager(page: Page, tab: string) {
  const root = page.locator(`#view-${tab}`);
  const box = tab === "assets"
    ? root.locator(":scope > .list-pagination")
    : root.locator('[data-testid="list-pagination"]');
  return {
    root,
    box,
    label: box.locator('[data-testid="pagination-label"]'),
    prev: box.locator('[data-testid="pagination-prev"]'),
    next: box.locator('[data-testid="pagination-next"]'),
  };
}

function notices(page: Page, tab: string) {
  return page.locator(`#view-${tab}`).locator('[data-testid="truncation-notice"]');
}

function itemIDs(items: Array<Record<string, unknown>>): string[] {
  return items.map((item) => String(item.id));
}

function expectSameSet(actual: string[], expected: string[]): void {
  expect(actual).toHaveLength(expected.length);
  expect(new Set(actual)).toEqual(new Set(expected));
}

test.describe("列表分页与低容量截断提示", () => {
  test.describe.configure({ mode: "serial" });
  test.setTimeout(240_000);

  test("用例1：空态与 ≤500 行为完全不变（REQ-006 / 示例 C、E）", async ({ app, page }) => {
    const consoleErrors = trackConsoleErrors(page);
    await gotoApp(page, app);

    for (const tab of ["contracts", "payments", "parties", "assets"]) {
      await switchToTab(page, tab);
      await expect(page.locator(tab === "assets" ? "#assetSummary" : `#view-${tab} .summary`)).not.toBeEmpty();
      await expect(pager(page, tab).box).toHaveCount(0);
      await expect(notices(page, tab)).toHaveCount(0);
      await assertNoPageZero(page, `#view-${tab}`);
    }
    await expect(page.locator(`${CONTRACT_TABLE} tbody tr[data-id]`)).toHaveCount(0);
    await expect(page.locator(PAY_TABLE)).toContainText("没有符合条件的收据");

    const stamp = makeStamp("T1C");
    const payStamp = makeStamp("T1P");
    const partyName = `空态租户${payStamp}`;
    const partyID = await seedParty(page, app, partyName, `ID${stamp}`);
    await seedContracts(page, app, partyID, 20, (i) => `T1C${stamp}-${String(i).padStart(2, "0")}`);
    const payContractID = await seedContract(page, app, {
      contractNo: `PAYONLY${payStamp}`,
      partyBID: partyID,
      title: `收款隔离合同 ${payStamp}`,
    });
    await seedPayments(page, app, payContractID, 20);

    await switchToTab(page, "contracts");
    await page.waitForTimeout(800);
    const cQuery = `T1C${stamp}`;
    const contractUrls: string[] = [];
    const onContractReq = (req: { url: () => string; method: () => string }): void => {
      if (matchesListGet(req.url(), req.method(), "/app/api/v1/contracts", { q: cQuery })) {
        contractUrls.push(req.url());
      }
    };
    page.on("request", onContractReq);
    try {
      await searchList(page, "#contractSearch", "/app/api/v1/contracts", cQuery);
    } finally {
      page.off("request", onContractReq);
    }
    expect(contractUrls).toHaveLength(1);
    const contractParams = new URL(contractUrls[0] ?? "").searchParams;
    expect(contractParams.get("limit")).toBe("500");
    expect(contractParams.has("offset")).toBe(false);
    await expect(page.locator("#contractSummary")).toContainText("共 20 份");
    await expect(page.locator(`${CONTRACT_TABLE} tbody tr[data-id]`)).toHaveCount(20);
    await expect(pager(page, "contracts").box).toHaveCount(0);
    await expectLedgerColumnsDialogWorks(page);

    await switchToTab(page, "payments");
    const paymentUrls: string[] = [];
    const onPaymentReq = (req: { url: () => string; method: () => string }): void => {
      if (matchesListGet(req.url(), req.method(), "/app/api/v1/payments", { q: partyName })) {
        paymentUrls.push(req.url());
      }
    };
    page.on("request", onPaymentReq);
    try {
      await searchList(page, "#paymentSearch", "/app/api/v1/payments", partyName);
    } finally {
      page.off("request", onPaymentReq);
    }
    expect(paymentUrls).toHaveLength(1);
    const paymentParams = new URL(paymentUrls[0] ?? "").searchParams;
    expect(paymentParams.get("limit")).toBe("500");
    expect(paymentParams.has("offset")).toBe(false);
    await expect(page.locator("#paymentSummary")).toContainText("共 20 张收据");
    await expect(page.locator(`${PAY_TABLE} tbody tr[data-id]`)).toHaveCount(20);
    await expect(pager(page, "payments").box).toHaveCount(0);
    await assertNoPageZero(page, "#view-payments");
    expect(consoleErrors).toEqual([]);
  });

  test("用例2：600 条收款可访问第 501–600 条（REQ-001/002/004 / 示例 A）", async ({ app, page }) => {
    const consoleErrors = trackConsoleErrors(page);
    const stamp = makeStamp("T2");
    const tenantName = `收款分页租户${stamp}`;
    const partyID = await seedParty(page, app, tenantName, `ID2${stamp}`);
    const contractID = await seedContract(page, app, {
      contractNo: `MAIN600${stamp}`,
      partyBID: partyID,
    });
    await seedPayments(page, app, contractID, 600);

    await gotoApp(page, app);
    await switchToTab(page, "payments");
    await searchList(page, "#paymentSearch", "/app/api/v1/payments", tenantName);
    const p = pager(page, "payments");

    await expect(page.locator("#paymentSummary")).toContainText("共 600 张收据");
    await expect(p.label).toHaveText("第 1 / 3 页");
    await expect(page.locator(`${PAY_TABLE} tbody tr[data-id]`)).toHaveCount(200);
    await expect(p.prev).toBeDisabled();
    await expect(p.next).toBeEnabled();

    const allPageIDs = new Set<string>();
    const page1IDs = await rowDataIds(page, PAY_TABLE);
    const truth1 = itemIDs(await fetchTruthIDs(page, app, "/payments", { q: tenantName, limit: "200", offset: "0" }));
    expectSameSet(page1IDs, truth1);
    page1IDs.forEach((id) => allPageIDs.add(id));

    await p.next.click();
    await expect(p.label).toHaveText("第 2 / 3 页");
    await expect(page.locator(`${PAY_TABLE} tbody tr[data-id]`)).toHaveCount(200);
    const page2IDs = await rowDataIds(page, PAY_TABLE);
    expect(page2IDs.some((id) => allPageIDs.has(id))).toBe(false);
    const truth2 = itemIDs(await fetchTruthIDs(page, app, "/payments", { q: tenantName, limit: "200", offset: "200" }));
    expectSameSet(page2IDs, truth2);
    page2IDs.forEach((id) => allPageIDs.add(id));

    await p.next.click();
    await expect(p.label).toHaveText("第 3 / 3 页");
    // pageSize=200 下第 3 页窗口是第 401–600 条（200 行），第 501–600 条在其中后半段。
    await expect(page.locator(`${PAY_TABLE} tbody tr[data-id]`)).toHaveCount(200);
    await expect(p.next).toBeDisabled();
    await expect(p.prev).toBeEnabled();
    const page3IDs = await rowDataIds(page, PAY_TABLE);
    const truth3 = await fetchTruthIDs(page, app, "/payments", { q: tenantName, limit: "200", offset: "400" });
    expect(truth3).toHaveLength(200);
    expectSameSet(page3IDs, itemIDs(truth3));
    const seq501To600 = itemIDs(await fetchTruthIDs(page, app, "/payments", {
      q: tenantName, limit: "200", offset: "400",
    })).slice(100);
    expect(seq501To600).toHaveLength(100);
    for (const id of seq501To600) {
      expect(page3IDs).toContain(id);
    }
    page3IDs.forEach((id) => allPageIDs.add(id));

    const receipts = await page.locator(`${PAY_TABLE} tbody tr[data-id]`).evaluateAll((rows) =>
      rows.map((row) => row.getAttribute("data-receipt-no")),
    );
    expect(receipts[0]).toBe(truth3[0]?.receipt_no);
    expect(receipts[199]).toBe(truth3[199]?.receipt_no);
    expect(allPageIDs.size).toBe(600);
    await expect(page.locator("#paymentSummary")).toContainText("共 600 张收据");
    expect(consoleErrors).toEqual([]);
  });

  test("用例3：搜索与筛选重置回第 1 页且不丢条件（REQ-003/004 / 示例 B）", async ({ app, page }) => {
    const consoleErrors = trackConsoleErrors(page);
    const stamp3 = makeStamp("T3");
    const partyID3 = await seedParty(page, app, `筛选租户${stamp3}`, `ID3${stamp3}`);
    const mainContractID = await seedContract(page, app, {
      contractNo: `MAIN${stamp3}`,
      partyBID: partyID3,
    });
    await seedPayments(page, app, mainContractID, 600);
    const subIndices = Array.from({ length: 12 }, (_, i) => i + 1);
    await Promise.all(subIndices.map(async (i) => {
      const subID = await seedContract(page, app, {
        contractNo: `SUB12${stamp3}-${String(i).padStart(2, "0")}`,
        partyBID: partyID3,
      });
      await seedPayments(page, app, subID, 1, { paidOn: "2026-01-16", notePrefix: "SUB" });
    }));

    const contractPartyID = await seedParty(page, app, `合同页租户${stamp3}`, `IDC${stamp3}`);
    await seedContracts(page, app, contractPartyID, 520, (i) => `C${stamp3}-${uniqueId("", i)}`);
    await seedParties(page, app, 520, (i) => ({
      name: `P${stamp3}-${uniqueId("", i)}`,
      idNumber: `IDP${stamp3}${uniqueId("", i)}`,
    }));
    await seedAssets(page, app, 520, (i) => `A${stamp3}-${uniqueId("", i)}`);

    await gotoApp(page, app);
    await switchToTab(page, "payments");

    // 3a 收款
    const pp = pager(page, "payments");
    const offsetUrls: string[] = [];
    page.on("request", (req) => {
      if (matchesListGet(req.url(), req.method(), "/app/api/v1/payments")) {
        if (new URL(req.url()).searchParams.get("offset") !== null) offsetUrls.push(req.url());
      }
    });
    await searchList(page, "#paymentSearch", "/app/api/v1/payments", `MAIN${stamp3}`);
    await expect(pp.label).toHaveText("第 1 / 3 页");
    await pp.next.click();
    await expect(pp.label).toHaveText("第 2 / 3 页");
    await pp.next.click();
    await expect(pp.label).toHaveText("第 3 / 3 页");

    offsetUrls.length = 0;
    const sub12 = `SUB12${stamp3}`;
    const subResponses: string[] = [];
    const respPromise = page.waitForResponse((resp) => {
      if (matchesListGet(resp.url(), resp.request().method(), "/app/api/v1/payments", { q: sub12 })) {
        subResponses.push(resp.url());
        return true;
      }
      return false;
    });
    await page.locator("#paymentSearch").fill(sub12);
    await respPromise;
    expect(subResponses).toHaveLength(1);
    expect(new URL(subResponses[0] ?? "").searchParams.has("offset")).toBe(false);
    await expect(page.locator("#paymentSummary")).toContainText("共 12 张收据");
    await expect(page.locator(`${PAY_TABLE} tbody tr[data-id]`)).toHaveCount(12);
    await expect(page.locator("#paymentSearch")).toHaveValue(sub12);
    await expect(pp.box).toHaveCount(0);
    expect(offsetUrls.some((url) => new URL(url).searchParams.get("offset") === "400")).toBe(false);

    await searchList(page, "#paymentSearch", "/app/api/v1/payments", `MAIN${stamp3}`);
    await expect(pp.label).toHaveText("第 1 / 3 页");
    await pp.next.click();
    await expect(pp.label).toHaveText("第 2 / 3 页");
    await page.locator("#paymentCategoryFilter").selectOption("deposit");
    await expect(page.locator("#paymentSummary")).toContainText("共 0 张收据");
    await expect(pp.box).toHaveCount(0);
    await assertNoPageZero(page, "#view-payments");
    await page.locator("#paymentCategoryFilter").selectOption("rent");
    await expect(page.locator("#paymentSummary")).toContainText("共 600 张收据");
    await expect(pp.label).toHaveText("第 1 / 3 页");
    await expect(page.locator(`${PAY_TABLE} tbody tr[data-id]`)).toHaveCount(200);
    await expect(page.locator("#paymentCategoryFilter")).toHaveValue("rent");

    // 3b-1 合同 520 条
    await switchToTab(page, "contracts");
    await page.locator("#yearSelect").selectOption("");
    await searchList(page, "#contractSearch", "/app/api/v1/contracts", `C${stamp3}`);
    const cp = pager(page, "contracts");
    await expect(cp.label).toHaveText("第 1 / 3 页");
    const cOffset2 = page.waitForResponse((r) => {
      const u = new URL(r.url());
      return u.pathname === "/app/api/v1/contracts" && u.searchParams.get("q") === `C${stamp3}` && u.searchParams.get("offset") === "200";
    });
    await cp.next.click();
    const cPage2Resp = await cOffset2;
    expect(cPage2Resp.url()).toContain("limit=200");
    await expect(cp.label).toHaveText("第 2 / 3 页");
    await page.locator("#statusFilter").selectOption("draft");
    await expect(page.locator("#contractSummary")).toContainText("共 0 份");
    await expect(cp.box).toHaveCount(0);
    await assertNoPageZero(page, "#view-contracts");
    await page.locator("#statusFilter").selectOption("active");
    await expect(cp.label).toHaveText("第 1 / 3 页");
    await expect(page.locator(`${CONTRACT_TABLE} tbody tr[data-id]`)).toHaveCount(200);
    await expect(page.locator("#statusFilter")).toHaveValue("active");
    await expectLedgerColumnsDialogWorks(page);

    // 3b-2 相对方 520 条
    await switchToTab(page, "parties");
    await searchList(page, "#partySearch", "/app/api/v1/parties", `P${stamp3}`);
    const partyp = pager(page, "parties");
    await expect(partyp.label).toHaveText("第 1 / 3 页");
    await partyp.next.click();
    await expect(partyp.label).toHaveText("第 2 / 3 页");
    const partySub = `P${stamp3}-000`;
    const pSubResp = page.waitForResponse((r) =>
      matchesListGet(r.url(), r.request().method(), "/app/api/v1/parties", { q: partySub }));
    await page.locator("#partySearch").fill(partySub);
    const pSubResponse = await pSubResp;
    expect(new URL(pSubResponse.url()).searchParams.has("offset")).toBe(false);
    const pTotalBody = (await pSubResponse.json()) as { total?: number };
    const pTotal = pTotalBody.total ?? 0;
    expect(pTotal).toBeGreaterThan(0);
    if (pTotal <= 500) {
      await expect(partyp.box).toHaveCount(0);
    } else {
      await expect(partyp.label).toHaveText(`第 1 / ${Math.ceil(pTotal / 200)} 页`);
    }
    await expect(page.locator("#partySearch")).toHaveValue(partySub);

    // 3b-3 资产 520 条
    await switchToTab(page, "assets");
    await searchList(page, "#assetSearch", "/app/api/v1/assets", `A${stamp3}`);
    const ap = pager(page, "assets");
    await expect(ap.label).toHaveText("第 1 / 3 页");
    await ap.next.click();
    await expect(ap.label).toHaveText("第 2 / 3 页");
    await page.locator("#assetLeaseStatusFilter").selectOption("rented");
    await expect(page.locator("#assetSummary")).toContainText("共 0 套房产");
    await expect(ap.box).toHaveCount(0);
    await assertNoPageZero(page, "#view-assets");
    await page.locator("#assetLeaseStatusFilter").selectOption("");
    await expect(ap.label).toHaveText("第 1 / 3 页");
    await expect(page.locator("#assetTable tbody tr[data-id]")).toHaveCount(200);
    await expect(page.locator("#assetSearch")).toHaveValue(`A${stamp3}`);
    expect(consoleErrors).toEqual([]);
  });

  test("用例4：无结果边界与末页作废删空自动回退（REQ-002 / 示例 E）", async ({ app, page }) => {
    const consoleErrors = trackConsoleErrors(page);
    const stamp = makeStamp("T4");
    const partyID = await seedParty(page, app, `边界租户${stamp}`, `IDE${stamp}`);
    const edgeContractID = await seedContract(page, app, {
      contractNo: `EDGE${stamp}`,
      partyBID: partyID,
    });
    await seedPayments(page, app, edgeContractID, 601, { paidOn: "2026-01-15", notePrefix: "EDGE" });

    await gotoApp(page, app);
    await switchToTab(page, "payments");
    const pp = pager(page, "payments");
    await searchList(page, "#paymentSearch", "/app/api/v1/payments", `NO_MATCH_${stamp}`);
    await expect(page.locator("#paymentSummary")).toContainText("共 0 张收据");
    await expect(pp.box).toHaveCount(0);
    await assertNoPageZero(page, "#view-payments");

    await searchList(page, "#paymentSearch", "/app/api/v1/payments", `EDGE${stamp}`);
    await expect(pp.label).toHaveText("第 1 / 4 页");
    await expect(page.locator(`${PAY_TABLE} tbody tr[data-id]`)).toHaveCount(200);
    await pp.next.click();
    await expect(pp.label).toHaveText("第 2 / 4 页");
    await pp.next.click();
    await expect(pp.label).toHaveText("第 3 / 4 页");
    await pp.next.click();
    await expect(pp.label).toHaveText("第 4 / 4 页");
    await expect(page.locator(`${PAY_TABLE} tbody tr[data-id]`)).toHaveCount(1);

    page.once("dialog", (dialog) => void dialog.accept());
    await page.locator(`${PAY_TABLE} tbody tr[data-id] button.danger`).click();
    await expect(page.locator("#paymentSummary")).toContainText("共 600 张收据");
    await expect(pp.label).toHaveText("第 3 / 3 页");
    await expect(page.locator(`${PAY_TABLE} tbody tr[data-id]`)).toHaveCount(200);
    expect(consoleErrors).toEqual([]);
  });

  test("用例5：模板与公章截断提示显隐（REQ-005 / 示例 D）", async ({ app, page }) => {
    const consoleErrors = trackConsoleErrors(page);
    // 用例 5 用独立 page 避免前序用例后端缓存与 reload 中断 SSE 噪音；直接在当前页干净挂载拦截。
    await page.unrouteAll({ behavior: "ignoreErrors" });
    let tplMock = true;
    let tplTotal = 720;
    await page.route("**/app/api/v1/templates/mock-tpl-*/check", async (route) => {
      await route.fulfill({ status: 200, json: { items: [], total: 0, issues: [] } });
    });
    await page.route("**/app/api/v1/templates?*", async (route) => {
      if (!tplMock) {
        await route.continue();
        return;
      }
      const resp = await route.fetch();
      const json = (await resp.json()) as { items?: Array<Record<string, unknown>>; total?: number };
      const items = (json.items ?? []).slice(0, 3).map((item, i) => ({ ...item, id: `mock-tpl-${i}`, name: `mock-template-${i}` }));
      while (items.length < 3) {
        const i = items.length;
        items.push({
          id: `mock-tpl-${i}`, name: `mock-template-${i}`, version: 1, kind: "pdf",
          variables: [], is_active: i === 0, page_count: 1, placements: [],
          created_at: "2026-01-01T00:00:00Z", updated_at: "2026-01-01T00:00:00Z",
        });
      }
      await route.fulfill({ response: resp, json: { ...json, total: tplTotal, items } });
    });
    await gotoApp(page, app);
    await switchToTab(page, "templates");
    await page.locator("#refreshTemplatesBtn").click();
    await expect(notices(page, "templates")).toHaveText("仅显示前 3 条，共 720 条");
    await expect(page.locator("#templateSummary")).toContainText("720 个版本");

    tplMock = false;
    await page.locator("#refreshTemplatesBtn").click();
    await expect(notices(page, "templates")).toHaveCount(0);

    tplMock = true;
    tplTotal = 3;
    await page.locator("#refreshTemplatesBtn").click();
    await expect(notices(page, "templates")).toHaveCount(0);
    await page.unroute("**/app/api/v1/templates?*");

    let sealMock = true;
    await page.route("**/app/api/v1/seals/mock-seal-*/image", async (route) => {
      await route.fulfill({ status: 200, contentType: "image/png", body: TINY_PNG });
    });
    await page.route("**/app/api/v1/seals?*", async (route) => {
      if (!sealMock) {
        await route.continue();
        return;
      }
      const resp = await route.fetch();
      const json = (await resp.json()) as Record<string, unknown>;
      const items = [0, 1, 2].map((i) => ({
        id: `mock-seal-${i}`, name: `测试章${i}`, asset_path: "", sha256: "0123456789abcdef",
        mime: "image/png", width_px: 100, height_px: 100, contract_count: 0,
        created_at: "2026-01-01T00:00:00Z", updated_at: "2026-01-01T00:00:00Z",
      }));
      await route.fulfill({ response: resp, json: { ...json, total: 720, items } });
    });
    await switchToTab(page, "seals");
    await searchList(page, "#sealSearch", "/app/api/v1/seals", "截断");
    await expect(notices(page, "seals")).toHaveText("仅显示前 3 条，共 720 条");

    sealMock = false;
    await searchList(page, "#sealSearch", "/app/api/v1/seals", "");
    await expect(notices(page, "seals")).toHaveCount(0);
    await page.unroute("**/app/api/v1/seals?*");

    await switchToTab(page, "templates");
    await page.locator("#refreshTemplatesBtn").click();
    await expect(notices(page, "templates")).toHaveCount(0);
    await switchToTab(page, "seals");
    await expect(notices(page, "seals")).toHaveCount(0);
    expect(consoleErrors).toEqual([]);
  });

  test("用例6：fetchFilteredContracts 跨页批量桥接回归（与 WI-03/WI-05 集成）", async ({ app, page }) => {
    const consoleErrors = trackConsoleErrors(page);
    const stamp = makeStamp("T6");
    const partyID = await seedParty(page, app, `桥接租户${stamp}`, `IDB${stamp}`);
    await seedContracts(page, app, partyID, 510, (i) => `BR${stamp}-${uniqueId("", i)}`);
    await seedPdfTemplate(page, app, `桥接模板${stamp}`);

    await gotoApp(page, app);
    await switchToTab(page, "contracts");
    await page.locator("#yearSelect").selectOption("");
    await searchList(page, "#contractSearch", "/app/api/v1/contracts", `BR${stamp}`);
    const cp = pager(page, "contracts");
    await expect(cp.label).toHaveText("第 1 / 3 页");
    await cp.next.click();
    await expect(cp.label).toHaveText("第 2 / 3 页");
    await cp.next.click();
    await expect(cp.label).toHaveText("第 3 / 3 页");
    await expect(page.locator(`${CONTRACT_TABLE} tbody tr[data-id]`)).toHaveCount(110);

    const bridged = await page.evaluate(async () => {
      const list = await window.__tengshouContracts?.fetchFilteredContracts?.();
      return (list ?? []).map((item) => item.contract_no);
    });
    expect(bridged).toHaveLength(200);
    expect(bridged.every((no) => no.startsWith(`BR${stamp}`))).toBe(true);

    await switchToTab(page, "templates");
    await page.locator("#templateBatchGenerateBtn").click();
    const dialog = page.getByRole("dialog").filter({ hasText: "批量生成 PDF" });
    await expect(dialog).toBeVisible();
    await expect(dialog.locator("#batchContractList .batch-contract-row")).toHaveCount(200);
    await expect(dialog.locator("#batchErrors")).toBeEmpty();
    await dialog.locator("button.close").click();
    await expect(dialog).toBeHidden();
    expect(consoleErrors).toEqual([]);
  });
});
