// 教程与验收报告的场景加强（te-u0c3z）：把 S1–S5 新功能从「文案级提及」
// 升级为「场景级覆盖」——合同生效、收款与三联收据、履约看板、资产在租
// 视图四个业务步骤。界面动作全部真实点击并由 FrameRecorder 采集成
// 报告/教程分镜；唯一的接口调用是仪表盘步骤前预置一份「已到期仍欠款」
// 的演示合同（李秀兰），让快捷预设与三维徽标有可对比的第二条数据。
//
// 日期口径与后端派生一致：剩余天数 = 到期日 − 今天（本地日历日差）。
import { expect, type Locator, type Page } from "@playwright/test";
import { appUrl } from "./business-api";
import type { FrameRecorder } from "./business-frames";
import {
  ASSET_NAME,
  LEASE_END,
  LEASE_START,
  PARTY_A_NAME,
  PARTY_B_NAME,
} from "./business-scenario";

const API_HEADERS = { "X-Tengshou-App": "1" };

/** 本地日期 +offset 天：与后端倒计时/在租派生的「今天」口径一致。 */
function utcDay(offset: number): string {
  const date = new Date();
  date.setDate(date.getDate() + offset);
  const month = String(date.getMonth() + 1).padStart(2, "0");
  const day = String(date.getDate()).padStart(2, "0");
  return `${date.getFullYear()}-${month}-${day}`;
}

function moneyText(value: number): string {
  return `¥${value.toLocaleString("en-US", {
    minimumFractionDigits: 2,
    maximumFractionDigits: 2,
  })}`;
}

/**
 * 标准月租合同按自然月期初到期的应收（与后端口径一致；本场景起租日为月初）。
 * 用于让业务验收断言跟随运行日期，不把「今天」写死。
 */
function dueReceivableForNaturalMonth(
  startISO: string,
  endISO: string,
  monthly: number,
  total: number,
): number {
  const today = utcDay(0);
  if (today < startISO) {
    return 0;
  }
  if (today >= endISO) {
    return total;
  }
  const start = new Date(`${startISO}T00:00:00Z`);
  const current = new Date(`${today}T00:00:00Z`);
  const months =
    (current.getUTCFullYear() - start.getUTCFullYear()) * 12 +
    (current.getUTCMonth() - start.getUTCMonth()) +
    1;
  return Math.min(total, months * monthly);
}

/** 到期日距「今天」的日历天数（与后端派生口径一致）。 */
function daysUntil(dateISO: string): number {
  const today = Date.parse(`${utcDay(0)}T00:00:00Z`);
  const target = Date.parse(`${dateISO}T00:00:00Z`);
  return Math.round((target - today) / 86_400_000);
}

/** 按表头文本定位资产台账单元格：动态字段列数由字段定义决定。 */
async function cellByHeader(
  page: Page,
  row: Locator,
  label: string,
): Promise<Locator> {
  const headers = page.locator("#assetTable thead th");
  const count = await headers.count();
  for (let index = 0; index < count; index += 1) {
    const text = (await headers.nth(index).textContent())?.trim();
    if (text === label) {
      return row.locator("td").nth(index);
    }
  }
  throw new Error(`资产台账缺少列「${label}」`);
}

/**
 * 合同生效（签订）：在台账打开草稿合同，把状态改为「生效」并保存。
 * 生效先于扫码签名，签名内容版本才对应生效后的合同内容，不会被标记失效。
 */
export async function activateContract(
  page: Page,
  contractId: string,
  contractNo: string,
  frames?: FrameRecorder,
): Promise<string> {
  await page.locator('#tabs button[data-tab="contracts"]').click();
  await expect(page.locator("#view-contracts")).toHaveClass(/active/);
  const row = page.locator(`#contractTable tr[data-id="${contractId}"]`);
  await expect(row).toBeVisible();
  await frames?.capture("① 在合同台账点开刚保存的草稿合同", {
    targets: [row],
  });
  await row.click();
  const dialog = page
    .getByRole("dialog")
    .filter({ has: page.getByRole("heading", { name: /编辑合同/ }) });
  await expect(dialog).toBeVisible();
  const statusSelect = dialog.locator("#f_contract_status");
  await expect(statusSelect).toHaveValue("草稿");
  await statusSelect.selectOption("生效");
  await frames?.capture(
    "② 把状态从「草稿」改为「生效」：合同签订，双方/资产/租期/金额全部锁定",
    { region: dialog, targets: [statusSelect] },
  );
  await dialog.getByRole("button", { name: "保存", exact: true }).click();
  await expect(dialog).toBeHidden();
  await expect(row).toContainText("生效");
  await frames?.capture("③ 保存后合同状态为「生效」，房产随即转为在租", {
    targets: [row],
  });
  return (
    `合同 ${contractNo} 已从草稿推进为「生效」；内容（双方、房产、租期、` +
    "金额、押金）锁定，软件内不可再改，只能更换模板或终止后重新签订。"
  );
}

/**
 * 收款与三联收据：给已生效合同记一笔租金收款 8,000.00 元，服务端分配
 * 首张收据号 SJ-01-000001；核对三联（存根/收据/记账）与合同收款区块。
 */
export async function recordPaymentAndPrintReceipt(
  page: Page,
  contractId: string,
  contractNo: string,
  frames?: FrameRecorder,
): Promise<string> {
  const due = dueReceivableForNaturalMonth(LEASE_START, LEASE_END, 1500, 18000);
  // 上一步「生成最终合同 PDF」在合同编辑弹窗内完成，弹窗仍开着；
  // 先关闭再切换页面（backdrop 会拦截顶栏点击）。
  const leftoverEdit = page
    .getByRole("dialog")
    .filter({ has: page.getByRole("heading", { name: /编辑合同/ }) });
  if ((await leftoverEdit.count()) > 0) {
    await leftoverEdit.locator(".modal-head .close").click();
    await expect(leftoverEdit).toBeHidden();
  }
  await page.locator('#tabs button[data-tab="payments"]').click();
  await expect(page.locator("#view-payments")).toHaveClass(/active/);
  await page.locator("#newPaymentBtn").click();
  const dialog = page.locator("#paymentFormDialog");
  await expect(dialog).toBeVisible();
  await dialog.locator("#paymentContractSearch").fill(contractNo);
  await expect(dialog.locator("#paymentContractSelect")).toBeVisible();
  await dialog.locator("#paymentContractSelect").selectOption(contractId);
  const summary = dialog.locator("#paymentContractSummary");
  await expect(summary).toContainText("应收（合同）¥18,000.00");
  await expect(summary).toContainText(`到期应收 ${moneyText(due)}`);
  if (due > 0) {
    await expect(summary).toContainText("未收");
  }
  await dialog.locator("#paymentAmount").fill("8000");
  await dialog.locator("#paymentMethod").selectOption("现金");
  await dialog.locator("#paymentNote").fill("首期租金");
  await frames?.capture(
    "① 记一笔租金收款：选中已生效合同，金额 8,000.00、方式现金、备注首期租金",
    {
      region: dialog,
      targets: [
        dialog.locator("#paymentContractSummary"),
        dialog.locator("#paymentAmount"),
        dialog.locator("#paymentMethod"),
        dialog.locator("#paymentNote"),
      ],
    },
  );
  await dialog.locator("#paymentSaveBtn").click();
  const receipt = page.locator("#receiptPrintDialog");
  await expect(receipt).toBeVisible();
  await expect(receipt).toContainText("SJ-01-000001");
  const copies = receipt.locator(".receipt-copy");
  await expect(copies).toHaveCount(3);
  await expect(copies.nth(0)).toHaveAttribute("data-copy", "存根联");
  await expect(copies.nth(1)).toHaveAttribute("data-copy", "收据联");
  await expect(copies.nth(2)).toHaveAttribute("data-copy", "记账联");
  for (const copy of await copies.all()) {
    await expect(copy).toContainText("¥8,000.00");
    await expect(copy).toContainText("人民币捌仟元整");
    await expect(copy).toContainText(PARTY_A_NAME);
    await expect(copy).toContainText(PARTY_B_NAME);
    await expect(copy).toContainText(contractNo);
    await expect(copy).toContainText("本收据为内部收款凭证，非财政票据、非发票");
  }
  await frames?.capture(
    "② 首张收据号 SJ-01-000001：一张 A4 三联（存根联①/收据联②/记账联③），金额小写+大写一致",
    {
      region: receipt.locator("#receiptSheet"),
      targets: [copies.nth(0), copies.nth(1), copies.nth(2)],
    },
  );
  await receipt
    .locator(".modal-foot")
    .getByRole("button", { name: "关闭" })
    .click();
  await expect(receipt).toBeHidden();

  await page.locator('#tabs button[data-tab="contracts"]').click();
  const row = page.locator(`#contractTable tr[data-id="${contractId}"]`);
  await expect(row).toBeVisible();
  await row.click();
  const edit = page
    .getByRole("dialog")
    .filter({ has: page.getByRole("heading", { name: /编辑合同/ }) });
  await expect(edit).toBeVisible();
  const section = edit.locator("#contractPayments");
  await expect(section).toBeVisible();
  const paySummary = section.locator("#contractPaymentSummary");
  await expect(paySummary).toContainText("已收（租金）¥8,000.00");
  let collectionText = "";
  if (due > 8000) {
    collectionText = `欠款 ${moneyText(due - 8000)}、部分收`;
    await expect(paySummary).toContainText(`欠款 ${moneyText(due - 8000)}`);
    await expect(paySummary).toContainText("部分收");
  } else {
    collectionText = `预收 ${moneyText(8000 - due)}、已收齐`;
    await expect(paySummary).toContainText(`预收 ${moneyText(8000 - due)}`);
    await expect(paySummary).toContainText("已收齐");
  }
  await expect(section.locator("#contractPaymentTable")).toContainText(
    "SJ-01-000001",
  );
  await frames?.capture(
    `③ 合同详情收款区块：应收（合同）¥18,000.00 / 到期应收 ${moneyText(due)} / 已收（租金）¥8,000.00 / ${collectionText}`,
    { region: section, targets: [paySummary] },
  );
  await edit.locator(".modal-head .close").click();
  await expect(edit).toBeHidden();
  return (
    "已记录首笔租金收款 8,000.00 元，服务端分配首张收据号 SJ-01-000001；" +
    "三联收据（存根联/收据联/记账联）金额小写与中文大写一致；" +
    `合同收款区块显示 已收（租金）¥8,000.00、${collectionText}。`
  );
}

interface DemoContract {
  id: string;
  contractNo: string;
}

/** 预置一份「已到期仍欠款」的演示合同（数据经页面接口准备）。 */
async function seedExpiredDemoContract(page: Page): Promise<DemoContract> {
  const stamp = Date.now().toString(36);
  const tenantResponse = await page.request.post(
    appUrl(page, "/app/api/v1/parties"),
    {
      headers: API_HEADERS,
      data: { kind: "person", name: "李秀兰（演示）", id_number: `DM${stamp}` },
    },
  );
  expect(tenantResponse.ok(), "新建演示租户失败").toBeTruthy();
  const tenantId = ((await tenantResponse.json()) as { item: { id: string } })
    .item.id;
  const created = await page.request.post(
    appUrl(page, "/app/api/v1/contracts"),
    {
      headers: API_HEADERS,
      data: {
        title: "演示：已到期仍欠款（李秀兰）",
        party_b_id: tenantId,
        year: Number(utcDay(-400).slice(0, 4)),
        status: "active",
        signed_on: utcDay(-400),
        lease_start: utcDay(-400),
        lease_end: utcDay(-35),
        amount: 6000,
      },
    },
  );
  expect(created.ok(), `新建演示合同失败：${await created.text()}`).toBeTruthy();
  const item = (
    (await created.json()) as { item: { id: string; contract_no: string } }
  ).item;
  return { id: item.id, contractNo: item.contract_no };
}

/**
 * 履约看板：三维短徽标与汇总卡、快捷预设「已到期仍欠款」、阈值调整与
 * 剩余天数着色、行点击打开合同。看板数据 = 场景合同（已收 8,000，按到期
 * 口径显示已收齐/部分收）+ 预置的
 * 已到期未收款演示合同（李秀兰）。
 */
export async function runPerformanceDashboardStep(
  page: Page,
  contractId: string,
  contractNo: string,
  frames?: FrameRecorder,
): Promise<string> {
  const demo = await seedExpiredDemoContract(page);
  const heroDays = daysUntil(LEASE_END);
  // 到期口径：场景合同（自动计价 1,500/月，已收 8,000）与手工演示合同
  // （6,000，已到期）分别派生到期应收与欠款/预收。
  const heroDue = dueReceivableForNaturalMonth(LEASE_START, LEASE_END, 1500, 18000);
  const heroOutstanding = Math.max(0, heroDue - 8000);
  const heroPrepaid = heroDue < 8000 ? 8000 - heroDue : 0;
  await page.locator('#tabs button[data-tab="dashboard"]').click();
  await expect(page.locator("#view-dashboard")).toHaveClass(/active/);
  await expect(page.locator("#dashboardTable")).toBeVisible();
  const row = (id: string): Locator =>
    page.locator(`#dashboardTable tr[data-id="${id}"]`);
  const card = (group: string, key: string): Locator =>
    page.locator(
      `#dashboardSummary [data-group="${group}"] button[data-${group}-state="${key}"]`,
    );
  const hero = row(contractId);
  const demoRow = row(demo.id);

  await expect(page.locator("#dashboardTotal")).toHaveText("共 2 份合同");
  const amounts = page.locator('#dashboardSummary [data-group="amounts"]');
  await expect(amounts.locator('[data-amount="receivable"] b')).toHaveText(
    "¥24,000.00",
  );
  await expect(amounts.locator('[data-amount="due-receivable"] b')).toHaveText(
    moneyText(heroDue + 6000),
  );
  await expect(amounts.locator('[data-amount="received"] b')).toHaveText(
    "¥8,000.00",
  );
  await expect(amounts.locator('[data-amount="outstanding"] b')).toHaveText(
    moneyText(heroOutstanding + 6000),
  );
  await expect(amounts.locator('[data-amount="prepaid"] b')).toHaveText(
    moneyText(heroPrepaid),
  );
  await expect(amounts.locator('[data-amount="deposit-received"] b')).toHaveText(
    "¥0.00",
  );
  await expect(
    amounts.locator('[data-amount="rented-monthly-rent"] b'),
  ).toHaveText("¥1,500.00");

  // 三维短徽标（场景合同按收款/待办稳定可断言；租期随运行日期在
  // 履行中/即将到期之间变化，用正则兼容）。
  await expect(hero.locator(".perf-badge.lease")).toHaveText(
    /^(履行中|即将到期)$/,
  );
  if (heroOutstanding > 0) {
    await expect(hero.locator(".perf-badge.payment")).toHaveText("部分收");
    await expect(hero.locator(".perf-badge.payment")).toHaveClass(/warn/);
    await expect(hero.locator(".perf-badge.action")).toHaveText("待收款");
  } else {
    await expect(hero.locator(".perf-badge.payment")).toHaveText("已收齐");
    await expect(hero.locator(".perf-badge.payment")).toHaveClass(/ok/);
    await expect(hero.locator(".perf-badge.action")).toHaveText("无");
  }
  await expect(hero.locator("td.days-remaining")).toHaveText(String(heroDays));
  // 预置的到期欠款合同：三组徽标全为红色警示，倒计时为负数。
  await expect(demoRow.locator(".perf-badge.lease")).toHaveText("已到期未续签");
  await expect(demoRow.locator(".perf-badge.lease")).toHaveClass(/danger/);
  await expect(demoRow.locator(".perf-badge.payment")).toHaveText("未收");
  await expect(demoRow.locator(".perf-badge.action")).toHaveText(
    "待续签+待收款",
  );
  await expect(demoRow.locator("td.days-remaining")).toHaveText("-35");
  await expect(demoRow.locator("td.days-remaining")).toHaveClass(/overdue/);
  await frames?.capture(
    "① 履约看板：三维短徽标（租期/收款/待办）+ 汇总卡，金额与明细一致",
    {
      region: page.locator("#view-dashboard"),
      targets: [amounts, hero, demoRow],
    },
  );

  // 阈值调整：3650 天后本合同进入「即将到期」，剩余天数颜色随紧急度变化。
  const thresholdInput = page.locator("#dashboardThreshold");
  await thresholdInput.fill("3650");
  await thresholdInput.press("Tab");
  await expect(hero.locator(".perf-badge.lease")).toHaveText("即将到期");
  await expect(hero.locator("td.days-remaining")).toHaveClass(/attention/);
  await frames?.capture(
    "② 阈值调到 3650 天：本合同进入「即将到期」，剩余天数着色随紧急度渐进",
    { targets: [thresholdInput, hero] },
  );
  await thresholdInput.fill("30");
  await thresholdInput.press("Tab");
  await expect(thresholdInput).toHaveValue("30");

  // 快捷预设「已到期仍欠款」：租期（已到期未续签/已终止）× 收款（未收/部分收）。
  await page.locator("#dashboardPresetOverdue").click();
  await expect(page.locator("#dashboardTotal")).toHaveText("共 1 份合同");
  await expect(demoRow).toBeVisible();
  await expect(hero).toHaveCount(0);
  await expect(card("lease", "expired")).toHaveAttribute("aria-pressed", "true");
  await expect(card("payment", "unpaid")).toHaveAttribute(
    "aria-pressed",
    "true",
  );
  await frames?.capture(
    "③ 快捷预设「已到期仍欠款」：一屏只剩已到期未续签 × 未收的那份演示合同",
    { targets: [page.locator("#dashboardPresetOverdue"), demoRow] },
  );
  for (const [group, key] of [
    ["lease", "expired"],
    ["lease", "terminated"],
    ["payment", "unpaid"],
    ["payment", "partial"],
  ] as const) {
    await card(group, key).click();
  }
  await expect(page.locator("#dashboardTotal")).toHaveText("共 2 份合同");

  // 行点击打开对应合同。
  await hero.click();
  await expect(page.locator("#view-contracts")).toHaveClass(/active/);
  const dialog = page.locator('.modal[role="dialog"]');
  await expect(dialog).toBeVisible();
  await expect(dialog.locator(".modal-head h2")).toHaveText(
    `编辑合同 · ${contractNo}`,
  );
  await dialog.locator(".modal-head .close").click();
  await expect(dialog).toBeHidden();
  return (
    `履约看板显示两份合同的三维短徽标与汇总卡（合同应收 ¥24,000.00 / 到期应收 ` +
    `${moneyText(heroDue + 6000)} / 已收 ¥8,000.00 / 欠款 ${moneyText(heroOutstanding + 6000)} / ` +
    `预收 ${moneyText(heroPrepaid)}）；快捷预设「已到期仍欠款」筛出到期未收的` +
    "演示合同；阈值调整后租期徽标与剩余天数颜色即时变化；行点击打开合同。"
  );
}

/**
 * 资产在租视图：资产台账显示当前租户、当前合同号、合同到期、剩余天数、
 * 空置天数与租赁状态；租赁状态筛选与在租月租金合计。
 */
export async function runAssetLeaseViewStep(
  page: Page,
  contractNo: string,
  frames?: FrameRecorder,
): Promise<string> {
  await page.locator('#tabs button[data-tab="assets"]').click();
  await expect(page.locator("#view-assets")).toHaveClass(/active/);
  const row = page.locator(
    `#assetTable tbody tr[data-id]:has-text("${ASSET_NAME}")`,
  );
  await expect(row).toBeVisible();
  const days = String(daysUntil(LEASE_END));
  const tenantCell = await cellByHeader(page, row, "当前租户");
  await expect(tenantCell).toContainText(PARTY_B_NAME);
  await expect(tenantCell.locator(".contract-no")).toHaveText(contractNo);
  await expect(await cellByHeader(page, row, "合同到期")).toHaveText(LEASE_END);
  await expect(await cellByHeader(page, row, "剩余天数")).toHaveText(days);
  await expect(await cellByHeader(page, row, "空置天数")).toHaveText("—");
  await expect(await cellByHeader(page, row, "租赁状态")).toHaveText("在租");
  await expect(page.locator("#assetSummary")).toContainText(
    "在租月租金合计 1,500.00 元",
  );
  await frames?.capture(
    "① 资产在租视图：当前租户/合同号/合同到期/剩余天数/空置天数/租赁状态列",
    {
      region: page.locator("#assetTable"),
      targets: [
        tenantCell,
        await cellByHeader(page, row, "合同到期"),
        await cellByHeader(page, row, "剩余天数"),
        await cellByHeader(page, row, "空置天数"),
      ],
    },
  );
  const filter = page.locator("#assetLeaseStatusFilter");
  await filter.selectOption("rented");
  await expect(row).toBeVisible();
  await expect(page.locator("#assetSummary")).toContainText("仅在租");
  await frames?.capture(
    "② 租赁状态筛选「在租」：汇总行给出在租数量与在租月租金合计",
    { targets: [filter, page.locator("#assetSummary")] },
  );
  await filter.selectOption("");
  await expect(row).toBeVisible();
  return (
    `资产「${ASSET_NAME}」显示为在租：当前租户=${PARTY_B_NAME}、合同号=` +
    `${contractNo}、合同到期=${LEASE_END}、剩余天数=${days}、空置天数=—；` +
    "租赁状态筛选与在租月租金合计（1,500.00 元）可用。"
  );
}
