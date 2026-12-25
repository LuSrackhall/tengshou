<script setup lang="ts">
defineProps<{ page: number; totalPages: number; total: number }>();

const emit = defineEmits<{ "update:page": [page: number] }>();
</script>

<template>
  <div v-if="total > 500 || page > 1" class="list-pagination" data-testid="list-pagination">
    <button type="button" data-testid="pagination-prev" :disabled="page <= 1" @click="emit('update:page', page - 1)">上一页</button>
    <span class="list-pagination-label" data-testid="pagination-label">第 {{ page }} / {{ totalPages }} 页</span>
    <button type="button" data-testid="pagination-next" :disabled="page >= totalPages" @click="emit('update:page', page + 1)">下一页</button>
  </div>
</template>

<style scoped>
.list-pagination {
  display: flex;
  align-items: center;
  gap: 8px;
  margin: 8px 0;
}
.list-pagination button {
  min-height: 30px;
  padding: 3px 12px;
  font-size: 13px;
  border: 1px solid var(--line, #d8d4cc);
  border-radius: 6px;
  background: var(--card, #fff);
  color: var(--ink, #222);
  cursor: pointer;
}
.list-pagination button:disabled {
  opacity: 0.55;
  cursor: not-allowed;
}
.list-pagination-label {
  font-size: 13px;
  color: var(--muted, #666);
}
</style>
