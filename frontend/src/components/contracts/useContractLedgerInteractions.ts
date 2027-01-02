// 合同台账的筛选与定位交互（issue #261 抽取，保持 ContractsView 单文件 ≤ 600 行）：
// 全局搜索定位高亮、空态筛选出口与台账桥接对象。
import { nextTick, ref } from "vue";
import type { Contract } from "../../api/types";
import { toast } from "../../bridge/app";
import { consumePendingLocate } from "../../shell/globalSearch";
import { LOCATE_ENTITY_EVENT, TAB_CHANGE_EVENT, type LocateEntityDetail } from "../../shell/events";

export interface ContractListBridge {
  currentContracts: () => Contract[];
  fetchFilteredContracts?: () => Promise<Contract[]>;
  resetPage: () => void;
  reload: (includeMeta: boolean) => Promise<void>;
  scheduleReload: (delay?: number) => void;
  year: { value: string };
  statusFilter: { value: string };
  signedMonth: { value: string };
  search: { value: string };
  page: { value: number };
}

export function useContractLedgerInteractions(options: {
  bridge: ContractListBridge;
  onFilterChange: () => void;
}) {
  const { bridge, onFilterChange } = options;
  const highlightedContractId = ref<string | null>(null);
  let locateSeq = 0;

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
      bridge.year.value !== "" ||
      bridge.statusFilter.value !== "" ||
      bridge.signedMonth.value !== "" ||
      bridge.search.value !== "" ||
      bridge.page.value !== 1;
    if (hadFilters) {
      bridge.year.value = "";
      bridge.statusFilter.value = "";
      bridge.signedMonth.value = "";
      bridge.search.value = "";
      bridge.resetPage();
      // 清空 search 由 watch(search) 在微任务内立即置 activeQuery="" 并触发
      // 一次 reload(false)：原 activeQuery 非空时共 2 次请求（微任务内 1 次 +
      // 280ms 后 1 次）；原 activeQuery 为空（仅防抖未生效的 next === activeQuery
      // 早退子情形）时仅 280ms 后 1 次。loadSeq 仅在首次请求晚于 280ms 的第二次
      // reload(false) 返回时才丢弃它（首次若在 280ms 内返回会被正常应用，随后被
      // 第二次 reload 覆盖）。280ms 等待仍用于覆盖 scheduleReload(150) 旧计时器。
      await new Promise((resolve) => setTimeout(resolve, 280));
      await bridge.reload(false);
    } else {
      await bridge.reload(false);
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
    bridge.search.value = "";
  }

  function showAllContractYears(): void {
    bridge.year.value = "";
    onFilterChange();
  }

  function clearContractStatusFilter(): void {
    bridge.statusFilter.value = "";
    onFilterChange();
  }

  function clearContractSignedMonthFilter(): void {
    bridge.signedMonth.value = "";
    onFilterChange();
  }

  function listenLocate(): () => void {
    window.addEventListener(LOCATE_ENTITY_EVENT, onLocateEntity);
    window.addEventListener(TAB_CHANGE_EVENT, onTabChangeClear);
    return () => {
      window.removeEventListener(LOCATE_ENTITY_EVENT, onLocateEntity);
      window.removeEventListener(TAB_CHANGE_EVENT, onTabChangeClear);
    };
  }

  return {
    highlightedContractId,
    clearContractSearch,
    showAllContractYears,
    clearContractStatusFilter,
    clearContractSignedMonthFilter,
    listenLocate,
  };
}
