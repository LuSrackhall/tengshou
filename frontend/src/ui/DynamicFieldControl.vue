<script setup lang="ts">
// 单个动态字段控件，覆盖 app.js fieldControlHTML 对档案与资产表单的用法：
// text / longtext / number / money / date / select / status / bool / party。
// 内置字段与自定义字段共用；required 星号与 help（note · 键：key）保持一致。
//
// idPrefix 决定控件 id（party → f_party_<key>，asset → f_asset_<key>），
// 既有 E2E 选择器依赖该约定。fullKeys 让调用方把指定键强制整行展示
// （房产的地址/备注保持原布局）。
import { computed } from "vue";
import type { FieldDefinition } from "../api/types";

const props = withDefaults(
  defineProps<{
    field: FieldDefinition;
    modelValue: string;
    /** 控件 id 前缀，如 party / asset。 */
    idPrefix?: string;
    /** 需要整行展示的字段键。 */
    fullKeys?: string[];
    /** 最小值固定为 0 的字段键（如房产面积）。 */
    minZeroKeys?: string[];
    /** 控件 id 后缀覆盖：键 → 后缀（房产面积沿用既有 f_asset_area）。 */
    idOverrides?: Record<string, string>;
    /** 文本输入的占位提示：键 → 文案。 */
    placeholders?: Record<string, string>;
  }>(),
  {
    idPrefix: "party",
    fullKeys: () => [],
    minZeroKeys: () => [],
    idOverrides: () => ({}),
    placeholders: () => ({}),
  },
);

const emit = defineEmits<{
  "update:modelValue": [value: string];
}>();

const id = computed(() => {
  const suffix = props.idOverrides[props.field.key] ?? props.field.key;
  return `f_${props.idPrefix}_${suffix}`;
});
const isFull = computed(
  () =>
    props.field.type === "longtext" ||
    (props.field.built_in && props.fullKeys.includes(props.field.key)),
);
const options = computed(() => props.field.options ?? []);

const help = computed(() => {
  const parts: string[] = [];
  if (props.field.note) {
    parts.push(props.field.note);
  }
  if (!props.field.built_in) {
    parts.push(`键：${props.field.key}`);
  }
  return parts.join(" · ");
});

const inputType = computed(() => {
  switch (props.field.type) {
    case "number":
    case "money":
      return "number";
    case "date":
      return "date";
    default:
      return "text";
  }
});

const stepAttr = computed(() => {
  if (props.field.type === "number") {
    return "any";
  }
  if (props.field.type === "money") {
    return "0.01";
  }
  return undefined;
});

const minAttr = computed(() => {
  if (props.field.type === "money") {
    return "0";
  }
  if (
    props.field.type === "number" &&
    props.field.built_in &&
    props.minZeroKeys.includes(props.field.key)
  ) {
    return "0";
  }
  return undefined;
});

const boolValue = computed(() => {
  if (props.modelValue === "是" || props.modelValue === "否") {
    return props.modelValue;
  }
  return "";
});

function onInput(event: Event): void {
  const target = event.target as HTMLInputElement | HTMLTextAreaElement | HTMLSelectElement;
  emit("update:modelValue", target.value);
}
</script>

<template>
  <div class="field" :class="{ full: isFull }" :data-key="field.key">
    <label :for="id">{{ field.label }}<span v-if="field.required" class="req">*</span></label>

    <textarea v-if="field.type === 'longtext'" :id="id" :value="modelValue" @input="onInput"></textarea>

    <select
      v-else-if="field.type === 'select' || field.type === 'status'"
      :id="id"
      :value="modelValue"
      @change="onInput"
    >
      <option value="">{{ field.required ? "请选择" : "（空）" }}</option>
      <option v-for="option in options" :key="option" :value="option">{{ option }}</option>
    </select>

    <select v-else-if="field.type === 'bool'" :id="id" :value="boolValue" @change="onInput">
      <option value="">（空）</option>
      <option value="是">是</option>
      <option value="否">否</option>
    </select>

    <input
      v-else-if="field.type === 'party'"
      :id="id"
      type="text"
      :value="modelValue"
      list="partyNameList"
      placeholder="输入或选择相对方名称"
      @input="onInput"
    >

    <input
      v-else
      :id="id"
      :type="inputType"
      :step="stepAttr"
      :min="minAttr"
      :value="modelValue"
      :placeholder="placeholders[field.key]"
      autocomplete="off"
      @input="onInput"
    >

    <span v-if="help" class="help">{{ help }}</span>
  </div>
</template>
