// 标定拖框坐标换算与到位判据：共享 helper（business-calibrate.ts 的
// dragBoxToPoint）与 e2e/tools/calibrate-drag-math.test.mjs 的数字自检共用
// 同一份公式，避免自检测试本地副本而与真实实现脱节。
// 必须保持无 import、只用可擦除 TS 语法：Node 24 的 `node --test` 直接去类型
// 加载本文件。坐标均为 PDF 点（左上原点），CSS 像素 = 点 × #tplZoom 的 scale。

export function dragStartX(boxX: number, boxWidth: number): number {
  return boxX + boxWidth / 2;
}

export function dragStartY(boxY: number, boxHeight: number): number {
  return boxY + boxHeight / 2;
}

export function dragEndX(
  pageX: number,
  xPt: number,
  scale: number,
  boxWidth: number,
): number {
  return pageX + xPt * scale + boxWidth / 2;
}

export function dragEndY(
  pageY: number,
  yPt: number,
  scale: number,
  boxHeight: number,
): number {
  return pageY + yPt * scale + boxHeight / 2;
}

export function withinDragTolerance(
  actualPt: number,
  targetPt: number,
): boolean {
  return Math.abs(actualPt - targetPt) <= 2;
}
