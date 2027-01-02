import { computed, ref, watch } from "vue";
import type { Ref } from "vue";
import {
  getBootstrap,
  listAssets,
  listContracts,
  listFields,
  listParties,
} from "../../api/endpoints";
import type {
  Asset,
  Bootstrap,
  Contract,
  ContractStatus,
  FieldDefinition,
  Party,
  YearCount,
} from "../../api/types";
import { errorMessage, toast } from "../../bridge/app";
import { useListPagination } from "../../composables/useListPagination";
import { deriveSignedMonthOptions, normalizeSignedMonth } from "./signedMonth";

export type StatusFilter = "" | ContractStatus;

export interface ContractListQueryOptions {
  bootstrap: Ref<Bootstrap | null>;
  fields: Ref<FieldDefinition[]>;
  partyFields: Ref<FieldDefinition[]>;
  assetFields: Ref<FieldDefinition[]>;
  parties: Ref<Party[]>;
  assets: Ref<Asset[]>;
}

// 合同台账首次加载默认当年是刻意策略：顶栏合同计数为全部年度口径，搜索态靠
// 跨年提示与「全部年度」出口避免漏查，不自动放宽年度。
function defaultYear(boot: Bootstrap): string {
  const list = boot.years ?? [];
  const hasCurrent = list.some((item) => item.year === boot.current_year);
  if (hasCurrent) {
    return String(boot.current_year);
  }
  return list.length ? String(list[0]?.year ?? "") : "";
}

export function useContractListQuery(options: ContractListQueryOptions) {
  const contracts = ref<Contract[]>([]);
  const total = ref(0);
  const years = ref<YearCount[]>([]);
  const allContractsForMonths = ref<Contract[]>([]);
  const year = ref("");
  const statusFilter = ref<StatusFilter>("");
  const signedMonth = ref("");
  const search = ref("");
  const activeQuery = ref("");
  const loaded = ref(false);
  const selectedIds = ref<string[]>([]);
  // 最近一次 reload()（seq === loadSeq 的请求）是否仍在途：仅在最新响应
  // 成功应用或进入 catch 时清零，过期响应与递归 reload 不清它。
  const requestInFlight = ref(false);

  // 输入值 trim 后的当前词：摘要 pending 文案与测试统一使用它作标识符。
  const pendingQuery = computed(() => search.value.trim());
  const searchPending = computed(
    () => pendingQuery.value !== activeQuery.value || requestInFlight.value,
  );
  // 库里是否真的存在合同（任意年度 count > 0），供空态分支②使用。
  const hasAnyContracts = computed(() => years.value.some((item) => item.count > 0));
  // 全部年度合同总数（由 bootstrap.years 聚合）；> 0 是台账摘要追加「全部年度共
  // N 份」的守卫，空库手动选年度时 allYearsTotal 为 0，不显示「全部年度共 0 份」。
  const allYearsTotal = computed(() => years.value.reduce((sum, item) => sum + item.count, 0));

  const {
    page,
    totalPages,
    windowQuery,
    resetPage,
    goToPage,
    normalizeAfterFetch,
  } = useListPagination(total);

  let yearInitialized = false;
  let loadSeq = 0;
  let searchTimer: ReturnType<typeof setTimeout> | undefined;
  let reloadTimer: ReturnType<typeof setTimeout> | undefined;

  const yearOptions = computed(() => {
    const list = years.value.map((item) => ({
      value: String(item.year),
      label: `${item.year} 年（${item.count} 份）`,
    }));
    if (!list.length && options.bootstrap.value) {
      const current = options.bootstrap.value.current_year;
      list.push({ value: String(current), label: `${current} 年` });
    }
    return list;
  });

  const signedMonthOptions = computed(() =>
    deriveSignedMonthOptions(allContractsForMonths.value),
  );

  async function fetchAllContractsForMonthOptions(
    seq: number,
  ): Promise<Contract[]> {
    const all: Contract[] = [];
    const pageSize = 500;
    const maxPages = 200; // 安全阀：最多 200 页（10 万条），防异常 total 导致死循环
    for (let pages = 0; pages < maxPages; pages += 1) {
      if (seq !== loadSeq) break; // 过期 loadSeq 尽早终止剩余分页请求
      const pageData = await listContracts({
        limit: pageSize,
        offset: pages * pageSize,
      });
      const items = pageData.items ?? [];
      all.push(...items);
      if (items.length === 0 || all.length >= (pageData.total ?? all.length)) {
        break;
      }
    }
    return all;
  }

  function buildQuery(): NonNullable<Parameters<typeof listContracts>[0]> {
    const query: NonNullable<Parameters<typeof listContracts>[0]> = { ...windowQuery.value };
    if (year.value) {
      query.year = Number(year.value);
    }
    if (statusFilter.value) {
      query.status = statusFilter.value;
    }
    const month = normalizeSignedMonth(signedMonth.value);
    if (month) {
      query.signed_month = month;
    }
    if (activeQuery.value) {
      query.q = activeQuery.value;
    }
    return query;
  }

  async function reload(includeMeta: boolean): Promise<void> {
    const seq = ++loadSeq;
    requestInFlight.value = true;
    try {
      if (includeMeta) {
        const [boot, fieldData, partyData, assetData, monthContracts] = await Promise.all([
          getBootstrap(),
          listFields({ archived: "1" }),
          listParties({ limit: 500 }),
          listAssets({ limit: 500 }),
          // 月份快照拉取失败时保留上次月份选项（静默降级）：主列表与 URL 的
          // signed_month 过滤不受影响；首次即失败时月份下拉暂只有「全部月份」，
          // 不弹错误 toast 干扰主流程。
          fetchAllContractsForMonthOptions(seq).catch(() => null),
        ]);
        if (seq !== loadSeq) {
          return;
        }
        if (monthContracts !== null) {
          allContractsForMonths.value = monthContracts;
        }
        options.bootstrap.value = boot;
        options.fields.value = (fieldData.contract ?? []).filter((field) => !field.archived);
        options.partyFields.value = (fieldData.party ?? []).filter((field) => !field.archived);
        options.assetFields.value = (fieldData.asset ?? []).filter((field) => !field.archived);
        options.parties.value = partyData.items ?? [];
        options.assets.value = assetData.items ?? [];
        years.value = boot.years ?? [];
        if (!yearInitialized) {
          year.value = defaultYear(boot);
          yearInitialized = true;
        } else if (
          year.value &&
          !years.value.some((item) => String(item.year) === year.value)
        ) {
          year.value = "";
          if (page.value !== 1) {
            resetPage();
          }
        }
      }
      const query = buildQuery();
      const data = await listContracts(query);
      if (seq !== loadSeq) {
        return;
      }
      contracts.value = data.items ?? [];
      total.value = data.total ?? 0;
      const visible = new Set(contracts.value.map((contract) => contract.id));
      selectedIds.value = selectedIds.value.filter((id) => visible.has(id));
      loaded.value = true;
      if (normalizeAfterFetch(query.limit)) {
        // 递归 reload(false) 会继续维持 requestInFlight=true，这里不清。
        void reload(false);
        return;
      }
      requestInFlight.value = false;
    } catch (error) {
      if (seq !== loadSeq) {
        return;
      }
      loaded.value = true;
      requestInFlight.value = false;
      toast(errorMessage(error), true);
    }
  }

  function scheduleReload(delay = 150): void {
    if (reloadTimer !== undefined) {
      clearTimeout(reloadTimer);
    }
    reloadTimer = setTimeout(() => {
      reloadTimer = undefined;
      void reload(true);
    }, delay);
  }

  function reloadPage(): void {
    if (reloadTimer !== undefined) {
      clearTimeout(reloadTimer);
      reloadTimer = undefined;
    }
    void reload(false);
  }

  function onPageChange(p: number): void {
    goToPage(p);
    reloadPage();
  }

  function onFilterChange(): void {
    if (page.value !== 1) {
      resetPage();
    }
    reloadPage();
  }

  /** 相对方增改只影响台账的名称列与新建表单的 datalist：单独重取即可。 */
  async function refreshParties(): Promise<void> {
    try {
      const data = await listParties({ limit: 500 });
      options.parties.value = data.items ?? [];
    } catch {
      /* transient: keep the previous list */
    }
  }

  async function fetchFilteredContracts(): Promise<Contract[]> {
    try {
      const month = normalizeSignedMonth(signedMonth.value);
      const data = await listContracts({
        limit: 200,
        ...(year.value ? { year: Number(year.value) } : {}),
        ...(statusFilter.value ? { status: statusFilter.value } : {}),
        ...(month ? { signed_month: month } : {}),
        ...(activeQuery.value ? { q: activeQuery.value } : {}),
      });
      return (data.items ?? []).slice(0, 200);
    } catch {
      return contracts.value.slice();
    }
  }

  watch(search, () => {
    if (searchTimer !== undefined) {
      clearTimeout(searchTimer);
      searchTimer = undefined;
    }
    const next = search.value.trim();
    // 防抖中编辑回原值或仅增删尾随空格：只取消定时器，不发请求，也不触碰
    // requestInFlight（在途「搜索中…」保持）。
    if (next === activeQuery.value) {
      return;
    }
    // 清空立即生效（无 250ms 防抖）；能走到这里说明 activeQuery 必非空。
    if (next === "") {
      activeQuery.value = "";
      if (page.value !== 1) {
        resetPage();
      }
      void reload(false);
      return;
    }
    searchTimer = setTimeout(() => {
      searchTimer = undefined;
      activeQuery.value = next;
      if (page.value !== 1) {
        resetPage();
      }
      void reload(false);
    }, 250);
  });

  function dispose(): void {
    if (searchTimer !== undefined) {
      clearTimeout(searchTimer);
      searchTimer = undefined;
    }
    if (reloadTimer !== undefined) {
      clearTimeout(reloadTimer);
      reloadTimer = undefined;
    }
  }

  return {
    contracts,
    total,
    year,
    statusFilter,
    signedMonth,
    search,
    activeQuery,
    pendingQuery,
    searchPending,
    hasAnyContracts,
    allYearsTotal,
    loaded,
    selectedIds,
    yearOptions,
    signedMonthOptions,
    page,
    totalPages,
    windowQuery,
    resetPage,
    reload,
    scheduleReload,
    refreshParties,
    onPageChange,
    onFilterChange,
    fetchFilteredContracts,
    dispose,
  };
}
