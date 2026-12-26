import test from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";

// 标定拖框 endX 换算的纯数学自检（te-tn55k / REQ-007）。
// 共享 helper 在 dragBoxToPoint 内按 #tplZoom 的 scale 显式换算：
//   startX = boxBox.x + boxBox.width / 2
//   endX   = pageBox.x + xPt * scale + boxBox.width / 2
// 指针事件把位移除以 scale 写回 PDF 点（style.left = placement.x * scale），
// 断言再按 left / scale 归一后与 xPt 比 ≤2。这里不启动浏览器，只验算
// 0.75 / 1 / 1.25 / 1.5 / 2 五个 scale 下的换算与门禁。

const SCALES = [0.75, 1, 1.25, 1.5, 2];
const PAGE_X = 120;
const BOX_X_PT = 60;
const BOX_WIDTH_PT = 180;
const TARGET_X_PT = 141.2;

function startX(boxX, boxWidth) {
  return boxX + boxWidth / 2;
}

function endX(pageX, xPt, scale, boxWidth) {
  return pageX + xPt * scale + boxWidth / 2;
}

test("endX：逐 scale 的换算期望值（pageX=120、目标 141.2pt、框宽 180pt）", () => {
  const expected = new Map([
    [0.75, 293.4],
    [1, 351.2],
    [1.25, 409],
    [1.5, 466.8],
    [2, 582.4],
  ]);
  for (const scale of SCALES) {
    const boxWidth = BOX_WIDTH_PT * scale;
    const actual = endX(PAGE_X, TARGET_X_PT, scale, boxWidth);
    assert.ok(
      Math.abs(actual - expected.get(scale)) < 1e-9,
      `scale=${scale} 的 endX 应为 ${expected.get(scale)}，实际 ${actual}`,
    );
  }
});

test("endX：拖动位移 = (目标点 − 起点) × scale，按 scale 归一后回到目标点", () => {
  for (const scale of SCALES) {
    const boxWidth = BOX_WIDTH_PT * scale;
    const boxX = PAGE_X + BOX_X_PT * scale;
    const dx =
      endX(PAGE_X, TARGET_X_PT, scale, boxWidth) - startX(boxX, boxWidth);
    assert.ok(
      Math.abs(dx - (TARGET_X_PT - BOX_X_PT) * scale) < 1e-9,
      `scale=${scale} 的拖动位移应为 (目标点−起点)×scale，实际 ${dx}`,
    );
    // PlacementBox 指针事件：placement.x = origin.x + (clientX 位移) / scale
    const placedX = BOX_X_PT + dx / scale;
    assert.ok(
      Math.abs(placedX - TARGET_X_PT) < 1e-9,
      `scale=${scale} 拖动后的 placement.x 应等于目标点 ${TARGET_X_PT}，实际 ${placedX}`,
    );
    // 拖动后 style.left = placement.x * scale；归一比较保持 ≤2px 门禁
    const left = placedX * scale;
    assert.ok(Math.abs(left / scale - TARGET_X_PT) <= 2, `scale=${scale}`);
  }
});

test("endX：scale=1 与旧式 1px=1pt 等价；scale≠1 时旧式误差 = xPt·|scale−1| 超过 2px", () => {
  for (const scale of SCALES) {
    const boxWidth = BOX_WIDTH_PT * scale;
    const scaled = endX(PAGE_X, TARGET_X_PT, scale, boxWidth);
    const legacy = PAGE_X + TARGET_X_PT + boxWidth / 2;
    if (scale === 1) {
      assert.equal(scaled, legacy);
      continue;
    }
    const error = Math.abs(scaled - legacy);
    assert.ok(
      Math.abs(error - TARGET_X_PT * Math.abs(scale - 1)) < 1e-9,
      `scale=${scale} 的旧式误差应为 xPt·|scale−1|，实际 ${error}`,
    );
    assert.ok(
      error > 2,
      `scale=${scale} 的旧式误差 ${error} 应超过 ≤2 门禁`,
    );
  }
});

test("共享 helper 源码按 #tplZoom 的 scale 显式换算 endX/endY 并按 scale 归一断言", () => {
  const source = readFileSync(
    new URL("../tests/support/business-calibrate.ts", import.meta.url),
    "utf8",
  );
  assert.match(
    source,
    /const\s+scale\s*=\s*Number\(await page\.locator\("#tplZoom"\)\.inputValue\(\)\)\s*\|\|\s*1\s*;/,
  );
  assert.match(
    source,
    /const\s+endX\s*=\s*pageBox!\.x\s*\+\s*xPt\s*\*\s*scale\s*\+\s*boxBox!\.width\s*\/\s*2\s*;/,
  );
  assert.match(
    source,
    /const\s+endY\s*=\s*pageBox!\.y\s*\+\s*yPt\s*\*\s*scale\s*\+\s*boxBox!\.height\s*\/\s*2\s*;/,
  );
  assert.match(source, /Math\.abs\(last\.left\s*\/\s*scale\s*-\s*xPt\)\s*<=\s*2/);
  assert.match(source, /Math\.abs\(last\.top\s*\/\s*scale\s*-\s*yPt\)\s*<=\s*2/);
});
