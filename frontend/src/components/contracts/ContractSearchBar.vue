<script setup lang="ts">
// 合同台账局部搜索栏（issue #239）：可见可点的入口按钮 #contractSearchEntry
// + 点击聚焦的 .contract-search 包装层 + 既有输入框 #contractSearch。
// 按钮显式 tabindex="0"：macOS/WebKit（含 WKWebView）默认 Tab 会跳过原生
// button，显式 tabindex 后双引擎 Tab 序列一致
// （#yearSelect → #contractSearchEntry → #contractSearch）。
import { ref } from "vue";

// 无 default 时 model 类型为 string | undefined，字符串操作会 TS2322
// （先例 AssetRentFields.vue:10）。
const keyword = defineModel<string>({ default: "" });
const inputRef = ref<HTMLInputElement | null>(null);

function focusInput(): void {
  inputRef.value?.focus();
}
</script>

<template>
  <div class="contract-search" @click="focusInput">
    <button
      type="button"
      id="contractSearchEntry"
      class="contract-search-entry"
      tabindex="0"
      aria-label="搜索合同台账（点击聚焦搜索框）"
      title="点击聚焦合同搜索框"
    >
      <svg viewBox="0 0 16 16" width="14" height="14" aria-hidden="true" focusable="false">
        <circle cx="7" cy="7" r="4.5" fill="none" stroke="currentColor" stroke-width="1.5" />
        <path d="M10.5 10.5 L14 14" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" />
      </svg>
      <span>搜索</span>
    </button>
    <input
      id="contractSearch"
      ref="inputRef"
      v-model="keyword"
      type="search"
      placeholder="搜索编号 / 名称 / 租户/相对方 / 资产"
      autocomplete="off"
      aria-label="搜索合同编号 / 名称 / 租户/相对方 / 资产"
    >
  </div>
</template>
