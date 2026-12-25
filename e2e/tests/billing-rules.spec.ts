// 计费规则与账单 E2E（WI-06 / REQ-017）：11 项场景。
// 设置页默认值、合同覆盖继承、整段生成、按月生成、明细文案（含规则行）、
// 算头不算尾天数、合同月 1/31→2/28、日转月、作废重生成、退租末期、尾差吸收。
// 造数走 /app/api/v1 真实接口，关键路径走页面；金额真值以接口返回的整数分为准。
import { expect, test } from "./support/app-fixture";
import { startApp, type AppHandle } from "./support/app";
import type { Locator, Page } from "@playwright/test";

const HEADERS = { "X-Tengshou-App": "1" };

interface BillDetailLine {
  kind: string;
  label: string;
  days?: number;
  denominator?: number;
  rate_cents?: number;
  amount_cents: number;
}

interface Bill {
  id: string;
  bill_no: string;
  period_index: number;
  period_start: string;
  period_end: string;
  amount_cents: number;
  status: string;
  note: string;
  detail: BillDetailLine[];
}

interface BillList {
  items: Bill[];
  total: number;
}

interface BillingRules {
  unit: string;
  month_basis: string;
  prorate_denominator: string;
  boundary: string;
  day_to_month: { enabled: boolean; month_days: number };
  termination_prorate: boolean;
  rate_cents: number;
}

const BASE_RULES: BillingRules = {
  unit: "month",
  month_basis: "calendar",
  prorate_denominator: "actual",
  boundary: "head_only",
  day_to_month: { enabled: false, month_days: 30 },
  termination_prorate: true,
  rate_cents: 300000,
};

async function api<T>(
  page: Page,
  app: AppHandle,
  method: "GET" | "POST" | "PUT",
  path: string,
  body?: unknown,
): Promise<T> {
  const response = await page.request.fetch(`${app.baseURL}/app/api/v1${path}`, {
    method,
    headers: HEADERS,
    data: body,
  });
  const text = await response.text();
  expect(response.ok(), `${method} ${path} 失败：${response.status()} ${text}`).toBeTruthy();
  return (text ? JSON.parse(text) : {}) as T;
}

async function setGlobalRules(
  page: Page,
  app: AppHandle,
  overrides: Partial<BillingRules> = {},
): Promise<void> {
  const body = { ...BASE_RULES, ...overrides };
  const view = await api<{ rules: BillingRules; source: string }>(
    page,
    app,
    "PUT",
    "/settings/billing-rules",
    body,
  );
  expect(view.rules.rate_cents).toBe(body.rate_cents);
}

let seedSeq = 0;

async function seedBillingContract(
  page: Page,
  app: AppHandle,
  leaseStart: string,
  leaseEnd: string,
): Promise<{ id: string; contractNo: string }> {
  const stamp = `${Date.now().toString(36)}${seedSeq++}`;
  const party = await api<{ item: { id: string } }>(page, app, "POST", "/parties", {
    kind: "person",
    name: `计费E2E租户${stamp}`,
    id_number: `BJE${stamp}`,
  });
  const contract = await api<{ item: { id: string; contract_no: string } }>(
    page,
    app,
    "POST",
    "/contracts",
    {
      party_b_id: party.item.id,
      year: 2026,
      title: `计费E2E合同 ${stamp}`,
      status: "active",
      signed_on: "2026-01-01",
      lease_start: leaseStart,
      lease_end: leaseEnd,
      amount: 1000,
    },
  );
  return { id: contract.item.id, contractNo: contract.item.contract_no };
}

async function openContract(
  page: Page,
  app: AppHandle,
  contractId: string,
): Promise<Locator> {
  await page.goto(`${app.baseURL}/app/`, { waitUntil: "domcontentloaded" });
  await page.locator("#tabs button[data-tab]").first().waitFor({ state: "visible" });
  await page.locator('#tabs button[data-tab="contracts"]').click();
  await expect(page.locator("#view-contracts")).toHaveClass(/active/);
  const row = page.locator(`#contractTable tr[data-id="${contractId}"]`);
  await expect(row).toBeVisible();
  await row.click();
  const dialog = page
    .getByRole("dialog")
    .filter({ has: page.getByRole("heading", { name: /编辑合同/ }) });
  await expect(dialog).toBeVisible();
  await expect(dialog.locator("#contractBills")).toBeVisible();
  return dialog;
}

async function generateBills(
  page: Page,
  app: AppHandle,
  contractId: string,
  body: Record<string, unknown>,
): Promise<BillList> {
  return api<BillList>(page, app, "POST", `/contracts/${contractId}/bills`, body);
}

async function listBills(
  page: Page,
  app: AppHandle,
  contractId: string,
  includeVoided?: boolean,
): Promise<BillList> {
  const suffix = includeVoided === undefined ? "" : `?include_voided=${includeVoided ? "1" : "0"}`;
  return api<BillList>(page, app, "GET", `/contracts/${contractId}/bills${suffix}`);
}

function byPeriod(items: Bill[]): Bill[] {
  return [...items].sort((a, b) => a.period_start.localeCompare(b.period_start));
}

test.describe("计费规则与账单（billing-rules）", () => {
  test("1. 设置页默认值：7 项规则内置默认与默认单价未配置", async ({ page }) => {
    const app = await startApp();
    try {
      await page.goto(`${app.baseURL}/app/`, { waitUntil: "domcontentloaded" });
      await page.locator("#tabs button[data-tab]").first().waitFor({ state: "visible" });
      await page.locator('#tabs button[data-tab="settings"]').click();
      await expect(page.locator("#view-settings")).toHaveClass(/active/);
      await expect(page.locator("#billingRulesPanel")).toBeVisible();
      await expect(page.locator("#billingRulesSource")).toContainText("全局默认");
      await expect(page.locator("#billingRuleUnit")).toHaveValue("month");
      await expect(page.locator("#billingRuleMonthBasis")).toHaveValue("calendar");
      await expect(page.locator("#billingRuleProrateDenominator")).toHaveValue("actual");
      await expect(page.locator("#billingRuleBoundary")).toHaveValue("head_only");
      await expect(page.locator("#billingRuleDayToMonthEnabled")).not.toBeChecked();
      await expect(page.locator("#billingRuleMonthDays")).toHaveValue("30");
      await expect(page.locator("#billingRuleTerminationProrate")).toBeChecked();
      await expect(page.locator("#billingRuleRateCents")).toHaveValue("");
      await expect(page.locator("#billingRuleBoundaryNotes")).toContainText("算头不算尾");
      await expect(page.locator("#billingRuleBoundaryNotes")).toContainText("1/31 → 2/28");
    } finally {
      await app.stop();
    }
  });

  test("2. 合同覆盖继承：全局默认 → 合同覆盖只改提供字段", async ({ page, app }) => {
    await setGlobalRules(page, app, { rate_cents: 300000, month_basis: "calendar" });
    const contract = await seedBillingContract(page, app, "2026-01-01", "2026-12-31");

    const before = await api<{ source: string; rules: BillingRules }>(
      page, app, "GET", `/contracts/${contract.id}/billing`,
    );
    expect(before.source).toBe("global");
    expect(before.rules.month_basis).toBe("calendar");
    expect(before.rules.rate_cents).toBe(300000);

    const overridden = await api<{ source: string; rules: BillingRules }>(
      page, app, "PUT", `/contracts/${contract.id}/billing`, { month_basis: "contract" },
    );
    expect(overridden.source).toBe("contract");
    expect(overridden.rules.month_basis).toBe("contract");
    // 未提供字段继承全局默认。
    expect(overridden.rules.unit).toBe("month");
    expect(overridden.rules.rate_cents).toBe(300000);

    const dialog = await openContract(page, app, contract.id);
    await expect(dialog.locator("#contractBillingSource")).toHaveAttribute("data-source", "contract");
    await expect(dialog.locator("#contractBillingSource")).toContainText("合同覆盖");
    await expect(dialog.locator("#contractBillingSummary")).toContainText("合同月");
  });

  test("3. 整段生成：默认 whole 一张、金额 36,000.00 元", async ({ page, app }) => {
    await setGlobalRules(page, app, { rate_cents: 300000 });
    const contract = await seedBillingContract(page, app, "2026-01-01", "2026-12-31");
    const dialog = await openContract(page, app, contract.id);
    await expect(dialog.locator("#contractBillsSummary")).toContainText("共 0 张账单");

    await dialog.locator("#generateBillBtn").click();
    const gen = page.locator("#generateBillDialog");
    await expect(gen).toBeVisible();
    await expect(page.locator("#generateBillModeWhole")).toBeChecked();
    await expect(page.locator("#generateBillRulePreview")).toContainText("计费单位：月租");
    await expect(page.locator("#generateBillRulePreview")).toContainText("单价：¥3,000.00");
    await expect(page.locator("#generateBillRuleSource")).toContainText("全局默认");
    await page.locator("#generateBillSubmitBtn").click();
    await expect(gen).toBeHidden();

    await expect(dialog.locator("#contractBillsSummary")).toContainText("共 1 张账单");
    await expect(dialog.locator("#contractBillsSummary")).toContainText("¥36,000.00");
    const row = dialog.locator("#contractBillsTable tbody tr[data-bill-no]").first();
    await expect(row).toContainText("2026-01-01 ～ 2026-12-31");
    await expect(row).toContainText("¥36,000.00");
    await expect(row).toContainText("已生成");

    const list = await listBills(page, app, contract.id);
    expect(list.total).toBe(1);
    expect(list.items[0]!.amount_cents).toBe(3600000);
    expect(list.items[0]!.period_start).toBe("2026-01-01");
    expect(list.items[0]!.period_end).toBe("2026-12-31");
    expect(list.items[0]!.bill_no).toMatch(/^BZ-2026-\d{4}$/);
  });

  test("4. 按月生成：3 期分期，末期吸收尾差后 Σ == 全段总额", async ({ page, app }) => {
    await setGlobalRules(page, app, { rate_cents: 1000 });
    const contract = await seedBillingContract(page, app, "2026-01-01", "2026-03-03");
    const dialog = await openContract(page, app, contract.id);
    await dialog.locator("#generateBillBtn").click();
    await expect(page.locator("#generateBillDialog")).toBeVisible();
    await page.locator("#generateBillModeMonthly").check();
    await page.locator("#generateBillSubmitBtn").click();
    await expect(page.locator("#generateBillDialog")).toBeHidden();

    await expect(dialog.locator("#contractBillsSummary")).toContainText("共 3 张账单");
    await expect(dialog.locator("#contractBillsSummary")).toContainText("¥20.97");
    await expect(dialog.locator("#contractBillsTable tbody tr[data-bill-no]")).toHaveCount(3);

    const list = await listBills(page, app, contract.id);
    expect(list.total).toBe(3);
    const items = byPeriod(list.items);
    expect(items.map((b) => [b.period_start, b.period_end])).toEqual([
      ["2026-01-01", "2026-01-31"],
      ["2026-02-01", "2026-02-28"],
      ["2026-03-01", "2026-03-03"],
    ]);
    expect(items.map((b) => b.amount_cents)).toEqual([1000, 1000, 97]);
    expect(items.reduce((sum, b) => sum + b.amount_cents, 0)).toBe(2097);
  });

  test("5. 明细文案（含规则行）：展开明细逐行展示规则行、整月部分、折算部分、合计", async ({ page, app }) => {
    await setGlobalRules(page, app, { rate_cents: 300000 });
    const contract = await seedBillingContract(page, app, "2026-01-01", "2026-01-31");
    const generated = await generateBills(page, app, contract.id, { mode: "whole" });
    const bill = generated.items[0]!;
    expect(bill.detail[0]!.kind).toBe("rule");
    expect(bill.detail[0]!.label).toContain("来源：全局默认");
    expect(bill.detail[0]!.label).toContain("单价：3,000.00 元");

    const dialog = await openContract(page, app, contract.id);
    const row = dialog.locator(`#contractBillsTable tr[data-bill-no="${bill.bill_no}"]`);
    await row.locator("button.bill-detail-toggle").click();
    const detailRow = dialog.locator("tr.bill-detail-row").first();
    await expect(detailRow).toContainText("规则行");
    await expect(detailRow).toContainText("来源：全局默认");
    await expect(detailRow).toContainText("整月部分");
    await expect(detailRow).toContainText("2026-01 整月");
    await expect(detailRow).toContainText("合计");
    await expect(detailRow.locator('[data-kind="rule"]')).toHaveCount(1);
    await expect(detailRow.locator('[data-kind="full_month"]')).toHaveCount(1);
    await expect(detailRow.locator('[data-kind="total"]')).toHaveCount(1);
    await expect(detailRow).toContainText("¥3,000.00");
  });

  test("6. 算头不算尾天数：退租日 1/20 时最后计费日为 1/19（19 天）", async ({ page, app }) => {
    await setGlobalRules(page, app, { rate_cents: 310000, boundary: "head_only" });
    const contract = await seedBillingContract(page, app, "2026-01-01", "2026-12-31");
    await api(page, app, "POST", `/contracts/${contract.id}/terminate`, {
      terminated_on: "2026-01-20", reason: "early", note: "计费E2E",
    });
    const list = await listBills(page, app, contract.id);
    expect(list.total).toBe(1);
    const bill = list.items[0]!;
    expect(bill.period_start).toBe("2026-01-01");
    expect(bill.period_end).toBe("2026-01-19");
    expect(bill.period_end).not.toBe("2026-01-20");
    const prorated = bill.detail.find((line) => line.kind === "prorated");
    expect(prorated?.days).toBe(19);
    expect(prorated?.denominator).toBe(31);
    expect(bill.amount_cents).toBe(190000);

    const dialog = await openContract(page, app, contract.id);
    const row = dialog.locator(`#contractBillsTable tr[data-bill-no="${bill.bill_no}"]`);
    await expect(row).toContainText("2026-01-01 ～ 2026-01-19");
    await row.locator("button.bill-detail-toggle").click();
    await expect(dialog.locator("tr.bill-detail-row").first()).toContainText("19/31");
  });

  test("7. 合同月 1/31→2/28：合同月边界从 1/31 起租，下一合同月首日为 2/28", async ({ page, app }) => {
    await setGlobalRules(page, app, { month_basis: "contract", rate_cents: 1000 });
    const contract = await seedBillingContract(page, app, "2026-01-31", "2026-02-28");
    const generated = await generateBills(page, app, contract.id, { mode: "monthly" });
    expect(generated.total).toBe(2);
    const items = byPeriod(generated.items);
    expect(items[0]!.period_start).toBe("2026-01-31");
    expect(items[0]!.period_end).toBe("2026-02-27");
    expect(items[1]!.period_start).toBe("2026-02-28");
    expect(items[1]!.period_end).toBe("2026-02-28");
    expect(items[0]!.detail.some((line) => line.kind === "full_month")).toBe(true);
  });

  test("8. 日转月：日租 100 元 × 31 天、day_to_month 开启 → 1 个月 + 1 天", async ({ page, app }) => {
    await setGlobalRules(page, app, {
      unit: "day",
      day_to_month: { enabled: true, month_days: 30 },
      rate_cents: 10000,
    });
    const contract = await seedBillingContract(page, app, "2026-01-01", "2026-01-31");
    const generated = await generateBills(page, app, contract.id, { mode: "whole" });
    const bill = generated.items[0]!;
    expect(bill.amount_cents).toBe(310000);
    const full = bill.detail.find((line) => line.kind === "full_month");
    expect(full?.label).toBe("整月 1 个月（30 天/月）");
    const rest = bill.detail.find((line) => line.kind === "prorated");
    expect(rest?.label).toBe("剩余 1 天");
    expect(bill.detail.some((line) => line.kind === "daily")).toBe(false);
  });

  test("9. 作废重生成：voided 保留号码，同周期重新生成新账单", async ({ page, app }) => {
    await setGlobalRules(page, app, { rate_cents: 300000 });
    const contract = await seedBillingContract(page, app, "2026-05-01", "2026-05-31");
    const first = (await generateBills(page, app, contract.id, { mode: "whole" })).items[0]!;

    const dialog = await openContract(page, app, contract.id);
    const row = dialog.locator(`#contractBillsTable tr[data-bill-no="${first.bill_no}"]`);
    await expect(row).toHaveAttribute("data-bill-status", "generated");
    page.once("dialog", (confirm) => void confirm.accept());
    await row.locator('button:has-text("作废")').click();
    await expect(dialog.locator(`#contractBillsTable tr[data-bill-no="${first.bill_no}"]`)).toHaveAttribute(
      "data-bill-status", "voided",
    );
    expect((await listBills(page, app, contract.id, false)).total).toBe(0);
    expect((await listBills(page, app, contract.id)).total).toBe(1);

    const regen = (await generateBills(page, app, contract.id, { mode: "whole" })).items[0]!;
    expect(regen.id).not.toBe(first.id);
    expect(regen.bill_no).not.toBe(first.bill_no);
    expect(regen.status).toBe("generated");
    expect(regen.amount_cents).toBe(first.amount_cents);
    expect((await listBills(page, app, contract.id)).total).toBe(2);
    expect((await listBills(page, app, contract.id, false)).total).toBe(1);
  });

  test("10. 退租末期：终止时生成截止 6/29 的退租末期账单", async ({ page, app }) => {
    await setGlobalRules(page, app, { rate_cents: 300000, boundary: "head_only", termination_prorate: true });
    const contract = await seedBillingContract(page, app, "2026-01-01", "2026-12-31");
    await api(page, app, "POST", `/contracts/${contract.id}/terminate`, {
      terminated_on: "2026-06-30", reason: "early", note: "计费E2E 退租",
    });
    const list = await listBills(page, app, contract.id);
    expect(list.total).toBe(1);
    const bill = list.items[0]!;
    expect(bill.period_start).toBe("2026-01-01");
    expect(bill.period_end).toBe("2026-06-29");
    expect(bill.note).toContain("退租末期账单");
    expect(bill.amount_cents).toBe(1790000);

    const dialog = await openContract(page, app, contract.id);
    await expect(dialog.locator("#contractBillsTable")).toContainText("2026-01-01 ～ 2026-06-29");
    await expect(dialog.locator("#contractBillsTable")).toContainText("¥17,900.00");
  });

  test("11. 尾差吸收：合同月按月批量末期尾差调整后 Σ == 全段总额", async ({ page, app }) => {
    await setGlobalRules(page, app, { month_basis: "contract", rate_cents: 1000 });
    const contract = await seedBillingContract(page, app, "2026-01-31", "2026-03-31");
    const generated = await generateBills(page, app, contract.id, { mode: "monthly" });
    expect(generated.total).toBeGreaterThan(1);
    const sum = generated.items.reduce((acc, b) => acc + b.amount_cents, 0);
    expect(sum).toBe(2032);
    const last = byPeriod(generated.items).at(-1)!;
    const tail = last.detail.find((line) => line.kind === "tail_adjustment");
    expect(tail, "末期账单应含「末期尾差吸收」明细行").toBeTruthy();
    expect(tail?.amount_cents).not.toBe(0);
    expect(last.detail.at(-1)?.kind).toBe("total");
  });
});
