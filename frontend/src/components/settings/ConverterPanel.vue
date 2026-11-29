<script setup lang="ts">
// 设置 · Word → PDF 转换器（te-yyv8d）：显示系统默认 .docx 程序与当前
// 生效结果，并允许在「自动」与本机检测到的可用转换器之间切换。选择写入
// config.json（converter.mode），下一次导入即生效。
import { computed } from "vue";
import type { ConverterSelection } from "../../api/types";
import ConverterSelect from "../common/ConverterSelect.vue";

const props = defineProps<{
  selection: ConverterSelection | null;
  saving: boolean;
}>();

const emit = defineEmits<{ select: [mode: string] }>();

const SOURCE_LABELS: Record<string, string> = {
  system_default: "系统默认",
  manual: "手动指定",
  only_available: "唯一可用",
};

const defaultAppText = computed(() => {
  const app = props.selection?.default_app;
  if (!app) {
    return "读取中…";
  }
  if (app.kind === "unknown") {
    return app.detail || "未知";
  }
  return app.path ? `${app.name}（${app.path}）` : app.name;
});

const effectiveText = computed(() => {
  const selection = props.selection;
  if (!selection) {
    return "读取中…";
  }
  if (selection.selection_required) {
    return "待选择（多个可用转换程序）";
  }
  if (!selection.effective) {
    return "无（没有可用的转换程序）";
  }
  const source = SOURCE_LABELS[selection.source] ?? "";
  return `${selection.effective_label ?? selection.effective}${source ? `（${source}）` : ""}`;
});
</script>

<template>
  <div class="mcp-card">
    <h3>Word → PDF 转换器</h3>
    <dl>
      <dt>系统默认 .docx 程序</dt>
      <dd>{{ defaultAppText }}</dd>
      <dt>当前生效</dt>
      <dd id="converterEffective">{{ effectiveText }}</dd>
    </dl>
    <div class="field">
      <label for="converterModeSelect">转换器</label>
      <ConverterSelect
        id="converterModeSelect"
        :mode="selection?.configured ?? 'auto'"
        :items="selection?.items ?? []"
        :disabled="selection === null || saving"
        @select="emit('select', $event)"
      />
    </div>
    <p
      class="hint"
      :class="{ 'warning-list': selection?.selection_required }"
    >
      {{ selection?.message || "默认跟随系统默认 .docx 程序；导入模板时会显示将使用哪个转换器。" }}
    </p>
    <p class="hint">
      只在 Windows 上跟随系统默认程序（Word / WPS / LibreOffice 均可）；macOS / Linux 固定使用
      LibreOffice。可随时切回「自动」；选择即时生效并写入 config.json（键 converter.mode）。
      不需要把某个程序设为系统默认，才能让它被腾手使用。
    </p>
  </div>
</template>
