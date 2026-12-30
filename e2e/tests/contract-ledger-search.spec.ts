// 合同台账局部搜索（issue #239）用户路径 E2E 门禁：
// 可见入口/包装层/键盘可达 → 聚焦 → 真实键盘输入 → 命中或明确空态/年度说明；
// 摘要 pending 六态、在途门控、乱序响应与失败负向路径、全局搜索快捷键不回归。
//
// 每个用例独占 startApp()（全新临时数据目录 + 空闲端口，不播种 demo），在
// finally 中回收，避免 worker 共享 app 夹具的数据漂移；数据一律经真实
// /app/api/v1 接口预置，年份取自 bootstrap.current_year（不硬编码 2026）。
import type { Request } from "@playwright/test";
import { expect, test } from "./support/app-fixture";
import { startApp } from "./support/app";
import { makeStamp, matchesListGet, seedParty } from "./support/pagination-seed";
import {
  CONTRACTS_PATH,
  ROUTE_GLOB,
  blurActiveElement,
  clickCrossYearShowAllYearsAndWait,
  deferred,
  fetchCurrentYear,
  fillSearchAndWait,
  openSeededLedger,
  searchFromEntryAndWait,
  seedAnchorAndOpen,
  seedContractWithYear,
  seedHitAndPastTenant,
  twoFrames,
  waitRealtimeCatchUp,
} from "./support/contract-ledger-helpers";

test.describe("合同台账局部搜索（issue #239）", () => {
  test("点击入口/包装层/键盘可达 → 聚焦 → 真实键盘输入 → 命中", async ({ page }) => {
    const app = await startApp();
    try {
      const { Y, stamp, anchor } = await seedAnchorAndOpen(page, app, "SR");
      const tenantName = `E2E 搜索租户 ${stamp}`;
      const entry = page.locator("#contractSearchEntry");
      const input = page.locator("#contractSearch");
      await expect(entry).toBeVisible();
      const ariaLabel = await entry.getAttribute("aria-label");
      expect(ariaLabel ?? "", "#contractSearchEntry 应有非空 aria-label").not.toBe("");
      await expect(entry).toContainText("搜索");
      await expect(input).toHaveAttribute("id", "contractSearch");
      await expect(input).toHaveAttribute("type", "search");
      await expect(input).toHaveAttribute("placeholder", "搜索编号 / 名称 / 租户/相对方 / 资产");
      await expect(input).toHaveAttribute("aria-label", "搜索合同编号 / 名称 / 租户/相对方 / 资产");

      await blurActiveElement(page);
      await expect(input).not.toBeFocused();
      const unfocused = await input.evaluate((el) => {
        const style = getComputedStyle(el);
        return { borderColor: style.borderColor, boxShadow: style.boxShadow };
      });
      await entry.click();
      await expect(input).toBeFocused();
      const focused = await input.evaluate((el) => {
        const style = getComputedStyle(el);
        return { borderColor: style.borderColor, boxShadow: style.boxShadow };
      });
      expect(
        focused.borderColor !== unfocused.borderColor || focused.boxShadow !== unfocused.boxShadow,
        "聚焦后 borderColor/boxShadow 应与未聚焦态有差异",
      ).toBeTruthy();

      await blurActiveElement(page);
      await expect(input).not.toBeFocused();
      await page.locator(".contract-search").click({ position: { x: 1, y: 1 } });
      await expect(input).toBeFocused();

      await page.locator("#yearSelect").focus();
      await page.keyboard.press("Tab");
      await expect(entry).toBeFocused();
      await page.keyboard.press("Tab");
      await expect(input).toBeFocused();

      await entry.focus();
      await page.keyboard.press("Enter");
      await expect(input).toBeFocused();

      await blurActiveElement(page);
      await entry.focus();
      await page.keyboard.press("Space");
      await expect(input).toBeFocused();

      const responsePromise = page.waitForResponse((resp) =>
        matchesListGet(resp.url(), resp.request().method(), CONTRACTS_PATH, { q: tenantName }),
      );
      await input.focus();
      await page.keyboard.type(tenantName);
      const response = await responsePromise;
      const summary = page.locator("#contractSummary");
      await expect(summary).toContainText(`搜索「${tenantName}」`);
      await expect(summary).toContainText("共 1 份");
      await expect(anchor).toBeVisible();
      const url = new URL(response.url());
      expect(url.searchParams.get("q")).toBe(tenantName);
      expect(url.searchParams.get("year")).toBe(String(Y));
    } finally {
      await app.stop();
    }
  });

  test("防抖中「正在搜索」显式等待 + 防抖窗口内清空零请求 + 已生效清空 1 次无 q 请求", async ({
    page,
  }) => {
    const app = await startApp();
    const listRequests: string[] = [];
    const onRequest = (request: Request): void => {
      if (matchesListGet(request.url(), request.method(), CONTRACTS_PATH)) {
        listRequests.push(request.url());
      }
    };
    try {
      const { stamp } = await seedAnchorAndOpen(page, app, "DB");
      await waitRealtimeCatchUp(page);
      page.on("request", onRequest);
      const kw1 = `防抖关键词${stamp}`;
      const input = page.locator("#contractSearch");
      const summary = page.locator("#contractSummary");

      // ① 防抖窗口内清空：单次 evaluate 内两次 input 派发，只等微任务（不等帧，
      // 避免慢机下一帧超过 250ms），并先在页面内确认「正在搜索」已渲染再清空。
      // 不得用两次 fill() 抢 250ms 防抖窗口（慢机/WebKit 下会先触发一次请求）。
      const pendingText = await page.evaluate(async (keyword) => {
        const el = document.querySelector<HTMLInputElement>("#contractSearch");
        if (!el) throw new Error("missing #contractSearch");
        el.value = keyword;
        el.dispatchEvent(new Event("input", { bubbles: true }));
        await Promise.resolve();
        await Promise.resolve();
        const text = document.querySelector("#contractSummary")?.textContent ?? "";
        el.value = "";
        el.dispatchEvent(new Event("input", { bubbles: true }));
        await Promise.resolve();
        await Promise.resolve();
        return text;
      }, kw1);
      expect(pendingText).toContain(`正在搜索：${kw1}…`);
      await page.waitForTimeout(400);
      expect(listRequests.length, "防抖窗口内清空不应发出列表请求").toBe(0);
      await expect(input).toHaveValue("");
      await expect(summary).not.toContainText("搜索");
      await expect(summary).not.toContainText("正在搜索");
      await expect(summary).not.toContainText("搜索中");

      // ② 防抖中「正在搜索：…」显式等待：真实输入 250ms 后就生效，慢机下无法
      // 稳定轮询捕捉防抖窗口，故合成 input 并在页面内显式等 DOM 刷新。
      const kw1Response = page.waitForResponse((resp) =>
        matchesListGet(resp.url(), resp.request().method(), CONTRACTS_PATH, { q: kw1 }),
      );
      const { summaryText, noticeShown } = await page.evaluate(async (keyword) => {
        const el = document.querySelector<HTMLInputElement>("#contractSearch");
        if (!el) throw new Error("missing #contractSearch");
        el.value = keyword;
        el.dispatchEvent(new Event("input", { bubbles: true }));
        await Promise.resolve();
        await Promise.resolve();
        const noticeShown = document.querySelector("#contractCrossYearNotice") !== null;
        await new Promise<void>((resolve) => requestAnimationFrame(() => resolve()));
        return { summaryText: document.querySelector("#contractSummary")?.textContent ?? "", noticeShown };
      }, kw1);
      expect(summaryText).toContain(`正在搜索：${kw1}…`);
      expect(summaryText).not.toContain(`搜索「${kw1}」`);
      expect(noticeShown, "防抖 pending 期间不应提前显示跨年提示").toBe(false);
      await expect(input).toHaveValue(kw1);
      await kw1Response;
      await expect(summary).toContainText(`搜索「${kw1}」`);
      await expect(summary).not.toContainText("搜索中…");

      // ④ 尾随空格早退（必须在 ③ 清空之前）：next === activeQuery，不发请求、
      // 不触碰在途状态；防抖中 abc → abcd → abc 也走同一早退分支。
      listRequests.length = 0;
      await page.evaluate(async (keyword) => {
        const el = document.querySelector<HTMLInputElement>("#contractSearch");
        if (!el) throw new Error("missing #contractSearch");
        el.value = `${keyword} `;
        el.dispatchEvent(new Event("input", { bubbles: true }));
        await Promise.resolve();
        await Promise.resolve();
        await new Promise<void>((resolve) => requestAnimationFrame(() => resolve()));
      }, kw1);
      await page.waitForTimeout(400);
      expect(listRequests.length, "尾随空格早退不应发出列表请求").toBe(0);
      await expect(summary).toContainText(`搜索「${kw1}」`);
      await expect(summary).not.toContainText("正在搜索");
      await expect(summary).not.toContainText("搜索中…");

      // ③ 已生效后清空：立即清空 activeQuery 并恰好发 1 次无 q 的列表 GET。
      listRequests.length = 0;
      const clearResponse = page.waitForResponse((resp) =>
        matchesListGet(resp.url(), resp.request().method(), CONTRACTS_PATH, { q: "" }),
      );
      await page.locator("#contractSearch").fill("");
      await clearResponse;
      await twoFrames(page);
      await expect(input).toHaveValue("");
      await expect(summary).not.toContainText("搜索");
      expect(
        listRequests.filter((url) => matchesListGet(url, "GET", CONTRACTS_PATH, { q: "" })).length,
        "已生效后清空应恰好产生 1 次无 q 列表 GET",
      ).toBe(1);
    } finally {
      page.off("request", onRequest);
      await app.stop();
    }
  });

  test("在途门控「搜索中…」确定性验证", async ({ page }) => {
    const app = await startApp();
    const gate = deferred();
    let routed = false;
    try {
      const { stamp } = await seedAnchorAndOpen(page, app, "IN");
      const kw = `在途关键词${stamp}`;
      const intercepted = deferred();
      await page.route(ROUTE_GLOB, async (route) => {
        const request = route.request();
        const url = new URL(request.url());
        if (
          request.method() === "GET" && url.pathname === CONTRACTS_PATH &&
          url.searchParams.get("q") === kw
        ) {
          intercepted.resolve();
          await gate.promise;
        }
        await route.continue();
      });
      routed = true;

      const responsePromise = page.waitForResponse((resp) =>
        matchesListGet(resp.url(), resp.request().method(), CONTRACTS_PATH, { q: kw }),
      );
      await page.locator("#contractSearch").fill(kw);
      await intercepted.promise;
      const summary = page.locator("#contractSummary");
      await expect(summary).toContainText(`搜索「${kw}」`);
      await expect(summary).toContainText("搜索中…");
      await expect(summary).not.toContainText("正在搜索");
      await expect(page.locator("#contractSearch")).toHaveValue(kw);
      gate.resolve();
      await responsePromise;
      await expect(summary).not.toContainText("搜索中…");
      await expect(summary).toContainText(`搜索「${kw}」`);
    } finally {
      gate.resolve();
      if (routed) await page.unroute(ROUTE_GLOB);
      await app.stop();
    }
  });

  test("无匹配空态含搜索词并可清空", async ({ page }) => {
    const app = await startApp();
    try {
      const { Y, stamp, anchor } = await seedAnchorAndOpen(page, app, "NM");
      const keyword = `无匹配关键${stamp}`;
      const summary = page.locator("#contractSummary");
      const searchResponse = page.waitForResponse((resp) =>
        matchesListGet(resp.url(), resp.request().method(), CONTRACTS_PATH, { q: keyword }),
      );
      await page.locator("#contractSearchEntry").click();
      await expect(page.locator("#contractSearch")).toBeFocused();
      await page.keyboard.type(keyword);
      await searchResponse;
      await expect(summary).toContainText(`搜索「${keyword}」`);
      await expect(summary).toContainText("共 0 份");
      const emptySearch = page.locator('[data-contract-empty="search"]');
      await expect(emptySearch).toBeVisible();
      await expect(emptySearch).toContainText(`没有找到与「${keyword}」匹配的合同`);
      await expect(emptySearch).toContainText(`当前仅显示 ${Y} 年度`);
      await expect(page.locator("#contractTable td.empty")).not.toContainText("还没有合同。可以新建");
      await expect(page.locator("#contractEmptyShowAllYearsBtn")).toBeVisible();
      await expect(page.locator("#contractEmptyClearSearchBtn")).toBeVisible();

      const clearResponse = page.waitForResponse((resp) =>
        matchesListGet(resp.url(), resp.request().method(), CONTRACTS_PATH, { q: "" }),
      );
      await page.locator("#contractEmptyClearSearchBtn").click();
      await clearResponse;
      await expect(page.locator("#contractSearch")).toHaveValue("");
      await expect(summary).not.toContainText("搜索");
      await expect(emptySearch).toBeHidden();
      await expect(anchor).toBeVisible();
    } finally {
      await app.stop();
    }
  });

  test("跨年过滤说明与「全部年度」出口", async ({ page }) => {
    const app = await startApp();
    try {
      const Y = await fetchCurrentYear(page, app);
      const stamp = makeStamp("CY");
      const anchorParty = await seedParty(page, app, `E2E 当年租户 ${stamp}`, `CUR-${stamp}`);
      const anchorId = await seedContractWithYear(page, app, {
        contractNo: `CUR-${stamp}-${Y}`, partyBID: anchorParty, year: Y,
      });
      const crossName = `E2E 跨年租户 ${stamp}`;
      const crossParty = await seedParty(page, app, crossName, `CROSS-${stamp}`);
      const crossId = await seedContractWithYear(page, app, {
        contractNo: `CROSS-${stamp}-${Y - 1}`, partyBID: crossParty, year: Y - 1,
      });
      await openSeededLedger(page, app, page.locator(`#contractTable tr[data-id="${anchorId}"]`));
      await expect(page.locator("#yearSelect")).toHaveValue(String(Y));

      const kw = crossName;
      const summary = page.locator("#contractSummary");
      const searchResponse = page.waitForResponse((resp) =>
        matchesListGet(resp.url(), resp.request().method(), CONTRACTS_PATH, { q: kw, year: String(Y) }),
      );
      await page.locator("#contractSearchEntry").click();
      await page.keyboard.type(kw);
      await searchResponse;
      await expect(summary).toContainText(`搜索「${kw}」`);
      await expect(summary).toContainText("共 0 份");
      const emptySearch = page.locator('[data-contract-empty="search"]');
      await expect(emptySearch).toBeVisible();
      await expect(emptySearch).toContainText(kw);
      await expect(emptySearch).toContainText(`当前仅显示 ${Y} 年度`);
      await expect(emptySearch).toContainText(`当前筛选：${Y} 年度`);
      await expect(page.locator("#contractEmptyShowAllYearsBtn")).toBeVisible();
      await expect(page.locator("#contractEmptyClearSearchBtn")).toBeVisible();
      await expect(page.locator("#contractCrossYearNotice")).toHaveCount(0);

      // 禁止写 { year: "" }：matchesListGet 只对 q 特判缺省，year 缺失为 null。
      const allYearsResponse = page.waitForResponse(
        (resp) =>
          matchesListGet(resp.url(), resp.request().method(), CONTRACTS_PATH, { q: kw }) &&
          !new URL(resp.url()).searchParams.has("year"),
      );
      await page.locator("#contractEmptyShowAllYearsBtn").click();
      await allYearsResponse;
      await expect(page.locator("#yearSelect")).toHaveValue("");
      await expect(summary).toContainText("全部年度");
      await expect(summary).toContainText(`搜索「${kw}」`);
      await expect(summary).toContainText("共 1 份");
      await expect(page.locator(`#contractTable tr[data-id="${crossId}"]`)).toBeVisible();
    } finally {
      await app.stop();
    }
  });

  test("年度 + 状态筛选无结果空态", async ({ page }) => {
    const app = await startApp();
    try {
      const { Y, anchor } = await seedAnchorAndOpen(page, app, "FS");
      const statusResponse = page.waitForResponse((resp) =>
        matchesListGet(resp.url(), resp.request().method(), CONTRACTS_PATH, {
          year: String(Y), status: "terminated",
        }),
      );
      await page.locator("#statusFilter").selectOption("terminated");
      await statusResponse;
      const emptyFilter = page.locator('[data-contract-empty="filter"]');
      await expect(emptyFilter).toBeVisible();
      await expect(emptyFilter).toContainText("没有符合当前筛选条件的合同");
      await expect(emptyFilter).toContainText(`当前筛选：${Y} 年度 · 状态：已终止`);
      await expect(page.locator("#contractTable td.empty")).not.toContainText("还没有合同。可以新建");
      await expect(page.locator("#contractEmptyShowAllYearsBtn")).toBeVisible();
      await expect(page.locator("#contractEmptyClearStatusBtn")).toBeVisible();

      const clearStatusResponse = page.waitForResponse((resp) =>
        matchesListGet(resp.url(), resp.request().method(), CONTRACTS_PATH, { year: String(Y) }),
      );
      await page.locator("#contractEmptyClearStatusBtn").click();
      await clearStatusResponse;
      await expect(page.locator("#statusFilter")).toHaveValue("");
      await expect(anchor).toBeVisible();
    } finally {
      await app.stop();
    }
  });

  test("全新空库仍显示「还没有合同…」", async ({ page }) => {
    const app = await startApp();
    try {
      // 全新数据目录在 bootstrap 返回后会自动切到 onboarding：先等 bootstrap
      // 落定（#meta 出现「相对方」）再切 contracts，避免被自动切页覆盖。
      await page.goto(`${app.baseURL}/app/`, { waitUntil: "domcontentloaded" });
      await expect(page.locator("#meta")).toContainText("相对方", { timeout: 15_000 });
      await page.locator('#tabs button[data-tab="contracts"]').click();
      await expect(page.locator("#view-contracts")).toHaveClass(/active/);

      const empty = page.locator("#contractTable td.empty");
      await expect(empty).toBeVisible();
      await expect(empty).toContainText("还没有合同。可以新建，或下载 Excel 模板填写后导入。");
      await expect(page.locator('[data-contract-empty="search"]')).toHaveCount(0);
      await expect(page.locator('[data-contract-empty="filter"]')).toHaveCount(0);
      await expect(page.locator("#contractSummary")).toContainText("全部年度");
      await expect(page.locator("#contractSummary")).toContainText("共 0 份");
      const Y = await fetchCurrentYear(page, app);
      const summary = page.locator("#contractSummary");
      await page.locator("#yearSelect").selectOption(String(Y));
      await expect(summary).toContainText(`${Y} 年度`);
      await expect(summary).toContainText("共 0 份");
      await expect(summary).not.toContainText("全部年度共");
      await page.locator("#yearSelect").selectOption("");
      await expect(summary).toContainText("全部年度");
      await expect(summary).toContainText("共 0 份");
      await expect(summary).not.toContainText("全部年度共");
    } finally {
      await app.stop();
    }
  });

  test("乱序响应竞态与请求失败负向路径", async ({ page }) => {
    const app = await startApp();
    const gateA = deferred();
    const gateB = deferred();
    let routed = false;
    try {
      const Y = await fetchCurrentYear(page, app);
      const stamp = makeStamp("RC");
      const kwA = `竞态甲${stamp}`;
      const kwB = `竞态乙${stamp}`;
      const partyA = await seedParty(page, app, `E2E ${kwA} 租户`, `RACE-A-${stamp}`);
      const contractA = await seedContractWithYear(page, app, {
        contractNo: `RACE-A-${stamp}-${Y}`, partyBID: partyA, year: Y, title: `竞态甲合同 ${stamp}`,
      });
      const partyB = await seedParty(page, app, `E2E ${kwB} 租户`, `RACE-B-${stamp}`);
      const contractB = await seedContractWithYear(page, app, {
        contractNo: `RACE-B-${stamp}-${Y}`, partyBID: partyB, year: Y, title: `竞态乙合同 ${stamp}`,
      });
      await openSeededLedger(page, app, page.locator(`#contractTable tr[data-id="${contractA}"]`));
      await expect(page.locator(`#contractTable tr[data-id="${contractB}"]`)).toBeVisible();

      const interceptedA = deferred();
      const interceptedB = deferred();
      await page.route(ROUTE_GLOB, async (route) => {
        const request = route.request();
        const url = new URL(request.url());
        if (request.method() === "GET" && url.pathname === CONTRACTS_PATH) {
          const q = url.searchParams.get("q");
          if (q === kwA) { interceptedA.resolve(); await gateA.promise; }
          else if (q === kwB) { interceptedB.resolve(); await gateB.promise; }
        }
        await route.continue();
      });
      routed = true;

      const summary = page.locator("#contractSummary");
      const respAPromise = page.waitForResponse((resp) =>
        matchesListGet(resp.url(), resp.request().method(), CONTRACTS_PATH, { q: kwA }),
      );
      await page.locator("#contractSearch").fill(kwA);
      await interceptedA.promise;
      await expect(summary).toContainText(`搜索「${kwA}」`);
      await expect(summary).toContainText("搜索中…");

      const respBPromise = page.waitForResponse((resp) =>
        matchesListGet(resp.url(), resp.request().method(), CONTRACTS_PATH, { q: kwB }),
      );
      await page.locator("#contractSearch").fill(kwB);
      await interceptedB.promise;
      await expect(summary).toContainText(`搜索「${kwB}」`);
      await expect(summary).toContainText("搜索中…");
      await expect(summary).not.toContainText(`搜索「${kwA}」`);

      // 先放行 A（过期请求）：loadSeq 丢弃它且不清在途 pending。
      gateA.resolve();
      await respAPromise;
      await twoFrames(page);
      await expect(summary).toContainText(`搜索「${kwB}」`);
      await expect(summary).toContainText("搜索中…");
      await expect(summary).not.toContainText(`搜索「${kwA}」`);

      gateB.resolve();
      await respBPromise;
      await expect(summary).not.toContainText("搜索中…");
      await expect(summary).toContainText(`搜索「${kwB}」`);
      await expect(summary).toContainText("共 1 份");
      await expect(page.locator("#contractTable tr[data-id]")).toHaveCount(1);
      await expect(page.locator(`#contractTable tr[data-id="${contractB}"]`)).toBeVisible();
      await expect(page.locator(`#contractTable tr[data-id="${contractA}"]`)).toHaveCount(0);

      // 请求失败负向路径：先卸载竞态路由，再安装 500 路由（避免同 glob 两条路由叠加）。
      await page.unroute(ROUTE_GLOB);
      routed = false;
      const kwFail = `失败关键${stamp}`;
      await page.route(ROUTE_GLOB, async (route) => {
        const request = route.request();
        const url = new URL(request.url());
        if (
          request.method() === "GET" && url.pathname === CONTRACTS_PATH &&
          url.searchParams.get("q") === kwFail
        ) {
          await route.fulfill({
            status: 500,
            contentType: "application/json",
            body: '{"error":{"code":"e","message":"boom"}}',
          });
          return;
        }
        await route.continue();
      });
      routed = true;

      const failRespPromise = page.waitForResponse((resp) =>
        matchesListGet(resp.url(), resp.request().method(), CONTRACTS_PATH, { q: kwFail }),
      );
      await page.locator("#contractSearch").fill(kwFail);
      await failRespPromise;
      await expect(page.locator("#toast.show")).toContainText("boom");
      await expect(summary).toContainText(`搜索「${kwFail}」`);
      await expect(summary).not.toContainText("搜索中…");
      await expect(page.locator("#contractSearch")).toHaveValue(kwFail);
    } finally {
      gateA.resolve();
      gateB.resolve();
      if (routed) await page.unroute(ROUTE_GLOB);
      await app.stop();
    }
  });

  test("全局搜索与快捷键不回归", async ({ page }) => {
    const app = await startApp();
    try {
      await seedAnchorAndOpen(page, app, "GS");
      await page.locator("#contractSearch").focus();
      for (const key of ["Control+k", "Meta+k", "/"]) {
        await page.keyboard.press(key);
        await expect(page.locator(".global-search-dialog")).toBeHidden();
      }
      await expect(page.locator("#contractSearch")).toHaveValue("/");

      await page.locator("#globalSearchBtn").click();
      await expect(page.locator(".global-search-dialog")).toBeVisible();
      await page.keyboard.press("Escape");
      await expect(page.locator(".global-search-dialog")).toBeHidden();
    } finally {
      await app.stop();
    }
  });

  test("当年命中时的跨年提示与「全部年度」出口", async ({ page }) => {
    const app = await startApp();
    try {
      const { Y, tenantName, hitRow, pastRow } = await seedHitAndPastTenant(page, app);
      await openSeededLedger(page, app, hitRow);
      await expect(page.locator("#yearSelect")).toHaveValue(String(Y));
      await waitRealtimeCatchUp(page);

      const meta = page.locator("#meta");
      const summary = page.locator("#contractSummary");
      const notice = page.locator("#contractCrossYearNotice");
      const showAllBtn = page.locator("#contractCrossYearShowAllYearsBtn");
      await expect(meta).toContainText("合同 2 份（全部年度）");
      await expect(summary).toContainText(`${Y} 年度`);
      await expect(summary).toContainText("共 1 份");
      await expect(summary).toContainText("全部年度共 2 份");
      await expect(notice).toHaveCount(0);

      await searchFromEntryAndWait(page, tenantName, { q: tenantName, year: String(Y) });
      await expect(summary).toContainText(`搜索「${tenantName}」`);
      await expect(summary).toContainText("共 1 份");
      await expect(summary).toContainText("全部年度共 2 份");
      await expect(hitRow).toBeVisible();
      await expect(pastRow).toHaveCount(0);
      await expect(notice).toBeVisible();
      await expect(notice).toContainText(`当前仅显示 ${Y} 年度`);
      await expect(notice).toContainText("其他年度的合同未参与本次搜索");
      await expect(showAllBtn).toBeVisible();
      await expect(page.locator("#contractEmptyShowAllYearsBtn")).toHaveCount(0);
      await page.setViewportSize({ width: 900, height: 960 });
      await expect(notice).toBeVisible();
      expect(
        await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth),
        "900px 视口不应出现页面级横向溢出",
      ).toBeLessThanOrEqual(0);
      await page.setViewportSize({ width: 1440, height: 960 });

      await fillSearchAndWait(page, "", { q: "", year: String(Y) });
      await expect(summary).not.toContainText("搜索");
      await expect(notice).toHaveCount(0);
      await expect(hitRow).toBeVisible();
      await expect(pastRow).toHaveCount(0);

      await fillSearchAndWait(page, tenantName, { q: tenantName, year: String(Y) });
      await expect(notice).toBeVisible();
      await expect(showAllBtn).toBeVisible();

      await clickCrossYearShowAllYearsAndWait(page, tenantName);
      await expect(page.locator("#yearSelect")).toHaveValue("");
      await expect(summary).toContainText("全部年度");
      await expect(summary).toContainText(`搜索「${tenantName}」`);
      await expect(summary).toContainText("共 2 份");
      await expect(summary).not.toContainText("全部年度共");
      await expect(notice).toHaveCount(0);
      await expect(hitRow).toBeVisible();
      await expect(pastRow).toBeVisible();
    } finally {
      await app.stop();
    }
  });
});
