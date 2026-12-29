// 履约看板（S5 / REQ-009 DASH-1～DASH-7）：三维短徽标、剩余天数数值列、
// 三组多选筛选与「已到期仍欠款」快捷预设、阈值联动、汇总卡、行点击打开
// 合同、归档合同默认不出现。
//
// 业务口径：看板只展示生效/终止（未归档）合同；租期状态按可调阈值派生
// （今天与阈值当天都算「即将到期」），收款状态只统计租金净额；汇总卡在
// 轴过滤之前计数，勾选某一维度不改变其它维度的数字。用例独占数据目录
// （startApp），汇总卡才能精确断言。
import { startApp } from "./support/app";
import { expect, test } from "./support/app-fixture";
import type { Locator } from "@playwright/test";
import {
  API_HEADERS,
  dashboardControls,
  expectPresetCardsPressed,
  expectThresholdKept,
  openDashboard,
  row,
  seedAsset,
  seedContract,
  seedFilterFixtures,
  seedPayment,
  seedTenant,
  setDashboardThreshold,
  summaryCard,
  utcDay,
} from "./support/dashboard-seed";
import { trackConsoleErrors } from "./support/ui";

test.describe("履约看板", () => {
  test("三维状态、筛选、阈值与打开合同", async ({ page }) => {
    const app = await startApp();
    try {
      const consoleErrors = trackConsoleErrors(page);
      const stamp = Date.now().toString(36);
      const tenantID = await seedTenant(page, app, `E2E 看板租户 ${stamp}`);
      const year = new Date().getFullYear();
      const base = {
        party_b_id: tenantID,
        year,
        status: "active",
        title: `E2E 看板合同 ${stamp}`,
        amount: 1000,
        data: {},
      };

      // 已到期+部分收（待续签+待收款） / 已到期+已收齐（待续签） /
      // 即将到期+已收齐（无） / 即将到期+部分收（待收款） / 已终止+未收。
      const expiredPartial = await seedContract(page, app, {
        ...base, title: `E2E 看板·已到期部分收 ${stamp}`, amount: 1000, lease_end: utcDay(-10),
      });
      await seedPayment(page, app, expiredPartial.id, 400);
      const expiredPaid = await seedContract(page, app, {
        ...base, title: `E2E 看板·已到期已收齐 ${stamp}`, amount: 500, lease_end: utcDay(-20),
      });
      await seedPayment(page, app, expiredPaid.id, 500);
      const expiringPaid = await seedContract(page, app, {
        ...base, title: `E2E 看板·即将到期已收齐 ${stamp}`, amount: 800, lease_end: utcDay(10),
      });
      await seedPayment(page, app, expiringPaid.id, 800);
      const expiringPartial = await seedContract(page, app, {
        ...base, title: `E2E 看板·即将到期部分收 ${stamp}`, amount: 600, lease_end: utcDay(5),
      });
      await seedPayment(page, app, expiringPartial.id, 100);
      const terminatedDebt = await seedContract(page, app, {
        ...base, title: `E2E 看板·已终止欠款 ${stamp}`, amount: 600,
      });
      const terminate = await page.request.post(
        `${app.baseURL}/app/api/v1/contracts/${terminatedDebt.id}/terminate`,
        { headers: API_HEADERS, data: { terminated_on: utcDay(0), reason: "early" } },
      );
      expect(terminate.ok(), `终止合同失败：${await terminate.text()}`).toBeTruthy();
      // 归档合同默认不出现。
      const archived = await seedContract(page, app, {
        ...base, title: `E2E 看板·归档 ${stamp}`, amount: 100, lease_end: utcDay(3), status: "归档",
      });

      const row = (id: string): Locator => page.locator(`#dashboardTable tr[data-id="${id}"]`);
      const summaryCard = (group: string, key: string): Locator =>
        page.locator(`#dashboardSummary [data-group="${group}"] button[data-${group}-state="${key}"]`);

      async function openDashboard(): Promise<void> {
        await page.goto(`${app.baseURL}/app/`, { waitUntil: "domcontentloaded" });
        // 等 bootstrap 落定（全新数据目录会自动切到新手引导，避免点击被覆盖）。
        await expect(page.locator("#meta")).toContainText("相对方", { timeout: 15_000 });
        await page.locator('#tabs button[data-tab="dashboard"]').click();
        await expect(page.locator("#view-dashboard")).toHaveClass(/active/);
        await expect(page.locator("#dashboardTable")).toBeVisible();
      }

      await openDashboard();

      await test.step("汇总卡按三维分组计数，金额与明细一致", async () => {
        await expect(page.locator("#dashboardTotal")).toHaveText("共 5 份合同");
        // 租期：即将到期 2、已到期未续签 2、已终止 1、履行中 0。
        await expect(summaryCard("lease", "expiring").locator(".perf-card-count")).toHaveText("2");
        await expect(summaryCard("lease", "expired").locator(".perf-card-count")).toHaveText("2");
        await expect(summaryCard("lease", "terminated").locator(".perf-card-count")).toHaveText("1");
        await expect(summaryCard("lease", "performing").locator(".perf-card-count")).toHaveText("0");
        // 收款：未收 1、部分收 2、已收齐 2、多收应退 0。
        await expect(summaryCard("payment", "unpaid").locator(".perf-card-count")).toHaveText("1");
        await expect(summaryCard("payment", "partial").locator(".perf-card-count")).toHaveText("2");
        await expect(summaryCard("payment", "paid").locator(".perf-card-count")).toHaveText("2");
        // 待办：待续签+待收款 1、待收款 2、待续签 1、无 1。
        await expect(summaryCard("action", "renew_and_collect").locator(".perf-card-count")).toHaveText("1");
        await expect(summaryCard("action", "collect").locator(".perf-card-count")).toHaveText("2");
        await expect(summaryCard("action", "renew").locator(".perf-card-count")).toHaveText("1");
        await expect(summaryCard("action", "none").locator(".perf-card-count")).toHaveText("1");
        // 金额：合同应收 3,500 / 到期应收 3,500（手工合同）/ 已收 1,800 / 本月实收 1,800 /
        // 欠款 1,700 / 预收 0；押金与在租月租金为 0。
        const amounts = page.locator('#dashboardSummary [data-group="amounts"]');
        await expect(amounts.locator('[data-amount="receivable"] b')).toHaveText("¥3,500.00");
        await expect(amounts.locator('[data-amount="due-receivable"] b')).toHaveText("¥3,500.00");
        await expect(amounts.locator('[data-amount="received"] b')).toHaveText("¥1,800.00");
        await expect(amounts.locator('[data-amount="month-received"] b')).toHaveText("¥1,800.00");
        await expect(amounts.locator('[data-amount="outstanding"] b')).toHaveText("¥1,700.00");
        await expect(amounts.locator('[data-amount="prepaid"] b')).toHaveText("¥0.00");
        await expect(amounts.locator('[data-amount="deposit-received"] b')).toHaveText("¥0.00");
        await expect(amounts.locator('[data-amount="rented-monthly-rent"] b')).toHaveText("¥0.00");
      });

      await test.step("三维短徽标与倒计时数值列：颜色按紧急度渐进", async () => {
        await expect(page.locator("#dashboardTable tbody tr")).toHaveCount(5);
        await expect(row(archived.id)).toHaveCount(0);

        const first = row(expiredPartial.id);
        await expect(first.locator(".perf-badge.lease")).toHaveText("已到期未续签");
        await expect(first.locator(".perf-badge.lease")).toHaveClass(/danger/);
        await expect(first.locator(".perf-badge.payment")).toHaveText("部分收");
        await expect(first.locator(".perf-badge.payment")).toHaveClass(/warn/);
        await expect(first.locator(".perf-badge.action")).toHaveText("待续签+待收款");
        await expect(first.locator(".perf-badge.action")).toHaveClass(/danger/);
        await expect(first.locator("td.days-remaining")).toHaveText("-10");
        await expect(first.locator("td.days-remaining")).toHaveClass(/overdue/);
        // 列顺序：合同应收 / 到期应收 / 已收 / 欠款·预收·应退。
        await expect(first.locator("td.money").nth(0)).toHaveText("¥1,000.00");
        await expect(first.locator("td.money").nth(1)).toHaveText("¥1,000.00");
        await expect(first.locator("td.money").nth(2)).toHaveText("¥400.00");
        await expect(first.locator("td.money").nth(3)).toHaveText("¥600.00");

        // 已到期已收齐：待办「待续签」，收款徽标绿色。
        await expect(row(expiredPaid.id).locator(".perf-badge.action")).toHaveText("待续签");
        await expect(row(expiredPaid.id).locator(".perf-badge.payment")).toHaveClass(/ok/);
        // 即将到期+已收齐：橙色临期徽标、无待办；+10 天落在阈值内（attention）。
        await expect(row(expiringPaid.id).locator(".perf-badge.lease")).toHaveText("即将到期");
        await expect(row(expiringPaid.id).locator(".perf-badge.lease")).toHaveClass(/attention/);
        await expect(row(expiringPaid.id).locator(".perf-badge.action")).toHaveText("无");
        await expect(row(expiringPaid.id).locator("td.days-remaining")).toHaveText("10");
        await expect(row(expiringPaid.id).locator("td.days-remaining")).toHaveClass(/attention/);
        // 即将到期+部分收：≤7 天倒计时琥珀色，待办「待收款」。
        await expect(row(expiringPartial.id).locator("td.days-remaining")).toHaveText("5");
        await expect(row(expiringPartial.id).locator("td.days-remaining")).toHaveClass(/soon/);
        await expect(row(expiringPartial.id).locator(".perf-badge.action")).toHaveText("待收款");
        // 已终止：中性徽标、倒计时占位符；仍有欠款所以待办「待收款」红色。
        await expect(row(terminatedDebt.id).locator(".perf-badge.lease")).toHaveText("已终止");
        await expect(row(terminatedDebt.id).locator(".perf-badge.lease")).toHaveClass(/muted/);
        await expect(row(terminatedDebt.id).locator("td.days-remaining")).toHaveText("—");
        await expect(row(terminatedDebt.id).locator(".perf-badge.action")).toHaveText("待收款");
      });

      await test.step("三维多选筛选可叠加，汇总卡不随轴过滤变化", async () => {
        await summaryCard("lease", "expired").click();
        await expect(row(expiredPartial.id)).toBeVisible();
        await expect(row(expiredPaid.id)).toBeVisible();
        await expect(row(expiringPaid.id)).toHaveCount(0);
        await expect(page.locator("#dashboardTotal")).toHaveText("共 2 份合同");

        await summaryCard("payment", "paid").click();
        await expect(row(expiredPaid.id)).toBeVisible();
        await expect(row(expiredPartial.id)).toHaveCount(0);
        await expect(page.locator("#dashboardTotal")).toHaveText("共 1 份合同");
        // 汇总卡仍是全量口径（勾选不改变其它维度/金额）。
        await expect(summaryCard("lease", "expired").locator(".perf-card-count")).toHaveText("2");
        await expect(summaryCard("payment", "paid").locator(".perf-card-count")).toHaveText("2");
        await expect(
          page.locator('#dashboardSummary [data-group="amounts"] [data-amount="receivable"] b'),
        ).toHaveText("¥3,500.00");
        await expect(
          page.locator('#dashboardSummary [data-group="amounts"] [data-amount="month-received"] b'),
        ).toHaveText("¥1,800.00");

        await summaryCard("lease", "expired").click();
        await summaryCard("payment", "paid").click();
        await expect(page.locator("#dashboardTotal")).toHaveText("共 5 份合同");

        // 待办轴单独窄化：只点「待续签+待收款」，列表只剩已到期部分收那一条。
        await summaryCard("action", "renew_and_collect").click();
        await expect(summaryCard("action", "renew_and_collect")).toHaveAttribute("aria-pressed", "true");
        await expect(page.locator("#dashboardTotal")).toHaveText("共 1 份合同");
        await expect(row(expiredPartial.id)).toBeVisible();
        await expect(row(terminatedDebt.id)).toHaveCount(0);
        await summaryCard("action", "renew_and_collect").click();
        await expect(summaryCard("action", "renew_and_collect")).toHaveAttribute("aria-pressed", "false");
        await expect(page.locator("#dashboardTotal")).toHaveText("共 5 份合同");
      });

      await test.step("快捷预设「已到期仍欠款」", async () => {
        await page.locator("#dashboardPresetOverdue").click();
        await expect(page.locator("#dashboardTotal")).toHaveText("共 2 份合同");
        await expect(row(expiredPartial.id)).toBeVisible();
        await expect(row(terminatedDebt.id)).toBeVisible();
        await expect(row(expiringPartial.id)).toHaveCount(0);
        await expect(summaryCard("lease", "expired")).toHaveAttribute("aria-pressed", "true");
        await expect(summaryCard("lease", "terminated")).toHaveAttribute("aria-pressed", "true");
        await expect(summaryCard("payment", "unpaid")).toHaveAttribute("aria-pressed", "true");
        await expect(summaryCard("payment", "partial")).toHaveAttribute("aria-pressed", "true");
      });

      await test.step("阈值修改立即生效并保存在本机", async () => {
        await openDashboard(); // 重新加载清空筛选，同时验证阈值持久化
        const thresholdInput = page.locator("#dashboardThreshold");
        await thresholdInput.fill("7");
        await thresholdInput.press("Tab");
        // 阈值 7：+10 天移出「即将到期」变履行中，+5 天仍在窗口内。
        await expect(summaryCard("lease", "expiring").locator(".perf-card-count")).toHaveText("1");
        await expect(summaryCard("lease", "performing").locator(".perf-card-count")).toHaveText("1");
        await expect(row(expiringPaid.id).locator(".perf-badge.lease")).toHaveText("履行中");
        await expect(row(expiringPaid.id).locator("td.days-remaining")).toHaveClass(/normal/);
        await expect(row(expiringPartial.id).locator(".perf-badge.lease")).toHaveText("即将到期");
        // 台账倒计时数值不受阈值影响。
        await expect(row(expiringPaid.id).locator("td.days-remaining")).toHaveText("10");

        await page.reload({ waitUntil: "domcontentloaded" });
        await expect(page.locator("#meta")).toContainText("相对方", { timeout: 15_000 });
        await page.locator('#tabs button[data-tab="dashboard"]').click();
        await expect(page.locator("#dashboardThreshold")).toHaveValue("7");
        await expect(summaryCard("lease", "expiring").locator(".perf-card-count")).toHaveText("1");
      });

      await test.step("行点击打开对应合同", async () => {
        await row(expiredPaid.id).click();
        await expect(page.locator("#view-contracts")).toHaveClass(/active/);
        const dialog = page.locator('.modal[role="dialog"]');
        await expect(dialog).toBeVisible();
        await expect(dialog.locator(".modal-head h2")).toHaveText(
          `编辑合同 · ${expiredPaid.contract_no}`,
        );
        await dialog.locator(".modal-head .close").click();
        await expect(dialog).toBeHidden();
      });

      expect(consoleErrors, "页面不应有控制台错误").toEqual([]);
    } finally {
      await app.stop();
    }
  });

  // 到期应收口径（receivables-due-basis）：自动计价 12 个月合同只收 1 个月时，
  // 看板欠款 = 已到期 9,000 − 已收 3,000 = 6,000，而不是全期未收 33,000；
  // 收满到期部分后欠款归零，超过到期部分的收款显示为预收。
  test("到期应收：未来租金不计欠款，预收单独展示", async ({ page }) => {
    const app = await startApp();
    try {
      const consoleErrors = trackConsoleErrors(page);
      const stamp = Date.now().toString(36);
      const tenantID = await seedTenant(page, app, `E2E 到期租户 ${stamp}`);
      const asset = await seedAsset(page, app, `E2E 到期房产 ${stamp}`, 3000);

      // 租期「上上个月 1 日 → 往后第 10 个月末日」= 12 个自然月。
      const now = new Date();
      const year = now.getUTCFullYear();
      const month = now.getUTCMonth();
      const leaseStart = new Date(Date.UTC(year, month - 2, 1)).toISOString().slice(0, 10);
      const leaseEnd = new Date(Date.UTC(year, month + 10, 0)).toISOString().slice(0, 10);
      const contract = await seedContract(page, app, {
        party_b_id: tenantID,
        year,
        status: "active",
        title: `E2E 到期合同 ${stamp}`,
        lease_start: leaseStart,
        lease_end: leaseEnd,
        assets: [{ asset_id: asset.id }],
        data: {},
      });
      await seedPayment(page, app, contract.id, 3000);

      const row = page.locator(`#dashboardTable tr[data-id="${contract.id}"]`);
      const amounts = page.locator('#dashboardSummary [data-group="amounts"]');

      async function openDashboard(): Promise<void> {
        await page.goto(`${app.baseURL}/app/`, { waitUntil: "domcontentloaded" });
        await expect(page.locator("#meta")).toContainText("相对方", { timeout: 15_000 });
        await page.locator('#tabs button[data-tab="dashboard"]').click();
        await expect(page.locator("#view-dashboard")).toHaveClass(/active/);
        await expect(page.locator("#dashboardTable")).toBeVisible();
        await expect(row).toBeVisible();
      }

      await openDashboard();

      await test.step("只收 1 个月：合同应收 36,000 / 到期应收 9,000 / 欠款 6,000", async () => {
        // 表头列名同步新口径。
        await expect(page.locator("#dashboardTable thead")).toContainText("合同应收");
        await expect(page.locator("#dashboardTable thead")).toContainText("到期应收");
        await expect(row.locator("td.money").nth(0)).toHaveText("¥36,000.00");
        await expect(row.locator("td.money").nth(1)).toHaveText("¥9,000.00");
        await expect(row.locator("td.money").nth(2)).toHaveText("¥3,000.00");
        await expect(row.locator("td.money").nth(3)).toHaveText("¥6,000.00");
        await expect(row.locator(".perf-badge.payment")).toHaveText("部分收");
        await expect(row.locator(".perf-badge.action")).toHaveText("待收款");
        await expect(amounts.locator('[data-amount="receivable"] b')).toHaveText("¥36,000.00");
        await expect(amounts.locator('[data-amount="due-receivable"] b')).toHaveText("¥9,000.00");
        await expect(amounts.locator('[data-amount="outstanding"] b')).toHaveText("¥6,000.00");
        await expect(amounts.locator('[data-amount="prepaid"] b')).toHaveText("¥0.00");
      });

      await test.step("补收 6,000：欠款归零、已收齐、待办无", async () => {
        await seedPayment(page, app, contract.id, 6000);
        await openDashboard();
        await expect(row.locator("td.money").nth(2)).toHaveText("¥9,000.00");
        await expect(row.locator("td.money").nth(3)).toHaveText("¥0.00");
        await expect(row.locator(".perf-badge.payment")).toHaveText("已收齐");
        await expect(row.locator(".perf-badge.action")).toHaveText("无");
      });

      await test.step("超过到期但未超过合同：显示预收，不是应退", async () => {
        await seedPayment(page, app, contract.id, 3000);
        await openDashboard();
        await expect(row.locator("td.money").nth(2)).toHaveText("¥12,000.00");
        await expect(row.locator("td.money").nth(3)).toHaveText("预收 ¥3,000.00");
        await expect(row.locator(".perf-badge.payment")).toHaveText("已收齐");
        await expect(amounts.locator('[data-amount="prepaid"] b')).toHaveText("¥3,000.00");
      });

      await test.step("合同详情收款区块显示合同应收 / 到期应收 / 预收", async () => {
        await row.click();
        const dialog = page.locator('.modal[role="dialog"]');
        await expect(dialog).toBeVisible();
        const summary = dialog.locator("#contractPaymentSummary");
        await expect(summary).toContainText("应收（合同）¥36,000.00");
        await expect(summary).toContainText("到期应收 ¥9,000.00");
        await expect(summary).toContainText("已收（租金）¥12,000.00");
        await expect(summary).toContainText("预收 ¥3,000.00");
      });

      expect(consoleErrors, "页面不应有控制台错误").toEqual([]);
    } finally {
      await app.stop();
    }
  });

  test("筛选反馈：一键清空、空态区分、预设激活态与组合提示", async ({ page }) => {
    const app = await startApp();
    try {
      const consoleErrors = trackConsoleErrors(page);
      const { currentYear, previousYear } = await seedFilterFixtures(page, app);
      await openDashboard(page, app);
      await setDashboardThreshold(page, "7");
      await expect(page.locator("#dashboardTotal")).toHaveText("共 4 份合同");

      const { presetButton, resetButton, activeFilters, emptyCell, filterHint, yearSelect, searchInput } =
        dashboardControls(page);
      await test.step("组合关系提示与生效条件摘要", async () => {
        await expect(filterHint).toHaveText("同组多选取并集，跨组条件取交集");
        await expect(resetButton).toBeDisabled();
        await expect(activeFilters).toHaveCount(0);
        await summaryCard(page, "lease", "expired").click();
        await expect(page.locator("#dashboardTotal")).toHaveText("共 2 份合同");
        await expect(activeFilters).toHaveText("已筛选：租期=已到期未续签");
        await expect(resetButton).toBeEnabled();
        await summaryCard(page, "payment", "partial").click();
        await expect(page.locator("#dashboardTotal")).toHaveText("共 1 份合同");
        await expect(activeFilters).toHaveText("已筛选：租期=已到期未续签 × 收款=部分收");
      });

      await test.step("空态区分：筛选无匹配时显示未匹配数与清除按钮", async () => {
        await resetButton.click();
        await expect(page.locator("#dashboardTotal")).toHaveText("共 4 份合同");
        await expect(activeFilters).toHaveCount(0);
        await expectThresholdKept(page);
        await summaryCard(page, "lease", "expired").click();
        await summaryCard(page, "payment", "unpaid").click();
        await expect(page.locator("#dashboardTotal")).toHaveText("共 0 份合同");
        await expect(emptyCell).toContainText("没有符合当前筛选条件的合同（共 4 份合同未匹配）");
        await expect(emptyCell).not.toContainText("新建合同");
        await expect(emptyCell.locator("#dashboardEmptyClearFilters")).toHaveText("清除筛选条件");
        await page.locator("#dashboardEmptyClearFilters").click();
        await expect(page.locator("#dashboardTotal")).toHaveText("共 4 份合同");
        await expect(summaryCard(page, "lease", "expired")).toHaveAttribute("aria-pressed", "false");
        await expect(summaryCard(page, "payment", "unpaid")).toHaveAttribute("aria-pressed", "false");
        await expect(yearSelect).toHaveValue("");
        await expect(searchInput).toHaveValue("");
        await expect(activeFilters).toHaveCount(0);
        await expect(resetButton).toBeDisabled();
        await expectThresholdKept(page);
      });

      await test.step("预设激活态、取消与手动改动清除", async () => {
        await presetButton.click();
        await expect(page.locator("#dashboardTotal")).toHaveText("共 2 份合同");
        await expect(presetButton).toHaveAttribute("aria-pressed", "true");
        await expect(presetButton).toHaveClass(/active/);
        await expectPresetCardsPressed(page, true);
        await presetButton.blur();
        await page.mouse.move(0, 0);
        await expect(presetButton).toHaveAttribute("aria-pressed", "true");
        await expect(presetButton).toHaveClass(/active/);
        const presetBg = await presetButton.evaluate((el) => getComputedStyle(el).backgroundColor);
        const activeCardBg = await page
          .locator(".perf-card.active")
          .first()
          .evaluate((el) => getComputedStyle(el).backgroundColor);
        expect(presetBg).toBe(activeCardBg);
        expect(presetBg).not.toBe("rgba(0, 0, 0, 0)");
        expect(presetBg).not.toBe("rgb(255, 255, 255)");

        await presetButton.click();
        await expect(page.locator("#dashboardTotal")).toHaveText("共 4 份合同");
        await expect(presetButton).toHaveAttribute("aria-pressed", "false");
        await expect(presetButton).not.toHaveClass(/active/);
        await expectPresetCardsPressed(page, false);

        await presetButton.click();
        await summaryCard(page, "lease", "terminated").click();
        await expect(presetButton).toHaveAttribute("aria-pressed", "false");
        await expect(page.locator("#dashboardTotal")).toHaveText("共 1 份合同");
        await expect(summaryCard(page, "lease", "terminated")).toHaveAttribute("aria-pressed", "false");
        await resetButton.click();
        await expect(page.locator("#dashboardTotal")).toHaveText("共 4 份合同");
        await expect(resetButton).toBeDisabled();
        await expectThresholdKept(page);

        await presetButton.click();
        await summaryCard(page, "payment", "unpaid").click();
        await expect(presetButton).toHaveAttribute("aria-pressed", "false");
        await expect(page.locator("#dashboardTotal")).toHaveText("共 1 份合同");
        await expect(summaryCard(page, "payment", "unpaid")).toHaveAttribute("aria-pressed", "false");
        await resetButton.click();
        await expect(page.locator("#dashboardTotal")).toHaveText("共 4 份合同");
        await expect(resetButton).toBeDisabled();

        await presetButton.click();
        await summaryCard(page, "action", "collect").click();
        await expect(presetButton).toHaveAttribute("aria-pressed", "false");
        await expect(page.locator("#dashboardTotal")).toHaveText("共 1 份合同");
        await expect(activeFilters).toContainText("待办=待收款");
        await resetButton.click();
        await expect(page.locator("#dashboardTotal")).toHaveText("共 4 份合同");
        await expect(resetButton).toBeDisabled();

        await presetButton.click();
        await searchInput.fill("zzz");
        await expect(presetButton).toHaveAttribute("aria-pressed", "false");
        await resetButton.click();
        await expect(page.locator("#dashboardTotal")).toHaveText("共 4 份合同");
        await expect(searchInput).toHaveValue("");
        await expect(resetButton).toBeDisabled();
      });

      await test.step("年度与预设叠加：保留年度并展示完整生效条件", async () => {
        await yearSelect.selectOption(String(previousYear));
        await expect(page.locator("#dashboardTotal")).toHaveText("共 1 份合同");
        await expect(activeFilters).toHaveText(`已筛选：年度=${previousYear}`);
        await presetButton.click();
        await expect(page.locator("#dashboardTotal")).toHaveText("共 0 份合同");
        await expect(presetButton).toHaveAttribute("aria-pressed", "true");
        await expect(activeFilters).toContainText("租期=已到期未续签、已终止");
        await expect(activeFilters).toContainText("收款=未收、部分收");
        await expect(activeFilters).toContainText(`年度=${previousYear}`);
        await expect(emptyCell).toContainText("没有符合当前筛选条件的合同（共 1 份合同未匹配）");
        await expect(emptyCell).not.toContainText("新建合同");
        await expect(emptyCell.locator("#dashboardEmptyClearFilters")).toBeVisible();
        await yearSelect.selectOption(String(currentYear));
        await expect(presetButton).toHaveAttribute("aria-pressed", "false");
        await expect(page.locator("#dashboardTotal")).toHaveText("共 2 份合同");
        await expect(activeFilters).toContainText(`年度=${currentYear}`);
        await resetButton.click();
        await expect(page.locator("#dashboardTotal")).toHaveText("共 4 份合同");
        await expect(yearSelect).toHaveValue("");
        await expect(presetButton).toHaveAttribute("aria-pressed", "false");
        await expect(activeFilters).toHaveCount(0);
        await expectThresholdKept(page);
      });

      await test.step("年度 + 无匹配关键词：省略数量括号与搜索摘要", async () => {
        await yearSelect.selectOption(String(previousYear));
        await expect(page.locator("#dashboardTotal")).toHaveText("共 1 份合同");
        await searchInput.fill("zzz");
        await expect(page.locator("#dashboardTotal")).toHaveText("共 0 份合同");
        await expect(emptyCell).toContainText("没有符合当前筛选条件的合同");
        await expect(emptyCell).not.toContainText("共 0 份合同未匹配");
        await expect(emptyCell).not.toContainText("新建合同");
        await expect(emptyCell.locator("#dashboardEmptyClearFilters")).toBeVisible();
        await expect(activeFilters).toContainText(`年度=${previousYear}`);
        await expect(activeFilters).toContainText("搜索「zzz」");
        await page.locator("#dashboardEmptyClearFilters").click();
        await expect(page.locator("#dashboardTotal")).toHaveText("共 4 份合同");
        await expect(searchInput).toHaveValue("");
        await expect(yearSelect).toHaveValue("");
        await expect(presetButton).toHaveAttribute("aria-pressed", "false");
        await expectPresetCardsPressed(page, false);
        await expect(activeFilters).toHaveCount(0);
        await expect(resetButton).toBeDisabled();
        await expectThresholdKept(page);
      });

      await test.step("切换页签往返保留筛选，工具栏一键清空", async () => {
        await summaryCard(page, "lease", "expired").click();
        await expect(page.locator("#dashboardTotal")).toHaveText("共 2 份合同");
        await page.locator('#tabs button[data-tab="contracts"]').click();
        await expect(page.locator("#view-contracts")).toHaveClass(/active/);
        await page.locator('#tabs button[data-tab="dashboard"]').click();
        await expect(page.locator("#view-dashboard")).toHaveClass(/active/);
        await expect(summaryCard(page, "lease", "expired")).toHaveAttribute("aria-pressed", "true");
        await expect(page.locator("#dashboardTotal")).toHaveText("共 2 份合同");
        await resetButton.click();
        await expect(page.locator("#dashboardTotal")).toHaveText("共 4 份合同");
        await expect(summaryCard(page, "lease", "expired")).toHaveAttribute("aria-pressed", "false");
        await expect(resetButton).toBeDisabled();
        await expectThresholdKept(page);
      });

      expect(consoleErrors, "页面不应有控制台错误").toEqual([]);
    } finally {
      await app.stop();
    }
  });

  test("履约看板空态：无筛选且无合同时提示新建合同", async ({ page }) => {
    const app = await startApp();
    try {
      const consoleErrors = trackConsoleErrors(page);
      await openDashboard(page, app);
      const { resetButton, activeFilters, emptyCell, filterHint } = dashboardControls(page);
      await expect(emptyCell).toHaveText("还没有合同。请先在「合同台账」新建合同。");
      await expect(page.locator("#dashboardEmptyClearFilters")).toHaveCount(0);
      await expect(resetButton).toBeDisabled();
      await expect(filterHint).toBeVisible();
      await expect(filterHint).toHaveText("同组多选取并集，跨组条件取交集");
      await expect(activeFilters).toHaveCount(0);
      expect(consoleErrors, "页面不应有控制台错误").toEqual([]);
    } finally {
      await app.stop();
    }
  });
});

test.describe("履约看板核心冒烟", { tag: "@smoke" }, () => {
  test("预设开关、空态清除与一键重置", async ({ page }) => {
    const app = await startApp();
    try {
      const consoleErrors = trackConsoleErrors(page);
      await seedFilterFixtures(page, app);
      await openDashboard(page, app);
      const { presetButton, resetButton, activeFilters, emptyCell } = dashboardControls(page);

      await test.step("初始全量、无筛选", async () => {
        await expect(page.locator("#dashboardTotal")).toHaveText("共 4 份合同");
        await expect(resetButton).toBeDisabled();
        await expect(activeFilters).toHaveCount(0);
      });

      await test.step("预设激活：持久激活态与四卡选中", async () => {
        await presetButton.click();
        await expect(page.locator("#dashboardTotal")).toHaveText("共 2 份合同");
        await expect(presetButton).toHaveAttribute("aria-pressed", "true");
        await expect(presetButton).toHaveClass(/active/);
        await expectPresetCardsPressed(page, true);
        await expect(activeFilters).toHaveText("已筛选：租期=已到期未续签、已终止 × 收款=未收、部分收");
      });

      await test.step("再次点击预设取消", async () => {
        await presetButton.click();
        await expect(page.locator("#dashboardTotal")).toHaveText("共 4 份合同");
        await expect(presetButton).toHaveAttribute("aria-pressed", "false");
        await expect(presetButton).not.toHaveClass(/active/);
        await expect(activeFilters).toHaveCount(0);
      });

      await test.step("叠加筛选无匹配：空态区分", async () => {
        await summaryCard(page, "lease", "expired").click();
        await summaryCard(page, "payment", "unpaid").click();
        await expect(page.locator("#dashboardTotal")).toHaveText("共 0 份合同");
        await expect(emptyCell).toContainText("没有符合当前筛选条件的合同");
        await expect(emptyCell).toContainText("（共 4 份合同未匹配）");
        await expect(emptyCell).not.toContainText("新建合同");
        await expect(emptyCell.locator("#dashboardEmptyClearFilters")).toHaveText("清除筛选条件");
        await expect(emptyCell.locator("#dashboardEmptyClearFilters")).toBeVisible();
      });

      await test.step("空态清除筛选恢复全量", async () => {
        await page.locator("#dashboardEmptyClearFilters").click();
        await expect(page.locator("#dashboardTotal")).toHaveText("共 4 份合同");
        await expect(summaryCard(page, "lease", "expired")).toHaveAttribute("aria-pressed", "false");
        await expect(summaryCard(page, "payment", "unpaid")).toHaveAttribute("aria-pressed", "false");
        await expect(page.locator("#dashboardYear")).toHaveValue("");
        await expect(page.locator("#dashboardSearch")).toHaveValue("");
        await expect(activeFilters).toHaveCount(0);
        await expect(resetButton).toBeDisabled();
      });

      expect(consoleErrors, "页面不应有控制台错误").toEqual([]);
    } finally {
      await app.stop();
    }
  });
});
