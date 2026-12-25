import { computed, ref } from "vue";
import type { ComputedRef, Ref } from "vue";

export const LIST_PAGE_SIZE = 200;
export const LEGACY_UNPAGED_LIMIT = 500;

export function computeTotalPages(total: number, pageSize: number = LIST_PAGE_SIZE): number {
  return Math.max(1, Math.ceil(Math.max(0, total) / pageSize));
}

export function formatTruncationNotice(total: number, loadedCount: number): string {
  return total > loadedCount ? `仅显示前 ${loadedCount} 条，共 ${total} 条` : "";
}

export function useListPagination(total: Ref<number>): {
  page: Ref<number>;
  totalPages: ComputedRef<number>;
  pageLabel: ComputedRef<string>;
  paginated: ComputedRef<boolean>;
  windowQuery: ComputedRef<{ limit: number; offset?: number }>;
  resetPage: () => void;
  goToPage: (next: number) => void;
  prevPage: () => void;
  nextPage: () => void;
  normalizeAfterFetch: (requestedLimit?: number) => boolean;
} {
  const page: Ref<number> = ref(1);
  const totalPages = computed(() => computeTotalPages(total.value, LIST_PAGE_SIZE));
  const pageLabel = computed(() => `第 ${page.value} / ${totalPages.value} 页`);
  const paginated = computed(() => total.value > LEGACY_UNPAGED_LIMIT || page.value > 1);
  const windowQuery = computed(() => {
    if (page.value > 1) {
      return { limit: LIST_PAGE_SIZE, offset: (page.value - 1) * LIST_PAGE_SIZE };
    }
    if (total.value <= LEGACY_UNPAGED_LIMIT) {
      return { limit: LEGACY_UNPAGED_LIMIT };
    }
    return { limit: LIST_PAGE_SIZE };
  });

  function resetPage(): void {
    page.value = 1;
  }

  function goToPage(next: number): void {
    if (Number.isNaN(next)) {
      return;
    }
    const target = Math.min(totalPages.value, Math.max(1, Math.trunc(next)));
    if (target !== page.value) {
      page.value = target;
    }
  }

  function prevPage(): void {
    goToPage(page.value - 1);
  }

  function nextPage(): void {
    goToPage(page.value + 1);
  }

  function normalizeAfterFetch(requestedLimit?: number): boolean {
    if (total.value > 0 && page.value > totalPages.value) {
      page.value = totalPages.value;
      return true;
    }
    if (total.value === 0 && page.value !== 1) {
      page.value = 1;
      return false;
    }
    // 筛选跨过 500 阈值时首次请求仍按旧 total 选 limit；total 更新后重取一次对齐窗口。
    if (
      requestedLimit !== undefined &&
      page.value === 1 &&
      ((total.value > LEGACY_UNPAGED_LIMIT && requestedLimit !== LIST_PAGE_SIZE) ||
        (total.value <= LEGACY_UNPAGED_LIMIT && requestedLimit !== LEGACY_UNPAGED_LIMIT))
    ) {
      return true;
    }
    return false;
  }

  return {
    page,
    totalPages,
    pageLabel,
    paginated,
    windowQuery,
    resetPage,
    goToPage,
    prevPage,
    nextPage,
    normalizeAfterFetch,
  };
}
