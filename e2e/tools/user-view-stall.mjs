export const STALL_ACTION_WINDOW = 3;
export const STALL_CLICK_DISTANCE = 12;
export const STALL_HINT =
  "若连续几步没有进展，请换一个动作（滚动、按 Escape、点别处）；确认走不通就用 finish 汇报，不要反复点击同一位置。";

export function detectRepeatStall(recentActions, windowSize = STALL_ACTION_WINDOW, distanceLimit = STALL_CLICK_DISTANCE) {
  const window = recentActions.slice(-windowSize);
  if (window.length < windowSize) return null;
  const clicks = window.filter((a) => a?.action === "click" && Number.isFinite(a.x) && Number.isFinite(a.y));
  if (clicks.length === windowSize) {
    const x = clicks[0].x;
    const y = clicks[0].y;
    if (clicks.every((a) => Math.hypot(a.x - x, a.y - y) <= distanceLimit)) {
      return "repeated_click";
    }
  }
  const signatures = new Set(
    window.map((a) => JSON.stringify([a?.action, a?.text ?? "", a?.key ?? "", a?.dy ?? "", a?.x ?? "", a?.y ?? ""])),
  );
  if (signatures.size === 1) return "repeated_action";
  return null;
}

export function stallSummary(stallReason, windowSize = STALL_ACTION_WINDOW) {
  if (stallReason === "repeated_click") return `连续 ${windowSize} 次点击同一位置，判定空转并提前结束。`;
  if (stallReason === "repeated_action") return `连续 ${windowSize} 次重复同一动作，判定空转并提前结束。`;
  return "达到最大步数上限，未收到 finish。";
}
