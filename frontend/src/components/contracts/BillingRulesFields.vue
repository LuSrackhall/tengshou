<script setup lang="ts">
// 计费规则表单字段（7 项规则枚举/开关 + 默认单价），设置页全局默认与
// 生成账单弹窗的合同级覆盖编辑共用；只负责取值与文案，校验在调用方。
import { computed } from "vue";
import type { BillingRules } from "../../api/types";
import {
  BILLING_BOUNDARY_OPTIONS,
  BILLING_MONTH_BASIS_OPTIONS,
  BILLING_UNIT_OPTIONS,
  PRORATE_DENOMINATOR_OPTIONS,
} from "./billingFormat";

const props = withDefaults(
  defineProps<{ idPrefix?: string; disabled?: boolean }>(),
  { idPrefix: "billingRule", disabled: false },
);

const rules = defineModel<BillingRules>({ required: true });
const rateYuan = defineModel<string>("rateYuan", { required: true });

const unit = computed({
  get: () => rules.value.unit,
  set: (value) => { rules.value = { ...rules.value, unit: value }; },
});
const monthBasis = computed({
  get: () => rules.value.month_basis,
  set: (value) => { rules.value = { ...rules.value, month_basis: value }; },
});
const prorateDenominator = computed({
  get: () => rules.value.prorate_denominator,
  set: (value) => { rules.value = { ...rules.value, prorate_denominator: value }; },
});
const boundary = computed({
  get: () => rules.value.boundary,
  set: (value) => { rules.value = { ...rules.value, boundary: value }; },
});
const dayToMonthEnabled = computed({
  get: () => rules.value.day_to_month.enabled,
  set: (value: boolean) => {
    rules.value = {
      ...rules.value,
      day_to_month: { ...rules.value.day_to_month, enabled: value },
    };
  },
});
const monthDays = computed({
  get: () => rules.value.day_to_month.month_days,
  set: (value: number) => {
    rules.value = {
      ...rules.value,
      day_to_month: { ...rules.value.day_to_month, month_days: Number(value) },
    };
  },
});
const terminationProrate = computed({
  get: () => rules.value.termination_prorate,
  set: (value: boolean) => {
    rules.value = { ...rules.value, termination_prorate: value };
  },
});
const rate = computed({
  get: () => rateYuan.value,
  set: (value: string) => { rateYuan.value = value; },
});
</script>

<template>
  <div class="billing-rules-fields form-grid">
    <div class="field">
      <label :for="`${props.idPrefix}Unit`">计费单位</label>
      <select :id="`${props.idPrefix}Unit`" v-model="unit" :disabled="props.disabled">
        <option v-for="option in BILLING_UNIT_OPTIONS" :key="option.value" :value="option.value">
          {{ option.label }}
        </option>
      </select>
    </div>

    <div class="field">
      <label :for="`${props.idPrefix}MonthBasis`">月租口径</label>
      <select :id="`${props.idPrefix}MonthBasis`" v-model="monthBasis" :disabled="props.disabled">
        <option v-for="option in BILLING_MONTH_BASIS_OPTIONS" :key="option.value" :value="option.value">
          {{ option.label }}
        </option>
      </select>
      <span class="help">自然月按自然月切段；合同月从起租日逐月对日（1/31 → 2/28）。</span>
    </div>

    <div class="field">
      <label :for="`${props.idPrefix}ProrateDenominator`">折算分母</label>
      <select
        :id="`${props.idPrefix}ProrateDenominator`"
        v-model="prorateDenominator"
        :disabled="props.disabled"
      >
        <option v-for="option in PRORATE_DENOMINATOR_OPTIONS" :key="option.value" :value="option.value">
          {{ option.label }}
        </option>
      </select>
      <span class="help">不足整月时：按所在自然月实际天数或固定 30 天折算。</span>
    </div>

    <div class="field">
      <label :for="`${props.idPrefix}Boundary`">退租边界</label>
      <select :id="`${props.idPrefix}Boundary`" v-model="boundary" :disabled="props.disabled">
        <option v-for="option in BILLING_BOUNDARY_OPTIONS" :key="option.value" :value="option.value">
          {{ option.label }}
        </option>
      </select>
      <span class="help">只作用于提前退租日：默认退租当日不计；自然到期永远含尾。</span>
    </div>

    <div class="field check-field">
      <label class="check">
        <input
          :id="`${props.idPrefix}DayToMonthEnabled`"
          v-model="dayToMonthEnabled"
          type="checkbox"
          :disabled="props.disabled"
        >
        <span>日租/间夜转月租</span>
      </label>
      <span class="help">默认关闭、不自动混用规则；开启后先按每月天数折算整月，余数按日租/间夜计。</span>
    </div>

    <div class="field">
      <label :for="`${props.idPrefix}MonthDays`">日转月每月天数</label>
      <input
        :id="`${props.idPrefix}MonthDays`"
        v-model.number="monthDays"
        type="number"
        min="1"
        max="31"
        step="1"
        :disabled="props.disabled"
      >
      <span class="help">1～31 的整数，默认 30。</span>
    </div>

    <div class="field check-field">
      <label class="check">
        <input
          :id="`${props.idPrefix}TerminationProrate`"
          v-model="terminationProrate"
          type="checkbox"
          :disabled="props.disabled"
        >
        <span>提前退租按规则折算</span>
      </label>
      <span class="help">开启：按剩余天数折算；关闭：退租末期按整月规则计（不折算）。</span>
    </div>

    <div class="field">
      <label :for="`${props.idPrefix}RateCents`">默认单价（元）</label>
      <input
        :id="`${props.idPrefix}RateCents`"
        v-model="rate"
        type="text"
        inputmode="decimal"
        placeholder="例如 3000.00（必填，> 0）"
        :disabled="props.disabled"
      >
      <span class="help">整数分换算：1 元 = 100 分；保存后全局生效。</span>
    </div>
  </div>
</template>
