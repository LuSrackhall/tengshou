<script setup lang="ts">
// 合同台账（阶段 1 迁移 + v0.2 生命周期）：年度/状态/关键词筛选、动态字段列、
// 到期提醒汇总、行操作（生成 PDF / 扫码签名 / 编辑 / 终止 / 删除）、批量勾选
// 与批量生成、Excel 模板与台账导出，以及新建/编辑/续签表单的打开逻辑。
//
// 结构与 app.js renderContracts 的输出一致（toolbar / summary / data-table /
// actions 类名不变），数据走 frontend/src/api 的 typed 端点。
//
// 跨域：Excel 导入由 components/imports 的 Vue 组件承接，经 bridge/app.ts
// 调用；「以此档案新建合同」「历史合同」等入口经 tengshou:open-contract-form
// 事件打开本域表单。扫码
// 签名对话框与签名摘要已迁到 Vue（components/signatures/），由本岛打开、
// 合同表单内渲染。合同详情里的生成面板与批量生成对话框由本域 Vue 组件渲染
// （模板页的「批量生成 / 整改重出」也经 tengshou:open-batch-generate 落到
// 这里）；外部写入经 shell/realtime.ts 派发的 tengshou:data-changed 到达后重取。
import { computed, nextTick, onBeforeUnmount, onMounted, ref } from "vue";
import {
  deleteContract as deleteContractRequest,
  downloadExcelLedger,
  downloadExcelTemplate,
  getContract,
  getRenewalDraft,
} from "../../api/endpoints";
import type {
  Asset,
  Bootstrap,
  Contract,
  ContractDetail,
  FieldDefinition,
  Party,
  RenewalDraft,
} from "../../api/types";
import {
  errorMessage,
  openBatchGenerateDialog,
  openExcelImport,
  refreshAfterWrite,
  subscribeDataChanged,
  subscribeOpenBatchGenerate,
  subscribeOpenContractForm,
  toast,
  type BatchGenerateOptions,
  type ContractFormOptions,
  type LedgerBridge,
  type PartyRef,
} from "../../bridge/app";
import ListPagination from "../common/ListPagination.vue";
import SignatureDialog from "../signatures/SignatureDialog.vue";
import { useSignatureDialog } from "../signatures/useSignatureDialog";
import BatchGenerateDialog from "./BatchGenerateDialog.vue";
import ContractFormModal from "./ContractFormModal.vue";
import ContractLedgerTable from "./ContractLedgerTable.vue";
import ContractSearchBar from "./ContractSearchBar.vue";
import LedgerColumnsDialog from "./LedgerColumnsDialog.vue";
import TerminateContractDialog from "./TerminateContractDialog.vue";
import { saveDownloadedFile } from "./download";
import {
  LOCATE_ENTITY_EVENT,
  TAB_CHANGE_EVENT,
  type LocateEntityDetail,
} from "../../shell/events";
import { consumePendingLocate } from "../../shell/globalSearch";
import { statusLabel } from "./format";
import { useContractListQuery } from "./useContractListQuery";
import { useLedgerColumns } from "./useLedgerColumns";

interface FormRequest {
  key: number;
  mode: "create" | "edit";
  contract: Contract | null;
  detail: ContractDetail | null;
  renewal: RenewalDraft | null;
  partyB: PartyRef | null;
  focusGenerate: boolean;
}

interface FormDraft {
  mode: "create" | "edit";
  contract?: Contract | null;
  detail?: ContractDetail | null;
  renewal?: RenewalDraft | null;
  partyB?: PartyRef | null;
  focusGenerate?: boolean;
}

const bootstrap = ref<Bootstrap | null>(null);
const fields = ref<FieldDefinition[]>([]);
// 合同表单内联新建与「查看档案信息」用：与「档案 / 资产档案」页同源。
const partyFields = ref<FieldDefinition[]>([]);
const assetFields = ref<FieldDefinition[]>([]);
const parties = ref<Party[]>([]);
const assets = ref<Asset[]>([]);
const formRequest = ref<FormRequest | null>(null);
const batchRequest = ref<{ key: number; options: BatchGenerateOptions } | null>(null);
const terminateRequest = ref<{ key: number; contract: Contract } | null>(null);
const {
  signRequest,
  open: openSignature,
  close: closeSignature,
} = useSignatureDialog();

let formSeq = 0;
let batchSeq = 0;
let terminateSeq = 0;
let locateSeq = 0;
let unsubData: (() => void) | null = null;
let unsubOpenForm: (() => void) | null = null;
let unsubBatch: (() => void) | null = null;
let unsubLocate: (() => void) | null = null;
let unsubTabChange: (() => void) | null = null;

const {
  ledgerFields,
  selectedKeys: ledgerColumnKeys,
  tableFields,
  dialogOpen: ledgerColumnsOpen,
  openDialog: openLedgerColumns,
  closeDialog: closeLedgerColumns,
  updateSelected: updateLedgerColumns,
  restoreDefaults: restoreLedgerColumns,
} = useLedgerColumns(fields);
const {
  contracts,
  total,
  year,
  statusFilter,
  search,
  activeQuery,
  pendingQuery,
  searchPending,
  hasAnyContracts,
  allYearsTotal,
  loaded,
  selectedIds,
  yearOptions,
  page,
  totalPages,
  resetPage,
  reload,
  scheduleReload,
  refreshParties,
  onPageChange,
  onFilterChange,
  fetchFilteredContracts,
  dispose,
} = useContractListQuery({ bootstrap, fields, partyFields, assetFields, parties, assets });

const highlightedContractId = ref<string | null>(null);

const reminders = computed(() => {
  let soon = 0;
  let expired = 0;
  for (const contract of contracts.value) {
    if (contract.expiry_state === "expiring") {
      soon += 1;
    } else if (contract.expiry_state === "expired") {
      expired += 1;
    }
  }
  return { soon, expired };
});

const summary = computed(
  () =>
    `${year.value ? `${year.value} 年度` : "全部年度"} · 共 ${total.value} 份` +
    (year.value && allYearsTotal.value > 0 ? ` · 全部年度共 ${allYearsTotal.value} 份` : "") +
    (statusFilter.value ? ` · 状态：${statusLabel(statusFilter.value)}` : "") +
    (reminders.value.soon ? ` · 即将到期 ${reminders.value.soon} 份` : "") +
    (reminders.value.expired ? ` · 已到期未续签 ${reminders.value.expired} 份` : "") +
    (activeQuery.value ? ` · 搜索「${activeQuery.value}」` : "") +
    // 防抖中 pending 文案刻意不含字面「搜索「」，避免命中既有摘要等待。
    (searchPending.value && pendingQuery.value !== "" && pendingQuery.value !== activeQuery.value
      ? ` · 正在搜索：${pendingQuery.value}…`
      : "") +
    (searchPending.value && pendingQuery.value !== "" && pendingQuery.value === activeQuery.value
      ? " · 搜索中…"
      : ""),
);

const visibleIds = computed(() => contracts.value.map((contract) => contract.id));
const batchLabel = computed(() =>
  selectedIds.value.length
    ? `批量生成 PDF（${selectedIds.value.length}）`
    : "批量生成 PDF",
);
const exportTitle = computed(
  () => `${year.value ? `${year.value} 年度` : "全部年度"}台账 Excel`,
);
const currentYear = computed(() =>
  bootstrap.value ? bootstrap.value.current_year : null,
);

const ledgerBridge: LedgerBridge & { fetchFilteredContracts?: () => Promise<Contract[]> } = {
  currentContracts: () => contracts.value.slice(),
  fetchFilteredContracts,
};

function isSelected(id: string): boolean {
  return selectedIds.value.includes(id);
}

function toggleSelect(id: string): void {
  selectedIds.value = isSelected(id)
    ? selectedIds.value.filter((item) => item !== id)
    : [...selectedIds.value, id];
}

function toggleAll(checked: boolean): void {
  const visible = visibleIds.value;
  selectedIds.value = checked
    ? Array.from(new Set([...selectedIds.value, ...visible]))
    : selectedIds.value.filter((id) => !visible.includes(id));
}

function openForm(draft: FormDraft): void {
  formRequest.value = {
    key: ++formSeq,
    mode: draft.mode,
    contract: draft.contract ?? null,
    detail: draft.detail ?? null,
    renewal: draft.renewal ?? null,
    partyB: draft.partyB ?? null,
    focusGenerate: draft.focusGenerate ?? false,
  };
}

function openCreate(partyB: PartyRef | null = null): void {
  openForm({ mode: "create", partyB });
}

async function openEdit(contract: Contract, focusGenerate = false): Promise<void> {
  try {
    const detail = await getContract(contract.id);
    openForm({ mode: "edit", contract, detail, focusGenerate });
  } catch (error) {
    toast(errorMessage(error), true);
  }
}

async function openRenew(contract: Contract): Promise<void> {
  try {
    // 续签仍是 create 模式；来源详情只作资产/档案兜底，停用资产也能显示名称。
    const [draft, source] = await Promise.all([
      getRenewalDraft(contract.id),
      getContract(contract.id),
    ]);
    openForm({ mode: "create", renewal: draft, detail: source });
  } catch (error) {
    toast(errorMessage(error), true);
  }
}

function openFromBridge(contract: Contract | null, options: ContractFormOptions): void {
  if (options.renew) {
    if (contract) {
      void openRenew(contract);
    }
    return;
  }
  if (contract) {
    void openEdit(contract, Boolean(options.focusGenerate));
    return;
  }
  openCreate(options.partyB ?? null);
}

function closeForm(): void {
  formRequest.value = null;
}

function onCreated(contract: Contract): void {
  void openEdit(contract);
}

function onRenew(contract: Contract): void {
  closeForm();
  void openRenew(contract);
}

function onOpenContract(contract: Contract): void {
  void openEdit(contract);
}

function openTerminate(contract: Contract): void {
  terminateRequest.value = { key: ++terminateSeq, contract };
}

function closeTerminate(): void {
  terminateRequest.value = null;
}

function onTerminated(): void {
  closeTerminate();
}

function onFormTerminate(contract: Contract): void {
  closeForm();
  openTerminate(contract);
}

async function remove(contract: Contract): Promise<void> {
  if (
    !window.confirm(
      `确定删除合同 ${contract.contract_no}「${contract.title}」吗？删除会记入变更记录。`,
    )
  ) {
    return;
  }
  try {
    await deleteContractRequest(contract.id);
    toast("合同已删除");
    await refreshAfterWrite();
  } catch (error) {
    toast(errorMessage(error), true);
  }
}

function batchGenerate(): void {
  const selected = contracts.value.filter((contract) =>
    selectedIds.value.includes(contract.id),
  );
  if (!selected.length) {
    toast("请先在台账中勾选要生成 PDF 的合同", true);
    return;
  }
  openBatchGenerateDialog({
    title: `批量生成 PDF · ${selected.length} 份合同`,
    contracts: selected,
  });
}

/** 批量生成事件（本岛与模板页共用）：对话框由本岛渲染，无合同时按旧行为提示。 */
function openBatchFromBridge(options: BatchGenerateOptions): void {
  if (!options.contracts.length) {
    toast("请选择要生成 PDF 的合同", true);
    return;
  }
  batchRequest.value = { key: ++batchSeq, options };
}

function closeBatch(): void {
  batchRequest.value = null;
}

async function downloadTemplate(): Promise<void> {
  try {
    const file = await downloadExcelTemplate();
    saveDownloadedFile(file, "tengshou-entry-template.xlsx");
  } catch (error) {
    toast(errorMessage(error), true);
  }
}

async function exportLedger(): Promise<void> {
  try {
    const file = await downloadExcelLedger({
      year: year.value ? Number(year.value) : undefined,
      status: statusFilter.value || undefined,
      q: activeQuery.value || undefined,
    });
    saveDownloadedFile(file, "tengshou-ledger.xlsx");
  } catch (error) {
    toast(errorMessage(error), true);
  }
}

async function highlightContractRow(contractId: string): Promise<boolean> {
  await nextTick();
  const row = document.querySelector<HTMLElement>(
    `#contractTable tr[data-id="${CSS.escape(contractId)}"]`,
  );
  if (!row) {
    return false;
  }
  highlightedContractId.value = contractId;
  row.scrollIntoView({ block: "center" });
  return true;
}

async function locateContract(contractId: string): Promise<void> {
  const seq = ++locateSeq;
  highlightedContractId.value = null;
  const hadFilters =
    year.value !== "" || statusFilter.value !== "" || search.value !== "" || page.value !== 1;
  if (hadFilters) {
    year.value = "";
    statusFilter.value = "";
    search.value = "";
    resetPage();
    // 清空 search 由 watch(search) 在微任务内立即置 activeQuery="" 并触发
    // 一次 reload(false)：原 activeQuery 非空时共 2 次请求（微任务内 1 次 +
    // 280ms 后 1 次）；原 activeQuery 为空（仅防抖未生效的 next === activeQuery
    // 早退子情形）时仅 280ms 后 1 次。loadSeq 仅在首次请求晚于 280ms 的第二次
    // reload(false) 返回时才丢弃它（首次若在 280ms 内返回会被正常应用，随后被
    // 第二次 reload 覆盖）。280ms 等待仍用于覆盖 scheduleReload(150) 旧计时器。
    await new Promise((resolve) => setTimeout(resolve, 280));
    await reload(false);
  } else {
    await reload(false);
  }
  if (seq !== locateSeq) {
    return;
  }
  if (!(await highlightContractRow(contractId))) {
    toast("未找到对应的合同", true);
  }
}

function onLocateEntity(event: Event): void {
  const detail = (event as CustomEvent<LocateEntityDetail>).detail;
  if (detail.kind === "contract") {
    void locateContract(detail.id);
  }
}

function onTabChangeClear(): void {
  const pending = consumePendingLocate("contract");
  if (pending) {
    void locateContract(pending.id);
    return;
  }
  highlightedContractId.value = null;
}

/** 空态出口：只置空 search，由 watch(search) 立即清空 activeQuery 并重取。 */
function clearContractSearch(): void {
  search.value = "";
}

function showAllContractYears(): void {
  year.value = "";
  onFilterChange();
}

function clearContractStatusFilter(): void {
  statusFilter.value = "";
  onFilterChange();
}

onMounted(() => {
  window.__tengshouContracts = ledgerBridge;
  void reload(true);
  unsubData = subscribeDataChanged((detail) => {
    const entities = detail.entities;
    if (entities.includes("party") && !entities.includes("contract")) {
      void refreshParties();
    }
    if (
      entities.length === 0 ||
      entities.includes("contract") ||
      entities.includes("field") ||
      entities.includes("asset")
    ) {
      scheduleReload(150);
    }
  });
  unsubOpenForm = subscribeOpenContractForm((detail) => {
    openFromBridge(detail.contract, detail.options ?? {});
  });
  unsubBatch = subscribeOpenBatchGenerate(openBatchFromBridge);
  unsubLocate = () => window.removeEventListener(LOCATE_ENTITY_EVENT, onLocateEntity);
  unsubTabChange = () => window.removeEventListener(TAB_CHANGE_EVENT, onTabChangeClear);
  window.addEventListener(LOCATE_ENTITY_EVENT, onLocateEntity);
  window.addEventListener(TAB_CHANGE_EVENT, onTabChangeClear);
});

onBeforeUnmount(() => {
  if (window.__tengshouContracts === ledgerBridge) {
    delete window.__tengshouContracts;
  }
  unsubData?.();
  unsubData = null;
  unsubOpenForm?.();
  unsubOpenForm = null;
  unsubBatch?.();
  unsubBatch = null;
  unsubLocate?.();
  unsubLocate = null;
  unsubTabChange?.();
  unsubTabChange = null;
  dispose();
});
</script>

<template>
  <div class="toolbar">
    <label class="inline">年度
      <select id="yearSelect" v-model="year" @change="onFilterChange">
        <option value="">全部年度（跨年查询）</option>
        <option v-for="option in yearOptions" :key="option.value" :value="option.value">
          {{ option.label }}
        </option>
      </select>
    </label>
    <ContractSearchBar v-model="search" />
    <select id="statusFilter" v-model="statusFilter" aria-label="合同状态" @change="onFilterChange">
      <option value="">全部状态</option>
      <option value="draft">草稿</option>
      <option value="active">生效</option>
      <option value="terminated">已终止</option>
      <option value="archived">归档</option>
    </select>
    <span class="spacer"></span>
    <button type="button" id="newContractBtn" class="primary" @click="openCreate(null)">新建合同</button>
    <button type="button" id="batchGenerateBtn" :disabled="!selectedIds.length" @click="batchGenerate">
      {{ batchLabel }}
    </button>
    <button type="button" id="downloadTemplateBtn" @click="downloadTemplate">Excel 模板</button>
    <button type="button" id="importBtn" @click="openExcelImport">导入 Excel</button>
    <button type="button" id="exportLedgerBtn" :title="exportTitle" @click="exportLedger">导出台账</button>
  </div>
  <div class="ledger-meta">
    <div id="contractSummary" class="summary" aria-live="polite">{{ loaded ? summary : "" }}</div>
  </div>
  <ContractLedgerTable
    :contracts="contracts"
    :fields="tableFields"
    :parties="parties"
    :selected-ids="selectedIds"
    :loaded="loaded"
    :highlighted-contract-id="highlightedContractId"
    :search-term="activeQuery"
    :year-filter="year"
    :status-filter-label="statusFilter ? statusLabel(statusFilter) : ''"
    :has-any-contracts="hasAnyContracts"
    @toggle-select="toggleSelect"
    @toggle-all="toggleAll"
    @edit="openEdit"
    @remove="remove"
    @sign="openSignature"
    @generate="openEdit($event, true)"
    @terminate="openTerminate"
    @column-settings="openLedgerColumns"
    @clear-search="clearContractSearch"
    @show-all-years="showAllContractYears"
    @clear-status-filter="clearContractStatusFilter"
  />
  <ListPagination :page="page" :total-pages="totalPages" :total="total" @update:page="onPageChange" />
  <ContractFormModal
    v-if="formRequest"
    :key="formRequest.key"
    :mode="formRequest.mode"
    :contract="formRequest.contract"
    :detail="formRequest.detail"
    :renewal="formRequest.renewal"
    :party-b="formRequest.partyB"
    :fields="fields"
    :party-fields="partyFields"
    :asset-fields="assetFields"
    :parties="parties"
    :assets="assets"
    :current-year="currentYear"
    :focus-generate="formRequest.focusGenerate"
    @close="closeForm"
    @created="onCreated"
    @renew="onRenew"
    @open-contract="onOpenContract"
    @terminate="onFormTerminate"
  />
  <TerminateContractDialog
    v-if="terminateRequest"
    :key="terminateRequest.key"
    :contract="terminateRequest.contract"
    @close="closeTerminate"
    @terminated="onTerminated"
  />
  <LedgerColumnsDialog
    v-if="ledgerColumnsOpen"
    :fields="ledgerFields"
    :selected-keys="ledgerColumnKeys"
    @update:selected-keys="updateLedgerColumns"
    @restore="restoreLedgerColumns"
    @close="closeLedgerColumns"
  />
  <BatchGenerateDialog
    v-if="batchRequest"
    :key="batchRequest.key"
    :title="batchRequest.options.title"
    :contracts="batchRequest.options.contracts"
    :template-id="batchRequest.options.templateId"
    :kind="batchRequest.options.kind"
    @close="closeBatch"
  />
  <SignatureDialog
    v-if="signRequest"
    :key="signRequest.key"
    :contract="signRequest.contract"
    :detail="signRequest.detail"
    @close="closeSignature"
  />
</template>
