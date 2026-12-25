<script setup lang="ts">
// 合同表单/详情上的「生效计费规则」只读徽标（REQ-002 / REQ-015）：
// 显示当前生效规则与来源（全局默认 / 合同覆盖），不内联扩张既有表单组件。
// 合同编辑模式读 getContractBilling；新建模式（无 contractId）读全局默认。
import { onBeforeUnmount, onMounted, ref, watch } from "vue";
import { getBillingRules, getContractBilling } from "../../api/endpoints";
import type { BillingRules } from "../../api/types";
import { errorMessage, subscribeDataChanged } from "../../bridge/app";
import { billingRulesSummary, billingSourceLabel } from "./billingFormat";

const props = withDefaults(defineProps<{ contractId?: string }>(), { contractId: "" });

const rules = ref<BillingRules | null>(null);
const source = ref("");
const errorText = ref("");
let loadSeq = 0;
let unsubData: (() => void) | null = null;

async function load(): Promise<void> {
  const seq = ++loadSeq;
  try {
    const view = props.contractId
      ? await getContractBilling(props.contractId)
      : await getBillingRules();
    if (seq !== loadSeq) {
      return;
    }
    rules.value = view.rules;
    source.value = view.source;
    errorText.value = "";
  } catch (error) {
    if (seq !== loadSeq) {
      return;
    }
    errorText.value = errorMessage(error);
  }
}

watch(() => props.contractId, () => void load());

onMounted(() => {
  void load();
  unsubData = subscribeDataChanged((detail) => {
    if (
      detail.entities.length === 0 ||
      detail.entities.includes("contract") ||
      detail.entities.includes("settings")
    ) {
      void load();
    }
  });
});

onBeforeUnmount(() => {
  unsubData?.();
  unsubData = null;
});
</script>

<template>
  <section v-if="rules" id="contractBillingBadge" class="contract-billing-badge">
    <span class="contract-billing-badge-title">生效计费规则</span>
    <span
      id="contractBillingSource"
      class="badge"
      :class="source === 'contract' ? 'active' : 'archived'"
      :data-source="source"
    >来源：{{ billingSourceLabel(source) }}</span>
    <span id="contractBillingSummary" class="contract-billing-summary">
      {{ billingRulesSummary(rules) }}
    </span>
  </section>
  <p v-else-if="errorText" class="hint">计费规则读取失败：{{ errorText }}</p>
</template>

<style scoped>
.contract-billing-badge {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 6px 10px;
  margin: 10px 0 4px;
  padding: 8px 12px;
  border: 1px solid var(--line);
  border-radius: 10px;
  font-size: 13px;
  color: var(--muted);
}
.contract-billing-badge-title {
  font-weight: 600;
  color: var(--text, inherit);
}
.contract-billing-summary {
  flex: 1 1 100%;
  color: var(--muted);
  font-size: 12.5px;
}
</style>
