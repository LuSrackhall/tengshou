// issue #230：设置页「本单位（默认甲方）」与「PDF 字体 / 套印文字」两卡片、
// 档案页可发现性与 1440px 粘性操作列、demo 种子本方、标定编辑器字号提示、
// 默认甲方「最近使用 vs 本方」两处文案。
//
// 约定：
//   - 每个用例独占 startApp()（全新临时数据目录 + 空闲端口），try/finally 回收；
//   - page.request 一律传 `${app.baseURL}/app/api/v1/...` 绝对地址；
//   - 路径断言用 node:path 的 join 或平台无关正则；
//   - trackConsoleErrors 在 goto 前注册，consoleErrors 断言在 app.stop() 前。
// 用例 2 使用 page.route 替身是有意的测试边界：不通过删改宿主字体制造不可用态。
import { join } from "node:path";
import type { Locator, Page } from "@playwright/test";
import { repoRoot, startApp, type AppHandle } from "./support/app";
import { expect, test } from "./support/app-fixture";
import { addPlacement, locateAnchors } from "./support/business-calibrate";
import { importTemplate } from "./support/business-templates";
import {
  API_HEADERS,
  closeDialog,
  dialogByHeading,
  expectInside,
  expectPdfFontDom,
  fetchFontStatus,
  goContracts,
  goParties,
  goSettings,
  openNewContract,
  seedParty,
  seedPartyField,
  setRememberedPartyA,
  type FontStatusPayload,
} from "./support/settings-discovery";
import { trackConsoleErrors } from "./support/ui";

const FONT_UNAVAILABLE_BODY: FontStatusPayload = {
  available: false,
  source: "unavailable",
  source_label: "不可用",
  path: "",
  index: 0,
  name: "",
  data_fonts_dir: "/data/fonts",
  config_file: "/data/config.json",
  config_key: "pdf.font_path",
  env_var: "TENGHSHOU_FONT",
  restart_required: true,
  message: "未找到可用的中文字体",
};

const FONT_AVAILABLE_BODY: FontStatusPayload = {
  available: true,
  source: "configured",
  source_label: "显式配置",
  path: "/data/fonts/DemoCJK.ttf",
  index: 0,
  name: "Demo CJK",
  data_fonts_dir: "/data/fonts",
  config_file: "/data/config.json",
  config_key: "pdf.font_path",
  env_var: "TENGHSHOU_FONT",
  restart_required: true,
  message: "当前生效字体：/data/fonts/DemoCJK.ttf",
};

async function gotoApp(page: Page, app: AppHandle): Promise<void> {
  await page.goto(`${app.baseURL}/app/`, { waitUntil: "domcontentloaded" });
  await expect(page.locator("#meta")).toContainText("相对方");
}

/** 设置页两卡片的公共同步断言（不依赖字体可用性）。 */
async function expectSettingsCards(page: Page): Promise<void> {
  await expect(page.locator("#unitPartyPanel")).toBeVisible();
  await expect(page.locator("#pdfFontPanel")).toBeVisible();
  await expect(page.locator("#pdfFontChangeGuide")).toContainText("pdf.font_path");
  await expect(page.locator("#pdfFontChangeGuide")).toContainText("需重启腾手生效");
  await expect(page.locator("#pdfFontChangeGuide")).toContainText("TENGHSHOU_FONT");
  await expect(page.locator("#pdfFontOverlayNote")).toContainText("底稿");
  await expect(page.locator("#pdfFontOverlayNote")).toContainText("标定框只能调整字号");
}

test.describe("设置页核心冒烟", { tag: "@smoke" }, () => {
  test("两卡片可见、未设置本方提示、字体配置说明与默认甲方", async ({ page }) => {
    const stamp = Date.now().toString(36);
    const app = await startApp();
    const consoleErrors = trackConsoleErrors(page);
    try {
      const partyA = await seedParty(page, app, {
        kind: "organization",
        name: "冒烟甲方 A " + stamp,
        id_number: "MA" + stamp,
        is_self: false,
      });

      await gotoApp(page, app);
      await goSettings(page);
      await expect(page.locator("#unitPartyPanel")).toBeVisible();
      await expect(page.locator("#unitPartyEmpty")).toHaveText("尚未指定本方单位");
      await expect(page.locator("#unitPartyPanel")).toContainText("未手动选择过其他甲方时优先");
      await expect(page.locator("#unitPartyEditBtn")).toHaveText("选择/修改本单位");

      const partyB = await seedParty(page, app, {
        kind: "organization",
        name: "冒烟甲方 B " + stamp,
        id_number: "MB" + stamp,
        is_self: true,
      });
      await goParties(page);
      await expect(
        page.locator('#partyTable tr[data-id]:has-text("冒烟甲方 B ' + stamp + '")'),
      ).toHaveCount(1);
      await goSettings(page);
      await expect(page.locator("#unitPartyName")).toHaveText(partyB.name);
      await expect(page.locator("#unitPartyEmpty")).toHaveCount(0);

      await expectSettingsCards(page);
      const fontStatus = await fetchFontStatus(page, app.baseURL);
      await expectPdfFontDom(page, fontStatus);

      await goContracts(page);
      // 首次点 #newContractBtn 前显式等待 ContractsView 档案列表刷新（T3-RC-2）：
      // B 经 API 创建只能靠 SSE party 事件到达后刷新 props.parties。
      await expect(page.locator("#meta")).toContainText("相对方 2 个");
      const dialog = await openNewContract(page);
      await expect(dialog.locator("#f_contract_party_a")).toHaveValue(partyB.id);
      await expect(
        dialog.locator(".help", { hasText: "未手动选择过其他甲方时" }),
      ).toBeVisible();
      await closeDialog(dialog);

      await setRememberedPartyA(page, partyA.id);
      const dialogRecent = await openNewContract(page);
      await expect(dialogRecent.locator("#f_contract_party_a")).toHaveValue(partyA.id);
      await closeDialog(dialogRecent);

      await setRememberedPartyA(page, null);
      const dialogDefault = await openNewContract(page);
      await expect(dialogDefault.locator("#f_contract_party_a")).toHaveValue(partyB.id);
      await closeDialog(dialogDefault);

      await goSettings(page);
      await page.locator("#unitPartyEditBtn").click();
      const editDialog = dialogByHeading(page, "编辑相对方 · " + partyB.name);
      await expect(editDialog).toBeVisible();
      await expect(editDialog.locator("#f_party_is_self")).toBeChecked();
      await expect(
        editDialog.locator(".field:has(#f_party_is_self) .help"),
      ).toContainText("未手动选择过其他甲方时");
      await closeDialog(editDialog);

      expect(consoleErrors, consoleErrors.join("\n")).toEqual([]);
    } finally {
      await app.stop();
    }
  });
});

test.describe("设置页两卡片", () => {
  test("未设置本方时显示提示并可新建预勾选本方；保存后卡片与编辑弹窗联动", async ({
    page,
  }) => {
    const stamp = Date.now().toString(36);
    const app = await startApp();
    const consoleErrors = trackConsoleErrors(page);
    try {
      await gotoApp(page, app);
      await goSettings(page);
      await expect(page.locator("#unitPartyPanel")).toBeVisible();
      await expect(page.locator("#unitPartyEmpty")).toHaveText("尚未指定本方单位");
      await expect(page.locator("#unitPartyPanel")).toContainText("未手动选择过其他甲方时优先");
      await expect(page.locator("#unitPartyEditBtn")).toHaveText("选择/修改本单位");
      await expectSettingsCards(page);

      const fontStatus = await fetchFontStatus(page, app.baseURL);
      if (app.dataDir !== null) {
        expect(fontStatus.data_fonts_dir).toBe(join(app.dataDir, "fonts"));
        expect(fontStatus.config_file).toBe(join(app.dataDir, "config.json"));
      } else {
        expect(fontStatus.data_fonts_dir).not.toBe("");
        expect(fontStatus.config_file).not.toBe("");
        expect(fontStatus.data_fonts_dir).toMatch(/[/\\]fonts$/);
        expect(fontStatus.config_file).toMatch(/[/\\]config\.json$/);
      }
      await expectPdfFontDom(page, fontStatus);

      const createdName = "设置页新建单位 " + stamp;
      const renamed = "设置页改名单位 " + stamp;
      await page.locator("#unitPartyEditBtn").click();
      const createDialog = dialogByHeading(page, "新建相对方");
      await expect(createDialog).toBeVisible();
      await expect(createDialog.locator("#f_party_is_self")).toBeChecked();
      await createDialog.locator("#f_party_kind").selectOption("单位");
      await createDialog.locator("#f_party_name").fill(createdName);
      await createDialog.locator("#f_party_doc_number_0").fill("U" + stamp);
      await createDialog.getByRole("button", { name: "保存", exact: true }).click();
      await expect(createDialog).toBeHidden();
      await expect(page.locator("#unitPartyName")).toHaveText(createdName);
      await expect(page.locator("#unitPartyEmpty")).toHaveCount(0);
      await expect(page.locator("#view-settings")).toHaveClass(/active/);

      await page.locator("#unitPartyEditBtn").click();
      const editDialog = dialogByHeading(page, "编辑相对方 · " + createdName);
      await expect(editDialog).toBeVisible();
      await expect(editDialog.locator("#f_party_is_self")).toBeChecked();
      await editDialog.locator("#f_party_name").fill(renamed);
      await editDialog.getByRole("button", { name: "保存", exact: true }).click();
      await expect(editDialog).toBeHidden();
      await expect(page.locator("#unitPartyName")).toHaveText(renamed);

      expect(consoleErrors, consoleErrors.join("\n")).toEqual([]);
    } finally {
      await app.stop();
    }
  });
});

test.describe("PDF 字体只读卡片", () => {
  test("字体状态不可用不阻塞设置页 + 可用态展示路径（确定性路由替身）", async ({
    page,
  }) => {
    const appUnavailable = await startApp();
    const errorsA = trackConsoleErrors(page);
    try {
      await page.route("**/app/api/v1/settings/font", (route) =>
        route.fulfill({
          status: 200,
          contentType: "application/json",
          body: JSON.stringify(FONT_UNAVAILABLE_BODY),
        }),
      );
      await gotoApp(page, appUnavailable);
      await goSettings(page);
      await expect(page.locator("#pdfFontUnavailable")).toBeVisible();
      await expect(page.locator("#pdfFontUnavailable")).toContainText("未找到可用的中文字体");
      await expect(page.locator("#pdfFontChangeGuide")).toContainText("pdf.font_path");
      await expect(page.locator("#billingRulesPanel")).toBeVisible();
      await expect(page.locator("#lanModePanel")).toBeVisible();
      expect(errorsA, errorsA.join("\n")).toEqual([]);
    } finally {
      await appUnavailable.stop();
    }

    const appAvailable = await startApp();
    const errorsB = trackConsoleErrors(page);
    try {
      await page.route("**/app/api/v1/settings/font", (route) =>
        route.fulfill({
          status: 200,
          contentType: "application/json",
          body: JSON.stringify(FONT_AVAILABLE_BODY),
        }),
      );
      await gotoApp(page, appAvailable);
      await goSettings(page);
      await expect(page.locator("#pdfFontPath")).toHaveText("/data/fonts/DemoCJK.ttf");
      await expect(page.locator("#pdfFontSource")).toHaveText("显式配置");
      await expect(page.locator("#pdfFontChangeGuide")).toContainText("pdf.font_path");
      await expect(page.locator("#pdfFontOverlayNote")).toContainText("标定框只能调整字号");
      expect(errorsB, errorsB.join("\n")).toEqual([]);
    } finally {
      await appAvailable.stop();
    }
  });
});

test.describe("档案页可发现性", () => {
  test("本方提示、设置本方单位入口、点击行编辑、1440px 操作列可见", async ({
    page,
  }) => {
    const stamp = Date.now().toString(36);
    const app = await startApp();
    const consoleErrors = trackConsoleErrors(page);
    try {
      for (const field of [
        { key: "legal_representative", label: "法定代表人" },
        { key: "contact_phone", label: "联系电话" },
        { key: "emergency_contact", label: "紧急联系人" },
      ]) {
        await seedPartyField(page, app, field);
      }
      const longText = "某某".repeat(24);
      const selfName = "E2E 本方单位 " + stamp;
      const plainName = "E2E 普通单位 " + stamp;
      await seedParty(page, app, {
        kind: "organization",
        name: selfName,
        id_number: "SF" + stamp,
        is_self: true,
        data: { legal_representative: longText, contact_phone: "13800000001" },
      });
      await seedParty(page, app, {
        kind: "organization",
        name: plainName,
        id_number: "PL" + stamp,
        is_self: false,
        data: { contact_phone: "13800000002" },
      });

      await page.setViewportSize({ width: 1440, height: 960 });
      await gotoApp(page, app);
      await goParties(page);
      await expect(page.locator("#partyTable tr[data-id]").first()).toBeVisible();

      await expect(page.locator("#partySelfHint")).toBeVisible();
      await expect(page.locator("#partySelfHint")).toContainText("本方");
      await expect(page.locator("#partySelfHint")).toContainText("未手动选择过其他甲方时优先带出");
      await expect(page.locator("#partySelfHint")).toContainText("点击任意行可编辑");
      await expect(page.locator("#setSelfPartyBtn")).toHaveText("设置本方单位");
      const selfRow = page.locator(
        '#partyTable tbody tr[data-id]:has-text("' + selfName + '")',
      );
      await expect(selfRow.locator(".badge.self")).toHaveText("本方");

      const wrap = page.locator("#view-parties .table-wrap");
      const scrollMetrics = await wrap.evaluate((el) => ({
        scrollWidth: el.scrollWidth,
        clientWidth: el.clientWidth,
      }));
      expect(
        scrollMetrics.scrollWidth,
        "1440px 下档案表应出现横向溢出",
      ).toBeGreaterThan(scrollMetrics.clientWidth);
      const opsCell = selfRow.locator("td:has(> .actions)");
      const actionButtons = opsCell.locator("button");
      await expect(actionButtons).toHaveCount(3);
      const wrapBefore = await wrap.boundingBox();
      expect(wrapBefore).toBeTruthy();
      if (wrapBefore) {
        for (let i = 0; i < 3; i += 1) {
          const box = await actionButtons.nth(i).boundingBox();
          expect(box).toBeTruthy();
          if (box) {
            expectInside(box, wrapBefore, `滚动前按钮 ${i}`);
          }
        }
      }

      await wrap.evaluate((el) => {
        el.scrollLeft = el.scrollWidth - el.clientWidth;
      });
      const scrollLeft = await wrap.evaluate((el) => el.scrollLeft);
      expect(scrollLeft, "滚到最右后 scrollLeft 应大于 0").toBeGreaterThan(0);
      expect(await opsCell.evaluate((el) => getComputedStyle(el).position)).toBe("sticky");
      const opsHeader = page.locator("#partyTable thead th:last-child");
      expect(await opsHeader.evaluate((el) => getComputedStyle(el).position)).toBe("sticky");

      const wrapBox = await wrap.boundingBox();
      const headBox = await opsHeader.boundingBox();
      const cellBox = await opsCell.boundingBox();
      expect(wrapBox && headBox && cellBox).toBeTruthy();
      if (wrapBox && headBox && cellBox) {
        for (const [label, box] of [
          ["操作表头", headBox],
          ["操作单元格", cellBox],
        ] as const) {
          expectInside(box, wrapBox, label);
          expect(
            Math.abs(box.x + box.width - (wrapBox.x + wrapBox.width)),
            `${label}右缘应贴合容器右缘（容差 2px）`,
          ).toBeLessThanOrEqual(2);
        }
        for (let i = 0; i < 3; i += 1) {
          const box = await actionButtons.nth(i).boundingBox();
          expect(box).toBeTruthy();
          if (box) {
            expectInside(box, wrapBox, `滚动后按钮 ${i}`);
          }
        }
      }
      await wrap.evaluate((el) => {
        el.scrollLeft = 0;
      });

      await selfRow.locator("td").first().click();
      const rowDialog = dialogByHeading(page, "编辑相对方 · " + selfName);
      await expect(rowDialog).toBeVisible();
      await closeDialog(rowDialog);

      await opsCell.getByRole("button", { name: "编辑", exact: true }).click();
      const editDialog = dialogByHeading(page, "编辑相对方 · " + selfName);
      await expect(editDialog).toBeVisible();
      await closeDialog(editDialog);

      await page.locator("#setSelfPartyBtn").click();
      const selfDialog = dialogByHeading(page, "编辑相对方 · " + selfName);
      await expect(selfDialog).toBeVisible();
      await expect(selfDialog.locator("#f_party_is_self")).toBeChecked();
      await closeDialog(selfDialog);

      expect(consoleErrors, consoleErrors.join("\n")).toEqual([]);
    } finally {
      await app.stop();
    }
  });
});

test.describe("demo 种子本方", () => {
  test("档案列表显示本方徽标、设置页卡片显示本单位", async ({ page }) => {
    test.skip(
      Boolean(process.env.PLAYWRIGHT_BASE_URL?.trim()),
      "外部 PLAYWRIGHT_BASE_URL 模式不播种 demo",
    );
    const app = await startApp({ seedDemo: true });
    const consoleErrors = trackConsoleErrors(page);
    try {
      await gotoApp(page, app);
      await goParties(page);
      const demoRow = page.locator(
        '#partyTable tr[data-id]:has-text("幸福村股份经济合作社")',
      );
      await expect(demoRow).toHaveCount(1);
      await expect(demoRow.locator(".badge.self")).toHaveText("本方");
      await expect(
        page.locator('#partyTable tr[data-id]:has-text("张三") .badge.self'),
      ).toHaveCount(0);

      await goSettings(page);
      await expect(page.locator("#unitPartyName")).toHaveText("幸福村股份经济合作社");

      expect(consoleErrors, consoleErrors.join("\n")).toEqual([]);
    } finally {
      await app.stop();
    }
  });
});

test.describe("标定编辑器字号提示", () => {
  test("字号字段旁显示底稿字体提示", async ({ page }) => {
    const localApp = await startApp();
    const consoleErrors = trackConsoleErrors(page);
    try {
      await gotoApp(page, localApp);
      await expect(page.locator("#tabs")).toBeVisible();
      const templateName = "字号提示回归 " + Date.now().toString(36);
      const imported = await importTemplate(
        page,
        join(repoRoot(), "e2e", "fixtures", "template-assist.pdf"),
        templateName,
      );
      await page.locator('#tabs button[data-tab="templates"]').click();
      await page.locator(`#templateTable tr[data-id="${imported.templateId}"]`).click();
      await expect(page.locator("#tplCloseBtn")).toBeVisible();
      await page.locator("#tplZoom").selectOption("1");
      await expect(page.locator('.tpl-page[data-page="1"]')).toBeVisible();

      const anchors = await locateAnchors(page, imported.templateId, ["甲方名称："]);
      await addPlacement(page, {
        kind: "field",
        anchor: anchors.get("甲方名称：")!,
        binding: "contract.title",
      });
      await expect(page.locator("#tplFontSize")).toBeVisible();
      const hint = page.locator("#tplFontSizeHint");
      await expect(hint).toBeVisible();
      for (const text of ["标定框只调字号", "底稿", "Word", "重新导入底稿"]) {
        await expect(hint).toContainText(text);
      }

      expect(consoleErrors, consoleErrors.join("\n")).toEqual([]);
    } finally {
      await localApp.stop();
    }
  });
});

test.describe("档案默认甲方", () => {
  test("最近使用 vs 本方与两处文案（EX-008 / BR-8 / AC-7）", async ({ page }) => {
    const stamp = Date.now().toString(36);
    const localApp = await startApp();
    const consoleErrors = trackConsoleErrors(page);
    try {
      const partyA = await seedParty(page, localApp, {
        kind: "organization",
        name: "默认甲方 A " + stamp,
        id_number: "MC" + stamp,
        is_self: false,
      });
      const partyB = await seedParty(page, localApp, {
        kind: "organization",
        name: "默认甲方 B " + stamp,
        id_number: "MD" + stamp,
        is_self: true,
      });
      await gotoApp(page, localApp);
      await expect(page.locator("#meta")).toContainText("相对方 2 个");

      const dialogDefault = await openNewContract(page);
      await expect(dialogDefault.locator("#f_contract_party_a")).toHaveValue(partyB.id);
      await expect(
        dialogDefault.locator(".help", { hasText: "未手动选择过其他甲方时" }),
      ).toBeVisible();
      await closeDialog(dialogDefault);

      await setRememberedPartyA(page, partyA.id);
      const dialogRecent = await openNewContract(page);
      await expect(dialogRecent.locator("#f_contract_party_a")).toHaveValue(partyA.id);
      await closeDialog(dialogRecent);

      await setRememberedPartyA(page, null);
      const dialogBack = await openNewContract(page);
      await expect(dialogBack.locator("#f_contract_party_a")).toHaveValue(partyB.id);
      await closeDialog(dialogBack);

      await goParties(page);
      const selfRow = page.locator(
        '#partyTable tbody tr[data-id]:has-text("' + partyB.name + '")',
      );
      await expect(selfRow).toBeVisible();
      await selfRow.locator("td").first().click();
      const editDialog = dialogByHeading(page, "编辑相对方 · " + partyB.name);
      await expect(editDialog).toBeVisible();
      await expect(
        editDialog.locator(".field:has(#f_party_is_self) .help"),
      ).toContainText("未手动选择过其他甲方时");
      await closeDialog(editDialog);

      expect(consoleErrors, consoleErrors.join("\n")).toEqual([]);
    } finally {
      await localApp.stop();
    }
  });
});
