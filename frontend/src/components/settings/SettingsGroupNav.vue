<script setup lang="ts">
// 设置页分组导航（issue #233）：按业务域快速跳转四个分组，仅维护最近一次
// 点击的选中态；静态顶条，不叠加第二层 sticky。
import { ref } from "vue";

const GROUPS: readonly { id: string; label: string }[] = [
  { id: "settings-group-contract", label: "合同与单位" },
  { id: "settings-group-billing", label: "计费与签章告知" },
  { id: "settings-group-import", label: "模板与导入" },
  { id: "settings-group-system", label: "AI 与系统" },
];

const activeId = ref<string>(GROUPS[0]?.id ?? "");

function jumpTo(id: string): void {
  const behavior: ScrollBehavior = window.matchMedia(
    "(prefers-reduced-motion: reduce)",
  ).matches
    ? "auto"
    : "smooth";
  document.getElementById(id)?.scrollIntoView({ block: "start", behavior });
  activeId.value = id;
}
</script>

<template>
  <nav id="settingsGroupNav" class="settings-group-nav" aria-label="设置分组">
    <span class="settings-group-nav-label">按业务域快速跳转</span>
    <button
      v-for="group in GROUPS"
      :key="group.id"
      type="button"
      :data-group-id="group.id"
      :class="{ active: activeId === group.id }"
      :aria-current="activeId === group.id ? 'true' : undefined"
      @click="jumpTo(group.id)"
    >
      {{ group.label }}
    </button>
  </nav>
</template>
