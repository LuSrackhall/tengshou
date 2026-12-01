// 表单字段错误的统一呈现（te-oirel）：汇总条数据 + 自动滚动定位第一个
// 出错字段；合同 / 相对方 / 资产三个弹窗共用，错误来源既包括客户端必填
// 预校验，也包括服务端 422 的 fields。

import { nextTick, ref, type Ref } from "vue";
import { ApiError } from "../api/client";
import type { ApiFieldError } from "../api/types";
import { errorMessage } from "../bridge/app";
import { scrollToFirstFieldError, type FieldFocusOptions } from "./fieldFocus";

export function useFieldErrors<T extends HTMLElement>(
  container: Ref<T | null>,
  options: FieldFocusOptions = {},
) {
  const fieldErrors = ref<ApiFieldError[]>([]);
  const errorText = ref("");

  function scrollToErrors(): void {
    void nextTick(() => {
      const keys = fieldErrors.value.map((problem) => problem.field);
      const found = scrollToFirstFieldError(container.value, keys, options);
      if (!found && container.value) {
        container.value.scrollTop = 0;
      }
    });
  }

  function showErrors(errors: ApiFieldError[], text: string): void {
    fieldErrors.value = errors;
    errorText.value = text;
    scrollToErrors();
  }

  function showError(error: unknown): void {
    if (error instanceof ApiError && error.fields.length) {
      showErrors(error.fields, "");
      return;
    }
    showErrors([], errorMessage(error));
  }

  return { fieldErrors, errorText, scrollToErrors, showErrors, showError };
}
