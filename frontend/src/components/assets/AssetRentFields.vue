<script setup lang="ts">
// 资产租金方案区（S1 / REQ-001 ASSET-1）：三种月租方案单选 + 按方案显示的
// 金额输入。方案与金额都是内核字段（不进 data），表单值统一按字符串处理；
// 切换方案只改显示，已填金额原样保留，保存时由 collectAssetInput 全部提交。
// 资产档案弹窗（AssetFormModal）与合同内联建档（InlineArchiveForm）共用。
import type { RentScheme } from "../../api/types";

// 值统一按字符串处理（与 AssetFormValues 一致）；default "" 让父级的
// Record 索引取值（string | undefined）可以直接 v-model 绑定。
const scheme = defineModel<string>("scheme", { default: "" });
const monthlyRent = defineModel<string>("monthlyRent", { default: "" });
const dailyRent = defineModel<string>("dailyRent", { default: "" });
const annualRent = defineModel<string>("annualRent", { default: "" });

const props = withDefaults(
  defineProps<{
    /** 控件 id 前缀：asset / assetInline，避免同屏多个表单 id 冲突。 */
    idPrefix?: string;
    /** 校验失败的字段键（rent_scheme / monthly_rent / daily_rent / annual_rent）。 */
    invalid?: Set<string>;
  }>(),
  {
    idPrefix: "asset",
    invalid: () => new Set<string>(),
  },
);

interface SchemeOption {
  value: RentScheme;
  label: string;
  desc: string;
}

const SCHEMES: SchemeOption[] = [
  {
    value: "natural_month",
    label: "标准月租（推荐）",
    desc: "填月租金；完整自然月按月租，残月按月租 ÷ 当月天数；不支持按日出租。",
  },
  {
    value: "daily_to_month",
    label: "日租折月",
    desc: "填日租金；月租 = 日租 × 当月实际天数（每月可能不同）；支持按日出租。",
  },
  {
    value: "annual_average",
    label: "年租平摊",
    desc: "填年租金 + 日租金；月租 = 年租 ÷ 12，残月按日租 × 实际天数。",
  },
];

/** type=number 的 v-model 会自动转数字，这里统一取字符串。 */
function inputValue(event: Event): string {
  return (event.target as HTMLInputElement).value;
}
</script>

<template>
  <div class="rent-section full">
    <div class="form-grid">
      <div
        class="field full rent-scheme-field"
        :class="{ 'field-invalid': invalid.has('rent_scheme') }"
        data-key="rent_scheme"
      >
        <label>租金方案</label>
        <div class="rent-schemes">
          <label
            v-for="option in SCHEMES"
            :key="option.value"
            class="rent-scheme-option"
          >
            <input
              :id="`f_${props.idPrefix}_rent_scheme_${option.value}`"
              type="radio"
              :name="`rent_scheme_${props.idPrefix}`"
              :value="option.value"
              :checked="scheme === option.value"
              @change="scheme = option.value"
            >
            <span class="rent-scheme-label">{{ option.label }}</span>
            <span class="help">{{ option.desc }}</span>
          </label>
        </div>
      </div>

      <div
        v-if="scheme === 'natural_month'"
        class="field"
        :class="{ 'field-invalid': invalid.has('monthly_rent') }"
        data-key="monthly_rent"
      >
        <label :for="`f_${props.idPrefix}_monthly_rent`">月租金（元）</label>
        <input
          :id="`f_${props.idPrefix}_monthly_rent`"
          type="number"
          step="0.01"
          min="0"
          placeholder="0.00"
          autocomplete="off"
          :value="monthlyRent"
          @input="monthlyRent = inputValue($event)"
        >
      </div>

      <div
        v-if="scheme === 'daily_to_month'"
        class="field"
        :class="{ 'field-invalid': invalid.has('daily_rent') }"
        data-key="daily_rent"
      >
        <label :for="`f_${props.idPrefix}_daily_rent`">日租金（元/天）</label>
        <input
          :id="`f_${props.idPrefix}_daily_rent`"
          type="number"
          step="0.01"
          min="0"
          placeholder="0.00"
          autocomplete="off"
          :value="dailyRent"
          @input="dailyRent = inputValue($event)"
        >
      </div>

      <template v-if="scheme === 'annual_average'">
        <div
          class="field"
          :class="{ 'field-invalid': invalid.has('annual_rent') }"
          data-key="annual_rent"
        >
          <label :for="`f_${props.idPrefix}_annual_rent`">年租金（元/年）</label>
          <input
            :id="`f_${props.idPrefix}_annual_rent`"
            type="number"
            step="0.01"
            min="0"
            placeholder="0.00"
            autocomplete="off"
            :value="annualRent"
            @input="annualRent = inputValue($event)"
          >
        </div>
        <div
          class="field"
          :class="{ 'field-invalid': invalid.has('daily_rent') }"
          data-key="daily_rent"
        >
          <label :for="`f_${props.idPrefix}_daily_rent`">日租金（元/天）</label>
          <input
            :id="`f_${props.idPrefix}_daily_rent`"
            type="number"
            step="0.01"
            min="0"
            placeholder="0.00"
            autocomplete="off"
            :value="dailyRent"
            @input="dailyRent = inputValue($event)"
          >
        </div>
      </template>
    </div>
    <p class="help rent-help">签约时按此方案 / 金额生成合同金额；资产调价不影响已签合同。</p>
  </div>
</template>
