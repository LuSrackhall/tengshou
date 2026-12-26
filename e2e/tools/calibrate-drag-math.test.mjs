import test from "node:test";
import assert from "node:assert/strict";
import {
  dragEndX,
  dragEndY,
  dragStartX,
  dragStartY,
  withinDragTolerance,
} from "../tests/support/calibrate-drag-math.ts";

// 标定拖框坐标换算的纯数学自检（te-tn55k / REQ-007）。
// 这里 import 的 dragStartX/Y、dragEndX/Y、withinDragTolerance 就是共享
// helper（business-calibrate.ts 的 dragBoxToPoint）实际调用的同一份实现：
//   startX = dragStartX(boxBox.x, boxBox.width)
//   endX   = dragEndX(pageBox.x, xPt, scale, boxBox.width)
//   startY / endY 同理，到位判据为 withinDragTolerance(left / scale, xPt)（≤2）。
// 指针事件把位移除以 scale 写回 PDF 点（style.left = placement.x * scale），
// 断言再按 left / scale 归一后与 xPt 比 ≤2。这里不启动浏览器，只验算
// 0.75 / 1 / 1.25 / 1.5 / 2 五个 scale 下的换算与门禁。

const SCALES = [0.75, 1, 1.25, 1.5, 2];
const PAGE_X = 120;
const PAGE_Y = 120;
const BOX_X_PT = 60;
const BOX_Y_PT = 60;
const BOX_WIDTH_PT = 180;
const BOX_HEIGHT_PT = 180;
const TARGET_X_PT = 141.2;
const TARGET_Y_PT = 141.2;

test("dragEndX / dragEndY：逐 scale 的换算期望值（page=120、目标 141.2pt、框 180pt）", () => {
  const expected = new Map([
    [0.75, 293.4],
    [1, 351.2],
    [1.25, 409],
    [1.5, 466.8],
    [2, 582.4],
  ]);
  for (const scale of SCALES) {
    const boxWidth = BOX_WIDTH_PT * scale;
    const boxHeight = BOX_HEIGHT_PT * scale;
    const actualX = dragEndX(PAGE_X, TARGET_X_PT, scale, boxWidth);
    const actualY = dragEndY(PAGE_Y, TARGET_Y_PT, scale, boxHeight);
    assert.ok(
      Math.abs(actualX - expected.get(scale)) < 1e-9,
      `scale=${scale} 的 endX 应为 ${expected.get(scale)}，实际 ${actualX}`,
    );
    assert.ok(
      Math.abs(actualY - expected.get(scale)) < 1e-9,
      `scale=${scale} 的 endY 应为 ${expected.get(scale)}，实际 ${actualY}`,
    );
  }
});

test("拖动位移 = (目标点 − 起点) × scale，按 scale 归一后回到目标点（x / y 同构）", () => {
  for (const scale of SCALES) {
    const boxWidth = BOX_WIDTH_PT * scale;
    const boxHeight = BOX_HEIGHT_PT * scale;
    const boxX = PAGE_X + BOX_X_PT * scale;
    const boxY = PAGE_Y + BOX_Y_PT * scale;
    const dx =
      dragEndX(PAGE_X, TARGET_X_PT, scale, boxWidth) -
      dragStartX(boxX, boxWidth);
    const dy =
      dragEndY(PAGE_Y, TARGET_Y_PT, scale, boxHeight) -
      dragStartY(boxY, boxHeight);
    assert.ok(
      Math.abs(dx - (TARGET_X_PT - BOX_X_PT) * scale) < 1e-9,
      `scale=${scale} 的 x 位移应为 (目标点−起点)×scale，实际 ${dx}`,
    );
    assert.ok(
      Math.abs(dy - (TARGET_Y_PT - BOX_Y_PT) * scale) < 1e-9,
      `scale=${scale} 的 y 位移应为 (目标点−起点)×scale，实际 ${dy}`,
    );
    // PlacementBox 指针事件：placement.x = origin.x + (clientX 位移) / scale
    const placedX = BOX_X_PT + dx / scale;
    const placedY = BOX_Y_PT + dy / scale;
    assert.ok(
      Math.abs(placedX - TARGET_X_PT) < 1e-9,
      `scale=${scale} 拖动后的 placement.x 应等于目标点 ${TARGET_X_PT}，实际 ${placedX}`,
    );
    assert.ok(
      Math.abs(placedY - TARGET_Y_PT) < 1e-9,
      `scale=${scale} 拖动后的 placement.y 应等于目标点 ${TARGET_Y_PT}，实际 ${placedY}`,
    );
    // 拖动后 style.left = placement.x * scale；归一比较保持 ≤2px 门禁
    const left = placedX * scale;
    const top = placedY * scale;
    assert.ok(
      withinDragTolerance(left / scale, TARGET_X_PT),
      `scale=${scale} 的 x 归一到 PDF 点后应到位`,
    );
    assert.ok(
      withinDragTolerance(top / scale, TARGET_Y_PT),
      `scale=${scale} 的 y 归一到 PDF 点后应到位`,
    );
  }
});

test("scale=1 与旧式 1px=1pt 等价；scale≠1 时旧式误差 = xPt·|scale−1| 超过 2px", () => {
  for (const scale of SCALES) {
    const boxWidth = BOX_WIDTH_PT * scale;
    const scaled = dragEndX(PAGE_X, TARGET_X_PT, scale, boxWidth);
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
      !withinDragTolerance(scaled, legacy),
      `scale=${scale} 的旧式误差 ${error} 应超过 ≤2 门禁`,
    );
  }
});

test("withinDragTolerance：≤2px 门禁边界（差 2 通过，超过 2 失败）", () => {
  assert.equal(withinDragTolerance(10, 10), true);
  assert.equal(withinDragTolerance(12, 10), true);
  assert.equal(withinDragTolerance(8, 10), true);
  assert.equal(withinDragTolerance(12.01, 10), false);
  assert.equal(withinDragTolerance(7.99, 10), false);
});
