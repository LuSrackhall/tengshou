<script setup lang="ts">
// 生成账单弹窗（REQ-010 / REQ-011 / REQ-014）：默认「整段」，可切「按月批量」；
// 展示规则预览并允许编辑合同级覆盖（继承自全局）；rate_cents 按合同字段
// 预填（可改写为手填）。生成金额由服务端计费引擎计算，前端不复制算法。
import { computed, onMounted, ref } from "vue";
import { generateContractBills, getContractBilling, updateContractBilling } from "../../api/endpoints";
import type {
  BillingRules,
  BillingRulesInput,
  Contract,
  ContractBillingView,
  GenerateBillsInput,
  GenerateBillsMode,
} from "../../api/types";
import { errorMessage, refreshAfterWrite, toast } from "../../bridge/app";
import ModalDialog from "../../ui/ModalDialog.vue";
import BillingRulesFields from "./BillingRulesFields.vue";
import {
  billingRulesSummary,
  billingSourceLabel,
  centsNumberText,
  centsToYuanInput,
  cloneBillingRules,
  yuanInputToCents,
} from "./billingFormat";

const props = defineProps<{ contract: Contract }>();
const emit = defineEmits<{ close: []; generated: [count: number] }>();

const loading = ref(true);
const loadError = ref("");
const view = ref<ContractBillingView | null>(null);
const draft = ref<BillingRules | null>(null);
const rateYuan = ref("");
const mode = ref<GenerateBillsMode>("whole");
const start = ref("");
const end = ref("");
const note = ref("");
const persistOverride = ref(false);
const saving = ref(false);
const savingOverride = ref(false);
const errorText = ref("");
const overrideMessage = ref("");

const sourceText = computed(() => billingSourceLabel(view.value?.source ?? ""));
const prefillText = computed(() => {
  const current = view.value;
  if (!current?.prefill_found || current.prefill_cents <= 0) {
    return "";
  }
  const amount = `¥${centsNumberText(current.prefill_cents)}`;
  if (current.prefill_state === "assets_monthly") {
    return `已按资产签约月租合计预填单价 ${amount}（可修改，也可手填）。`;
  }
  if (current.prefill_state === "assets_estimated") {
    return `已按资产签约租金合计预填单价 ${amount}（含年租平摊月均，估算/合计口径，可修改，也可手填）。`;
  }
  return `已按合同租金字段预填单价 ${amount}（可修改，也可手填）。`;
});
const unconvertibleText = computed(() => {
  const current = view.value;
  if (current?.prefill_found || current?.prefill_state !== "assets_unconvertible") {
    return "";
  }
  return "合同按资产签约快照计价，但含按日租折月等无法折算为单一固定月租的资产（各月金额随当月天数变化，或签约快照租金不完整），无法自动预填单价；请在下方「默认单价（元）」手填计费单价。";
});
const previewRules = computed<BillingRules | null>(() =>
  draft.value
    ? { ...draft.value, rate_cents: yuanInputToCents(rateYuan.value) ?? 0 }
    : null,
);

async function load(): Promise<void> {
  loading.value = true;
  loadError.value = "";
  try {
    const next = await getContractBilling(props.contract.id);
    view.value = next;
    draft.value = cloneBillingRules(next.rules);
    if (next.rules.rate_cents > 0) {
      rateYuan.value = centsToYuanInput(next.rules.rate_cents);
    } else if (next.prefill_found && next.prefill_cents > 0) {
      rateYuan.value = centsToYuanInput(next.prefill_cents);
    } else {
      rateYuan.value = "";
    }
  } catch (error) {
    loadError.value = errorMessage(error);
  } finally {
    loading.value = false;
  }
}

function localError(): string {
  const cents = yuanInputToCents(rateYuan.value);
  if (cents === null || cents <= 0) {
    return "请填写大于 0 的计费单价（元，最多两位小数）";
  }
  if (draft.value) {
    const days = Number(draft.value.day_to_month.month_days);
    if (!Number.isInteger(days) || days < 1 || days > 31) {
      return "日转月每月天数必须是 1～31 的整数";
    }
  }
  return "";
}

function rulesInput(rules: BillingRules, cents: number): BillingRulesInput {
  return {
    unit: rules.unit,
    month_basis: rules.month_basis,
    prorate_denominator: rules.prorate_denominator,
    boundary: rules.boundary,
    day_to_month: {
      enabled: rules.day_to_month.enabled,
      month_days: Number(rules.day_to_month.month_days),
    },
    termination_prorate: rules.termination_prorate,
    rate_cents: cents,
  };
}

async function submit(): Promise<void> {
  if (saving.value || !draft.value) {
    return;
  }
  const invalid = localError();
  if (invalid) {
    errorText.value = invalid;
    return;
  }
  const cents = yuanInputToCents(rateYuan.value) ?? 0;
  const payload: GenerateBillsInput = {
    mode: mode.value,
    start: start.value.trim() || undefined,
    end: end.value.trim() || undefined,
    rate_cents: cents,
    rules: { ...rulesInput(draft.value, cents) },
    persist_rules: persistOverride.value,
    note: note.value.trim() || undefined,
  };
  saving.value = true;
  errorText.value = "";
  try {
    const result = await generateContractBills(props.contract.id, payload);
    toast(`已生成 ${result.total} 张账单`);
    await refreshAfterWrite();
    emit("generated", result.total);
    emit("close");
  } catch (error) {
    errorText.value = errorMessage(error);
  } finally {
    saving.value = false;
  }
}

async function saveOverride(): Promise<void> {
  if (savingOverride.value || !draft.value) {
    return;
  }
  const invalid = localError();
  if (invalid) {
    errorText.value = invalid;
    return;
  }
  const cents = yuanInputToCents(rateYuan.value) ?? 0;
  savingOverride.value = true;
  errorText.value = "";
  overrideMessage.value = "";
  try {
    const next = await updateContractBilling(
      props.contract.id,
      rulesInput(draft.value, cents),
    );
    view.value = next;
    draft.value = cloneBillingRules(next.rules);
    rateYuan.value = centsToYuanInput(next.rules.rate_cents);
    overrideMessage.value = "合同级覆盖已保存，本合同的计费规则来源现为「合同覆盖」。";
    toast("合同级覆盖已保存");
    await refreshAfterWrite();
  } catch (error) {
    errorText.value = errorMessage(error);
  } finally {
    savingOverride.value = false;
  }
}

onMounted(() => {
  void load();
});
</script>

<template>
  <ModalDialog :title="`生成账单 · ${props.contract.contract_no}`" wide @close="emit('close')">
    <div id="generateBillDialog">
      <div v-if="errorText" class="form-errors">{{ errorText }}</div>
      <p v-if="loading" class="hint">正在读取计费规则…</p>
      <div v-else-if="loadError" class="form-errors">{{ loadError }}</div>
      <template v-else-if="draft">
        <div class="form-grid">
          <div class="field full">
            <span class="field-label"><strong>生成方式</strong></span>
            <div class="generate-bill-modes">
              <label>
                <input id="generateBillModeWhole" v-model="mode" type="radio" value="whole" name="generateBillMode">
                整段（默认）
              </label>
              <label>
                <input id="generateBillModeMonthly" v-model="mode" type="radio" value="monthly" name="generateBillMode">
                按月批量
              </label>
            </div>
            <span class="help">整段：整个计费区间生成 1 张账单；按月批量按当前月租口径的月边界分期生成。</span>
          </div>
          <div class="field">
            <label for="generateBillStart">起始日（可选）</label>
            <input id="generateBillStart" v-model="start" type="date">
            <span class="help">留空 = 合同起租日 {{ props.contract.lease_start || "（未填）" }}</span>
          </div>
          <div class="field">
            <label for="generateBillEnd">结束日（可选）</label>
            <input id="generateBillEnd" v-model="end" type="date">
            <span class="help">留空 = 合同最后计费日（提前退租按退租边界折算）</span>
          </div>
        </div>

        <section id="generateBillRulePreviewSection" class="generate-bill-rule-preview">
          <h3>规则预览</h3>
          <p id="generateBillRulePreview">{{ previewRules ? billingRulesSummary(previewRules) : "" }}</p>
          <p id="generateBillRuleSource">当前生效规则来源：{{ sourceText }}</p>
          <p v-if="prefillText" id="generateBillPrefillHint">{{ prefillText }}</p>
          <p v-else-if="unconvertibleText" id="generateBillPrefillHint">{{ unconvertibleText }}</p>
          <p v-else class="hint">合同未识别到租金字段，请在下方「默认单价（元）」手填计费单价。</p>
        </section>

        <details class="form-section" open>
          <summary>编辑合同级覆盖（继承自全局）</summary>
          <BillingRulesFields
            v-model="draft"
            v-model:rate-yuan="rateYuan"
            id-prefix="generateBillRule"
            :disabled="saving || savingOverride"
          />
          <div class="generate-bill-override-actions">
            <label class="check">
              <input id="generateBillPersistRules" v-model="persistOverride" type="checkbox">
              <span>同时保存为合同级覆盖（以后该合同按此规则）</span>
            </label>
            <button
              id="generateBillSaveOverrideBtn"
              type="button"
              :disabled="saving || savingOverride"
              @click="saveOverride"
            >
              {{ savingOverride ? "保存中…" : "保存合同级覆盖" }}
            </button>
            <span class="hint">{{ overrideMessage }}</span>
          </div>
        </details>

        <div class="field">
          <label for="generateBillNote">备注（可选）</label>
          <input id="generateBillNote" v-model="note" type="text" maxlength="500" placeholder="例如：2026 年一季度租金">
        </div>
        <p class="hint">账单金额由计费规则与明细计算得出，不可手改。明细逐行展示计算过程（规则行、整月部分、折算部分、合计）。</p>
      </template>
    </div>
    <template #foot>
      <button type="button" @click="emit('close')">取消</button>
      <button
        id="generateBillSubmitBtn"
        type="button"
        class="primary"
        :disabled="saving || savingOverride || loading || Boolean(loadError)"
        @click="submit"
      >
        {{ saving ? "生成中…" : "生成账单" }}
      </button>
    </template>
  </ModalDialog>
</template>

<style scoped>
.generate-bill-modes {
  display: flex;
  gap: 18px;
  align-items: center;
  font-size: 14px;
}
.generate-bill-rule-preview {
  margin: 12px 0;
  padding: 10px 12px;
  border: 1px solid var(--line);
  border-radius: 10px;
}
.generate-bill-rule-preview h3 {
  font-size: 14px;
  margin-bottom: 6px;
}
.generate-bill-override-actions {
  display: flex;
  align-items: center;
  gap: 10px;
  margin-top: 10px;
  flex-wrap: wrap;
}
</style>
