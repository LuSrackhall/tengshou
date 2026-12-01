// 合同编号（te-bonbf）：新建态标注「留空自动生成」、不显示必填红星，
// 留空保存后由服务端分配 HT-<年>-NNNN；编辑态只读并标注「创建后不可修改」；
// 字段页的 contract_no 仍是 built_in 系统必填，语义不变。
// 只驱动发布形态的 tengshou-cli serve；断言走界面。
import type { Locator, Page } from "@playwright/test";
import { expect, test } from "./support/app-fixture";
import type { AppHandle } from "./support/app";
import { shot, trackConsoleErrors } from "./support/ui";

async function openNewContract(page: Page): Promise<Locator> {
  await page.locator('#tabs button[data-tab="contracts"]').click();
  await expect(page.locator("#view-contracts")).toHaveClass(/active/);
  await page.locator("#newContractBtn").click();
  const dialog = page
    .getByRole("dialog")
    .filter({ has: page.getByRole("heading", { name: "新建合同" }) });
  await expect(dialog).toBeVisible();
  return dialog;
}

async function seedParty(
  page: Page,
  app: AppHandle,
  name: string,
  idNumber: string,
): Promise<void> {
  const response = await page.request.post(`${app.baseURL}/app/api/v1/parties`, {
    headers: { "X-Tengshou-App": "1" },
    data: { kind: "person", name, id_number: idNumber },
  });
  expect(response.ok(), `新建档案 ${name} 失败`).toBeTruthy();
}

test.describe("合同编号：新建留空自动生成", () => {
  test("新建态提示留空自动生成并自动分配编号，编辑态只读，字段页语义不变", async ({
    app,
    page,
  }, testInfo) => {
    const consoleErrors = trackConsoleErrors(page);
    const stamp = Date.now().toString(36);
    const partyName = `E2E 编号租户 ${stamp}`;
    const contractTitle = `E2E 编号合同 ${stamp}`;
    await seedParty(page, app, partyName, `N${stamp}`);

    await page.goto(`${app.baseURL}/app/`, { waitUntil: "domcontentloaded" });
    const dialog = await openNewContract(page);
    const noLabel = dialog.locator('label[for="f_contract_contract_no"]');
    const noInput = dialog.locator("#f_contract_contract_no");

    await test.step("新建态：无必填红星，标注并占位「留空自动生成」", async () => {
      await expect(noLabel).toContainText("合同编号");
      await expect(noLabel.locator(".req-note")).toHaveText("留空自动生成");
      await expect(noLabel.locator(".req")).toHaveCount(0);
      await expect(noInput).toHaveAttribute("placeholder", "留空自动生成");
      await expect(noInput).toHaveValue("");
      await shot(page, testInfo, "01-新建态留空自动生成");
    });

    await test.step("留空保存成功，台账出现 HT-<年>-NNNN 编号", async () => {
      const partyField = dialog.locator('.picker-field[data-key="party_b"]');
      await partyField.locator("#f_contract_party_b").fill(partyName);
      await partyField
        .locator(`#partyBPickerList button[data-party-id]:has-text("${partyName}")`)
        .click();
      await expect(partyField.locator(".picker-selected")).toContainText(partyName);

      await dialog.locator("#f_contract_title").fill(contractTitle);
      await dialog.getByRole("button", { name: "保存", exact: true }).click();
      await expect(dialog).toBeHidden();
      await expect(page.locator("#toast")).toContainText("合同已保存");
      const row = page.locator(
        `#contractTable tr[data-id]:has-text("${contractTitle}")`,
      );
      await expect(row).toBeVisible();
      await expect(row).toContainText(/HT-\d{4}-\d{4}/);
      await shot(page, testInfo, "02-留空保存后自动分配编号");
    });

    await test.step("编辑态：编号只读，注记为「创建后不可修改」，无红星", async () => {
      const row = page.locator(
        `#contractTable tr[data-id]:has-text("${contractTitle}")`,
      );
      await row.locator('button[data-action="edit"]').click();
      const editDialog = page
        .getByRole("dialog")
        .filter({ has: page.getByRole("heading", { name: /编辑合同/ }) });
      await expect(editDialog).toBeVisible();
      const editLabel = editDialog.locator('label[for="f_contract_contract_no"]');
      await expect(editLabel.locator(".req-note")).toHaveText("创建后不可修改");
      await expect(editLabel.locator(".req")).toHaveCount(0);
      await expect(editDialog.locator("#f_contract_contract_no")).toBeDisabled();
      await shot(page, testInfo, "03-编辑态只读与注记");
      await editDialog.getByRole("button", { name: "取消", exact: true }).click();
      await expect(editDialog).toBeHidden();
    });

    await test.step("字段页：合同编号仍是系统必填，语义不变", async () => {
      await page.locator('#tabs button[data-tab="fields"]').click();
      await expect(page.locator("#view-fields")).toHaveClass(/active/);
      const fieldRow = page.locator(
        '#view-fields tbody tr[data-id]:has(td:first-child:has-text("合同编号"))',
      );
      await expect(fieldRow).toBeVisible();
      await expect(fieldRow).toContainText("系统字段·锁定");
      await expect(fieldRow).toContainText("系统必填·不可取消");
      await shot(page, testInfo, "04-字段页语义不变");
    });

    expect(
      consoleErrors,
      `浏览器控制台出现错误：\n${consoleErrors.join("\n")}`,
    ).toEqual([]);
  });
});
