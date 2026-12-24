// 用户视角评审的页面文本采集与历史截断 helper：可见弹窗优先、首尾保留截断。

export const VISIBLE_DIALOG_SELECTOR = '[role="dialog"], .modal-backdrop .modal';
export const PANEL_TEXT_LIMIT = 2000;
export const DIALOG_HISTORY_TEXT_LIMIT = 2000;
export const HISTORY_TEXT_LIMIT = 1500;

const ELLIPSIS_MARK = " …（中段省略）… ";
const DIALOG_LABEL = "【当前弹窗】 ";

export function collapseWhitespace(raw) {
  return String(raw ?? "").replace(/\s+/g, " ").trim();
}

export function truncateWithEdges(text, limit) {
  const value = String(text ?? "");
  if (value.length <= limit) return value;
  if (limit <= ELLIPSIS_MARK.length) return value.slice(0, Math.max(0, limit));
  const budget = Math.max(0, limit - ELLIPSIS_MARK.length);
  const headLen = Math.ceil(budget * 0.7);
  const tailLen = budget - headLen;
  return value.slice(0, headLen) + ELLIPSIS_MARK + value.slice(value.length - tailLen);
}

export function formatPanelText({ dialogText = "", bodyText = "", hasDialog = false } = {}, limit = PANEL_TEXT_LIMIT) {
  const dialog = collapseWhitespace(dialogText);
  const body = collapseWhitespace(bodyText);
  if (hasDialog && dialog) {
    const combined = `${DIALOG_LABEL}${dialog}`;
    if (combined.length <= limit) return combined;
    return DIALOG_LABEL + truncateWithEdges(dialog, Math.max(0, limit - DIALOG_LABEL.length));
  }
  return truncateWithEdges(body, limit);
}

export async function collectPanelText(page, { selector = VISIBLE_DIALOG_SELECTOR, limit = PANEL_TEXT_LIMIT } = {}) {
  try {
    const dialogs = page.locator(selector);
    const count = await dialogs.count();
    for (let i = count - 1; i >= 0; i--) {
      const dialog = dialogs.nth(i);
      if (!(await dialog.isVisible())) continue;
      const dialogText = collapseWhitespace(await dialog.innerText());
      if (dialogText) {
        return { text: formatPanelText({ dialogText, hasDialog: true }, limit), hasDialog: true };
      }
      const bodyText = await page.locator("body").innerText();
      return { text: formatPanelText({ dialogText: "", bodyText, hasDialog: false }, limit), hasDialog: false };
    }
    const bodyText = await page.locator("body").innerText();
    return { text: formatPanelText({ bodyText, hasDialog: false }, limit), hasDialog: false };
  } catch {
    return { text: "", hasDialog: false };
  }
}

export function stepHistoryMessage(step, panelText = "", options = {}) {
  const limit = options?.hasDialog ? DIALOG_HISTORY_TEXT_LIMIT : HISTORY_TEXT_LIMIT;
  const body = truncateWithEdges(collapseWhitespace(panelText), limit);
  return { role: "user", content: `第 ${step} 步的屏幕截图已省略（页面文字：${body}）。请返回恰好一个 JSON 动作。` };
}
