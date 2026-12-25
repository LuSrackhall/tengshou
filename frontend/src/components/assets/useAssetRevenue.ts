// 资产收益（合同口径）面板的数据编排：筛选、分页、防抖重取与实时刷新。
// 汇总、排行与明细全部来自 GET /app/api/v1/asset-revenue 的服务端信封，
// 前端只展示、不自行聚合。
import { onBeforeUnmount, onMounted, ref, watch } from "vue";
import { listAssetRevenue } from "../../api/endpoints";
import type {
  AssetLeaseStatusFilter,
  AssetRevenueQuery,
  AssetRevenueRow,
  AssetRevenueSummary,
  AssetStatusFilter,
} from "../../api/types";
import { errorMessage, subscribeDataChanged } from "../../bridge/app";
import { useListPagination } from "../../composables/useListPagination";

export interface AssetRevenuePanelProps {
  status: AssetStatusFilter | "";
  leaseStatus: AssetLeaseStatusFilter | "";
  assetSearch?: string;
}

function emptySummary(): AssetRevenueSummary {
  return {
    total_contracted_cents: 0,
    total_contracted_text: "",
    asset_count: 0,
    has_snapshot_count: 0,
    no_snapshot_count: 0,
    ranking: [],
  };
}

export function useAssetRevenue(props: AssetRevenuePanelProps) {
  const query = ref("");
  const year = ref("");
  const leaseStart = ref("");
  const leaseEnd = ref("");
  const items = ref<AssetRevenueRow[]>([]);
  const summary = ref<AssetRevenueSummary>(emptySummary());
  const total = ref(0);
  const loaded = ref(false);
  const errorText = ref("");

  const { page, totalPages, windowQuery, resetPage, goToPage, normalizeAfterFetch } =
    useListPagination(total);

  let loadSeq = 0;
  let reloadTimer: ReturnType<typeof setTimeout> | undefined;
  let unsubscribe: (() => void) | null = null;

  function buildQuery(): AssetRevenueQuery {
    const q: AssetRevenueQuery = { ...windowQuery.value };
    const keyword = query.value.trim() || (props.assetSearch ?? "").trim();
    if (keyword !== "") {
      q.q = keyword;
    }
    const yearText = year.value.trim();
    if (yearText !== "") {
      q.year = Number(yearText);
    }
    if (leaseStart.value !== "") {
      q.lease_start = leaseStart.value;
    }
    if (leaseEnd.value !== "") {
      q.lease_end = leaseEnd.value;
    }
    if (props.status !== "") {
      q.status = props.status;
    }
    if (props.leaseStatus !== "") {
      q.lease_status = props.leaseStatus;
    }
    return q;
  }

  async function fetchData(): Promise<void> {
    const seq = ++loadSeq;
    const q = buildQuery();
    try {
      const data = await listAssetRevenue(q);
      if (seq !== loadSeq) {
        return;
      }
      items.value = data.items ?? [];
      summary.value = data.summary ?? emptySummary();
      total.value = data.total ?? 0;
      loaded.value = true;
      errorText.value = "";
      if (normalizeAfterFetch(q.limit)) {
        void fetchData();
        return;
      }
    } catch (error) {
      if (seq !== loadSeq) {
        return;
      }
      loaded.value = true;
      errorText.value = errorMessage(error);
    }
  }

  function scheduleFetch(delay: number): void {
    if (reloadTimer !== undefined) {
      clearTimeout(reloadTimer);
    }
    reloadTimer = setTimeout(() => {
      reloadTimer = undefined;
      void fetchData();
    }, delay);
  }

  watch([query, year, leaseStart, leaseEnd], () => {
    if (page.value !== 1) {
      resetPage();
    }
    scheduleFetch(250);
  });

  watch(
    () => [props.status, props.leaseStatus, props.assetSearch ?? ""] as const,
    () => {
      if (page.value !== 1) {
        resetPage();
      }
      scheduleFetch(250);
    },
  );

  function onPageChange(next: number): void {
    goToPage(next);
    scheduleFetch(0);
  }

  onMounted(() => {
    void fetchData();
    unsubscribe = subscribeDataChanged((detail) => {
      const entities = detail.entities;
      if (
        entities.length === 0 ||
        entities.includes("asset") ||
        entities.includes("contract") ||
        entities.includes("payment")
      ) {
        scheduleFetch(150);
      }
    });
  });

  onBeforeUnmount(() => {
    unsubscribe?.();
    unsubscribe = null;
    if (reloadTimer !== undefined) {
      clearTimeout(reloadTimer);
      reloadTimer = undefined;
    }
  });

  return {
    query,
    year,
    leaseStart,
    leaseEnd,
    items,
    summary,
    total,
    loaded,
    errorText,
    page,
    totalPages,
    onPageChange,
  };
}
