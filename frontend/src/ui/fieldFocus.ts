// 表单校验定位（te-oirel）：顶部汇总条给出字段名后，把第一个出错字段
// 滚到视野内。字段控件统一带 data-key（DynamicFieldControl /
// ContractFieldControl / 三个档案选择器的根节点），这里只按 data-key 找。
//
// exclude 用于合同表单：内联新建块（.picker-create）里也有同名字段
// （如 note），合同自身的错误不能滚到内联表单里去。

export interface FieldFocusOptions {
  /** 命中元素的祖先匹配该选择器时跳过（例如 ".picker-create"）。 */
  exclude?: string;
}

/** 滚动到第一个出错字段；返回是否找到目标。 */
export function scrollToFirstFieldError(
  container: HTMLElement | null,
  keys: string[],
  options: FieldFocusOptions = {},
): boolean {
  if (!container) {
    return false;
  }
  for (const key of keys) {
    if (!key) {
      continue;
    }
    const matches = Array.from(
      container.querySelectorAll<HTMLElement>(`[data-key="${cssEscape(key)}"]`),
    );
    const target = matches.find(
      (element) => !options.exclude || !element.closest(options.exclude),
    );
    if (target) {
      // 出错字段可能被收起的折叠区块（合同表单分区 / 内联「更多字段」）挡住：
      // 先展开最近的 details，再滚动定位，否则用户看不到红框。
      const details = target.closest("details");
      if (details && !details.open) {
        details.open = true;
      }
      target.scrollIntoView({ block: "center", behavior: "auto" });
      return true;
    }
  }
  return false;
}

function cssEscape(value: string): string {
  if (typeof CSS !== "undefined" && typeof CSS.escape === "function") {
    return CSS.escape(value);
  }
  return value.replace(/["\\]/g, "\\$&");
}
