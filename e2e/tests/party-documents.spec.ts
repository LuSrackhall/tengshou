// 场景 H：主体多证件与单位负责人（te-x3jvk）。
//
// 业务含义：
//   - 档案表单的「证件号」单值输入改为证件列表：类型 + 号码 + 主证件，可增删改；
//   - 单位档案可选择个人档案作为负责人（法定代表人 / 经营者）；
//   - 模板可按证件类型分别取号（party_a.doc.credit_code / party_b.doc.id_card），
//     并可绑定负责人姓名与负责人证件（party_a.rep.name / party_a.rep.doc.id_card）；
//   - 自助录入按 (证件类型, 证件号) 查重：同号不同证类型不算重复。
//
// 只驱动发布形态服务；模板与合同数据经页面接口准备，生成结果用 PDF 文本断言。
import { readFile } from "node:fs/promises";
import { join } from "node:path";
import { expect, test } from "./support/business-fixture";
import { analyzePdf } from "./support/business-pdf";
import { repoRoot, type AppHandle } from "./support/app";
import { shot, trackConsoleErrors } from "./support/ui";
import type { Locator, Page, TestInfo } from "@playwright/test";

const APP_HEADERS = { "X-Tengshou-App": "1" };

// 1x1 PNG：服务端会把证件照压缩为 JPEG；尺寸只要求可解码。手写签名仍需在
// 画布上真实绘制（服务端会拒绝过小的签名图片）。
const ONE_PIXEL_PNG = Buffer.from(
  "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNkYAAAAAYAAjCB0C8AAAAASUVORK5CYII=",
  "base64",
);

interface PartyWire {
  id: string;
  name: string;
  id_number?: string;
  rep_party_id?: string;
  documents?: { type: string; number: string; primary: boolean }[];
}

interface ContractItem {
  id: string;
  title: string;
}

async function postJSON<T>(
  page: Page,
  app: AppHandle,
  path: string,
  data: unknown,
): Promise<T> {
  const response = await page.request.post(`${app.baseURL}/app/api/v1${path}`, {
    headers: APP_HEADERS,
    data,
  });
  expect(response.ok(), `POST ${path} → ${response.status()}`).toBeTruthy();
  return (await response.json()) as T;
}

async function getJSON<T>(page: Page, app: AppHandle, path: string): Promise<T> {
  const response = await page.request.get(`${app.baseURL}/app/api/v1${path}`);
  expect(response.ok(), `GET ${path} → ${response.status()}`).toBeTruthy();
  return (await response.json()) as T;
}

async function putJSON<T>(
  page: Page,
  app: AppHandle,
  path: string,
  data: unknown,
): Promise<T> {
  const response = await page.request.put(`${app.baseURL}/app/api/v1${path}`, {
    headers: APP_HEADERS,
    data,
  });
  expect(response.ok(), `PUT ${path} → ${response.status()}`).toBeTruthy();
  return (await response.json()) as T;
}

async function seedParty(
  page: Page,
  app: AppHandle,
  body: Record<string, unknown>,
): Promise<PartyWire> {
  const created = await postJSON<{ item: PartyWire }>(page, app, "/parties", body);
  return created.item;
}

async function openParties(page: Page, app: AppHandle): Promise<void> {
  await page.goto(`${app.baseURL}/app/`, { waitUntil: "domcontentloaded" });
  await page.locator('#tabs button[data-tab="parties"]').click();
  await expect(page.locator("#view-parties")).toHaveClass(/active/);
}

async function openNewParty(page: Page): Promise<Locator> {
  await page.locator("#newPartyBtn").click();
  const dialog = page
    .getByRole("dialog")
    .filter({ has: page.getByRole("heading", { name: "新建相对方", exact: true }) });
  await expect(dialog).toBeVisible();
  return dialog;
}

async function openEditParty(page: Page, name: string): Promise<Locator> {
  await page.locator(`#partyTable tr[data-id]:has-text("${name}")`).click();
  const dialog = page
    .getByRole("dialog")
    .filter({ has: page.getByRole("heading", { name: `编辑相对方 · ${name}` }) });
  await expect(dialog).toBeVisible();
  return dialog;
}

/** 手机页自助录入：选择证件类型、填号码、上传证件照、手写签名并提交。 */
async function submitEnroll(
  phone: Page,
  url: string,
  values: { name: string; docType: string; idNumber: string },
  testInfo: TestInfo,
  shotName: string,
): Promise<void> {
  const response = await phone.goto(url, { waitUntil: "domcontentloaded" });
  expect(response?.status()).toBe(200);
  await expect(phone.locator("#enrollCard")).toBeVisible();
  await phone.locator("#enrollName").fill(values.name);
  await phone.locator("#enrollDocType").selectOption(values.docType);
  await phone.locator("#enrollIDNumber").fill(values.idNumber);
  await phone.locator("#enrollIdFront").setInputFiles({
    name: "front.png", mimeType: "image/png", buffer: ONE_PIXEL_PNG,
  });
  await phone.locator("#enrollIdBack").setInputFiles({
    name: "back.png", mimeType: "image/png", buffer: ONE_PIXEL_PNG,
  });
  // te-g12xq：自助录入页与合同签名页共用签名板，先进入全屏层再手写。
  await phone.locator("#enrollSignBtn").click();
  await expect(phone.locator("#signFullscreen")).toBeVisible();
  const canvas = phone.locator("#pad");
  await canvas.scrollIntoViewIfNeeded();
  const box = await canvas.boundingBox();
  expect(box).not.toBeNull();
  if (box) {
    const startX = box.x + 40;
    const endX = box.x + box.width - 40;
    const midY = box.y + box.height / 2;
    await phone.mouse.move(startX, midY);
    await phone.mouse.down();
    for (let i = 1; i <= 24; i += 1) {
      const x = startX + ((endX - startX) * i) / 24;
      const y = midY + Math.sin(i / 1.7) * (box.height / 5);
      await phone.mouse.move(x, y, { steps: 3 });
    }
    await phone.mouse.up();
  }
  await phone.getByRole("button", { name: "确认签名", exact: true }).click();
  await expect(phone.locator("#signFullscreen")).toBeHidden();
  await expect(phone.locator("#enrollSignBtn")).toHaveClass(/signed/);
  await expect(phone.locator("#enrollSubmitBtn")).toBeEnabled();
  await phone.locator("#enrollSubmitBtn").click();
  await shot(phone, testInfo, shotName);
}

/** 生成一个新的自助建档二维码，返回手机页 URL。 */
async function createEnrollURL(page: Page, app: AppHandle): Promise<string> {
  const dialog = page.getByRole("dialog").filter({
    has: page.getByRole("heading", { name: "租户自助建档二维码" }),
  });
  if (await dialog.isVisible()) {
    await dialog.locator(".modal-head button.close").click();
    await expect(dialog).toBeHidden();
  }
  await page.locator("#enrollQrBtn").click();
  await expect(dialog).toBeVisible();
  await expect(dialog.locator("#enrollQrImg")).toBeVisible({ timeout: 15_000 });
  const urlText = (await dialog.locator(".sign-url").textContent())?.trim() ?? "";
  const token = urlText.split("/enroll/")[1] ?? "";
  expect(token).toHaveLength(64);
  return `${app.baseURL}/enroll/${token}`;
}

test.describe("场景 H1：档案多证件与单位负责人", () => {
  test("证件列表增删改、主证件切换与负责人选择", async ({ app, page }, testInfo) => {
    const consoleErrors = trackConsoleErrors(page);
    const stamp = Date.now().toString(36);
    const orgName = `多证件单位 ${stamp}`;
    const repName = `负责人 ${stamp}`;
    const creditCode = `91330100DOC${stamp.toUpperCase()}`;
    const idNumber = `33010219800101${stamp.slice(-4)}`;
    const passportNumber = `E${stamp.toUpperCase()}`;

    const rep = await seedParty(page, app, {
      kind: "person", name: repName, id_number: `11010119800101${stamp.slice(-4)}`,
    });

    await openParties(page, app);
    await test.step("新建单位档案：默认信用代码证件，追加身份证证件", async () => {
      const dialog = await openNewParty(page);
      await dialog.locator("#f_party_kind").selectOption("单位");
      await dialog.locator("#f_party_name").fill(orgName);
      // 类型切到单位后，第一条证件的默认类型自动跟随为统一社会信用代码。
      await expect(dialog.locator("#f_party_doc_type_0")).toHaveValue("credit_code");
      await dialog.locator("#f_party_doc_number_0").fill(creditCode);
      await dialog.locator("#partyAddDocBtn").click();
      await dialog.locator("#f_party_doc_type_1").selectOption("id_card");
      await dialog.locator("#f_party_doc_number_1").fill(idNumber);
      await expect(dialog.locator("#f_party_doc_primary_0")).toBeChecked();
      await shot(page, testInfo, "01-多证件新建");
      await dialog.getByRole("button", { name: "保存", exact: true }).click();
      await expect(dialog).toBeHidden();
    });

    let partyID = "";
    await test.step("服务端保存两条带类型证件，主证件号派生", async () => {
      const row = page.locator(`#partyTable tr[data-id]:has-text("${orgName}")`);
      await expect(row).toBeVisible();
      partyID = (await row.getAttribute("data-id")) ?? "";
      expect(partyID).not.toBe("");
      const detail = await getJSON<PartyWire>(page, app, `/parties/${partyID}`);
      expect(detail.id_number).toBe(creditCode);
      expect(detail.documents?.map((doc) => doc.type)).toEqual(["credit_code", "id_card"]);
      expect(detail.documents?.find((doc) => doc.primary)?.number).toBe(creditCode);
    });

    await test.step("编辑档案：追加护照、切换主证件为身份证", async () => {
      const dialog = await openEditParty(page, orgName);
      await expect(dialog.locator("#f_party_doc_number_0")).toHaveValue(creditCode);
      await expect(dialog.locator("#f_party_doc_number_1")).toHaveValue(idNumber);
      await dialog.locator("#partyAddDocBtn").click();
      await dialog.locator("#f_party_doc_type_2").selectOption("passport");
      await dialog.locator("#f_party_doc_number_2").fill(passportNumber);
      await dialog.locator("#f_party_doc_primary_1").check();
      await dialog.getByRole("button", { name: "保存", exact: true }).click();
      await expect(dialog).toBeHidden();

      const detail = await getJSON<PartyWire>(page, app, `/parties/${partyID}`);
      expect(detail.documents).toHaveLength(3);
      expect(detail.documents?.find((doc) => doc.primary)?.type).toBe("id_card");
      expect(detail.id_number).toBe(idNumber);
    });

    await test.step("编辑档案：删除护照并选择单位负责人", async () => {
      // 列表由 SSE/轮询异步刷新；等列表行显示新的主证件后再打开，确保弹窗
      // 拿到的是刚保存的三条证件，而不是上一轮的两条。
      await expect(
        page.locator(`#partyTable tr[data-id="${partyID}"]`),
      ).toContainText("居民身份证");
      const dialog = await openEditParty(page, orgName);
      await expect(dialog.locator(".doc-row")).toHaveCount(3);
      await dialog.locator('.doc-row[data-doc-index="2"]').getByRole("button", { name: "删除" }).click();
      await dialog.locator("#f_party_rep_party_id").selectOption({ label: repName });
      await dialog.getByRole("button", { name: "保存", exact: true }).click();
      await expect(dialog).toBeHidden();

      const detail = await getJSON<PartyWire>(page, app, `/parties/${partyID}`);
      expect(detail.documents).toHaveLength(2);
      expect(detail.documents?.some((doc) => doc.type === "passport")).toBe(false);
      expect(detail.rep_party_id).toBe(rep.id);
      await shot(page, testInfo, "02-负责人已设置");
    });

    // 列表证件列显示主证件（类型 + 号码）。
    await expect(
      page.locator(`#partyTable tr[data-id="${partyID}"]`),
    ).toContainText("居民身份证");

    expect(consoleErrors, consoleErrors.join("\n")).toEqual([]);
  });
});

test.describe("场景 H2：模板按证件类型与负责人取值生成", () => {
  test("party_a.doc.credit_code / party_b.doc.id_card / 负责人证件写入 PDF", async ({
    app,
    page,
  }, testInfo) => {
    const consoleErrors = trackConsoleErrors(page);
    const stamp = Date.now().toString(36);
    const templateName = `E2E 证件模板 ${stamp}`;
    const contractTitle = `E2E 证件合同 ${stamp}`;
    const creditCode = `91330100TY${stamp.toUpperCase()}`;
    const tenantID = `33010219800102${stamp.slice(-4)}`;
    const repIDNumber = `11010119800103${stamp.slice(-4)}`;
    const repName = `法定代表 ${stamp}`;

    const rep = await seedParty(page, app, {
      kind: "person", name: repName,
      documents: [{ type: "id_card", number: repIDNumber, primary: true }],
    });
    const partyA = await seedParty(page, app, {
      kind: "organization", name: `签约出租方 ${stamp}`,
      documents: [{ type: "credit_code", number: creditCode, primary: true }],
      rep_party_id: rep.id,
    });
    const partyB = await seedParty(page, app, {
      kind: "person", name: `签约租户 ${stamp}`,
      documents: [{ type: "id_card", number: tenantID, primary: true }],
    });

    const pdfBytes = await readFile(join(repoRoot(), "e2e", "fixtures", "template.pdf"));
    const imported = await postJSON<{ item: { id: string } }>(
      page, app, "/templates/import",
      { name: templateName, file_name: "party-docs.pdf", file_base64: pdfBytes.toString("base64") },
    );
    const mapped = await putJSON<{ item: { id: string } }>(
      page, app, `/templates/${imported.item.id}/mapping`,
      {
        placements: [
          { id: "a-credit", page: 1, x: 50, y: 60, w: 480, h: 28, type: "field", field: "party_a.doc.credit_code", font_size: 0, align: "left" },
          { id: "b-id", page: 1, x: 50, y: 100, w: 480, h: 28, type: "field", field: "party_b.doc.id_card", font_size: 0, align: "left" },
          { id: "a-rep", page: 1, x: 50, y: 140, w: 480, h: 28, type: "field", field: "party_a.rep.name", font_size: 0, align: "left" },
          { id: "a-rep-id", page: 1, x: 50, y: 180, w: 480, h: 28, type: "field", field: "party_a.rep.doc.id_card", font_size: 0, align: "left" },
        ],
      },
    );
    const templateID = mapped.item.id;
    const contract = await postJSON<{ item: ContractItem }>(page, app, "/contracts", {
      year: new Date().getFullYear(),
      title: contractTitle,
      party_a_id: partyA.id,
      party_b_id: partyB.id,
      status: "draft",
    });

    // PDF 文本分析复用界面加载的本地 pdf.js。
    await page.goto(`${app.baseURL}/app/`, { waitUntil: "domcontentloaded" });

    const preview = await postJSON<{ preview_sha256: string; warnings?: { code: string }[] }>(
      page, app, `/templates/${templateID}/preview`, { contract_id: contract.item.id },
    );
    // 负责人与证件都已设置，不应出现缺失告警。
    expect(
      (preview.warnings ?? []).filter((warning) => warning.code === "missing_representative"),
    ).toEqual([]);
    const generated = await postJSON<{ item: { id: string } }>(
      page, app, `/templates/${templateID}/generate`,
      { contract_id: contract.item.id, preview_sha256: preview.preview_sha256 },
    );
    const file = await page.request.get(
      `${app.baseURL}/app/api/v1/documents/${generated.item.id}/file`,
    );
    expect(file.ok()).toBeTruthy();
    const analysis = await analyzePdf(page, await file.body());
    const text = analysis.text.replace(/\s+/g, "");
    expect(text).toContain(creditCode);
    expect(text).toContain(tenantID);
    expect(text).toContain(repName.replace(/\s+/g, ""));
    expect(text).toContain(repIDNumber);
    await shot(page, testInfo, "01-类型化绑定已写入PDF");

    expect(consoleErrors, consoleErrors.join("\n")).toEqual([]);
  });
});

test.describe("场景 H3：自助录入按证件类型查重", () => {
  test("同号不同证件类型可建档；同类型同号被拒绝且页面可继续修改", async ({
    app,
    page,
    context,
  }, testInfo) => {
    const consoleErrors = trackConsoleErrors(page);
    const stamp = Date.now().toString(36);
    const sharedNumber = `E${stamp.toUpperCase()}`;
    const firstName = `护照租户 ${stamp}`;
    const secondName = `身份证同号 ${stamp}`;

    await openParties(page, app);
    const firstURL = await createEnrollURL(page, app);
    const phone = await context.newPage();
    const phoneErrors = trackConsoleErrors(phone);

    await test.step("第一次：护照类型自助建档成功", async () => {
      await submitEnroll(
        phone,
        firstURL,
        { name: firstName, docType: "passport", idNumber: sharedNumber },
        testInfo,
        "01-护照自助建档",
      );
      await expect(phone.getByRole("heading", { name: "档案已提交" })).toBeVisible({
        timeout: 20_000,
      });
      await expect(
        page.locator(`#partyTable tr[data-id]:has-text("${firstName}")`),
      ).toBeVisible({ timeout: 20_000 });
    });

    await test.step("第二次：同号但选身份证类型，可以建档", async () => {
      const secondURL = await createEnrollURL(page, app);
      await submitEnroll(
        phone,
        secondURL,
        { name: secondName, docType: "id_card", idNumber: sharedNumber },
        testInfo,
        "02-同号不同证件类型",
      );
      await expect(phone.getByRole("heading", { name: "档案已提交" })).toBeVisible({
        timeout: 20_000,
      });
      await expect(
        page.locator(`#partyTable tr[data-id]:has-text("${secondName}")`),
      ).toBeVisible({ timeout: 20_000 });
    });

    await test.step("第三次：同类型同号被拒绝，提示已有档案", async () => {
      const thirdURL = await createEnrollURL(page, app);
      await submitEnroll(
        phone,
        thirdURL,
        { name: `重复护照 ${stamp}`, docType: "passport", idNumber: sharedNumber },
        testInfo,
        "03-同类型同号被拒绝",
      );
      await expect(phone.locator("#enrollMessage")).toContainText("已有档案", {
        timeout: 20_000,
      });
      await expect(phone.locator("#enrollSubmitBtn")).toBeEnabled();
    });

    // 第三次提交按设计返回 409（同类型同号），浏览器会把这次响应记成
    // 「Failed to load resource」控制台错误；业务上已通过页面提示核对。
    const unexpectedPhoneErrors = phoneErrors.filter(
      (line) => !line.includes("409") && !line.includes("Conflict"),
    );
    expect(unexpectedPhoneErrors, unexpectedPhoneErrors.join("\n")).toEqual([]);
    expect(consoleErrors, consoleErrors.join("\n")).toEqual([]);
    await phone.close();
  });
});
