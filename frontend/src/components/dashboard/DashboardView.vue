<script setup lang="ts">
// 履约看板（S5 / REQ-009 DASH-1～DASH-7）：应收/已收/欠款与履行状态一屏
// 可见。顶部汇总卡按租期/收款/待办三维分组（计数在轴过滤前由服务端按
// year/q 算好），三组多选 chip 可叠加，另有「已到期仍欠款」快捷预设；
// 明细表每个维度一个短徽标，剩余天数一直可见并按阈值着色；行点击经桥
// 打开对应合同。阈值保存在本机（localStorage），只影响看板边界与颜色。
import { computed, onBeforeUnmount, onMounted, ref, watch } from "vue";
import { getBootstrap, getPerformanceDashboard } from "../../api/endpoints";
import type {
  Bootstrap,
  ContractPerformance,
  LeaseState,
  PaymentState,
  PerformanceAction,
  PerformanceQuery,
  PerformanceSummary,
} from "../../api/types";
import {
  errorMessage,
  openContractForm,
  subscribeDataChanged,
  switchTab,
  toast,
} from "../../bridge/app";
import TruncationNotice from "../common/TruncationNotice.vue";
import DashboardSummary from "./DashboardSummary.vue";
import DashboardTable from "./DashboardTable.vue";
import {
  dashboardActiveFilterSummary,
  hasDashboardActiveFilter,
  OVERDUE_UNPAID_LEASE,
  OVERDUE_UNPAID_PAYMENT,
} from "./filters";
import type { DashboardFilterState } from "./filters";

const THRESHOLD_KEY = "tengshou.dashboardThresholdDays";
const SAVED_THRESHOLD = 30;

function loadThreshold(): number {
  try {
    const raw = Number(localStorage.getItem(THRESHOLD_KEY));
    if (Number.isFinite(raw) && raw >= 1 && raw <= 3650) {
      return Math.round(raw);
    }
  } catch {
    /* 存储不可用时用默认阈值 */
  }
  return SAVED_THRESHOLD;
}

const bootstrap = ref<Bootstrap | null>(null);
const items = ref<ContractPerformance[]>([]);
const summary = ref<PerformanceSummary | null>(null);
const total = ref(0);
const loaded = ref(false);
const year = ref("");
const search = ref("");
const activeQuery = ref("");
const threshold = ref(loadThreshold());
const leaseStates = ref<LeaseState[]>([]);
const paymentStates = ref<PaymentState[]>([]);
const actions = ref<PerformanceAction[]>([]);
const presetActive = ref(false);

let loadSeq = 0;
let searchTimer: ReturnType<typeof setTimeout> | undefined;
let reloadTimer: ReturnType<typeof setTimeout> | undefined;
let unsubData: (() => void) | null = null;

const yearOptions = computed(() => bootstrap.value?.years ?? []);

const filterState = computed<DashboardFilterState>(() => ({
  year: year.value,
  search: search.value,
  activeQuery: activeQuery.value,
  leaseStates: leaseStates.value,
  paymentStates: paymentStates.value,
  actions: actions.value,
}));
const hasActiveFilter = computed(() => hasDashboardActiveFilter(filterState.value));
const activeFilterText = computed(() => dashboardActiveFilterSummary(filterState.value));
// DASH-2 预过滤口径：year/q 范围内、轴过滤前的候选合同总数（空态未匹配数，D-6）。
const scopeTotal = computed(() => {
  const s = summary.value;
  if (!s) {
    return 0;
  }
  return Object.values(s.lease_counts).reduce((sum, n) => sum + n, 0);
});

function buildQuery(): PerformanceQuery {
  const query: PerformanceQuery = { limit: 500, threshold: threshold.value };
  if (year.value) {
    query.year = Number(year.value);
  }
  if (activeQuery.value) {
    query.q = activeQuery.value;
  }
  if (leaseStates.value.length) {
    query.lease_states = leaseStates.value.join(",");
  }
  if (paymentStates.value.length) {
    query.payment_states = paymentStates.value.join(",");
  }
  if (actions.value.length) {
    query.actions = actions.value.join(",");
  }
  return query;
}

async function fetchData(): Promise<void> {
  const seq = ++loadSeq;
  try {
    const [board, boot] = await Promise.all([
      getPerformanceDashboard(buildQuery()),
      getBootstrap().catch(() => null),
    ]);
    if (seq !== loadSeq) {
      return;
    }
    items.value = board.items ?? [];
    total.value = board.total ?? 0;
    summary.value = board.summary;
    if (boot) {
      bootstrap.value = boot;
    }
    loaded.value = true;
  } catch (error) {
    if (seq !== loadSeq) {
      return;
    }
    loaded.value = true;
    toast(errorMessage(error), true);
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

function toggleLease(state: LeaseState): void {
  leaseStates.value = leaseStates.value.includes(state)
    ? leaseStates.value.filter((item) => item !== state)
    : [...leaseStates.value, state];
  presetActive.value = false;
}

function togglePayment(state: PaymentState): void {
  paymentStates.value = paymentStates.value.includes(state)
    ? paymentStates.value.filter((item) => item !== state)
    : [...paymentStates.value, state];
  presetActive.value = false;
}

function toggleAction(action: PerformanceAction): void {
  actions.value = actions.value.includes(action)
    ? actions.value.filter((item) => item !== action)
    : [...actions.value, action];
  presetActive.value = false;
}

/**
 * 快捷预设「已到期仍欠款」：已到期未续签/已终止 × 未收/部分收（DASH-3）。
 * 再次点击已激活的预设清空三组状态（D-4），保留年度/关键词与阈值（D-2）。
 */
function applyOverdueUnpaidPreset(): void {
  if (presetActive.value) {
    leaseStates.value = [];
    paymentStates.value = [];
    actions.value = [];
    presetActive.value = false;
    return;
  }
  leaseStates.value = [...OVERDUE_UNPAID_LEASE];
  paymentStates.value = [...OVERDUE_UNPAID_PAYMENT];
  actions.value = [];
  presetActive.value = true;
}

/** 一键清空全部筛选条件；不触碰「即将到期阈值」（DASH-4，D-5）。 */
function resetFilters(): void {
  if (searchTimer !== undefined) {
    clearTimeout(searchTimer);
    searchTimer = undefined;
  }
  if (reloadTimer !== undefined) {
    clearTimeout(reloadTimer);
    reloadTimer = undefined;
  }
  year.value = "";
  search.value = "";
  activeQuery.value = "";
  leaseStates.value = [];
  paymentStates.value = [];
  actions.value = [];
  presetActive.value = false;
  void fetchData();
}

function commitThreshold(): void {
  const raw = Number(threshold.value);
  const value = Number.isFinite(raw) && raw > 0 ? Math.round(raw) : SAVED_THRESHOLD;
  threshold.value = Math.min(3650, Math.max(1, value));
  try {
    localStorage.setItem(THRESHOLD_KEY, String(threshold.value));
  } catch {
    /* 存储不可用时只在本次会话生效 */
  }
  void fetchData();
}

function openContract(item: ContractPerformance): void {
  switchTab("contracts");
  openContractForm(item.contract);
}

watch(search, () => {
  presetActive.value = false;
  if (searchTimer !== undefined) {
    clearTimeout(searchTimer);
  }
  searchTimer = setTimeout(() => {
    searchTimer = undefined;
    activeQuery.value = search.value.trim();
    void fetchData();
  }, 250);
});

watch(year, () => {
  presetActive.value = false;
});

watch([year, leaseStates, paymentStates, actions], () => {
  scheduleFetch(150);
});

onMounted(() => {
  void fetchData();
  unsubData = subscribeDataChanged((detail) => {
    const entities = detail.entities;
    if (
      entities.length === 0 ||
      entities.includes("contract") ||
      entities.includes("payment") ||
      entities.includes("party") ||
      entities.includes("asset")
    ) {
      scheduleFetch(150);
    }
  });
});

onBeforeUnmount(() => {
  unsubData?.();
  unsubData = null;
  if (searchTimer !== undefined) {
    clearTimeout(searchTimer);
    searchTimer = undefined;
  }
  if (reloadTimer !== undefined) {
    clearTimeout(reloadTimer);
    reloadTimer = undefined;
  }
});
</script>

<template>
  <div class="toolbar">
    <label class="inline">年度
      <select id="dashboardYear" v-model="year">
        <option value="">全部年度</option>
        <option v-for="item in yearOptions" :key="item.year" :value="String(item.year)">
          {{ item.year }} 年（{{ item.count }} 份）
        </option>
      </select>
    </label>
    <input
      id="dashboardSearch"
      v-model="search"
      type="search"
      placeholder="搜索合同编号 / 租户 / 资产"
      autocomplete="off"
    >
    <label class="inline">即将到期阈值
      <input
        id="dashboardThreshold"
        v-model.number="threshold"
        type="number"
        min="1"
        max="3650"
        aria-label="即将到期阈值（天）"
        @change="commitThreshold"
      >
      天
    </label>
    <button
      type="button"
      id="dashboardPresetOverdue"
      class="perf-preset"
      :class="{ active: presetActive }"
      :aria-pressed="presetActive"
      @click="applyOverdueUnpaidPreset"
    >
      已到期仍欠款
    </button>
    <button type="button" id="dashboardResetFilters" :disabled="!hasActiveFilter" @click="resetFilters">
      清除筛选
    </button>
    <span class="spacer"></span>
    <span id="dashboardTotal" class="muted">{{ loaded ? `共 ${total} 份合同` : "" }}</span>
  </div>
  <p id="dashboardFilterHint" class="perf-filter-hint">同组多选取并集，跨组条件取交集</p>
  <p
    v-if="activeFilterText !== ''"
    id="dashboardActiveFilters"
    class="perf-filter-hint perf-active-filters"
  >
    已筛选：{{ activeFilterText }}
  </p>
  <TruncationNotice v-if="loaded" :total="total" :loaded="items.length" />
  <DashboardSummary
    v-if="summary"
    :summary="summary"
    :lease-states="leaseStates"
    :payment-states="paymentStates"
    :actions="actions"
    @toggle-lease="toggleLease"
    @toggle-payment="togglePayment"
    @toggle-action="toggleAction"
  />
  <div class="perf-legend" aria-label="颜色图例">
    <span><i class="dot danger"></i>逾期 / 欠款 / 应退</span>
    <span><i class="dot warn"></i>临近到期（≤7 天）/ 部分收</span>
    <span><i class="dot attention"></i>即将到期（阈值内）</span>
    <span><i class="dot ok"></i>正常</span>
  </div>
  <DashboardTable
    :items="items"
    :loaded="loaded"
    :threshold="threshold"
    :has-active-filter="hasActiveFilter"
    :scope-total="scopeTotal"
    @open="openContract"
    @clear-filters="resetFilters"
  />
</template>
