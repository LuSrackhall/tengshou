<script setup lang="ts">
// 设置页「PDF 字体 / 套印文字」只读卡片（issue #230）：展示当前生效字体
// 来源与路径（GET /settings/font，复用进程内 sync.Once 缓存，不热更新）、
// 更换方法与重启生效提示，以及底稿字体与标定框只调字号的区分。
import { onBeforeUnmount, onMounted, ref } from "vue";
import { getPdfFontStatus } from "../../api/endpoints";
import type { PdfFontStatus } from "../../api/types";
import {
  errorMessage,
  subscribeDataChanged,
  subscribeTabChanged,
} from "../../bridge/app";
import { currentTab } from "../../shell/tabs";

const status = ref<PdfFontStatus | null>(null);
const loaded = ref(false);
const errorText = ref("");

let unsubTabs: (() => void) | null = null;
let unsubData: (() => void) | null = null;

async function load(): Promise<void> {
  try {
    status.value = await getPdfFontStatus();
    errorText.value = "";
  } catch (error) {
    errorText.value = errorMessage(error);
    status.value = null;
  } finally {
    loaded.value = true;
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
  <section id="pdfFontPanel" class="mcp-card">
    <h3>PDF 字体 / 套印文字</h3>
    <p v-if="!loaded" class="hint">正在读取字体状态…</p>
    <template v-else>
      <div v-if="errorText" id="pdfFontError" class="form-errors">
        字体状态读取失败：{{ errorText }}
      </div>
      <template v-else-if="status">
        <p id="pdfFontCurrent" class="hint">
          当前生效字体：
          <span
            id="pdfFontSource"
            class="badge"
            :class="status.available ? 'active' : 'error'"
          >{{ status.source_label }}</span>
          <template v-if="status.available">
            <code id="pdfFontPath">{{ status.path }}</code>
            <span v-if="status.name" class="muted">
              （{{ status.name }}<template v-if="status.index > 0"> · 索引 {{ status.index }}</template>）
            </span>
          </template>
        </p>
        <div v-if="!status.available" id="pdfFontUnavailable" class="form-errors">
          字体不可用：{{ status.message }}
        </div>
        <p id="pdfFontChangeGuide" class="hint">
          更换方法：把 .ttf / .ttc / .otf 字体文件放入数据目录
          <code>{{ status.data_fonts_dir }}</code>（优先于系统字体），或在
          <code>{{ status.config_file }}</code> 设置 <code>pdf.font_path</code>（也可用环境变量
          <code>TENGHSHOU_FONT</code>）。保存或放置字体后<strong>需重启腾手生效</strong>。
        </p>
        <p id="pdfFontOverlayNote" class="hint">
          这里指套印与排版文字的字体；模板底稿（Word / PDF）里已有的文字与字体不随此设置变化——请在 Word 中修改后重新导入底稿，模板标定框只能调整字号。
        </p>
      </template>
    </template>
  </section>
</template>

<style scoped>
#pdfFontPath {
  overflow-wrap: anywhere;
}
</style>
