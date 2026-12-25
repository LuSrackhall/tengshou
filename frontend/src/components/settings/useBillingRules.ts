// 设置页「计费规则」区块的数据编排：读取/保存全局默认计费规则
// （GET/PUT /settings/billing-rules）。错误由调用方展示，不静默吞错。

import { ref } from "vue";
import { getBillingRules, updateBillingRules } from "../../api/endpoints";
import type { BillingRulesInput, BillingRulesView } from "../../api/types";
import { errorMessage } from "../../bridge/app";

export function useBillingRules() {
  const view = ref<BillingRulesView | null>(null);
  const loading = ref(false);
  const saving = ref(false);
  const error = ref("");

  async function load(): Promise<void> {
    loading.value = true;
    try {
      view.value = await getBillingRules();
      error.value = "";
    } catch (err) {
      error.value = errorMessage(err);
    } finally {
      loading.value = false;
    }
  }

  async function save(input: BillingRulesInput): Promise<BillingRulesView | null> {
    if (saving.value) {
      return null;
    }
    saving.value = true;
    error.value = "";
    try {
      const next = await updateBillingRules(input);
      view.value = next;
      return next;
    } catch (err) {
      error.value = errorMessage(err);
      return null;
    } finally {
      saving.value = false;
    }
  }

  return { view, loading, saving, error, load, save };
}
