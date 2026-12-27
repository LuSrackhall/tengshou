// 资产收益明细（合同口径）E2E：并列展示、三项指标与快照不变性、筛选叠加、
// 排行定位、存量无快照、D4 到期不释放、实时刷新与只读边界（REQ-010）。
//
// 造数走 /app/api/v1 真实接口；关键路径走页面；金额真值以接口返回的整数分为准。
// 每个用例用唯一 stamp 前缀隔离数据，并独占 startApp() 的临时数据目录。
import { expect, test } from "./support/app-fixture";
import { startApp } from "./support/app";
import {
  api,
  assetCellByHeader,
  localDay,
  newStamp,
  openAssets,
  revenue,
  revenueRow,
  rowOf,
  seedAsset,
  seedContract,
  seedParty,
  updateAssetMonthlyRent,
  withDb,
  type ContractDetail,
} from "./support/asset-revenue";

test("1. 并列展示与口径标注：资产台账同页呈现合同口径收益区块", async ({ page }) => {
  const app = await startApp();
  try {
    await openAssets(page, app);
    await expect(page.locator("#view-assets #assetRevenuePanel")).toBeVisible();
    await expect(page.locator("#assetRevenuePanel")).toContainText("合同口径·累计签约应收");
    await expect(page.locator("#assetRevenuePanel")).toContainText("不含实收、欠款、押金与账单金额");
    await expect(page.locator("#assetRevenuePanel")).toContainText("合同到期不自动终止合同、不释放房产");
    await expect(page.locator("#assetTable")).toBeVisible();
    await expect(page.locator("#assetTable thead")).toContainText("剩余天数");
    await expect(page.locator("#assetTable thead")).toContainText("租赁状态");
    await expect(page.locator("#assetRevenueTable")).toBeVisible();
    await expect(page.locator('[data-testid="asset-revenue-summary"]')).toContainText("累计签约应收合计（全部筛选结果）");
    await expect(page.locator("#assetRevenueTable tbody")).toContainText("当前筛选条件下暂无资产收益记录");
    await expect(page.locator('[data-testid="asset-revenue-ranking"]')).toContainText("暂无排行数据");
    await expect(page.locator('#tabs button[data-tab="asset-revenue"]')).toHaveCount(0);
  } finally {
    await app.stop();
  }
});

test("2. 三项指标与快照：多合同累计、一合同多资产按快照拆分、调价不影响历史", async ({ page }) => {
  const app = await startApp();
  try {
    const stamp = newStamp();
    const party = await seedParty(page, app, `E2E 收益租户 ${stamp}`);
    const assetA = await seedAsset(page, app, `E2E 收益甲 ${stamp}`, 3000);
    const assetB = await seedAsset(page, app, `E2E 收益乙 ${stamp}`, 4500);

    const c1 = await seedContract(page, app, {
      title: `E2E 收益合同一 ${stamp}`,
      party_b_id: party.id,
      year: 2026,
      lease_start: "2026-01-01",
      lease_end: "2026-12-31",
      status: "active",
      assets: [{ asset_id: assetA.id }],
    });
    const c2 = await seedContract(page, app, {
      title: `E2E 收益合同二 ${stamp}`,
      party_b_id: party.id,
      year: 2025,
      lease_start: "2025-01-01",
      lease_end: "2025-10-31",
      status: "active",
      assets: [{ asset_id: assetA.id }],
    });
    await api(page, app, "POST", `/contracts/${c2.id}/terminate`, {
      terminated_on: "2025-10-31",
      reason: "early",
    });
    const c3 = await seedContract(page, app, {
      title: `E2E 收益合同三 ${stamp}`,
      party_b_id: party.id,
      year: 2025,
      lease_start: "2025-02-01",
      lease_end: "2025-05-31",
      status: "active",
      assets: [{ asset_id: assetA.id }, { asset_id: assetB.id }],
    });
    await api(page, app, "POST", `/contracts/${c3.id}/terminate`, {
      terminated_on: "2025-05-31",
      reason: "early",
    });

    const detail = await api<ContractDetail>(page, app, "GET", `/contracts/${c3.id}`);
    expect(detail.contract.amount).toBe(30000);

    const data = await revenue(page, app, { q: stamp, limit: 500 });
    expect(data.total).toBe(2);
    const rowA = rowOf(data, assetA.id);
    expect(rowA.total_contracted_cents).toBe(7_800_000);
    expect(rowA.total_contracted_text).toBe("78000.00");
    expect(rowA.active_contract_count).toBe(1);
    expect(rowA.latest_lease_start).toBe("2026-01-01");
    expect(rowA.latest_lease_end).toBe("2026-12-31");
    expect(rowA.latest_contract_no).toBe(c1.contract_no);
    expect(rowA.has_snapshot).toBe(true);
    expect(rowA.snapshot_count).toBe(3);
    const rowB = rowOf(data, assetB.id);
    expect(rowB.total_contracted_cents).toBe(1_800_000);
    expect(rowB.active_contract_count).toBe(0);
    expect(rowB.latest_lease_start).toBe("2025-02-01");
    expect(rowB.latest_lease_end).toBe("2025-05-31");
    expect(rowB.latest_contract_no).toBe(c3.contract_no);

    await openAssets(page, app);
    await page.locator("#assetRevenueQuery").fill(stamp);
    await expect(page.locator("#assetRevenueTable tbody tr[data-id]")).toHaveCount(2);
    await expect(revenueRow(page, assetA.id).locator("td.money")).toHaveAttribute("data-cents", "7800000");
    await expect(revenueRow(page, assetA.id).locator("td.money")).toContainText("¥78,000.00");
    await expect(revenueRow(page, assetA.id).locator("td").nth(2)).toHaveText("1");
    await expect(revenueRow(page, assetA.id)).toContainText("2026-01-01 ~ 2026-12-31");
    await expect(revenueRow(page, assetA.id)).toContainText(c1.contract_no);
    await expect(revenueRow(page, assetB.id).locator("td.money")).toHaveAttribute("data-cents", "1800000");
    await expect(page.locator('[data-testid="asset-revenue-summary"]')).toContainText(
      "累计签约应收合计（全部筛选结果） ¥96,000.00 · 资产 2 套 · 有快照 2 套 · 无快照 0 套",
    );

    await updateAssetMonthlyRent(page, app, assetA, 3500);
    const after = await revenue(page, app, { q: stamp });
    expect(rowOf(after, assetA.id).total_contracted_cents).toBe(7_800_000);
    await page.reload({ waitUntil: "domcontentloaded" });
    await page.locator('#tabs button[data-tab="assets"]').click();
    await page.locator("#assetRevenueQuery").fill(stamp);
    await expect(revenueRow(page, assetA.id).locator("td.money")).toHaveAttribute("data-cents", "7800000");
  } finally {
    await app.stop();
  }
});

test("3. 筛选叠加：年度、租期区间、关键词/ID 与 status/lease_status", async ({ page }) => {
  const app = await startApp();
  try {
    const stamp = newStamp();
    const party = await seedParty(page, app, `E2E 筛选租户 ${stamp}`);
    const assetA = await seedAsset(page, app, `E2E 筛选甲 ${stamp}`, 2500);
    const oldContract = await seedContract(page, app, {
      title: `E2E 筛选旧约 ${stamp}`,
      party_b_id: party.id,
      year: 2025,
      lease_start: "2025-01-01",
      lease_end: "2025-12-31",
      status: "active",
      assets: [{ asset_id: assetA.id }],
    });
    await api(page, app, "POST", `/contracts/${oldContract.id}/terminate`, {
      terminated_on: "2025-12-31",
      reason: "early",
    });
    await updateAssetMonthlyRent(page, app, assetA, 3000);
    await seedContract(page, app, {
      title: `E2E 筛选新约 ${stamp}`,
      party_b_id: party.id,
      year: 2026,
      lease_start: "2026-01-01",
      lease_end: "2026-12-31",
      status: "active",
      assets: [{ asset_id: assetA.id }],
    });
    const assetB = await seedAsset(page, app, `E2E 筛选乙 ${stamp}`, 2000);
    await seedContract(page, app, {
      title: `E2E 筛选半年约 ${stamp}`,
      party_b_id: party.id,
      year: 2026,
      lease_start: "2026-07-01",
      lease_end: "2026-12-31",
      status: "active",
      assets: [{ asset_id: assetB.id }],
    });
    const assetC = await seedAsset(page, app, `E2E 筛选丙 ${stamp}`, 1000, { enabled: false });

    const all = await revenue(page, app, { q: stamp });
    expect(all.summary.total_contracted_cents).toBe(7_800_000);

    await openAssets(page, app);
    await page.locator("#assetRevenueQuery").fill(stamp);
    await expect(revenueRow(page, assetA.id).locator("td.money")).toHaveAttribute("data-cents", "6600000");

    await page.locator("#assetRevenueYear").fill("2025");
    await expect(revenueRow(page, assetA.id).locator("td.money")).toHaveAttribute("data-cents", "3000000");
    await expect(page.locator('[data-testid="asset-revenue-summary"]')).toContainText("¥30,000.00");
    await page.locator("#assetRevenueYear").fill("2026");
    await expect(revenueRow(page, assetA.id).locator("td.money")).toHaveAttribute("data-cents", "3600000");
    await expect(revenueRow(page, assetB.id).locator("td.money")).toHaveAttribute("data-cents", "1200000");
    await expect(page.locator('[data-testid="asset-revenue-summary"]')).toContainText("¥48,000.00");
    await page.locator("#assetRevenueYear").fill("");
    await expect(revenueRow(page, assetA.id).locator("td.money")).toHaveAttribute("data-cents", "6600000");

    await page.locator("#assetRevenueLeaseStart").fill("2025-06-01");
    await page.locator("#assetRevenueLeaseEnd").fill("2025-12-31");
    await expect(revenueRow(page, assetA.id).locator("td.money")).toHaveAttribute("data-cents", "3000000");
    await page.locator("#assetRevenueLeaseStart").fill("2024-01-01");
    await page.locator("#assetRevenueLeaseEnd").fill("2024-12-31");
    await expect(page.locator('[data-testid="asset-revenue-summary"]')).toContainText("¥0.00");
    await page.locator("#assetRevenueLeaseStart").fill("");
    await page.locator("#assetRevenueLeaseEnd").fill("");
    await expect(revenueRow(page, assetA.id).locator("td.money")).toHaveAttribute("data-cents", "6600000");

    await page.locator("#assetRevenueQuery").fill(assetA.id);
    await expect(revenueRow(page, assetA.id).locator("td.money")).toHaveAttribute("data-cents", "6600000");
    await expect(revenueRow(page, assetB.id).locator("td.money")).toHaveAttribute("data-cents", "0");
    await page.locator("#assetRevenueQuery").fill(`E2E 筛选甲 ${stamp}`);
    await expect(revenueRow(page, assetA.id).locator("td.money")).toHaveAttribute("data-cents", "6600000");
    await page.locator("#assetRevenueQuery").fill(stamp);

    await page.locator("#assetLeaseStatusFilter").selectOption("rented");
    await expect(page.locator("#assetRevenueTable tbody tr[data-id]")).toHaveCount(2);
    await expect(revenueRow(page, assetC.id)).toHaveCount(0);
    await page.locator("#assetLeaseStatusFilter").selectOption("vacant");
    await expect(page.locator("#assetRevenueTable tbody tr[data-id]")).toHaveCount(1);
    await expect(revenueRow(page, assetC.id)).toBeVisible();
    await page.locator("#assetLeaseStatusFilter").selectOption("");
    await page.locator("#assetStatusFilter").selectOption("disabled");
    await expect(page.locator("#assetRevenueTable tbody tr[data-id]")).toHaveCount(1);
    await expect(revenueRow(page, assetC.id)).toBeVisible();
    await page.locator("#assetStatusFilter").selectOption("enabled");
    await expect(page.locator("#assetRevenueTable tbody tr[data-id]")).toHaveCount(2);
    await page.locator("#assetLeaseStatusFilter").selectOption("rented");
    await expect(page.locator("#assetRevenueTable tbody tr[data-id]")).toHaveCount(2);
    await page.locator("#assetStatusFilter").selectOption("");
    await page.locator("#assetLeaseStatusFilter").selectOption("");

    const byAssetID = await revenue(page, app, { asset_id: assetA.id });
    expect(rowOf(byAssetID, assetA.id).total_contracted_cents).toBe(6_600_000);
    expect(rowOf(byAssetID, assetB.id).total_contracted_cents).toBe(0);
  } finally {
    await app.stop();
  }
});

test("4. 非法筛选输入：中文错误提示可见且不白屏", async ({ page }) => {
  const app = await startApp();
  try {
    await openAssets(page, app);
    const error = page.locator('[data-testid="asset-revenue-error"]');

    await page.locator("#assetRevenueYear").fill("abc");
    await expect(error).toBeVisible();
    await expect(error).toContainText("年度必须是 1～9999 的整数");
    await expect(page.locator("#assetRevenuePanel")).toBeVisible();
    await expect(page.locator("#assetRevenueTable")).toBeVisible();
    await page.locator("#assetRevenueYear").fill("");
    await expect(error).toHaveCount(0);

    await page.locator("#assetRevenueLeaseStart").fill("2026-12-31");
    await page.locator("#assetRevenueLeaseEnd").fill("2026-01-01");
    await expect(error).toBeVisible();
    await expect(error).toContainText("租期起始日期不能晚于结束日期");
    await expect(page.locator("#assetRevenuePanel")).toBeVisible();
    await page.locator("#assetRevenueLeaseStart").fill("");
    await page.locator("#assetRevenueLeaseEnd").fill("");
    await expect(error).toHaveCount(0);

    const badYear = await page.request.get(`${app.baseURL}/app/api/v1/asset-revenue?year=abc`);
    expect(badYear.status()).toBe(400);
    const badYearBody = (await badYear.json()) as { error: { code: string; message: string } };
    expect(badYearBody.error.code).toBe("invalid_year");
    expect(badYearBody.error.message).toContain("年度");

    const badDate = await page.request.get(
      `${app.baseURL}/app/api/v1/asset-revenue?lease_start=2026-02-30`,
    );
    expect(badDate.status()).toBe(400);
    const badDateBody = (await badDate.json()) as { error: { message: string } };
    expect(badDateBody.error.message).toContain("lease_start");
  } finally {
    await app.stop();
  }
});

test("5. 排行排序与定位：金额降序、同额名称升序、无快照最后、点击定位高亮", async ({ page }) => {
  const app = await startApp();
  try {
    const stamp = newStamp();
    const party = await seedParty(page, app, `E2E 排行租户 ${stamp}`);
    const assetA = await seedAsset(page, app, `E2E 排行A ${stamp}`, 5000);
    const assetB = await seedAsset(page, app, `E2E 排行B ${stamp}`, 5000);
    const assetC = await seedAsset(page, app, `E2E 排行C ${stamp}`, 3000);
    const assetD = await seedAsset(page, app, `E2E 排行D ${stamp}`, 1000);
    for (const asset of [assetA, assetB, assetC]) {
      await seedContract(page, app, {
        title: `E2E 排行合同 ${stamp}`,
        party_b_id: party.id,
        year: 2026,
        lease_start: "2026-01-01",
        lease_end: "2026-12-31",
        status: "active",
        assets: [{ asset_id: asset.id }],
      });
    }

    const data = await revenue(page, app, { q: stamp });
    expect(data.summary.ranking.map((row) => row.asset_id)).toEqual([
      assetA.id,
      assetB.id,
      assetC.id,
      assetD.id,
    ]);
    expect(data.items.map((row) => row.asset_id)).toEqual([
      assetA.id,
      assetB.id,
      assetC.id,
      assetD.id,
    ]);
    expect(data.summary.ranking.map((row) => row.total_contracted_cents)).toEqual([
      6_000_000, 6_000_000, 3_600_000, 0,
    ]);
    expect(data.summary.ranking[3]!.has_snapshot).toBe(false);

    await openAssets(page, app);
    await page.locator("#assetRevenueQuery").fill(stamp);
    const rankingItems = page.locator(
      '[data-testid="asset-revenue-ranking"] li[data-testid^="ranking-item-"]',
    );
    await expect(rankingItems).toHaveCount(4);
    const order = await rankingItems.evaluateAll((elements) =>
      elements.map((element) => element.getAttribute("data-asset-id")),
    );
    expect(order).toEqual([assetA.id, assetB.id, assetC.id, assetD.id]);

    const rowA = page.locator(`#assetTable tbody tr[data-id="${assetA.id}"]`);
    await page.locator(`[data-testid="locate-asset-${assetA.id}"]`).click();
    await expect(rowA).toHaveClass(/highlighted/);
    await expect(rowA).toBeInViewport();
    await expect(page.getByRole("dialog")).toHaveCount(0);

    await page.locator(`[data-testid="ranking-locate-${assetC.id}"]`).click();
    await expect(page.locator(`#assetTable tbody tr[data-id="${assetC.id}"]`)).toHaveClass(/highlighted/);
    await expect(page.getByRole("dialog")).toHaveCount(0);

    await page.locator("#assetSearch").fill(assetA.name);
    await expect(page.locator("#assetTable tbody tr[data-id]")).toHaveCount(1);
    await page.locator(`[data-testid="ranking-locate-${assetC.id}"]`).click();
    await expect(page.locator("#assetSearch")).toHaveValue("");
    await expect(page.locator(`#assetTable tbody tr[data-id="${assetC.id}"]`)).toHaveClass(/highlighted/);
    await expect(page.getByText("已重置资产筛选以定位目标房产")).toBeVisible();
  } finally {
    await app.stop();
  }
});

test("6. 存量无快照回退可区分：无快照与有快照 0 元行", async ({ page }) => {
  const app = await startApp();
  try {
    const stamp = newStamp();
    const party = await seedParty(page, app, `E2E 无快照租户 ${stamp}`);
    const legacy = await seedAsset(page, app, `E2E 存量甲 ${stamp}`, 3000);
    const zero = await seedAsset(page, app, `E2E 存量乙 ${stamp}`, 3000);
    const cLegacy = await seedContract(page, app, {
      title: `E2E 无快照合同甲 ${stamp}`,
      party_b_id: party.id,
      year: 2026,
      lease_start: "2026-01-01",
      lease_end: "2026-12-31",
      status: "active",
      assets: [{ asset_id: legacy.id }],
    });
    const cZero = await seedContract(page, app, {
      title: `E2E 无快照合同乙 ${stamp}`,
      party_b_id: party.id,
      year: 2026,
      lease_start: "2026-01-01",
      lease_end: "2026-12-31",
      status: "active",
      assets: [{ asset_id: zero.id }],
    });
    withDb(app, (db) => {
      db.prepare("DELETE FROM contract_assets WHERE contract_id = ?").run(cLegacy.id);
      db.prepare("UPDATE contract_assets SET amount = 0 WHERE contract_id = ?").run(cZero.id);
    });

    const data = await revenue(page, app, { q: stamp });
    const legacyRow = rowOf(data, legacy.id);
    expect(legacyRow.has_snapshot).toBe(false);
    expect(legacyRow.no_snapshot_only).toBe(true);
    expect(legacyRow.total_contracted_cents).toBe(0);
    expect(legacyRow.snapshot_count).toBe(0);
    expect(legacyRow.legacy_snapshot_count).toBe(1);
    const zeroRow = rowOf(data, zero.id);
    expect(zeroRow.has_snapshot).toBe(true);
    expect(zeroRow.snapshot_count).toBe(1);
    expect(zeroRow.total_contracted_cents).toBe(0);
    expect(data.summary.has_snapshot_count).toBe(1);
    expect(data.summary.no_snapshot_count).toBe(1);

    await openAssets(page, app);
    await page.locator("#assetRevenueQuery").fill(stamp);
    await expect(revenueRow(page, legacy.id)).toContainText("无快照");
    await expect(revenueRow(page, legacy.id)).toContainText(
      "存量合同无 contract_assets 签约金额快照，不代表实收为 0",
    );
    await expect(revenueRow(page, zero.id)).toContainText("有快照");
    await expect(revenueRow(page, zero.id).locator("td.money")).toHaveAttribute("data-cents", "0");
    await expect(revenueRow(page, zero.id).locator("td.money")).toContainText("¥0.00");
    await expect(revenueRow(page, zero.id)).not.toContainText("无快照");
    await expect(page.locator('[data-testid="asset-revenue-summary"]')).toContainText(
      "有快照 1 套 · 无快照 1 套",
    );
  } finally {
    await app.stop();
  }
});

test("7. D4 到期不终止、不释放资产：到期仍计入、在租、剩余天数为负", async ({ page }) => {
  const app = await startApp();
  try {
    const stamp = newStamp();
    const party = await seedParty(page, app, `E2E 到期租户 ${stamp}`);
    const asset = await seedAsset(page, app, `E2E 到期资产 ${stamp}`, 3000);
    const contract = await seedContract(page, app, {
      title: `E2E 到期合同 ${stamp}`,
      party_b_id: party.id,
      year: new Date().getFullYear(),
      lease_start: localDay(-40),
      lease_end: localDay(-1),
      status: "active",
      assets: [{ asset_id: asset.id }],
    });
    const detail = await api<ContractDetail>(page, app, "GET", `/contracts/${contract.id}`);
    expect(detail.contract.status).toBe("active");
    expect(detail.contract.amount).toBeGreaterThan(0);
    const expectedCents = Math.round(detail.contract.amount * 100);

    const data = await revenue(page, app, { q: stamp });
    const row = rowOf(data, asset.id);
    expect(row.total_contracted_cents).toBe(expectedCents);
    expect(row.lease_status).toBe("rented");
    expect(row.days_remaining).toBe(-1);
    expect(row.expiry_state).toBe("expired");

    await openAssets(page, app);
    await page.locator("#assetRevenueQuery").fill(stamp);
    await expect(revenueRow(page, asset.id).locator("td.money")).toHaveAttribute(
      "data-cents",
      String(expectedCents),
    );
    await expect(revenueRow(page, asset.id)).toContainText("在租");
    await expect(revenueRow(page, asset.id)).toContainText("-1");
    const assetRow = page.locator(`#assetTable tbody tr[data-id="${asset.id}"]`);
    await expect(assetRow).toBeVisible();
    await expect(await assetCellByHeader(page, assetRow, "租赁状态")).toHaveText("在租");

    const afterDetail = await api<ContractDetail>(page, app, "GET", `/contracts/${contract.id}`);
    expect(afterDetail.contract.status).toBe("active");
    expect(afterDetail.contract.terminated_on ?? "").toBe("");
  } finally {
    await app.stop();
  }
});

test("8. 实时刷新与只读边界：外部写入后收益面板自动更新且合同/收款不变", async ({ page }) => {
  const app = await startApp();
  try {
    const stamp = newStamp();
    const party = await seedParty(page, app, `E2E 实时租户 ${stamp}`);
    const asset = await seedAsset(page, app, `E2E 实时资产 ${stamp}`, 3000);
    await openAssets(page, app);
    await page.locator("#assetRevenueQuery").fill(stamp);
    const row = revenueRow(page, asset.id);
    await expect(row).toBeVisible();
    await expect(row.locator("td.money")).toHaveAttribute("data-cents", "0");

    const c1 = await seedContract(page, app, {
      title: `E2E 实时合同一 ${stamp}`,
      party_b_id: party.id,
      year: 2026,
      lease_start: "2026-01-01",
      lease_end: "2026-12-31",
      status: "active",
      assets: [{ asset_id: asset.id }],
    });
    await expect(row.locator("td.money")).toHaveAttribute("data-cents", "3600000", { timeout: 10000 });

    const detail1 = await api<ContractDetail>(page, app, "GET", `/contracts/${c1.id}`);
    expect(detail1.contract.amount).toBe(36000);
    expect(detail1.payments.length).toBe(0);
    const summaryBefore = JSON.stringify(detail1.payment_summary);

    await revenue(page, app, { q: stamp });
    const detail2 = await api<ContractDetail>(page, app, "GET", `/contracts/${c1.id}`);
    expect(detail2.contract.amount).toBe(36000);
    expect(JSON.stringify(detail2.payment_summary)).toBe(summaryBefore);
    expect(detail2.payments.length).toBe(0);

    await seedContract(page, app, {
      title: `E2E 实时合同二 ${stamp}`,
      party_b_id: party.id,
      year: 2025,
      lease_start: "2025-01-01",
      lease_end: "2025-12-31",
      status: "active",
      assets: [{ asset_id: asset.id }],
    });
    await expect(row.locator("td.money")).toHaveAttribute("data-cents", "7200000", { timeout: 10000 });
  } finally {
    await app.stop();
  }
});
