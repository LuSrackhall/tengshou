<script setup lang="ts">
// 资产档案（te-to7tr）：工具栏搜索 / 启用状态筛选、台账表格、新建/编辑与
// 行内停用/启用。在租/空置由后端按「存在生效中且未终止的合同」派生
// （te-thrth 接入合同引用；S2 起覆盖多资产合同的 contract_assets 关联），
// 本页只读展示。
//
// 字段架构（te-pqv67）：只有名称是内核列；表单与台账都按资产字段定义
// （entity=asset）渲染，地址、房号、面积、备注与自定义字段一样读 data。
// 台账列由字段页的「出现在台账」开关决定，随后固定追加租金（S1，方案 +
// 金额）与在租视图列（S3：当前租户 / 当前合同编号 / 合同到期 / 剩余天数 /
// 空置天数）、派生状态与操作列。
//
// 实时刷新：shell/realtime.ts 收到变更后派发 tengshou:data-changed，本组件
// 据此重取资产与字段定义，外部（后续 MCP/agent）写入数秒内可见。
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from "vue";
import { listAssets, listFieldsForEntity, updateAsset } from "../../api/endpoints";
import type {
  Asset,
  AssetInput,
  AssetLeaseStatusFilter,
  AssetStatusFilter,
  AssetsQuery,
  FieldDefinition,
} from "../../api/types";
import {
  errorMessage,
  refreshAfterWrite,
  subscribeDataChanged,
  toast,
} from "../../bridge/app";
import { daysUrgency } from "../../ui/format";
import { useListPagination } from "../../composables/useListPagination";
import {
  LOCATE_ENTITY_EVENT,
  TAB_CHANGE_EVENT,
  type LocateEntityDetail,
} from "../../shell/events";
import { consumePendingLocate } from "../../shell/globalSearch";
import { switchTab } from "../../shell/tabs";
import ListPagination from "../common/ListPagination.vue";
import AssetFormModal from "./AssetFormModal.vue";
import AssetRevenuePanel from "./AssetRevenuePanel.vue";
import { toggleAssetInput } from "./form";
import {
  assetFieldValue,
  daysRemainingLabel,
  enabledLabel,
  extraActiveContracts,
  hasActiveFilter,
  leaseEndLabel,
  leaseStatusLabel,
  rentSummary,
  rentedMonthlyRentTotal,
  tenantLabel,
  vacantDaysLabel,
} from "./format";

const assets = ref<Asset[]>([]);
// 资产字段定义（entity=asset）：表单与台账列都由它驱动。
const fields = ref<FieldDefinition[]>([]);
const total = ref(0);
const activeQuery = ref("");
const search = ref("");
const status = ref<AssetStatusFilter | "">("");
const leaseStatus = ref<AssetLeaseStatusFilter | "">("");
const loaded = ref(false);
const formOpen = ref(false);
const editingAsset = ref<Asset | null>(null);
const highlightedAssetId = ref<string | null>(null);
const { page, totalPages, windowQuery, resetPage, goToPage, normalizeAfterFetch } = useListPagination(total);

let loadSeq = 0;
let reloadTimer: ReturnType<typeof setTimeout> | undefined;
let unsubscribe: (() => void) | null = null;
let unsubLocate: (() => void) | null = null;
let unsubTabChange: (() => void) | null = null;

const tableFields = computed(() => fields.value.filter((field) => field.in_ledger));

const summary = computed(() => {
  const rented = assets.value.filter((asset) => asset.lease_status === "rented").length;
  const vacant = assets.value.filter((asset) => asset.lease_status === "vacant").length;
  const parts = [
    `共 ${total.value} 套房产`,
    `在租 ${rented}`,
    `空置 ${vacant}`,
    // 在租资产月租金合计（S3 ASSETVIEW-2）：按各资产方案折算成月租金。
    `在租月租金合计 ${rentedMonthlyRentTotal(assets.value)} 元`,
  ];
  if (activeQuery.value) {
    parts.push(`搜索「${activeQuery.value}」`);
  }
  if (status.value === "enabled") {
    parts.push("仅启用");
  } else if (status.value === "disabled") {
    parts.push("仅停用");
  }
  if (leaseStatus.value !== "") {
    parts.push(leaseStatus.value === "rented" ? "仅在租" : "仅空置");
  }
  return parts.join(" · ");
});

const emptyText = computed(() =>
  hasActiveFilter(activeQuery.value, status.value, leaseStatus.value)
    ? "没有符合条件的资产档案。"
    : "还没有资产档案。点击「新建房产」建立第一套。",
);

async function fetchData(): Promise<void> {
  const seq = ++loadSeq;
  const query: AssetsQuery = { ...windowQuery.value };
  const keyword = search.value.trim();
  if (keyword) {
    query.q = keyword;
  }
  if (status.value !== "") {
    query.status = status.value;
  }
  if (leaseStatus.value !== "") {
    query.lease_status = leaseStatus.value;
  }
  try {
    const [data, fieldData] = await Promise.all([
      listAssets(query),
      listFieldsForEntity("asset"),
    ]);
    if (seq !== loadSeq) {
      return;
    }
    assets.value = data.items ?? [];
    total.value = data.total ?? assets.value.length;
    fields.value = fieldData.items ?? [];
    activeQuery.value = keyword;
    loaded.value = true;
    if (normalizeAfterFetch(query.limit)) {
      void fetchData();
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

function scheduleFetch(delay: number): void {
  if (reloadTimer !== undefined) {
    clearTimeout(reloadTimer);
  }
  reloadTimer = setTimeout(() => {
    reloadTimer = undefined;
    void fetchData();
  }, delay);
}

watch([search, status, leaseStatus], () => {
  highlightedAssetId.value = null;
  if (page.value !== 1) resetPage();
  scheduleFetch(250);
});

function onPageChange(p: number): void {
  highlightedAssetId.value = null;
  goToPage(p);
  scheduleFetch(0);
}

function findAssetRow(assetId: string): HTMLElement | null {
  const rows = document.querySelectorAll<HTMLElement>("#assetTable tr[data-id]");
  for (const row of rows) {
    if (row.dataset.id === assetId) {
      return row;
    }
  }
  return null;
}

async function highlightAssetRow(assetId: string): Promise<boolean> {
  await nextTick();
  const row = findAssetRow(assetId);
  if (!row) {
    return false;
  }
  highlightedAssetId.value = assetId;
  row.scrollIntoView({ block: "center", behavior: "smooth" });
  return true;
}

function onLocateEntity(event: Event): void {
  const detail = (event as CustomEvent<LocateEntityDetail>).detail;
  if (detail.kind === "asset") {
    void locateAsset(detail.id);
  }
}

function onTabChange(): void {
  const pending = consumePendingLocate("asset");
  if (pending) {
    void locateAsset(pending.id);
  }
}

async function findAssetPosition(assetId: string): Promise<{ index: number; total: number } | null> {
  const base: AssetsQuery = {};
  const keyword = search.value.trim();
  if (keyword) {
    base.q = keyword;
  }
  if (status.value !== "") {
    base.status = status.value;
  }
  if (leaseStatus.value !== "") {
    base.lease_status = leaseStatus.value;
  }
  for (let offset = 0; ; offset += 200) {
    const data = await listAssets({ ...base, limit: 200, offset });
    const pageItems = data.items ?? [];
    const index = pageItems.findIndex((asset) => asset.id === assetId);
    if (index >= 0) {
      return { index: offset + index, total: data.total ?? 0 };
    }
    if (pageItems.length === 0 || offset + pageItems.length >= (data.total ?? 0)) {
      return null;
    }
  }
}

async function locateAsset(assetId: string): Promise<void> {
  try {
    if (await highlightAssetRow(assetId)) {
      return;
    }
    let found = await findAssetPosition(assetId);
    if (!found && (search.value.trim() !== "" || status.value !== "" || leaseStatus.value !== "")) {
      search.value = "";
      status.value = "";
      leaseStatus.value = "";
      toast("已重置资产筛选以定位目标房产");
      found = await findAssetPosition(assetId);
    }
    if (!found) {
      toast("未找到对应的资产档案", true);
      return;
    }
    const targetPage = found.total > 500 && found.index >= 200 ? Math.floor(found.index / 200) + 1 : 1;
    total.value = found.total;
    goToPage(targetPage);
    await fetchData();
    if (!(await highlightAssetRow(assetId))) {
      toast("未找到对应的资产档案", true);
    }
  } catch (error) {
    toast(errorMessage(error), true);
  }
}

/** 资产档案页「字段配置」：直达「字段」页并选中「资产字段」页签。 */
function openAssetFieldConfig(): void {
  switchTab("fields", { entity: "asset" });
}

function openCreate(): void {
  editingAsset.value = null;
  formOpen.value = true;
}

function openEdit(asset: Asset): void {
  editingAsset.value = asset;
  formOpen.value = true;
}

function closeForm(): void {
  formOpen.value = false;
}

async function toggleEnabled(asset: Asset): Promise<void> {
  const next = !asset.enabled;
  const verb = next ? "启用" : "停用";
  const tail = next ? "" : "停用后档案继续保留，可随时重新启用。";
  if (!window.confirm(`确定${verb}房产「${asset.name}」吗？${tail}`)) {
    return;
  }
  const input: AssetInput = toggleAssetInput(asset, next);
  try {
    await updateAsset(asset.id, input);
    toast(`房产已${verb}`);
    await refreshAfterWrite();
  } catch (error) {
    toast(errorMessage(error), true);
  }
}

onMounted(() => {
  void fetchData();
  unsubscribe = subscribeDataChanged((detail) => {
    const entities = detail.entities;
    if (
      entities.length === 0 ||
      entities.includes("asset") ||
      entities.includes("contract") ||
      entities.includes("field")
    ) {
      scheduleFetch(150);
    }
  });
  unsubLocate = () => window.removeEventListener(LOCATE_ENTITY_EVENT, onLocateEntity);
  unsubTabChange = () => window.removeEventListener(TAB_CHANGE_EVENT, onTabChange);
  window.addEventListener(LOCATE_ENTITY_EVENT, onLocateEntity);
  window.addEventListener(TAB_CHANGE_EVENT, onTabChange);
});

onBeforeUnmount(() => {
  unsubscribe?.();
  unsubscribe = null;
  unsubLocate?.();
  unsubLocate = null;
  unsubTabChange?.();
  unsubTabChange = null;
  if (reloadTimer !== undefined) {
    clearTimeout(reloadTimer);
    reloadTimer = undefined;
  }
});
</script>

<template>
  <div class="toolbar">
    <input
      id="assetSearch"
      v-model="search"
      type="search"
      placeholder="搜索名称 / 地址 / 房号 / 租户"
      autocomplete="off"
    >
    <select id="assetStatusFilter" v-model="status" aria-label="启用状态">
      <option value="">全部状态</option>
      <option value="enabled">启用</option>
      <option value="disabled">停用</option>
    </select>
    <select id="assetLeaseStatusFilter" v-model="leaseStatus" aria-label="租赁状态">
      <option value="">全部租赁状态</option>
      <option value="rented">在租</option>
      <option value="vacant">空置</option>
    </select>
    <span class="spacer"></span>
    <button type="button" id="assetFieldConfigBtn" title="配置资产字段" @click="openAssetFieldConfig">字段配置</button>
    <button type="button" id="newAssetBtn" class="primary" @click="openCreate">新建房产</button>
  </div>
  <div id="assetSummary" class="summary">{{ loaded ? summary : "" }}</div>
  <p class="hint">在租 / 空置与当前租户、剩余 / 空置天数由合同自动派生，不手工维护；合同到期不会自动释放房产，需显式归档/终止合同。</p>
  <div class="table-wrap">
    <table id="assetTable" class="data-table">
      <template v-if="loaded">
        <template v-if="!tableFields.length">
          <tbody>
            <tr><td class="empty">没有可显示的档案字段，请先在「字段」页新增。</td></tr>
          </tbody>
        </template>
        <template v-else>
          <thead>
            <tr>
              <th v-for="field in tableFields" :key="field.key">{{ field.label }}</th>
              <th>租金</th>
              <th>当前租户</th>
              <th>合同到期</th>
              <th>剩余天数</th>
              <th>空置天数</th>
              <th>租赁状态</th>
              <th>状态</th>
              <th>操作</th>
            </tr>
          </thead>
          <tbody>
            <tr
              v-for="asset in assets"
              :key="asset.id"
              :data-id="asset.id"
              :data-asset-id="asset.id"
              :class="{ highlighted: highlightedAssetId === asset.id, located: highlightedAssetId === asset.id }"
              @click="openEdit(asset)"
            >
              <td
                v-for="field in tableFields"
                :key="field.key"
                :class="{ wrap: field.type === 'longtext' || field.key === 'address' }"
              >{{ assetFieldValue(asset, field) }}</td>
              <td class="wrap">{{ rentSummary(asset) }}</td>
              <td class="wrap">
                {{ tenantLabel(asset) }}
                <span
                  v-if="extraActiveContracts(asset) > 0"
                  class="badge archived"
                  :title="`同一资产存在多份生效合同，当前显示最早到期的一份`"
                >另有 {{ extraActiveContracts(asset) }} 份在租合同</span>
                <span v-if="asset.current_contract_no" class="contract-no">{{ asset.current_contract_no }}</span>
              </td>
              <td>{{ leaseEndLabel(asset) }}</td>
              <td :class="['money', 'days-remaining', daysUrgency(asset.days_remaining)]">
                {{ daysRemainingLabel(asset) }}
              </td>
              <td class="money">{{ vacantDaysLabel(asset) }}</td>
              <td>
                <span class="badge" :class="asset.lease_status === 'rented' ? 'active' : 'archived'">
                  {{ leaseStatusLabel(asset.lease_status) }}
                </span>
              </td>
              <td>
                <span class="badge" :class="asset.enabled ? 'active' : 'draft'">
                  {{ enabledLabel(asset.enabled) }}
                </span>
              </td>
              <td>
                <div class="actions">
                  <button type="button" @click.stop="openEdit(asset)">编辑</button>
                  <button
                    type="button"
                    :class="asset.enabled ? 'danger' : ''"
                    @click.stop="toggleEnabled(asset)"
                  >{{ asset.enabled ? "停用" : "启用" }}</button>
                </div>
              </td>
            </tr>
            <tr v-if="!assets.length">
              <td class="empty" :colspan="tableFields.length + 8">{{ emptyText }}</td>
            </tr>
          </tbody>
        </template>
      </template>
    </table>
  </div>
  <ListPagination :page="page" :total-pages="totalPages" :total="total" @update:page="onPageChange" />
  <AssetRevenuePanel
    :status="status"
    :lease-status="leaseStatus"
    :asset-search="activeQuery"
    @locate-asset="locateAsset"
  />
  <AssetFormModal
    v-if="formOpen"
    :asset="editingAsset"
    :fields="fields"
    @close="closeForm"
  />
</template>

<style scoped>
#assetTable tr.highlighted {
  background: var(--warn-soft, #fff4d6);
}
</style>
