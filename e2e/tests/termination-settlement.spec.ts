// 终止结算预览（S4 / PAY-7）：截至终止日（含当天）重新核算应收——自动
// 计价合同按签约快照按自然月口径重算——并显示应补缴 / 应退 / 已结清与
// 押金已收（参考）。确认终止后服务端按同一口径留存结算金额，预览与记录
// 必须一致；提前终止日期早于起租日会被拒绝。
import { expect, test } from "./support/app-fixture";
import type { Page } from "@playwright/test";
import { trackConsoleErrors } from "./support/ui";

const API_HEADERS = { "X-Tengshou-App": "1" };

async function seedTenant(
  page: Page,
  app: { baseURL: string },
  name: string,
): Promise<string> {
  const response = await page.request.post(`${app.baseURL}/app/api/v1/parties`, {
    headers: API_HEADERS,
    data: { kind: "person", name, id_number: `TS${Date.now()}` },
  });
  expect(response.ok(), "新建相对方失败").toBeTruthy();
  const payload = (await response.json()) as { item: { id: string } };
  return payload.item.id;
}

async function seedAsset(
  page: Page,
  app: { baseURL: string },
  name: string,
  monthlyRent: number,
): Promise<string> {
  const response = await page.request.post(`${app.baseURL}/app/api/v1/assets`, {
    headers: API_HEADERS,
    data: {
      asset_type: "house",
      name,
      rent_scheme: "natural_month",
      monthly_rent: monthlyRent,
    },
  });
  expect(response.ok(), `新建资产失败：${await response.text()}`).toBeTruthy();
  const payload = (await response.json()) as { item: { id: string } };
  return payload.item.id;
}

async function seedPayment(
  page: Page,
  app: { baseURL: string },
  data: Record<string, unknown>,
): Promise<void> {
  const response = await page.request.post(`${app.baseURL}/app/api/v1/payments`, {
    headers: API_HEADERS,
    data,
  });
  expect(response.ok(), `登记收款失败：${await response.text()}`).toBeTruthy();
}

test("终止结算预览与最终结算一致，提前终止按签约快照核算", async ({ app, page }) => {
  const consoleErrors = trackConsoleErrors(page);
  const stamp = Date.now().toString(36);
  const tenantID = await seedTenant(page, app, `E2E 结算租户 ${stamp}`);
  const assetID = await seedAsset(page, app, `E2E 结算房产 ${stamp}`, 3100);

  // 整年合同 2026-01-01–2026-12-31，标准月租 3,100：签约金额 = 12 × 3,100。
  const createResponse = await page.request.post(
    `${app.baseURL}/app/api/v1/contracts`,
    {
      headers: API_HEADERS,
      data: {
        title: `E2E 结算合同 ${stamp}`,
        party_b_id: tenantID,
        year: 2026,
        status: "active",
        signed_on: "2026-01-01",
        lease_start: "2026-01-01",
        lease_end: "2026-12-31",
        assets: [{ asset_id: assetID }],
        deposit: 3100,
      },
    },
  );
  expect(createResponse.ok(), `新建合同失败：${await createResponse.text()}`).toBeTruthy();
  const created = (await createResponse.json()) as {
    item: { id: string; contract_no: string; amount: number };
  };
  const contract = created.item;
  expect(contract.amount, "整年合同金额应为 12 个月租金").toBe(37200);

  // 已收：租金 500（部分收）+ 押金 3,100（单独统计）。
  await seedPayment(page, app, {
    contract_id: contract.id,
    direction: "in",
    category: "rent",
    paid_on: "2026-02-01",
    amount: 500,
  });
  await seedPayment(page, app, {
    contract_id: contract.id,
    direction: "in",
    category: "deposit",
    paid_on: "2026-02-01",
    amount: 3100,
  });

  await page.goto(`${app.baseURL}/app/`, { waitUntil: "domcontentloaded" });
  await page.locator('#tabs button[data-tab="contracts"]').click();
  await page.locator("#contractSearch").fill(stamp);
  const ledgerRow = page.locator(`#contractTable tr[data-id="${contract.id}"]`);
  await expect(ledgerRow).toBeVisible();

  await test.step("打开终止对话框：预览按终止日重算并显示应补缴", async () => {
    await ledgerRow.locator('button[data-action="terminate"]').click();
    const dialog = page.locator("#terminateContractDialog");
    await expect(dialog).toBeVisible();
    const preview = dialog.locator("#terminationSettlementPreview");
    await dialog.locator("#terminateContractDate").fill("2026-03-14");
    // 1 月整月 3,100 + 2 月整月 3,100 + 3 月 1–14 日 14/31 × 3,100 = 7,600。
    await expect(preview).toContainText("¥7,600.00");
    await expect(preview).toContainText("已收（租金净额）");
    await expect(preview).toContainText("¥500.00");
    await expect(preview).toContainText("应补缴");
    await expect(preview).toContainText("¥7,100.00");
    // 押金已收只作参考，不并入应收。
    await expect(preview).toContainText("押金已收（参考）");
    await expect(preview).toContainText("¥3,100.00");
  });

  await test.step("日期变化即重算；早于起租日的中止日期被拒绝", async () => {
    const dialog = page.locator("#terminateContractDialog");
    const preview = dialog.locator("#terminationSettlementPreview");
    await dialog.locator("#terminateContractDate").fill("2026-03-15");
    // 3 月 1–15 日 15/31 × 3,100 = 1,500 → 应收 7,700。
    await expect(preview).toContainText("¥7,700.00");
    await expect(preview).toContainText("¥7,200.00");

    await dialog.locator("#terminateContractDate").fill("2025-12-31");
    await expect(preview).toContainText("终止日期不能早于租赁起租日");
    await dialog.locator("#terminateContractDate").fill("2026-03-14");
    await expect(preview).toContainText("¥7,600.00");
  });

  await test.step("确认终止：服务端留存结算金额与预览一致", async () => {
    const dialog = page.locator("#terminateContractDialog");
    await dialog.getByRole("button", { name: "确认终止" }).click();
    await expect(page.locator("#toast")).toContainText("已终止");
    await expect(page.locator("#toast")).toContainText("应补缴 ¥7,100.00");
    await expect(dialog).toBeHidden();

    const detailResponse = await page.request.get(
      `${app.baseURL}/app/api/v1/contracts/${contract.id}`,
      { headers: API_HEADERS },
    );
    expect(detailResponse.ok()).toBeTruthy();
    const detail = (await detailResponse.json()) as {
      contract: {
        status: string;
        terminated_on: string;
        termination_receivable?: number;
      };
      payment_summary: {
        receivable: number;
        rent_received: number;
        deposit_received: number;
        outstanding: number;
        state: string;
      };
    };
    expect(detail.contract.status).toBe("terminated");
    expect(detail.contract.terminated_on).toBe("2026-03-14");
    // 预览与最终结算一致：7,600（不是整年 37,200）。
    expect(detail.contract.termination_receivable).toBe(7600);
    expect(detail.payment_summary.receivable).toBe(7600);
    expect(detail.payment_summary.rent_received).toBe(500);
    expect(detail.payment_summary.deposit_received).toBe(3100);
    expect(detail.payment_summary.outstanding).toBe(7100);
    expect(detail.payment_summary.state).toBe("partial");
  });

  // 「早于起租日」的预览请求是预期内的校验拒绝：浏览器会为这次 400
  // 记一条资源错误，其余控制台错误一律不允许。
  const unexpectedErrors = consoleErrors.filter(
    (message) => !message.includes("status of 400"),
  );
  expect(unexpectedErrors, "页面不应有控制台错误").toEqual([]);
});

test("已签订合同经编辑弹窗终止：入口收敛到终止对话框并给出结算结论", async ({
  app,
  page,
}, testInfo) => {
  const consoleErrors = trackConsoleErrors(page);
  const stamp = Date.now().toString(36);
  const tenantID = await seedTenant(page, app, `E2E 编辑终止租户 ${stamp}`);
  const assetID = await seedAsset(page, app, `E2E 编辑终止房产 ${stamp}`, 3100);

  const createResponse = await page.request.post(`${app.baseURL}/app/api/v1/contracts`, {
    headers: API_HEADERS,
    data: {
      title: `E2E 编辑终止合同 ${stamp}`,
      party_b_id: tenantID,
      year: 2026,
      status: "active",
      signed_on: "2026-01-01",
      lease_start: "2026-01-01",
      lease_end: "2026-12-31",
      assets: [{ asset_id: assetID }],
      deposit: 3100,
    },
  });
  expect(createResponse.ok(), `新建合同失败：${await createResponse.text()}`).toBeTruthy();
  const created = (await createResponse.json()) as {
    item: { id: string; contract_no: string; amount: number };
  };
  const contract = created.item;
  expect(contract.amount, "整年合同金额应为 12 个月租金").toBe(37200);

  const billingResponse = await page.request.put(
    `${app.baseURL}/app/api/v1/contracts/${contract.id}/billing`,
    {
      headers: API_HEADERS,
      data: {
        rate_cents: 310000,
        unit: "month",
        month_basis: "calendar",
        prorate_denominator: "actual",
        boundary: "head_only",
        termination_prorate: true,
      },
    },
  );
  expect(billingResponse.ok(), `设置合同计费规则失败：${await billingResponse.text()}`).toBeTruthy();

  await seedPayment(page, app, {
    contract_id: contract.id,
    direction: "in",
    category: "rent",
    paid_on: "2026-02-01",
    amount: 500,
  });
  await seedPayment(page, app, {
    contract_id: contract.id,
    direction: "in",
    category: "deposit",
    paid_on: "2026-02-01",
    amount: 3100,
  });

  await test.step("步骤 1：接口断言编辑保存被拒（409 invalid_status）", async () => {
    const putResponse = await page.request.put(
      `${app.baseURL}/app/api/v1/contracts/${contract.id}`,
      {
        headers: API_HEADERS,
        data: {
          status: "terminated",
          terminated_on: "2026-01-20",
          termination_reason: "early",
        },
      },
    );
    expect(putResponse.status()).toBe(409);
    const putBody = await putResponse.text();
    expect(putBody).toContain("invalid_status");
    expect(putBody).toContain("终止合同");

    const detailResponse = await page.request.get(
      `${app.baseURL}/app/api/v1/contracts/${contract.id}`,
      { headers: API_HEADERS },
    );
    expect(detailResponse.ok()).toBeTruthy();
    const detail = (await detailResponse.json()) as { contract: { status: string } };
    expect(detail.contract.status).toBe("active");

    const billsResponse = await page.request.get(
      `${app.baseURL}/app/api/v1/contracts/${contract.id}/bills`,
      { headers: API_HEADERS },
    );
    expect(billsResponse.ok()).toBeTruthy();
    const bills = (await billsResponse.json()) as { total: number };
    expect(bills.total).toBe(0);
  });

  await page.goto(`${app.baseURL}/app/`, { waitUntil: "domcontentloaded" });
  await page.locator('#tabs button[data-tab="contracts"]').click();
  await page.locator("#contractSearch").fill(stamp);
  const ledgerRow = page.locator(`#contractTable tr[data-id="${contract.id}"]`);
  await expect(ledgerRow).toBeVisible();

  await test.step("步骤 2：编辑弹窗状态选项无「已终止」，出现「终止合同」入口", async () => {
    await ledgerRow.locator('button[data-action="edit"]').click();
    const editDialog = page
      .getByRole("dialog")
      .filter({ has: page.getByRole("heading", { name: /编辑合同/ }) });
    await expect(editDialog).toBeVisible();
    const statusOptions = editDialog.locator('#f_contract_status option:not([value=""])');
    await expect(statusOptions).toHaveText(["生效", "归档"]);
    await expect(statusOptions).toHaveCount(2);
    await expect(statusOptions.nth(0)).toHaveAttribute("value", "生效");
    await expect(statusOptions.nth(1)).toHaveAttribute("value", "归档");
    await expect(editDialog.locator("#contractLockNotice")).toContainText("终止合同");
    await expect(editDialog.locator("#openTerminateContractBtn")).toBeVisible();
    await expect(editDialog.locator("#openTerminateContractBtn")).toHaveText("终止合同");
  });

  await test.step("步骤 3：终止合同按钮打开终止对话框并显示结算预览", async () => {
    const editDialog = page
      .getByRole("dialog")
      .filter({ has: page.getByRole("heading", { name: /编辑合同/ }) });
    await editDialog.locator("#openTerminateContractBtn").click();
    await expect(editDialog).toBeHidden();
    const dialog = page.locator("#terminateContractDialog");
    await expect(dialog).toBeVisible();
    await dialog.locator("#terminateContractDate").fill("2026-01-20");
    await dialog.locator("#terminateContractReason").selectOption("early");
    const preview = dialog.locator("#terminationSettlementPreview");
    await expect(preview).toContainText("应收");
    await expect(preview).toContainText("¥2,000.00");
    await expect(preview).toContainText("已收（租金净额）");
    await expect(preview).toContainText("¥500.00");
    await expect(preview).toContainText("应补缴");
    await expect(preview).toContainText("¥1,500.00");
    await expect(preview).toContainText("押金已收（参考）");
    await expect(preview).toContainText("¥3,100.00");
    await expect(preview).toContainText("押金退还请另开退款收据");
  });

  await test.step("步骤 4：确认终止后 toast 给出结算结论", async () => {
    const dialog = page.locator("#terminateContractDialog");
    await dialog.getByRole("button", { name: "确认终止" }).click();
    await expect(dialog).toBeHidden();
    const toast = page.locator("#toast");
    await expect(toast).toContainText("已终止：应收 ¥2,000.00");
    await expect(toast).toContainText("已收（租金净额）¥500.00");
    await expect(toast).toContainText("应补缴 ¥1,500.00");
    await expect(toast).toContainText("押金已收（参考）¥3,100.00");
    await expect(toast).toContainText("押金单独统计、不并入应收");
    await expect(ledgerRow).toContainText("已终止");
  });

  await test.step("步骤 5：接口核对终止结果与末期账单", async () => {
    const detailResponse = await page.request.get(
      `${app.baseURL}/app/api/v1/contracts/${contract.id}`,
      { headers: API_HEADERS },
    );
    expect(detailResponse.ok()).toBeTruthy();
    const detail = (await detailResponse.json()) as {
      contract: { status: string; terminated_on: string; termination_receivable: number };
    };
    expect(detail.contract.status).toBe("terminated");
    expect(detail.contract.terminated_on).toBe("2026-01-20");
    expect(detail.contract.termination_receivable).toBe(2000);

    const billsResponse = await page.request.get(
      `${app.baseURL}/app/api/v1/contracts/${contract.id}/bills`,
      { headers: API_HEADERS },
    );
    expect(billsResponse.ok()).toBeTruthy();
    const bills = (await billsResponse.json()) as {
      total: number;
      items: Array<{ period_start: string; period_end: string; amount_cents: number; status: string }>;
    };
    expect(bills.total).toBe(1);
    expect(bills.items[0].period_start).toBe("2026-01-01");
    expect(bills.items[0].period_end).toBe("2026-01-19");
    expect(bills.items[0].amount_cents).toBe(190000);
    expect(bills.items[0].status).toBe("generated");
  });

  await test.step("步骤 6：新建弹窗状态选项不含「已终止」", async () => {
    await page.locator("#newContractBtn").click();
    const createDialog = page
      .getByRole("dialog")
      .filter({ has: page.getByRole("heading", { name: "新建合同" }) });
    await expect(createDialog).toBeVisible();
    const options = createDialog.locator('#f_contract_status option:not([value=""])');
    await expect(options).toHaveText(["草稿", "生效", "归档"]);
    expect((await options.allTextContents()).map((text) => text.trim())).not.toContain("已终止");
    await createDialog.getByRole("button", { name: "取消" }).click();
    await expect(createDialog).toBeHidden();
  });

  await test.step("步骤 7：应退 / 已结清分支与结算重取失败", async () => {
    const createActive = async (label: string, amount: number) => {
      const response = await page.request.post(`${app.baseURL}/app/api/v1/contracts`, {
        headers: API_HEADERS,
        data: {
          title: `E2E 编辑终止${label} ${stamp}`,
          party_b_id: tenantID,
          year: 2026,
          status: "active",
          signed_on: "2026-01-01",
          lease_start: "2026-01-01",
          lease_end: "2026-12-31",
          amount,
        },
      });
      expect(response.ok(), `新建${label}合同失败：${await response.text()}`).toBeTruthy();
      return ((await response.json()) as { item: { id: string } }).item;
    };

    const openTerminateFromRow = async (contractId: string, query: string) => {
      await page.locator("#contractSearch").fill(query);
      const row = page.locator(`#contractTable tr[data-id="${contractId}"]`);
      await expect(row).toBeVisible();
      await row.locator('button[data-action="terminate"]').click();
      const dialog = page.locator("#terminateContractDialog");
      await expect(dialog).toBeVisible();
      await dialog.locator("#terminateContractDate").fill("2026-01-20");
      return dialog;
    };

    // 应退：manual 合同 Amount 1000，已收租金 1200 → 应退 ¥200.00。
    const refund = await createActive("应退", 1000);
    await seedPayment(page, app, {
      contract_id: refund.id,
      direction: "in",
      category: "rent",
      paid_on: "2026-02-01",
      amount: 1200,
    });
    let dialog = await openTerminateFromRow(refund.id, `E2E 编辑终止应退 ${stamp}`);
    await expect(dialog.locator("#terminationSettlementPreview")).toContainText("应退");
    await dialog.getByRole("button", { name: "确认终止" }).click();
    await expect(dialog).toBeHidden();
    await expect(page.locator("#toast")).toContainText("应退 ¥200.00");

    // 已结清：manual 合同 Amount 1000，已收租金 1000 → 已结清。
    const settled = await createActive("已结清", 1000);
    await seedPayment(page, app, {
      contract_id: settled.id,
      direction: "in",
      category: "rent",
      paid_on: "2026-02-01",
      amount: 1000,
    });
    dialog = await openTerminateFromRow(settled.id, `E2E 编辑终止已结清 ${stamp}`);
    await expect(dialog.locator("#terminationSettlementPreview")).toContainText("已结清");
    await dialog.getByRole("button", { name: "确认终止" }).click();
    await expect(dialog).toBeHidden();
    await expect(page.locator("#toast")).toContainText("已结清");

    // 重取 getContractSettlement 失败：page.route 让成功终止后的 /settlement 返回 500，
    // error toast 出现且对话框照常关闭、台账照常刷新。
    const refetchFail = await createActive("重取失败", 1000);
    dialog = await openTerminateFromRow(refetchFail.id, `E2E 编辑终止重取失败 ${stamp}`);
    await expect(dialog.locator("#terminationSettlementPreview")).toContainText("¥1,000.00");
    await page.route(`**/app/api/v1/contracts/${refetchFail.id}/settlement*`, (route) =>
      route.fulfill({
        status: 500,
        contentType: "application/json",
        body: JSON.stringify({ error: { code: "internal", message: "结算服务暂不可用" } }),
      }),
    );
    await dialog.getByRole("button", { name: "确认终止" }).click();
    await expect(dialog).toBeHidden();
    await expect(page.locator("#toast")).toContainText("已终止（应收 ¥1,000.00）");
    await expect(page.locator("#toast")).toContainText("结算明细加载失败：结算服务暂不可用");
    await expect(page.locator(`#contractTable tr[data-id="${refetchFail.id}"]`)).toContainText("已终止");
    await page.unroute(`**/app/api/v1/contracts/${refetchFail.id}/settlement*`);
  });

  const unexpectedErrors = consoleErrors.filter((message) => !message.includes("status of 500"));
  expect(unexpectedErrors, "页面不应有控制台错误").toEqual([]);
});
