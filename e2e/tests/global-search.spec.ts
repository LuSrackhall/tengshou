// 全局搜索入口与跨模块定位 E2E（issue #238）：
// 独立 startApp() 数据目录 + API 预置唯一关键词，避免共享 worker 与 demo 种子污染。
import { expect, type Page, type Route } from "@playwright/test";
import { test } from "./support/app-fixture";
import { makeStamp } from "./support/pagination-seed";

const API_HEADERS = { "X-Tengshou-App": "1" };

interface SeededData {
  keyword: string;
  partyId: string;
  partyName: string;
  orphanPartyId: string;
  orphanPartyName: string;
  assetId: string;
  assetName: string;
  contracts: { id: string; no: string; year: number }[];
}

async function seedGlobalSearchData(page: Page, baseURL: string): Promise<SeededData> {
  const keyword = `GS-UNIQ-${makeStamp("")}`;
  const api = (path: string) => `${baseURL}/app/api/v1${path}`;
  async function post(path: string, data: Record<string, unknown>): Promise<string> {
    const response = await page.request.post(api(path), { headers: API_HEADERS, data });
    expect(response.ok(), `POST ${path} 失败：${await response.text()}`).toBeTruthy();
    const body = (await response.json()) as { item?: { id?: string } };
    return body.item?.id ?? "";
  }
  const partyName = `${keyword} 相对方`;
  // 仅用于档案定位失败断言的孤立档案：无合同引用，命名不含旧名子串，
  // 且与 partyName 不互含子串，避免被 new RegExp(data.partyName) 误匹配。
  const orphanPartyName = `${keyword} 孤立档案`;
  const assetName = `${keyword} 资产`;
  const partyId = await post("/parties", {
    kind: "person",
    name: partyName,
    id_number: `${keyword}-ID`,
  });
  const orphanPartyId = await post("/parties", {
    kind: "person",
    name: orphanPartyName,
    id_number: `${keyword}-ORPHAN-ID`,
  });
  const assetId = await post("/assets", { name: assetName, enabled: true });
  expect(partyId).not.toBe("");
  expect(orphanPartyId).not.toBe("");
  expect(assetId).not.toBe("");

  const contracts: SeededData["contracts"] = [];
  for (const year of [2025, 2026]) {
    const no = `${keyword}-${year}`;
    const id = await post("/contracts", {
      contract_no: no,
      year,
      title: `${keyword} 合同 ${year}`,
      party_b_id: partyId,
      status: "active",
      signed_on: `${year}-01-10`,
      lease_start: `${year}-01-15`,
      lease_end: `${year + 1}-01-14`,
      amount: 1200,
    });
    expect(id).not.toBe("");
    contracts.push({ id, no, year });
  }
  return {
    keyword,
    partyId,
    partyName,
    orphanPartyId,
    orphanPartyName,
    assetId,
    assetName,
    contracts,
  };
}

const externalMode = () => Boolean(process.env.PLAYWRIGHT_BASE_URL?.trim());

test.describe("全局搜索", () => {
  test.skip(externalMode(), "独立数据目录预置在外部 PLAYWRIGHT_BASE_URL 模式下不可用");

  test("可见入口与两档视顶栏布局", async ({ page, app }) => {
    await page.goto(`${app.baseURL}/app/`, { waitUntil: "domcontentloaded" });
    const trigger = page.locator("#globalSearchBtn");
    await expect(trigger).toBeVisible();
    await expect(trigger).toHaveAttribute("aria-label", "全局搜索");
    await expect(trigger).toHaveAttribute("title", /Ctrl\+K/);
    for (const viewport of [{ width: 1440, height: 900 }, { width: 1280, height: 800 }]) {
      await page.setViewportSize(viewport);
      await expect(page.locator("#meta")).toContainText("相对方");
      const layout = await page.evaluate(() => {
        const topbar = document.querySelector<HTMLElement>(".topbar");
        const meta = document.querySelector<HTMLElement>(".meta");
        const help = document.querySelector<HTMLElement>(".help-entry[data-tab='onboarding']");
        const metaBox = meta?.getBoundingClientRect();
        const helpBox = help?.getBoundingClientRect();
        return {
          scrollWidth: topbar?.scrollWidth ?? 0,
          clientWidth: topbar?.clientWidth ?? 0,
          metaY: metaBox?.y ?? 0,
          helpY: helpBox?.y ?? 0,
          metaH: metaBox?.height ?? 0,
          helpH: helpBox?.height ?? 0,
        };
      });
      expect(layout.scrollWidth, `视口 ${viewport.width} 顶栏不得横向溢出`).toBeLessThanOrEqual(
        layout.clientWidth,
      );
      // .meta 与「帮助」同处 flex 行：垂直中心对齐容差内（align-items: center）。
      expect(
        Math.abs(layout.metaY + layout.metaH / 2 - (layout.helpY + layout.helpH / 2)),
        "操作者统计与帮助按钮应同行",
      ).toBeLessThan(6);
    }
  });

  test("点击打开、聚焦与空输入提示", async ({ page, app }) => {
    await page.goto(`${app.baseURL}/app/`, { waitUntil: "domcontentloaded" });
    await page.locator("#globalSearchBtn").click();
    await expect(page.locator(".global-search-dialog")).toBeVisible();
    await expect(page.locator("#globalSearchInput")).toBeFocused();
    const searchInput = page.locator("#globalSearchInput");
    await expect(searchInput).toHaveAttribute(
      "placeholder",
      "搜索合同号、租户/相对方名称或资产名",
    );
    await expect(searchInput).toHaveAttribute("aria-label", "搜索合同、租户/相对方、资产");
    await expect(page.locator(".global-search-dialog")).toContainText(
      "输入租户/相对方名称、合同号或资产名",
    );
    // 空关键词不发起任何列表请求。
    await page.waitForTimeout(350);
    expect(page.locator(".global-search-status")).toHaveCount(0);
  });

  test("快捷键唤起与负向用例", async ({ page, app }) => {
    await page.goto(`${app.baseURL}/app/`, { waitUntil: "domcontentloaded" });
    await page.locator('#tabs button[data-tab="contracts"]').click();
    await expect(page.locator("#view-contracts")).toHaveClass(/active/);
    for (const key of ["Control+k", "Meta+k", "/"]) {
      await page.keyboard.press(key);
      await expect(page.locator(".global-search-dialog")).toBeVisible();
      await expect(page.locator("#globalSearchInput")).toBeFocused();
      await page.keyboard.press("Escape");
      await expect(page.locator(".global-search-dialog")).toBeHidden();
    }
    // 输入态不触发；"/" 正常输入到当前控件。
    await page.locator("#contractSearch").focus();
    for (const key of ["Control+k", "Meta+k", "/"]) {
      await page.keyboard.press(key);
      await expect(page.locator(".global-search-dialog")).toBeHidden();
    }
    await expect(page.locator("#contractSearch")).toHaveValue("/");
    // 已有 ModalDialog 打开时不触发。
    await page.locator("#newContractBtn").click();
    const form = page.getByRole("dialog").filter({ hasText: "新建合同" });
    await expect(form).toBeVisible();
    for (const key of ["Control+k", "Meta+k", "/"]) {
      await page.keyboard.press(key);
      await expect(page.locator(".global-search-dialog")).toBeHidden();
    }
    await page.keyboard.press("Escape");
    await expect(form).toBeHidden();
    // 弹层已打开时重复快捷键 no-op，"/" 不输入搜索框。
    await page.locator("#globalSearchBtn").click();
    await expect(page.locator("#globalSearchInput")).toBeFocused();
    await page.keyboard.press("Control+k");
    await page.keyboard.press("Meta+k");
    await page.keyboard.press("/");
    await expect(page.locator(".global-search-dialog")).toHaveCount(1);
    await expect(page.locator("#globalSearchInput")).toHaveValue("");
    await page.keyboard.press("Escape");
    await expect(page.locator(".global-search-dialog")).toBeHidden();
    // PDF preview 打开时 Control+k 不触发全局搜索。
    await page.evaluate(() => {
      const overlay = document.createElement("div");
      overlay.className = "pdf-overlay";
      overlay.id = "e2ePdfOverlay";
      document.body.appendChild(overlay);
    });
    await page.keyboard.press("Control+k");
    await expect(page.locator(".global-search-dialog")).toBeHidden();
    await page.evaluate(() => document.querySelector("#e2ePdfOverlay")?.remove());
    expect(app.baseURL).toBeTruthy();
  });

  test("跨年度分组结果、可控加载态与空态", async ({ page, app }) => {
    const data = await seedGlobalSearchData(page, app.baseURL);
    await page.goto(`${app.baseURL}/app/`, { waitUntil: "domcontentloaded" });
    await page.locator("#globalSearchBtn").click();

    let releaseContracts: (() => void) | null = null;
    await page.route("**/app/api/v1/contracts?*", async (route: Route) => {
      await new Promise<void>((resolve) => {
        releaseContracts = resolve;
      });
      await route.continue();
    });
    const contractResponse = page.waitForResponse((response) => {
      const url = new URL(response.url());
      return (
        url.pathname === "/app/api/v1/contracts" &&
        url.searchParams.get("q") === data.keyword &&
        !url.searchParams.has("year") &&
        !url.searchParams.has("status")
      );
    });
    await page.locator("#globalSearchInput").fill(data.keyword);
    await expect(page.locator(".global-search-dialog")).toContainText("搜索中…");
    releaseContracts?.();
    await contractResponse;
    await page.unroute("**/app/api/v1/contracts?*");

    const dialog = page.locator(".global-search-dialog");
    const headings = await dialog.locator(".global-search-group h3").allTextContents();
    expect(headings).toEqual(["相对方", "合同", "资产"]);
    await expect(dialog.getByRole("button", { name: new RegExp(data.partyName) })).toBeVisible();
    await expect(dialog.getByRole("button", { name: new RegExp(data.contracts[0].no) })).toBeVisible();
    await expect(dialog.getByRole("button", { name: new RegExp(data.contracts[1].no) })).toBeVisible();
    await expect(dialog.getByRole("button", { name: new RegExp(data.assetName) })).toBeVisible();

    await page.locator("#globalSearchInput").fill("不存在的租户XYZ999");
    await expect(dialog).toContainText("没有匹配的合同/相对方/资产");
    await expect(dialog).toBeVisible();
  });

  test("三类结果跳转与显式高亮定位", async ({ page, app }) => {
    const data = await seedGlobalSearchData(page, app.baseURL);
    await page.goto(`${app.baseURL}/app/`, { waitUntil: "domcontentloaded" });
    const dialog = page.locator(".global-search-dialog");
    async function searchAndSelect(label: RegExp): Promise<void> {
      await page.locator("#globalSearchBtn").click();
      await page.locator("#globalSearchInput").fill(data.keyword);
      await expect(dialog.getByRole("button", { name: label })).toBeVisible();
      await dialog.getByRole("button", { name: label }).click();
      await expect(dialog).toBeHidden();
    }

    await searchAndSelect(new RegExp(data.partyName));
    await expect(page.locator("#view-parties")).toHaveClass(/active/);
    await expect(
      page.locator(`#partyTable tr[data-id="${data.partyId}"].located`),
    ).toBeVisible({ timeout: 5000 });

    await searchAndSelect(new RegExp(data.contracts[0].no));
    await expect(page.locator("#view-contracts")).toHaveClass(/active/);
    await expect(
      page.locator(`#contractTable tr[data-id="${data.contracts[0].id}"].located`),
    ).toBeVisible({ timeout: 5000 });

    await searchAndSelect(new RegExp(data.assetName));
    await expect(page.locator("#view-assets")).toHaveClass(/active/);
    await expect(
      page.locator(`#assetTable tr[data-id="${data.assetId}"].located`),
    ).toBeVisible({ timeout: 5000 });
  });

  test("定位失败提示", async ({ page, app }) => {
    const data = await seedGlobalSearchData(page, app.baseURL);
    await page.goto(`${app.baseURL}/app/`, { waitUntil: "domcontentloaded" });
    await page.locator("#globalSearchBtn").click();
    await page.locator("#globalSearchInput").fill(data.keyword);
    const dialog = page.locator(".global-search-dialog");
    const toast = page.locator("#toast");
    await expect(dialog.getByRole("button", { name: new RegExp(data.partyName) })).toBeVisible();
    await expect(
      dialog.getByRole("button", { name: new RegExp(data.orphanPartyName) }),
    ).toBeVisible();
    // 档案定位失败：点击结果前删除无合同引用的孤立档案，令 locateParty() 无法高亮该档案。
    const delOrphan = await page.request.delete(
      `${app.baseURL}/app/api/v1/parties/${data.orphanPartyId}`,
      { headers: API_HEADERS },
    );
    expect(delOrphan.ok()).toBeTruthy();
    await dialog.getByRole("button", { name: new RegExp(data.orphanPartyName) }).click();
    await expect(page.locator("#view-parties")).toHaveClass(/active/);
    await expect(toast).toHaveClass(/show/);
    await expect(toast).toHaveText("未找到对应的档案");
    await expect(toast).not.toContainText("相对方档案");
    // 错误 toast 6 秒后只隐藏、保留文案；等它退出后再触发合同定位失败。
    await expect(toast).not.toHaveClass(/show/);

    await page.locator("#globalSearchBtn").click();
    await page.locator("#globalSearchInput").fill(data.keyword);
    await expect(dialog.getByRole("button", { name: new RegExp(data.contracts[0].no) })).toBeVisible();
    // 点击结果前删除目标合同，令定位失败（相对方被合同引用，故以合同为目标）。
    const del = await page.request.delete(`${app.baseURL}/app/api/v1/contracts/${data.contracts[0].id}`, {
      headers: API_HEADERS,
    });
    expect(del.ok()).toBeTruthy();
    await dialog.getByRole("button", { name: new RegExp(data.contracts[0].no) }).click();
    await expect(page.locator("#view-contracts")).toHaveClass(/active/);
    await expect(toast).toHaveClass(/show/);
    await expect(toast).toHaveText("未找到对应的合同");
  });

  test("Escape 关闭与弹层互斥", async ({ page, app }) => {
    await page.goto(`${app.baseURL}/app/`, { waitUntil: "domcontentloaded" });
    await page.locator('#tabs button[data-tab="contracts"]').click();
    await page.locator("#newContractBtn").click();
    const form = page.getByRole("dialog").filter({ hasText: "新建合同" });
    await expect(form).toBeVisible();
    await page.keyboard.press("Control+k");
    await expect(page.locator(".global-search-dialog")).toBeHidden();
    await page.keyboard.press("Escape");
    await expect(form).toBeHidden();
    await expect(page.getByRole("dialog")).toHaveCount(0);

    await page.locator("#globalSearchBtn").click();
    await expect(page.locator(".global-search-dialog")).toBeVisible();
    await page.keyboard.press("Escape");
    await expect(page.locator(".global-search-dialog")).toBeHidden();
    await expect(page.getByRole("dialog")).toHaveCount(0);
  });

  test("失败、竞态与超限截断", async ({ page, app }) => {
    const data = await seedGlobalSearchData(page, app.baseURL);
    await page.goto(`${app.baseURL}/app/`, { waitUntil: "domcontentloaded" });
    await page.locator("#globalSearchBtn").click();
    await page.route("**/app/api/v1/parties?*", async (route) => {
      await route.fulfill({ status: 500, body: '{"error":{"code":"e","message":"boom"}}' });
    });
    await page.locator("#globalSearchInput").fill(data.keyword);
    const dialog = page.locator(".global-search-dialog");
    await expect(dialog.getByRole("button", { name: new RegExp(data.contracts[0].no) })).toBeVisible();
    await expect(dialog.getByRole("button", { name: new RegExp(data.assetName) })).toBeVisible();
    await expect(dialog.locator(".global-search-group").first()).toContainText("加载失败");
    await page.unroute("**/app/api/v1/parties?*");

    // 快速连续输入：最终仅展示最后一次关键词的结果。
    const miss = "GS-NOMATCH-ZZZZ";
    await page.locator("#globalSearchInput").fill(data.keyword.slice(0, 8));
    await page.locator("#globalSearchInput").fill(miss);
    await expect(dialog).toContainText("没有匹配的合同/相对方/资产");
    await expect(dialog).not.toContainText(data.contracts[0].no);

    // 构造 total > 8 的分组：截断提示基于 List.total。
    await page.route("**/app/api/v1/contracts?*", async (route) => {
      const url = new URL(route.request().url());
      const q = url.searchParams.get("q") ?? "";
      const items = Array.from({ length: 8 }, (_, index) => ({
        id: `trunc-${index}`,
        contract_no: `${q}-${index}`,
        year: 2026,
        title: `${q} 合同 ${index}`,
        status: "active",
        amount: 100,
        data: {},
        created_at: "2026-01-01T00:00:00Z",
        updated_at: "2026-01-01T00:00:00Z",
      }));
      await route.fulfill({
        status: 200,
        contentType: "application/json",
        body: JSON.stringify({ items, total: 23, limit: 500, offset: 0 }),
      });
    });
    await page.locator("#globalSearchInput").fill(data.keyword);
    const contractsGroup = dialog.locator(".global-search-group[aria-label='合同']");
    await expect(contractsGroup).toContainText("仅显示前 8 条，共 23 条，请细化关键词");
    await expect(contractsGroup.locator(".global-search-item")).toHaveCount(8);
    expect(app.baseURL).toBeTruthy();
  });
});
