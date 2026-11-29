<script setup lang="ts">
// 转换器下拉：自动（跟随系统默认 .docx 程序）+ 本机检测到可用的转换器。
// 只列出可用的转换器供手动指定；当前手动指定但已不可用的项仍展示，避免
// 下拉框展示的「当前值」与真实配置不一致。
import { computed } from "vue";
import type { ConverterAvailability } from "../../api/types";

interface ConverterOption {
  value: string;
  label: string;
}

const props = defineProps<{
  /** 当前持久化的模式：auto | word | wps | libreoffice。 */
  mode: string;
  items: ConverterAvailability[];
  disabled?: boolean;
}>();

const emit = defineEmits<{ select: [mode: string] }>();

const options = computed<ConverterOption[]>(() => {
  const list: ConverterOption[] = [
    { value: "auto", label: "自动（跟随系统默认 .docx 程序）" },
  ];
  for (const item of props.items) {
    if (item.available) {
      list.push({ value: item.name, label: `${item.label}（可用）` });
    }
  }
  if (
    props.mode !== "auto" &&
    !props.items.some((item) => item.name === props.mode && item.available)
  ) {
    const current = props.items.find((item) => item.name === props.mode);
    list.push({
      value: props.mode,
      label: `${current?.label ?? props.mode}（不可用）`,
    });
  }
  return list;
});

function onChange(event: Event): void {
  const value = (event.target as HTMLSelectElement).value;
  if (value !== props.mode) {
    emit("select", value);
  }
}
</script>

<template>
  <select
    class="converter-select"
    :value="mode"
    :disabled="disabled"
    @change="onChange"
  >
    <option v-for="option in options" :key="option.value" :value="option.value">
      {{ option.label }}
    </option>
  </select>
</template>
