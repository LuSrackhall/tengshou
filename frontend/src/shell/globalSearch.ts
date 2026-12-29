// 全局搜索弹层的单一开关状态、快捷键与定位兜底（plan D-2 / RC-2）。
//
// 在 document 捕获阶段统一处理 Ctrl+K / Meta+K / / 与 Escape：
// 避免与 ModalDialog.vue、PdfOverlay.vue 等既有冒泡/捕获监听器双重关闭，
// 也避免弹层与 PDF preview 等其它弹窗并存。
import { ref } from "vue";
import type { LocateEntityDetail } from "./events";

export const globalSearchOpen = ref(false);

/** 点击结果时写入，供目标视图在 TAB_CHANGE_EVENT 兜底消费一次。 */
export let pendingLocate: LocateEntityDetail | null = null;

export function setPendingLocate(detail: LocateEntityDetail | null): void {
  pendingLocate = detail;
}

export function consumePendingLocate(kind: LocateEntityDetail["kind"]): LocateEntityDetail | null {
  if (pendingLocate && pendingLocate.kind === kind) {
    const detail = pendingLocate;
    pendingLocate = null;
    return detail;
  }
  return null;
}

export function openGlobalSearch(): void {
  if (hasOtherVisibleDialog()) {
    return;
  }
  globalSearchOpen.value = true;
}

export function closeGlobalSearch(): void {
  globalSearchOpen.value = false;
  pendingLocate = null;
}

function isEditingTarget(target: EventTarget | null): boolean {
  if (!(target instanceof Element)) {
    return false;
  }
  const tag = target.tagName;
  if (tag === "INPUT" || tag === "TEXTAREA" || tag === "SELECT") {
    return true;
  }
  return (
    (target as HTMLElement).isContentEditable ||
    target.closest("[contenteditable]") !== null
  );
}

/** 常驻打印宿主与全局搜索弹层本身不算「其它可见弹层」。 */
function hasOtherVisibleDialog(): boolean {
  const dialogs = document.querySelectorAll<HTMLElement>(
    ".modal-backdrop, .pdf-overlay, [role=\"dialog\"]",
  );
  for (const dialog of dialogs) {
    if (dialog.closest(".global-search-dialog")) {
      continue;
    }
    if (dialog.id === "receiptPrintHost" || dialog.id === "enrollPosterHost") {
      continue;
    }
    const style = window.getComputedStyle(dialog);
    if (style.display === "none" || style.visibility === "hidden") {
      continue;
    }
    const rect = dialog.getBoundingClientRect();
    if (rect.width > 0 && rect.height > 0) {
      return true;
    }
  }
  return false;
}

function isOpenShortcut(event: KeyboardEvent): boolean {
  const key = event.key;
  if ((event.ctrlKey || event.metaKey) && key.toLowerCase() === "k") {
    return true;
  }
  return (
    key === "/" && !event.ctrlKey && !event.metaKey && !event.altKey
  );
}

function onKeydown(event: KeyboardEvent): void {
  if (globalSearchOpen.value) {
    if (event.key === "Escape") {
      event.stopImmediatePropagation();
      event.preventDefault();
      closeGlobalSearch();
      return;
    }
    if (isOpenShortcut(event)) {
      // 重复快捷键一律 no-op：不关闭、不重复打开、不把 "/" 输入搜索框。
      event.stopImmediatePropagation();
      event.preventDefault();
    }
    return;
  }
  if (!isOpenShortcut(event)) {
    return;
  }
  const key = event.key;
  if (hasOtherVisibleDialog() || isEditingTarget(event.target)) {
    if (key === "/") {
      // 输入态或其它弹窗下 "/" 正常输入到当前控件，不拦截。
      return;
    }
    event.preventDefault();
    return;
  }
  event.preventDefault();
  event.stopImmediatePropagation();
  openGlobalSearch();
}

export function installGlobalSearchShortcuts(): () => void {
  document.addEventListener("keydown", onKeydown, true);
  return () => {
    document.removeEventListener("keydown", onKeydown, true);
  };
}
