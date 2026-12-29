<script setup lang="ts">
// 设置页「计费规则」区块（REQ-015 / AC-1）：展示并编辑全局默认计费规则的
// 7 项枚举与默认单价，保存后全局生效；含起租日/退租日/月底/闰年/跨月边界
// 说明。数据读写走 useBillingRules（GET/PUT /settings/billing-rules）。
import { onBeforeUnmount, onMounted, ref, watch } from "vue";
import type { BillingRules } from "../../api/types";
import { subscribeDataChanged, subscribeTabChanged, toast } from "../../bridge/app";
import { currentTab } from "../../shell/tabs";
import BillingRulesFields from "../contracts/BillingRulesFields.vue";
import {
  centsToYuanInput,
  cloneBillingRules,
  yuanInputToCents,
} from "../contracts/billingFormat";
import { useBillingRules } from "./useBillingRules";

const { view, loading, saving, error, load, save } = useBillingRules();
const draft = ref<BillingRules | null>(null);
const rateYuan = ref("");
const message = ref("");
const boundaryNotesExpanded = ref(false);

let unsubTabs: (() => void) | null = null;
let unsubData: (() => void) | null = null;

watch(
  view,
  (next) => {
    if (!next) {
      return;
    }
    draft.value = cloneBillingRules(next.rules);
    rateYuan.value = next.rules.rate_cents > 0 ? centsToYuanInput(next.rules.rate_cents) : "";
  },
  { immediate: true },
);

async function onSave(): Promise<void> {
  if (!draft.value || saving.value) {
    return;
  }
  message.value = "";
  const cents = yuanInputToCents(rateYuan.value);
  if (cents === null || cents <= 0) {
    message.value = "默认单价必须大于 0，请按元填写（最多两位小数）。";
    toast(message.value, true);
    return;
  }
  const days = Number(draft.value.day_to_month.month_days);
  if (!Number.isInteger(days) || days < 1 || days > 31) {
    message.value = "日转月每月天数必须是 1～31 的整数。";
    toast(message.value, true);
    return;
  }
  const saved = await save({
    ...draft.value,
    day_to_month: { ...draft.value.day_to_month, month_days: days },
    rate_cents: cents,
  });
  if (saved) {
    message.value = "已保存：全局默认计费规则即时生效。";
    toast("计费规则已保存，全局默认生效");
  }
}

onMounted(() => {
  if (currentTab.value === "settings") {
    void load();
  }
  unsubTabs = subscribeTabChanged((tab) => {
    if (tab === "settings") {
      void load();
    }
  });
  unsubData = subscribeDataChanged((detail) => {
    if (currentTab.value !== "settings") {
      return;
    }
    if (detail.entities.length === 0 || detail.entities.includes("settings")) {
      void load();
    }
  });
});

onBeforeUnmount(() => {
  unsubTabs?.();
  unsubTabs = null;
  unsubData?.();
  unsubData = null;
});
</script>

<template>
  <section id="billingRulesPanel" class="billing-rules-panel">
    <div class="billing-rules-head">
      <h3>计费规则</h3>
      <span class="hint">全局默认：所有未做合同级覆盖的合同都按这套规则计费。</span>
    </div>
    <p v-if="loading && !view" class="hint">正在读取计费规则…</p>
    <template v-else-if="draft">
      <p id="billingRulesSource" class="summary">
        当前来源：<span class="badge active">全局默认</span>
        <span class="muted">（app_meta: billing_rules_default）</span>
      </p>
      <div v-if="error" id="billingRulesError" class="form-errors">{{ error }}</div>
      <BillingRulesFields
        v-model="draft"
        v-model:rate-yuan="rateYuan"
        id-prefix="billingRule"
        :disabled="saving"
      />
      <p id="billingRuleBoundaryNotes" class="hint">
        边界说明：起租日当天为计费第一天，计费天数 = 结束日 − 起始日 + 1（含尾）；
        退租日边界只作用于提前退租：算头不算尾 = 退租当日不计，算头算尾 = 退租当日计，自然到期永远含尾；
        月底：1/31 → 2/28 取月末；闰年 2 月按 29 天；跨月不足整月按自然月分段折算。
      </p>
      <button
        type="button"
        id="billingRuleBoundaryNotesToggle"
        class="link-button"
        :aria-expanded="boundaryNotesExpanded"
        @click="boundaryNotesExpanded = !boundaryNotesExpanded"
      >
        {{ boundaryNotesExpanded ? "收起完整边界说明" : "查看完整边界与折算规则说明" }}
      </button>
      <div v-show="boundaryNotesExpanded" id="billingRuleBoundaryDetails">
        <p class="hint">
          完整边界说明：起租日当天为计费第一天，计费天数 = 结束日 − 起始日 + 1（含尾）；
          退租日边界只作用于提前退租：算头不算尾 = 退租当日不计（最后计费日 = 退租日 − 1），
          算头算尾 = 退租当日计，自然到期永远含尾；月底：合同月从起租日逐月对日、遇月底取月末
          （1/31 → 2/28）；闰年：按当月实际天数折算时 2 月按 29 天；跨月：不足整月跨自然月时
          按自然月分段折算。
        </p>
        <p class="hint">
          不自动混用规则：月租按当前月租口径计；日租/间夜默认按实际天数/间夜累计、不自动转月租，
          只有开启「日租/间夜转月租」才先按每月天数折算整月、余数按日租/间夜计。
        </p>
      </div>
      <div class="billing-rules-actions">
        <button
          id="billingRulesSaveBtn"
          type="button"
          class="primary"
          :disabled="saving"
          @click="onSave"
        >
          {{ saving ? "保存中…" : "保存计费规则" }}
        </button>
        <span id="billingRulesMessage" class="hint">{{ message }}</span>
      </div>
    </template>
  </section>
</template>

<style scoped>
.billing-rules-panel {
  border: 1px solid var(--line);
  border-radius: 12px;
  background: var(--card);
  padding: 14px 16px;
  margin-bottom: 18px;
}
.billing-rules-head {
  display: flex;
  align-items: baseline;
  gap: 10px;
  margin-bottom: 8px;
}
.billing-rules-head h3 {
  font-size: 15px;
}
.billing-rules-actions {
  display: flex;
  align-items: center;
  gap: 12px;
  margin-top: 12px;
}
.link-button {
  border: 0;
  background: transparent;
  color: var(--accent);
  min-height: 0;
  padding: 0;
  margin: -6px 0 12px;
  font-size: 12.5px;
  text-decoration: underline;
}
</style>
