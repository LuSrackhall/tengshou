<script setup lang="ts">
// 档案（阶段 1 迁移）：工具栏搜索、台账表格、行操作与新建/编辑弹窗。
// 结构与 app.js renderParties 的输出一致（toolbar / summary / data-table /
// actions 类名不变），数据走 frontend/src/api 的 typed 端点。
//
// 实时刷新：shell/realtime.ts 持有 SSE/轮询调度，收到变更后派发
// tengshou:data-changed；本组件据此重取字段与档案（外部写入数秒内可见）。
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from "vue";
import { deleteParty as deletePartyRequest, getParty, listFields, listParties } from "../../api/endpoints";
import type { Contract, FieldDefinition, Party } from "../../api/types";
import {
  errorMessage,
  openContractFormForHistory,
  openContractFormForParty,
  refreshAfterWrite,
  subscribeDataChanged,
  subscribeOpenPartyForm,
  toast,
  type OpenPartyFormDetail,
} from "../../bridge/app";
import { useListPagination } from "../../composables/useListPagination";
import {
  LAN_MODE_BLOCKED_SHORT,
  LAN_MODE_STEPS,
} from "../../shell/lanMode";
import {
  LOCATE_ENTITY_EVENT,
  TAB_CHANGE_EVENT,
  type LocateEntityDetail,
} from "../../shell/events";
import { consumePendingLocate } from "../../shell/globalSearch";
import { switchTab } from "../../shell/tabs";
import ListPagination from "../common/ListPagination.vue";
import PartyFormModal from "./PartyFormModal.vue";
import EnrollSessionDialog from "./EnrollSessionDialog.vue";
import EnrollPosterDialog from "./EnrollPosterDialog.vue";
import { partyFieldValue } from "./format";

const props = defineProps<{ allowLan: boolean | null; modeReady: boolean }>();

const loopbackOnly = computed(() => props.modeReady && props.allowLan === false);
const lanModeGuide = computed(
  () =>
    "当前为仅本机模式，手机无法打开自助建档/海报页。切换到局域网模式：" +
    LAN_MODE_STEPS,
);

const fields = ref<FieldDefinition[]>([]);
const parties = ref<Party[]>([]);
const total = ref(0);
const activeQuery = ref("");
const search = ref("");
const loaded = ref(false);
const formOpen = ref(false);
const editingParty = ref<Party | null>(null);
const formInitialSelf = ref(false);
const enrollOpen = ref(false);
const posterOpen = ref(false);
const formParties = ref<Party[]>([]);
const highlightedPartyId = ref<string | null>(null);
const { page, totalPages, windowQuery, resetPage, goToPage, normalizeAfterFetch } = useListPagination(total);

let loadSeq = 0;
let formPartiesSeq = 0;
let openFormSeq = 0;
let reloadTimer: ReturnType<typeof setTimeout> | undefined;
let unsubscribe: (() => void) | null = null;
let unsubOpenForm: (() => void) | null = null;
let unsubLocate: (() => void) | null = null;
let unsubTabChange: (() => void) | null = null;
let locateSeq = 0;

const tableFields = computed(() => fields.value.filter((field) => field.in_ledger));
const summary = computed(
  () =>
    `共 ${total.value} 个相对方` +
    (activeQuery.value ? ` · 搜索「${activeQuery.value}」` : ""),
);

async function fetchData(): Promise<void> {
  const seq = ++loadSeq;
  const query = search.value.trim();
  const listQuery = { ...windowQuery.value, ...(query ? { q: query } : {}) };
  try {
    const [fieldData, partyData] = await Promise.all([
      listFields({ archived: "1" }),
      listParties(listQuery),
    ]);
    if (seq !== loadSeq) {
      return;
    }
    fields.value = (fieldData.party ?? []).filter((field) => !field.archived);
    parties.value = partyData.items ?? [];
    total.value = partyData.total ?? 0;
    activeQuery.value = query;
    loaded.value = true;
    if (normalizeAfterFetch(listQuery.limit)) {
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

// 搜索输入与外部变更事件共用同一个防抖计时器：150ms 内相继触发时只取一次数。
watch(search, () => {
  highlightedPartyId.value = null;
  if (page.value !== 1) resetPage();
  scheduleFetch(250);
});

function onPageChange(p: number): void {
  highlightedPartyId.value = null;
  goToPage(p);
  scheduleFetch(0);
}

async function highlightPartyRow(partyId: string): Promise<boolean> {
  await nextTick();
  const row = document.querySelector<HTMLElement>(
    `#partyTable tr[data-id="${CSS.escape(partyId)}"]`,
  );
  if (!row) {
    return false;
  }
  highlightedPartyId.value = partyId;
  row.scrollIntoView({ block: "center" });
  return true;
}

async function locateParty(partyId: string): Promise<void> {
  const seq = ++locateSeq;
  highlightedPartyId.value = null;
  if (reloadTimer !== undefined) {
    clearTimeout(reloadTimer);
    reloadTimer = undefined;
  }
  if (search.value !== "" || page.value !== 1) {
    search.value = "";
    resetPage();
    // 等 watch(search) 的 250ms 防抖与紧随其后的单次重取完成。
    await new Promise((resolve) => setTimeout(resolve, 300));
    await fetchData();
  } else {
    await fetchData();
  }
  if (seq !== locateSeq) {
    return;
  }
  if (!(await highlightPartyRow(partyId))) {
    toast("未找到对应的相对方档案", true);
  }
}

function onLocateEntity(event: Event): void {
  const detail = (event as CustomEvent<LocateEntityDetail>).detail;
  if (detail.kind === "party") {
    void locateParty(detail.id);
  }
}

function onTabChange(): void {
  const pending = consumePendingLocate("party");
  if (pending) {
    void locateParty(pending.id);
  }
}

async function openPartyForm(party: Party | null, initialSelf = false): Promise<void> {
  const seq = ++formPartiesSeq;
  formInitialSelf.value = initialSelf;
  editingParty.value = party;
  formOpen.value = true;
  try {
    const data = await listParties({ limit: 500 });
    if (seq !== formPartiesSeq) return;
    formParties.value = data.items ?? [];
  } catch {
    if (seq !== formPartiesSeq) return;
    formParties.value = parties.value.slice();
  }
}

function openCreate(): void {
  openFormSeq += 1;
  void openPartyForm(null, false);
}

function openEdit(party: Party): void {
  openFormSeq += 1;
  void openPartyForm(party, false);
}

async function openPartyByID(partyId: string): Promise<void> {
  const seq = ++openFormSeq;
  try {
    const party = await getParty(partyId);
    if (seq !== openFormSeq) return;
    await openPartyForm(party, false);
  } catch (error) {
    if (seq !== openFormSeq) return;
    toast(errorMessage(error), true);
  }
}

function onOpenPartyForm(detail: OpenPartyFormDetail): void {
  if (detail.partyId) {
    void openPartyByID(detail.partyId);
    return;
  }
  openFormSeq += 1;
  void openPartyForm(null, detail.initialSelf === true);
}

async function openSelfPartyForm(): Promise<void> {
  const seq = ++openFormSeq;
  try {
    const data = await listParties({ limit: 500 });
    if (seq !== openFormSeq) return;
    const self = (data.items ?? []).find((party) => party.is_self === true) ?? null;
    await openPartyForm(self, self === null);
  } catch (error) {
    if (seq !== openFormSeq) return;
    toast(errorMessage(error), true);
  }
}

function closeForm(): void {
  formPartiesSeq += 1;
  formOpen.value = false;
}

function newContract(party: Party): void {
  openContractFormForParty(party);
}

async function remove(party: Party): Promise<void> {
  if (!window.confirm(`确定删除相对方「${party.name}」吗？`)) {
    return;
  }
  try {
    await deletePartyRequest(party.id);
    toast("相对方已删除");
    await refreshAfterWrite();
  } catch (error) {
    toast(errorMessage(error), true);
  }
}

// 历史合同的查看/续签由合同域的 Vue 表单承接：先关弹窗再跨域调用。
function onOpenContract(contract: Contract, renew: boolean): void {
  closeForm();
  openContractFormForHistory(contract, renew);
}

onMounted(() => {
  void fetchData();
  unsubscribe = subscribeDataChanged((detail) => {
    const entities = detail.entities;
    if (
      entities.length === 0 ||
      entities.includes("party") ||
      entities.includes("field")
    ) {
      scheduleFetch(150);
    }
  });
  unsubOpenForm = subscribeOpenPartyForm(onOpenPartyForm);
  unsubLocate = () => window.removeEventListener(LOCATE_ENTITY_EVENT, onLocateEntity);
  unsubTabChange = () => window.removeEventListener(TAB_CHANGE_EVENT, onTabChange);
  window.addEventListener(LOCATE_ENTITY_EVENT, onLocateEntity);
  window.addEventListener(TAB_CHANGE_EVENT, onTabChange);
});

onBeforeUnmount(() => {
  unsubscribe?.();
  unsubscribe = null;
  unsubOpenForm?.();
  unsubOpenForm = null;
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
      id="partySearch"
      v-model="search"
      type="search"
      placeholder="搜索名称 / 证件号"
      autocomplete="off"
    >
    <span class="spacer"></span>
    <button
      type="button"
      id="enrollQrBtn"
      :disabled="loopbackOnly"
      :title="loopbackOnly ? lanModeGuide : '让租户手机扫码自助填写档案'"
      @click="enrollOpen = true"
    >自助建档二维码<span v-if="loopbackOnly" class="lan-unavailable">（{{ LAN_MODE_BLOCKED_SHORT }}）</span></button>
    <button
      type="button"
      id="enrollPosterBtn"
      :disabled="loopbackOnly"
      :title="loopbackOnly ? lanModeGuide : '生成可打印的长期自助录入海报'"
      @click="posterOpen = true"
    >自助录入海报（可打印）<span v-if="loopbackOnly" class="lan-unavailable">（{{ LAN_MODE_BLOCKED_SHORT }}）</span></button>
    <button type="button" id="setSelfPartyBtn" @click="openSelfPartyForm">设置本方单位</button>
    <button type="button" id="newPartyBtn" class="primary" @click="openCreate">新建相对方</button>
  </div>
  <div v-if="loopbackOnly" id="lanModeGuide" class="hint lan-mode-guide">
    {{ lanModeGuide }}
    <button type="button" @click="switchTab('settings')">前往设置查看当前模式</button>
  </div>
  <div id="partySummary" class="summary">{{ loaded ? summary : "" }}</div>
  <div id="partySelfHint" class="hint">
    标注「本方」的单位档案将作为新建合同默认甲方（未手动选择过其他甲方时优先带出）；点击任意行可编辑名称与勾选本方。
  </div>
  <div class="table-wrap">
    <table id="partyTable" class="data-table">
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
              <th>操作</th>
            </tr>
          </thead>
          <tbody>
            <tr
              v-for="party in parties"
              :key="party.id"
              :data-id="party.id"
              :class="{ located: highlightedPartyId === party.id }"
              @click="openEdit(party)"
            >
              <td
                v-for="field in tableFields"
                :key="field.key"
                :class="{ wrap: field.key === 'note' || field.key === 'address' }"
              >
                <template v-if="field.key === 'name'">
                  {{ partyFieldValue(party, field) }}<span
                    v-if="party.is_self"
                    class="badge self"
                  >本方</span>
                </template>
                <template v-else>{{ partyFieldValue(party, field) }}</template>
              </td>
              <td>
                <div class="actions">
                  <button type="button" @click.stop="newContract(party)">以此档案新建合同</button>
                  <button type="button" @click.stop="openEdit(party)">编辑</button>
                  <button type="button" class="danger" @click.stop="remove(party)">删除</button>
                </div>
              </td>
            </tr>
            <tr v-if="!parties.length">
              <td class="empty" :colspan="tableFields.length + 1">还没有档案。</td>
            </tr>
          </tbody>
        </template>
      </template>
    </table>
  </div>
  <ListPagination :page="page" :total-pages="totalPages" :total="total" @update:page="onPageChange" />
  <PartyFormModal
    v-if="formOpen"
    :party="editingParty"
    :fields="fields"
    :parties="formParties"
    :initial-self="formInitialSelf"
    @close="closeForm"
    @open-contract="onOpenContract"
  />
  <EnrollSessionDialog v-if="enrollOpen && props.allowLan === true" @close="enrollOpen = false" />
  <EnrollPosterDialog v-if="posterOpen && props.allowLan === true" @close="posterOpen = false" />
</template>

<style scoped>
.lan-unavailable {
  color: var(--danger, #b4342c);
  font-size: 12px;
}
.lan-mode-guide {
  display: flex;
  align-items: center;
  gap: 12px;
  flex-wrap: wrap;
  border-color: var(--danger, #b4342c);
}
</style>
