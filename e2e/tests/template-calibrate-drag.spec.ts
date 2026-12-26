// 标定拖框回归（te-tn55k，REQ-007）：模板标定拖拽在滚动/布局未稳时也要
// 确定性到位。共享 helper 是 support/business-calibrate.ts 的
// dragPlacementToAnchor / dragBoxToPoint（WI-02）。
// 夹具用 e2e/fixtures/template-assist.pdf（无需 Word 转换）。
//
// 三种失效形态各一条用例：
//   1) addPlacement 后不显式等待（平滑滚动/布局未稳）立即拖拽；
//   2) addPlacement 后逐帧注入 #tplPages.scrollTop 抖动（布局未稳）；
//   3) 包装 document.elementFromPoint 让首次起点命中失败，验证会重测重试。
import { join } from "node:path";
import type { Page } from "@playwright/test";
import { repoRoot } from "./support/app";
import {
  addPlacement,
  dragBoxToPoint,
  dragPlacementToAnchor,
  locateAnchors,
  type PlacementSpec,
} from "./support/business-calibrate";
import type { LabelAnchor } from "./support/business-pdf";
import { expect, test } from "./support/business-fixture";
import { importTemplate } from "./support/business-templates";

const FIXTURE = join(repoRoot(), "e2e", "fixtures", "template-assist.pdf");
const FIELD_BINDING = "contract.title";
/** 5 个锚点覆盖两页：第 1 页靠上，第 2 页新增后编辑器会平滑滚动到框。 */
const ANCHOR_LABELS = [
  "甲方名称：",
  "乙方姓名：",
  "标的名称：",
  "甲方签章：",
  "乙方签字：",
];

async function openApp(page: Page, baseURL: string): Promise<void> {
  const response = await page.goto(`${baseURL}/app/`, {
    waitUntil: "domcontentloaded",
  });
  expect(response?.status()).toBe(200);
  await expect(page.locator("#tabs")).toBeVisible();
}

async function openEditor(page: Page, templateId: string): Promise<void> {
  await page.locator('#tabs button[data-tab="templates"]').click();
  await page.locator(`#templateTable tr[data-id="${templateId}"]`).click();
  await expect(page.locator("#tplCloseBtn")).toBeVisible();
  await page.locator("#tplZoom").selectOption("1");
  await expect(page.locator('.tpl-page[data-page="1"]')).toBeVisible();
}

async function zoomScale(page: Page): Promise<number> {
  return Number(await page.locator("#tplZoom").inputValue()) || 1;
}

async function readBoxStyle(
  page: Page,
  placementId: string,
): Promise<{ left: number; top: number }> {
  return await page
    .locator(`.tpl-box[data-id="${placementId}"]`)
    .evaluate((element) => {
      const html = element as HTMLElement;
      return {
        left: Number.parseFloat(html.style.left),
        top: Number.parseFloat(html.style.top),
      };
    });
}

/** 拖动后按 scale 归一回 PDF 点，断言横纵坐标都落在目标 ±2 内（门禁不放松）。 */
async function expectBoxAt(
  page: Page,
  placementId: string,
  xPt: number,
  yPt: number,
): Promise<void> {
  const scale = await zoomScale(page);
  const style = await readBoxStyle(page, placementId);
  expect(
    Math.abs(style.left / scale - xPt),
    `框 ${placementId} 的 x 未到位`,
  ).toBeLessThanOrEqual(2);
  expect(
    Math.abs(style.top / scale - yPt),
    `框 ${placementId} 的 y 未到位`,
  ).toBeLessThanOrEqual(2);
}

/** 与 dragPlacementToAnchor 的字段目标一致（PDF 点，1 位小数）：
 *  框顶 = 基线 − (框高 − 0.8×字号)，按页宽/页高夹取后四舍五入到 0.1pt。 */
function fieldTarget(anchor: LabelAnchor): { x: number; y: number } {
  const w = 180;
  const h = 22;
  const x = Math.min(
    Math.max(anchor.x, 4),
    Math.max(4, anchor.pageWidth - w - 4),
  );
  const y = Math.min(
    Math.max(anchor.baseline - (h - 0.8 * anchor.fontSize), 4),
    Math.max(4, anchor.pageHeight - h - 4),
  );
  return { x: Math.round(x * 10) / 10, y: Math.round(y * 10) / 10 };
}

/** 在 #tplPages 上逐帧注入 scrollTop 抖动（共 frames 帧），结束后停在第 pageNumber 页顶部。 */
async function injectScrollJitter(
  page: Page,
  pageNumber: number,
  frames: number,
): Promise<void> {
  await page.evaluate(
    ({ pageNo, count }) => {
      const pageEl = document.querySelector(`.tpl-page[data-page="${pageNo}"]`);
      const scroller = document.querySelector("#tplPages");
      if (
        !(pageEl instanceof HTMLElement) ||
        !(scroller instanceof HTMLElement)
      ) {
        throw new Error("标定编辑器未渲染页面或滚动容器");
      }
      const top =
        pageEl.getBoundingClientRect().top -
        scroller.getBoundingClientRect().top +
        scroller.scrollTop;
      const rest = Math.max(0, top - 8);
      let frame = 0;
      const tick = (): void => {
        frame += 1;
        if (frame > count) {
          scroller.scrollTop = rest;
          return;
        }
        scroller.scrollTop = rest + (frame % 2 === 0 ? 24 : -24);
        requestAnimationFrame(tick);
      };
      requestAnimationFrame(tick);
    },
    { pageNo: pageNumber, count: frames },
  );
}

test.describe("模板标定拖拽回归：滚动/布局未稳也能确定性到位", () => {
  test("新增位置后立即拖拽（滚动未稳）也能到位", async ({ app, page }) => {
    await openApp(page, app.baseURL);
    const imported = await importTemplate(
      page,
      FIXTURE,
      "标定拖拽回归（滚动未稳）",
    );
    expect(imported.converter).toBe("pdf");
    expect(imported.pageCount).toBe(2);
    await openEditor(page, imported.templateId);

    const anchors = await locateAnchors(
      page,
      imported.templateId,
      ANCHOR_LABELS,
    );
    for (const label of ANCHOR_LABELS) {
      const anchor = anchors.get(label)!;
      const target = fieldTarget(anchor);
      const spec: PlacementSpec = {
        kind: "field",
        anchor,
        binding: FIELD_BINDING,
      };
      const id = await addPlacement(page, spec);
      // 不显式等待平滑滚动/布局稳定：addPlacement 返回后立刻调共享 helper。
      await dragPlacementToAnchor(page, id, spec);
      await expectBoxAt(page, id, target.x, target.y);
    }
  });

  test("布局未稳：逐帧滚动抖动后仍能拖到位", async ({ app, page }) => {
    await openApp(page, app.baseURL);
    const imported = await importTemplate(
      page,
      FIXTURE,
      "标定拖拽回归（布局未稳）",
    );
    await openEditor(page, imported.templateId);

    const anchors = await locateAnchors(page, imported.templateId, [
      "甲方名称：",
    ]);
    const anchor = anchors.get("甲方名称：")!;
    const spec: PlacementSpec = {
      kind: "field",
      anchor,
      binding: FIELD_BINDING,
    };
    const id = await addPlacement(page, spec);
    // addPlacement 后注入逐 rAF 的 scrollTop 抖动：滚动/布局未稳时量到的
    // 坐标会过期，helper 必须等到稳定后再测量并拖到位。
    await injectScrollJitter(page, anchor.page, 14);
    await dragBoxToPoint(page, id, anchor.page, anchor.x, anchor.baseline);
    await expectBoxAt(page, id, anchor.x, anchor.baseline);
  });

  test("起点未命中要重试：首次 elementFromPoint 失配后仍能拖到位", async ({
    app,
    page,
  }) => {
    await openApp(page, app.baseURL);
    const imported = await importTemplate(
      page,
      FIXTURE,
      "标定拖拽回归（起点重试）",
    );
    await openEditor(page, imported.templateId);

    const anchors = await locateAnchors(page, imported.templateId, [
      "甲方名称：",
    ]);
    const anchor = anchors.get("甲方名称：")!;
    const spec: PlacementSpec = {
      kind: "field",
      anchor,
      binding: FIELD_BINDING,
    };
    const id = await addPlacement(page, spec);

    await page.evaluate(() => {
      const original = document.elementFromPoint.bind(document);
      const state = { calls: 0 };
      const holder = window as unknown as {
        __tplDragHitState?: { calls: number };
        __tplDragHitOriginal?: (x: number, y: number) => Element | null;
      };
      holder.__tplDragHitState = state;
      holder.__tplDragHitOriginal = original;
      document.elementFromPoint = ((x: number, y: number): Element | null => {
        state.calls += 1;
        if (state.calls === 1) {
          return null;
        }
        return original(x, y);
      }) as typeof document.elementFromPoint;
    });

    await dragBoxToPoint(page, id, anchor.page, anchor.x, anchor.baseline);
    await expectBoxAt(page, id, anchor.x, anchor.baseline);

    const calls = await page.evaluate(() => {
      const holder = window as unknown as {
        __tplDragHitState?: { calls: number };
        __tplDragHitOriginal?: (x: number, y: number) => Element | null;
      };
      if (holder.__tplDragHitOriginal) {
        document.elementFromPoint = holder.__tplDragHitOriginal as typeof document.elementFromPoint;
      }
      return holder.__tplDragHitState?.calls ?? 0;
    });
    expect(calls, "起点未命中后应重新测量重试").toBeGreaterThanOrEqual(2);
  });
});
