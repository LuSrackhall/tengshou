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

export type StatusFilter = "" | ContractStatus;

export interface ContractListQueryOptions {
  bootstrap: Ref<Bootstrap | null>;
  fields: Ref<FieldDefinition[]>;
  partyFields: Ref<FieldDefinition[]>;
  assetFields: Ref<FieldDefinition[]>;
  parties: Ref<Party[]>;
  assets: Ref<Asset[]>;
}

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
  const year = ref("");
  const statusFilter = ref<StatusFilter>("");
  const search = ref("");
  const activeQuery = ref("");
  const loaded = ref(false);
  const selectedIds = ref<string[]>([]);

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

  function buildQuery(): NonNullable<Parameters<typeof listContracts>[0]> {
    const query: NonNullable<Parameters<typeof listContracts>[0]> = { ...windowQuery.value };
    if (year.value) {
      query.year = Number(year.value);
    }
    if (statusFilter.value) {
      query.status = statusFilter.value;
    }
    if (activeQuery.value) {
      query.q = activeQuery.value;
    }
    return query;
  }

  async function reload(includeMeta: boolean): Promise<void> {
    const seq = ++loadSeq;
    try {
      if (includeMeta) {
        const [boot, fieldData, partyData, assetData] = await Promise.all([
          getBootstrap(),
          listFields({ archived: "1" }),
          listParties({ limit: 500 }),
          listAssets({ limit: 500 }),
        ]);
        if (seq !== loadSeq) {
          return;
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
        void reload(false);
        return;
      }
    } catch (error) {
      if (seq !== loadSeq) {
        return;
      }
      loaded.value = true;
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
      const data = await listContracts({
        limit: 200,
        ...(year.value ? { year: Number(year.value) } : {}),
        ...(statusFilter.value ? { status: statusFilter.value } : {}),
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
    }
    searchTimer = setTimeout(() => {
      searchTimer = undefined;
      activeQuery.value = search.value.trim();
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
    search,
    activeQuery,
    loaded,
    selectedIds,
    yearOptions,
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
