// 合同台账操作列几何断言（issue #157）：供扩展矩阵与独立 @smoke 共用。
import { expect, type Locator, type Page } from "@playwright/test";
import type { AppHandle } from "./app";

const TOLERANCE = 0.5;
const TABLE_WRAP = "#view-contracts .table-wrap";
const GEAR_BUTTON = "#contractTable thead th:last-child #ledgerColumnsBtn";
const API_HEADERS = { "X-Tengshou-App": "1" };

/** 固定先合同后相对方清理剩余 id，404 容忍、逐项移除、汇总非预期错误。 */
export async function cleanupSeededEntities(
  page: Page,
  app: AppHandle,
  contracts: string[],
  parties: string[],
  errors: string[] = [],
): Promise<void> {
  for (const id of [...contracts]) {
    const response = await page.request.delete(`${app.baseURL}/app/api/v1/contracts/${id}`, {
      headers: API_HEADERS,
    });
    if (!response.ok() && response.status() !== 404) {
      const message = `contract ${id} delete status ${response.status()}`;
      errors.push(message);
      console.error(message);
    }
    contracts.splice(contracts.indexOf(id), 1);
  }
  for (const id of [...parties]) {
    const response = await page.request.delete(`${app.baseURL}/app/api/v1/parties/${id}`, {
      headers: API_HEADERS,
    });
    if (!response.ok() && response.status() !== 404) {
      const message = `party ${id} delete status ${response.status()}`;
      errors.push(message);
      console.error(message);
    }
    parties.splice(parties.indexOf(id), 1);
  }
  if (errors.length > 0) {
    throw new Error(errors.join("; "));
  }
}

export async function resetViewportAndScroll(page: Page): Promise<void> {
  await page.setViewportSize({ width: 1440, height: 960 });
  await page.locator(TABLE_WRAP).evaluate((element) => {
    element.scrollLeft = 0;
  });
}

async function scrollWrapTo(page: Page, position: "start" | "end"): Promise<number> {
  const wrap = page.locator(TABLE_WRAP);
  await wrap.evaluate((element, target) => {
    element.scrollLeft = target === "end" ? element.scrollWidth - element.clientWidth : 0;
  }, position);
  const scrollLeft = await wrap.evaluate((element) => element.scrollLeft);
  if (position === "start") {
    expect(scrollLeft, "未滚回表格左端").toBe(0);
  } else {
    const maxScroll = await wrap.evaluate(
      (element) => element.scrollWidth - element.clientWidth,
    );
    expect(Math.abs(scrollLeft - maxScroll), "未滚到表格右端").toBeLessThanOrEqual(1);
    if (maxScroll > 0) {
      expect(scrollLeft, "表格存在横向滚动余量时未实际滚动").toBeGreaterThan(0);
    }
  }
  return scrollLeft;
}

async function assertRowShape(
  page: Page,
  rowId: string,
  label: string,
  scrollLeft: number,
): Promise<void> {
  const row = page.locator(`#contractTable tr[data-id="${rowId}"]`);
  const cell = row.locator("td:has(> .actions)");
  const actions = cell.locator(".actions");
  const wrapRect = await page.locator(TABLE_WRAP).boundingBox();
  const cellRect = await cell.boundingBox();
  const actionsRect = await actions.boundingBox();
  expect(wrapRect, `${label} scrollLeft=${scrollLeft} 表格容器不可见`).not.toBeNull();
  expect(cellRect, `${label} scrollLeft=${scrollLeft} 操作列不可见`).not.toBeNull();
  expect(actionsRect, `${label} scrollLeft=${scrollLeft} 操作按钮区不可见`).not.toBeNull();

  const cellStyle = await cell.evaluate((element) => {
    const style = getComputedStyle(element);
    return { width: element.getBoundingClientRect().width, position: style.position };
  });
  const flexWrap = await actions.evaluate((element) => getComputedStyle(element).flexWrap);
  expect(cellStyle.width, `${label} scrollLeft=${scrollLeft} 操作列宽度`).toBeGreaterThanOrEqual(251);
  expect(cellStyle.width, `${label} scrollLeft=${scrollLeft} 操作列宽度`).toBeLessThanOrEqual(255);
  expect(cellStyle.position, `${label} scrollLeft=${scrollLeft} 操作列未 sticky`).toBe("sticky");
  expect(flexWrap, `${label} scrollLeft=${scrollLeft} 操作按钮未换行`).toBe("wrap");

  const buttons: Locator = actions.locator("button[data-action]");
  const count = await buttons.count();
  expect(count, `${label} scrollLeft=${scrollLeft} 缺少操作按钮`).toBeGreaterThanOrEqual(4);
  const tops = new Set<number>();
  for (let index = 0; index < count; index += 1) {
    const button = buttons.nth(index);
    const text = (await button.textContent())?.trim() ?? "";
    const box = await button.boundingBox();
    expect(box, `${label} scrollLeft=${scrollLeft} 按钮 ${text} 不可见`).not.toBeNull();
    tops.add(Math.round(box!.y));
    expect(
      box!.x,
      `${label} scrollLeft=${scrollLeft} 按钮 ${text} 越过左边界`,
    ).toBeGreaterThanOrEqual(wrapRect!.x - TOLERANCE);
    expect(
      box!.x + box!.width,
      `${label} scrollLeft=${scrollLeft} 按钮 ${text} 越过右边界`,
    ).toBeLessThanOrEqual(wrapRect!.x + wrapRect!.width + TOLERANCE);
  }
  if (count === 5) {
    expect(actionsRect!.height, `${label} scrollLeft=${scrollLeft} 操作按钮区高度`).toBeGreaterThan(32);
    expect(tops.size, `${label} scrollLeft=${scrollLeft} 按钮未排成两行`).toBeGreaterThanOrEqual(2);
  } else {
    expect(tops.size, `${label} scrollLeft=${scrollLeft} 按钮异常换行`).toBe(1);
  }
}

async function assertClippedCells(page: Page, rowIds: string[], label: string): Promise<void> {
  const rendered = await page.locator("#contractTable tr[data-id]").evaluateAll((rows) =>
    rows.map((row) => row.getAttribute("data-id") ?? ""),
  );
  expect(rendered.length, `${label} 实际扫描行数与预期不符`).toBe(rowIds.length);
  const clipped = await page.locator("#contractTable tr[data-id]").evaluateAll((rows) => {
    const bad: string[] = [];
    for (const row of rows) {
      const id = row.getAttribute("data-id") ?? "";
      for (const cell of row.querySelectorAll("td")) {
        if (cell.querySelector(":scope > .actions")) {
          continue;
        }
        if (cell.scrollWidth > cell.clientWidth + 2) {
          bad.push(`${id}:${cell.textContent?.trim() ?? ""}`);
        }
      }
    }
    return bad;
  });
  expect(clipped, `${label} 数据列被裁切`).toEqual([]);
}

export async function assertGearInsideThead(page: Page, label: string): Promise<void> {
  const buttonBox = await page.locator(GEAR_BUTTON).boundingBox();
  const theadBox = await page.locator("#contractTable thead").boundingBox();
  expect(buttonBox, `${label} 列设置按钮不可见`).not.toBeNull();
  expect(theadBox, `${label} 表头不可见`).not.toBeNull();
  expect(buttonBox!.x, `${label} 列设置按钮越过表头左边界`).toBeGreaterThanOrEqual(
    theadBox!.x - TOLERANCE,
  );
  expect(buttonBox!.x + buttonBox!.width, `${label} 列设置按钮越过表头右边界`).toBeLessThanOrEqual(
    theadBox!.x + theadBox!.width + TOLERANCE,
  );
  expect(buttonBox!.y, `${label} 列设置按钮越过表头上边界`).toBeGreaterThanOrEqual(
    theadBox!.y - TOLERANCE,
  );
  expect(buttonBox!.y + buttonBox!.height, `${label} 列设置按钮越过表头下边界`).toBeLessThanOrEqual(
    theadBox!.y + theadBox!.height + TOLERANCE,
  );
  const wrapBox = await page.locator(TABLE_WRAP).boundingBox();
  expect(wrapBox, `${label} 表格容器不可见`).not.toBeNull();
  expect(
    buttonBox!.x,
    `${label} 列设置按钮不在可见表格右半区`,
  ).toBeGreaterThan(wrapBox!.x + wrapBox!.width / 2);
  expect(
    buttonBox!.x + buttonBox!.width,
    `${label} 列设置按钮未贴靠可见表格右边缘`,
  ).toBeGreaterThanOrEqual(wrapBox!.x + wrapBox!.width - 1 - TOLERANCE);
}

export async function assertLedgerColumnsEntry(page: Page, label: string): Promise<void> {
  const settingsBtn = page.locator("#contractTable thead #ledgerColumnsBtn");
  await expect(settingsBtn, `${label} 齿轮入口应唯一存在`).toHaveCount(1);
  await expect(settingsBtn, `${label} 齿轮入口不可见`).toBeVisible();
  await expect(settingsBtn.locator("svg"), `${label} 入口缺少齿轮 SVG`).toHaveCount(1);
  await expect(settingsBtn, `${label} 入口缺少 aria-label`).toHaveAttribute("aria-label", "列设置");
  await expect(settingsBtn, `${label} 入口缺少 title`).toHaveAttribute("title", "列设置");
  await expect(page.locator(GEAR_BUTTON), `${label} 入口不在表头最后一列`).toHaveCount(1);
  await expect(page.locator(".ledger-meta #ledgerColumnsBtn"), `${label} 摘要行仍有旧入口`).toHaveCount(0);
  await assertGearInsideThead(page, label);
  await settingsBtn.click();
  const ledgerDialog = page
    .getByRole("dialog")
    .filter({ has: page.getByRole("heading", { name: "台账列设置" }) });
  await expect(ledgerDialog, `${label} 点击齿轮未打开台账列设置弹窗`).toBeVisible();
  await ledgerDialog.getByRole("button", { name: "完成" }).click();
  await expect(ledgerDialog).toBeHidden();
}

async function assertAtCurrentScroll(
  page: Page,
  rowIds: string[],
  label: string,
  scrollLeft: number,
): Promise<void> {
  for (const rowId of rowIds) {
    await assertRowShape(page, rowId, label, scrollLeft);
  }
  await assertClippedCells(page, rowIds, label);
  await assertGearInsideThead(page, label);
}

/** 在指定滚动位置检查操作列按钮双边界、固定宽度、换行、列无裁切与齿轮列位置。 */
export async function assertActionButtonsVisible(
  page: Page,
  rowIds: string[],
  label: string,
  positions: Array<"start" | "end"> = [],
): Promise<void> {
  if (positions.length === 0) {
    const scrollLeft = await scrollWrapTo(page, "start");
    await assertAtCurrentScroll(page, rowIds, label, scrollLeft);
    return;
  }
  for (const position of positions) {
    const scrollLeft = await scrollWrapTo(page, position);
    await assertAtCurrentScroll(page, rowIds, `${label} ${position}`, scrollLeft);
  }
  const finalScrollLeft = await scrollWrapTo(page, "start");
  await assertAtCurrentScroll(page, rowIds, `${label} back-to-start`, finalScrollLeft);
}
