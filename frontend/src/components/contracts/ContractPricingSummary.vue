<script setup lang="ts">
// 合同金额与押金摘要（S2 / S2.11、REQ-004）：金额提示行（自动计价只读 /
// 历史手工金额）与押金输入框。金额输入本身仍由金额字段控件渲染（含中文
// 大写），本组件只负责提示与押金。押金是单一自由填写的金额输入框，默认 0，
// 不提供按月快捷选项，也不进入合同金额与应收。
const props = withDefaults(
  defineProps<{
    deposit: string;
    /** 金额区提示：按资产自动计算（只读）/ 历史合同手工填写 / 待补全租期。 */
    amountHint?: string;
    disabled?: boolean;
    invalid?: boolean;
  }>(),
  { amountHint: "", disabled: false, invalid: false },
);

const emit = defineEmits<{
  "update:deposit": [value: string];
}>();

function onDepositInput(event: Event): void {
  emit("update:deposit", (event.target as HTMLInputElement).value);
}
</script>

<template>
  <p v-if="amountHint" id="contractAmountHint" class="help pricing-hint">
    {{ amountHint }}
  </p>

  <div class="field" :class="{ 'field-invalid': invalid }" data-key="deposit">
    <label for="f_contract_deposit_kernel">押金（元）</label>
    <input
      id="f_contract_deposit_kernel"
      type="number"
      step="0.01"
      min="0"
      placeholder="0.00"
      autocomplete="off"
      :value="deposit"
      :disabled="disabled"
      :aria-invalid="invalid || undefined"
      @input="onDepositInput"
    >
    <span class="help">押金不进入合同金额、应收与欠款；默认 0，自由填写，退款走独立收据。</span>
  </div>
</template>
