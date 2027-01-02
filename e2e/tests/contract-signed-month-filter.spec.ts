// 合同台账「签订月份」筛选 E2E（issue #262）：独立 startApp({ seedDemo: true })
// 发布形态服务，每个用例独占数据目录与空闲端口，try/finally 回收。
// demo 种子含 DEMO-2026-001（2026-11-22）与 DEMO-2025-001（2025-01-05），
// 月份选项固定为「全部月份」+ 2026-11 + 2025-01（共 3 项）。
// 约定：显式选择年度，不依赖 current_year 巧合；selectOption/fill 均配响应
// 等待，随后用自动重试 expect 断言最终行/摘要/控件值。
import type { Page } from "@playwright/test";
import { expect, test } from "./support/app-fixture";
import { startApp, type AppHandle } from "./support/app";
import { gotoApp, switchToTab } from "./support/pagination-seed";

const CONTRACTS_PATH = "/app/api/v1/contracts";
const LEDGER_PATH = "/app/api/v1/excel/ledger";
const CONTRACT_NOS = "#contractTable .contract-no-link";

function skipExternal(): void {
  test.skip(
    Boolean(process.env.PLAYWRIGHT_BASE_URL?.trim()),
    "外部 PLAYWRIGHT_BASE_URL 模式不播种 demo",
  );
}

// 控件可见 ≠ 选项/摘要就绪：等全量月份快照落定（3 项）与摘要脱离 loaded=false 空串。
async function openContractsTab(page: Page, app: AppHandle): Promise<void> {
  await gotoApp(page, app);
  await switchToTab(page, "contracts");
  await expect(page.locator("#yearSelect")).toBeVisible();
  await expect(page.locator("#signedMonthFilter")).toBeVisible();
  await expect(page.locator("#signedMonthFilter option")).toHaveCount(3);
  await expect(page.locator("#contractSummary")).toContainText("共 ");
}

// 切年度：值未变时跳过；切「全部年度」(value "") 用自定义谓词（matchesListGet
// 只对 q 特殊处理空值，{ year: "" } 不等价于无 year）。
async function selectYearAndWait(page: Page, yearVal: string): Promise<void> {
  const current = await page.locator("#yearSelect").inputValue();
  if (current === yearVal) {
    return;
  }
  const respPromise = page.waitForResponse((resp) => {
    if (resp.request().method() !== "GET") return false;
    const u = new URL(resp.url());
    if (u.pathname !== CONTRACTS_PATH) return false;
    if (yearVal === "") return !u.searchParams.has("year");
    return u.searchParams.get("year") === yearVal;
  });
  await page.locator("#yearSelect").selectOption(yearVal);
  await respPromise;
}

// 切签订月份并返回本次列表请求 URL（空月份断言不含 signed_month 参数）。
async function selectMonthAndWait(page: Page, month: string): Promise<URL> {
  const respPromise = page.waitForResponse((resp) => {
    if (resp.request().method() !== "GET") return false;
    const u = new URL(resp.url());
    if (u.pathname !== CONTRACTS_PATH) return false;
    if (month === "") return !u.searchParams.has("signed_month");
    return u.searchParams.get("signed_month") === month;
  });
  await page.locator("#signedMonthFilter").selectOption(month);
  const resp = await respPromise;
  return new URL(resp.url());
}

function contractListResponse(page: Page, match: (u: URL) => boolean) {
  return page.waitForResponse((resp) => {
    if (resp.request().method() !== "GET") return false;
    const u = new URL(resp.url());
    return u.pathname === CONTRACTS_PATH && match(u);
  });
}

test.describe("合同台账签订月份筛选", () => {
  test("签订月份控件锚点、选 2026-11 筛选与切回全部月份恢复（①②、EX-001、EX-002）", async ({ page }) => {
    skipExternal();
    const app = await startApp({ seedDemo: true });
    try {
      await openContractsTab(page, app);
      await selectYearAndWait(page, "2026");
      await expect(page.locator(CONTRACT_NOS)).toHaveText(["DEMO-2026-001"]);
      await expect(page.locator("#contractSummary")).toContainText("2026 年度 · 共 1 份");

      const monthSelect = page.locator("#signedMonthFilter");
      await expect(monthSelect).toBeVisible();
      await expect(monthSelect).toHaveAttribute("aria-label", "签订月份");
      await expect(page.locator("label:has(#signedMonthFilter)")).toContainText("签订月份");

      const order = await page.evaluate(() => {
        const status = document.querySelector("#statusFilter");
        const month = document.querySelector("#signedMonthFilter");
        const exportBtn = document.querySelector("#exportLedgerBtn");
        if (!status || !month || !exportBtn) return null;
        return {
          statusBeforeMonth: Boolean(
            status.compareDocumentPosition(month) & Node.DOCUMENT_POSITION_FOLLOWING,
          ),
          monthBeforeExport: Boolean(
            month.compareDocumentPosition(exportBtn) & Node.DOCUMENT_POSITION_FOLLOWING,
          ),
        };
      });
      expect(order).toEqual({ statusBeforeMonth: true, monthBeforeExport: true });

      await expect(page.locator("#signedMonthFilter option")).toHaveCount(3);
      const options = await page
        .locator("#signedMonthFilter option")
        .evaluateAll((els) =>
          els.map((el) => ({
            value: (el as HTMLOptionElement).value,
            label: (el.textContent ?? "").trim(),
          })),
        );
      expect(options[0]).toEqual({ value: "", label: "全部月份" });
      expect(options.slice(1).map((o) => o.value)).toEqual(["2026-11", "2025-01"]);
      expect(options.slice(1).map((o) => o.label)).toEqual(["2026 年 11 月", "2025 年 1 月"]);
      await expect(monthSelect).toHaveValue("");
      await expect(page.locator("#contractSummary")).not.toContainText("签订月份：");

      // ① 选 2026-11：请求带 signed_month=2026-11，摘要追加签订月份。
      const selectedUrl = await selectMonthAndWait(page, "2026-11");
      expect(selectedUrl.searchParams.get("signed_month")).toBe("2026-11");
      await expect(page.locator(CONTRACT_NOS)).toHaveText(["DEMO-2026-001"]);
      await expect(page.locator("#contractSummary")).toContainText("· 签订月份：2026-11");
      await expect(page.locator("#contractSummary")).toContainText("共 1 份");

      // ② 切回全部月份：请求不含 signed_month，摘要恢复，年度切全部年度后 2 份。
      const clearedUrl = await selectMonthAndWait(page, "");
      expect(clearedUrl.searchParams.has("signed_month")).toBe(false);
      await expect(page.locator("#contractSummary")).not.toContainText("签订月份");
      await expect(page.locator(CONTRACT_NOS)).toHaveText(["DEMO-2026-001"]);
      await selectYearAndWait(page, "");
      await expect(page.locator(CONTRACT_NOS)).toHaveText(["DEMO-2026-001", "DEMO-2025-001"]);
    } finally {
      await app.stop();
    }
  });

  test("年度/状态/关键词组合筛选、跨年月份可选、搜索空态与既有 q 语义不回归（③部分、EX-003、EX-008）", async ({ page }) => {
    skipExternal();
    const app = await startApp({ seedDemo: true });
    try {
      await openContractsTab(page, app);
      await selectYearAndWait(page, "");
      await expect(page.locator(CONTRACT_NOS)).toHaveText(["DEMO-2026-001", "DEMO-2025-001"]);
      await expect(page.locator("#contractSummary")).toContainText("全部年度 · 共 2 份");

      // 全部年度 + 2026-11：请求同时带 signed_month=2026-11 且不带 year。
      const monthUrl = await selectMonthAndWait(page, "2026-11");
      expect(monthUrl.searchParams.get("signed_month")).toBe("2026-11");
      expect(monthUrl.searchParams.has("year")).toBe(false);
      await expect(page.locator(CONTRACT_NOS)).toHaveText(["DEMO-2026-001"]);

      // 叠加状态「生效」。
      const statusResp = contractListResponse(
        page,
        (u) => u.searchParams.get("status") === "active" && u.searchParams.get("signed_month") === "2026-11",
      );
      await page.locator("#statusFilter").selectOption("active");
      await statusResp;
      await expect(page.locator(CONTRACT_NOS)).toHaveText(["DEMO-2026-001"]);
      await expect(page.locator("#contractSummary")).toContainText("状态：生效");
      await expect(page.locator("#contractSummary")).toContainText("签订月份：2026-11");

      // EX-008：q 语义不变，搜索 signed_on 日期串 2026-11 仍为 0 条。
      await selectMonthAndWait(page, "");
      const clearStatusResp = contractListResponse(page, (u) => !u.searchParams.has("status"));
      await page.locator("#statusFilter").selectOption("");
      await clearStatusResp;
      await selectYearAndWait(page, "");
      const qResp = contractListResponse(page, (u) => u.searchParams.get("q") === "2026-11");
      await page.locator("#contractSearch").fill("2026-11");
      await qResp;
      await expect(page.locator("#contractSummary")).toContainText("共 0 份");
      await expect(page.locator("#contractSummary")).toContainText("搜索「2026-11」");
      await expect(page.locator('[data-contract-empty="search"]')).toBeVisible();
      const searchBox = page.locator("#contractSearch");
      await expect(searchBox).toHaveAttribute("placeholder", "搜索编号 / 名称 / 租户/相对方 / 资产");
      await expect(searchBox).toHaveAttribute("aria-label", "搜索合同编号 / 名称 / 租户/相对方 / 资产");
      const clearSearchResp = contractListResponse(
        page,
        (u) => !u.searchParams.has("q") || u.searchParams.get("q") === "",
      );
      await page.locator("#contractEmptyClearSearchBtn").click();
      await clearSearchResp;
      await expect(page.locator(CONTRACT_NOS)).toHaveText(["DEMO-2026-001", "DEMO-2025-001"]);

      // EX-003：搜索空态带月份说明且无清除月份按钮（按钮仅在筛选空态内）。
      await expect(page.locator("#yearSelect")).toHaveValue("");
      await expect(page.locator("#statusFilter")).toHaveValue("");
      await selectMonthAndWait(page, "2026-11");
      await expect(page.locator("#contractSummary")).toContainText("签订月份：2026-11");
      const missResp = contractListResponse(page, (u) => u.searchParams.get("q") === "绝不命中词");
      await page.locator("#contractSearch").fill("绝不命中词");
      await missResp;
      const searchEmpty = page.locator('[data-contract-empty="search"]');
      await expect(searchEmpty).toBeVisible();
      await expect(searchEmpty).toContainText("当前筛选：");
      await expect(searchEmpty).toContainText("签订月份：2026-11");
      await expect(
        page.locator('[data-contract-empty="search"] #contractEmptyClearSignedMonthBtn'),
      ).toHaveCount(0);
      const clearMissResp = contractListResponse(
        page,
        (u) => !u.searchParams.has("q") || u.searchParams.get("q") === "",
      );
      await page.locator("#contractEmptyClearSearchBtn").click();
      await clearMissResp;
      await expect(page.locator(CONTRACT_NOS)).toHaveText(["DEMO-2026-001"]);
    } finally {
      await app.stop();
    }
  });

  test("无匹配筛选空态与一键清空签订月份（③后半、EX-004、EX-005、US-2）", async ({ page }) => {
    skipExternal();
    const app = await startApp({ seedDemo: true });
    try {
      await openContractsTab(page, app);
      await selectYearAndWait(page, "2026");
      await expect(page.locator("#contractSummary")).toContainText("2026 年度 · 共 1 份");

      // 2025-01 在 2026 年度筛选下仍可选（选项来源为全量合同快照）。
      await expect(page.locator('#signedMonthFilter option[value="2025-01"]')).toHaveCount(1);
      const url = await selectMonthAndWait(page, "2025-01");
      expect(url.searchParams.get("year")).toBe("2026");
      expect(url.searchParams.get("signed_month")).toBe("2025-01");

      const filterEmpty = page.locator('[data-contract-empty="filter"]');
      await expect(filterEmpty).toBeVisible();
      await expect(filterEmpty).toContainText("没有符合当前筛选条件的合同。");
      await expect(filterEmpty).toContainText("当前筛选：2026 年度 · 签订月份：2025-01");
      await expect(filterEmpty).not.toContainText("还没有合同。可以新建");
      await expect(page.locator("#contractEmptyClearSignedMonthBtn")).toBeVisible();
      await expect(page.locator("#contractEmptyClearSignedMonthBtn")).toHaveText("清空签订月份筛选");
      await expect(page.locator("#contractEmptyShowAllYearsBtn")).toBeVisible();
      await expect(page.locator("#contractEmptyClearStatusBtn")).toHaveCount(0);

      // 仅月份+状态组合生效的筛选空态：demo 两份均 active，无法在「全部年度 +
      // 仅月份」构造无匹配，故用「全部年度 + 2025-01 + 已终止」触发（计划 O-6）。
      await selectYearAndWait(page, "");
      await expect(page.locator(CONTRACT_NOS)).toHaveText(["DEMO-2025-001"]);
      const termResp = contractListResponse(
        page,
        (u) => u.searchParams.get("status") === "terminated" && u.searchParams.get("signed_month") === "2025-01",
      );
      await page.locator("#statusFilter").selectOption("terminated");
      await termResp;
      await expect(filterEmpty).toContainText("当前筛选：状态：已终止 · 签订月份：2025-01");
      await expect(page.locator("#contractEmptyClearSignedMonthBtn")).toBeVisible();
      const clearTermResp = contractListResponse(
        page,
        (u) => !u.searchParams.has("signed_month") && u.searchParams.get("status") === "terminated",
      );
      await page.locator("#contractEmptyClearSignedMonthBtn").click();
      await clearTermResp;
      await expect(page.locator("#signedMonthFilter")).toHaveValue("");
      await expect(page.locator("#statusFilter")).toHaveValue("terminated");
      await expect(page.locator("#yearSelect")).toHaveValue("");
      const resetStatusResp = contractListResponse(
        page,
        (u) => !u.searchParams.has("status") && !u.searchParams.has("signed_month"),
      );
      await page.locator("#statusFilter").selectOption("");
      await resetStatusResp;
      await expect(page.locator(CONTRACT_NOS)).toHaveText(["DEMO-2026-001", "DEMO-2025-001"]);

      // EX-004 → EX-005：2026 年度 + 2025-01 筛选空态，一键清空仅清月份保留年度。
      await selectYearAndWait(page, "2026");
      await selectMonthAndWait(page, "2025-01");
      await expect(filterEmpty).toBeVisible();
      const clearYearResp = contractListResponse(
        page,
        (u) => !u.searchParams.has("signed_month") && u.searchParams.get("year") === "2026",
      );
      await page.locator("#contractEmptyClearSignedMonthBtn").click();
      await clearYearResp;
      await expect(page.locator("#signedMonthFilter")).toHaveValue("");
      await expect(page.locator("#yearSelect")).toHaveValue("2026");
      await expect(page.locator(CONTRACT_NOS)).toHaveText(["DEMO-2026-001"]);
      await expect(page.locator("#contractSummary")).not.toContainText("签订月份");
      await expect(page.locator("#contractEmptyClearSignedMonthBtn")).toHaveCount(0);
    } finally {
      await app.stop();
    }
  });

  test("导出台账请求携带 signed_month 且与列表同口径（④、EX-006、US-3）", async ({ page }) => {
    skipExternal();
    const app = await startApp({ seedDemo: true });
    try {
      await openContractsTab(page, app);
      await selectYearAndWait(page, "2026");
      await selectMonthAndWait(page, "2026-11");
      await expect(page.locator("#contractSummary")).toContainText("签订月份：2026-11");

      const exportReq = page.waitForRequest(
        (req) => req.method() === "GET" && new URL(req.url()).pathname === LEDGER_PATH,
      );
      await page.locator("#exportLedgerBtn").click();
      const exportUrl = new URL((await exportReq).url());
      expect(exportUrl.searchParams.get("signed_month")).toBe("2026-11");
      expect(exportUrl.searchParams.get("year")).toBe("2026");

      await selectMonthAndWait(page, "");
      const exportReqAll = page.waitForRequest(
        (req) => req.method() === "GET" && new URL(req.url()).pathname === LEDGER_PATH,
      );
      await page.locator("#exportLedgerBtn").click();
      const exportAllUrl = new URL((await exportReqAll).url());
      expect(exportAllUrl.searchParams.has("signed_month")).toBe(false);

      // 端到端真实 xlsx 核对：200、spreadsheetml、ZIP 魔数 PK。
      const resp = await page.request.get(`${app.baseURL}${LEDGER_PATH}?signed_month=2026-11`);
      expect(resp.ok()).toBeTruthy();
      expect(resp.headers()["content-type"] ?? "").toContain("spreadsheetml");
      const body = await resp.body();
      expect(body.length).toBeGreaterThan(0);
      expect(body.subarray(0, 2).toString()).toBe("PK");
    } finally {
      await app.stop();
    }
  });

  test("fetchFilteredContracts 透传 signed_month，模板批量生成与台账月份口径一致（R2①，AC-3）", async ({ page }) => {
    skipExternal();
    const app = await startApp({ seedDemo: true });
    try {
      await openContractsTab(page, app);
      await selectYearAndWait(page, "");
      await expect(page.locator(CONTRACT_NOS)).toHaveText(["DEMO-2026-001", "DEMO-2025-001"]);
      await selectMonthAndWait(page, "2026-11");
      await expect(page.locator("#signedMonthFilter")).toHaveValue("2026-11");
      await expect(page.locator(CONTRACT_NOS)).toHaveText(["DEMO-2026-001"]);

      const bridgeReqPromise = page.waitForRequest((req) => {
        if (req.method() !== "GET") return false;
        const u = new URL(req.url());
        return (
          u.pathname === CONTRACTS_PATH &&
          u.searchParams.get("limit") === "200" &&
          u.searchParams.get("signed_month") === "2026-11"
        );
      });
      const bridgedNos: string[] = await page.evaluate(async () => {
        const list = await window.__tengshouContracts?.fetchFilteredContracts?.();
        return (list ?? []).map((item) => item.contract_no ?? "");
      });
      await bridgeReqPromise;
      expect(bridgedNos).toEqual(["DEMO-2026-001"]);

      await selectMonthAndWait(page, "");
      const allNos: string[] = await page.evaluate(async () => {
        const list = await window.__tengshouContracts?.fetchFilteredContracts?.();
        return (list ?? []).map((item) => item.contract_no ?? "");
      });
      expect(allNos.slice().sort()).toEqual(["DEMO-2025-001", "DEMO-2026-001"]);
    } finally {
      await app.stop();
    }
  });

  test("locateContract 清空 signedMonth，全局搜索定位其他月份合同不误报未找到（R2②，AC-5/BR-6 兼容）", async ({ page }) => {
    skipExternal();
    const app = await startApp({ seedDemo: true });
    try {
      await openContractsTab(page, app);
      await selectYearAndWait(page, "");
      await selectMonthAndWait(page, "2026-11");
      await expect(page.locator("#signedMonthFilter")).toHaveValue("2026-11");
      await expect(page.locator(CONTRACT_NOS)).toHaveText(["DEMO-2026-001"]);

      await page.locator("#globalSearchBtn").click();
      const dialog = page.locator(".global-search-dialog");
      await expect(dialog).toBeVisible();
      await page.locator("#globalSearchInput").fill("DEMO-2025-001");
      const targetBtn = dialog.locator(
        'section.global-search-group[aria-label="合同"] button.global-search-item',
        { hasText: "DEMO-2025-001" },
      );
      await expect(targetBtn).toBeVisible();
      await targetBtn.click();

      await expect(dialog).toBeHidden();
      await expect(page.locator("#view-contracts")).toHaveClass(/active/);
      await expect(page.locator("#yearSelect")).toHaveValue("");
      await expect(page.locator("#signedMonthFilter")).toHaveValue("");
      const targetRow = page.locator("#contractTable tbody tr[data-id]", {
        hasText: "DEMO-2025-001",
      });
      await expect(targetRow).toHaveClass(/located/, { timeout: 5000 });
      await expect(targetRow.locator(".contract-no-link")).toHaveText("DEMO-2025-001");
      // #toast 常驻 DOM：失败提示会加 .show 并写入文案，用 not 断言而非 toBeHidden。
      await expect(page.locator("#toast")).not.toContainText("未找到对应的合同");
      await expect(page.locator("#toast")).not.toHaveClass(/show/);
    } finally {
      await app.stop();
    }
  });
});
