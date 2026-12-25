<script setup lang="ts">
import { computed } from "vue";
import { formatTruncationNotice } from "../../composables/useListPagination";

const props = defineProps<{ total: number; loaded: number }>();

const visible = computed(() => props.total > props.loaded);
const text = computed(() => formatTruncationNotice(props.total, props.loaded));
</script>

<template>
  <p v-if="visible" class="truncation-notice" data-testid="truncation-notice">{{ text }}</p>
</template>

<style scoped>
.truncation-notice {
  margin: 4px 0 8px;
  font-size: 12.5px;
  color: var(--muted, #666);
}
</style>
