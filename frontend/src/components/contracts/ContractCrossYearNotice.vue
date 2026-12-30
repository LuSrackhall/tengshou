<script setup lang="ts">
// 合同台账搜索命中态的跨年提示（issue #240）：搜索已生效且年度筛选为具体年度时，
// 其他年度的合同不参与本次搜索，给出与 0 命中空态一致的跨年说明与「全部年度」出口。
defineProps<{ yearFilter: string }>();

const emit = defineEmits<{ "show-all-years": [] }>();
</script>

<template>
  <div id="contractCrossYearNotice" class="contract-crossyear-notice">
    <p>当前仅显示 {{ yearFilter }} 年度；其他年度的合同未参与本次搜索，可切换到「全部年度」后再查。</p>
    <button
      type="button"
      id="contractCrossYearShowAllYearsBtn"
      @click="emit('show-all-years')"
    >切换到「全部年度」</button>
  </div>
</template>

<style scoped>
.contract-crossyear-notice {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px 12px;
  margin: 0 0 10px;
  padding: 8px 12px;
  border: 1px solid color-mix(in srgb, var(--warn) 45%, var(--line));
  border-radius: 9px;
  background: var(--warn-soft);
  color: var(--ink);
  font-size: 13px;
  line-height: 1.6;
  white-space: normal;
}
.contract-crossyear-notice p { margin: 0; flex: 1 1 260px; min-width: 0; }
.contract-crossyear-notice button { flex: 0 0 auto; }
</style>
