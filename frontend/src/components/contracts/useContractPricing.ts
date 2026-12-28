// 合同表单的计价接线（S2 / S2.4、S2.11）：资产多选、押金、自动/手工计价
// 状态、金额提示与状态选项。从 ContractFormModal 拆出以守住单文件行数上限。
//
// 口径：
//   - 新建合同未选资产 = 手工金额（历史/非租赁用法）；选了资产 = 按资产自动
//     计价，金额只读并由预览接口回填（PRICE-1/PRICE-3）。
//   - 续签新建沿用来源合同 pricing_mode：manual 手工可编辑、不请求预览；
//     assets 自动只读并由预览回填。
//   - 编辑合同沿用已存 pricing_mode：manual 永远手工（改为自动需新建合同，
//     PRICE-4），assets 永远自动。
//   - 已签订（非草稿）合同内容锁定（LIFE-5）：资产/甲方/乙方/字段/押金只读，
//     状态只能按生命周期前进，只有模板可以更换；进入已终止只能经终止对话框
//     （TerminateContractDialog）。

import { computed, ref, type ComputedRef, type Ref } from "vue";
import type {
  Asset,
  Contract,
  ContractDetail,
  ContractPricePreviewItem,
  RenewalDraft,
} from "../../api/types";
import { dedupeByID } from "./archiveOptions";
import { amountSourceSummary } from "./sourceHints";

export interface ContractPricingFormOptions {
  mode: "create" | "edit";
  contract: Contract | null;
  detail: ContractDetail | null;
  renewal: RenewalDraft | null;
}

/** 资产区预览上报的状态（错误原因 / 非阻断提示 / 是否计算中 / 每件资产明细）。 */
export interface ContractPreviewState {
  error: string;
  warnings: string[];
  pending: boolean;
  items: ContractPricePreviewItem[];
}

export interface ContractPricingForm {
  assetIDs: Ref<string[]>;
  deposit: Ref<string>;
  formLocked: ComputedRef<boolean>;
  manualPricing: ComputedRef<boolean>;
  autoPriced: ComputedRef<boolean>;
  /** 资产多选上限：手工金额合同只允许一件；0 = 不限。 */
  assetMax: ComputedRef<number>;
  /** 详情/续签回带的资产档案（停用或不在当前列表时仍可显示）。 */
  fallbackAssets: ComputedRef<Asset[]>;
  /** 已签订合同的状态下拉：只保留当前状态与生命周期前进项。 */
  statusOptions: ComputedRef<string[] | undefined>;
  /** 金额区提示（自动计价只读 / 历史合同手工填写 / 计算中或错误原因）。 */
  amountHint: ComputedRef<string>;
  /** 预览最新状态，与保存门禁共用同一状态源。 */
  previewState: Ref<ContractPreviewState>;
  onPreviewState: (state: ContractPreviewState) => void;
}

const STATUS_FORWARD: Record<string, string[]> = {
  draft: ["草稿", "生效", "归档"],
  active: ["生效", "归档"],
  terminated: ["已终止", "归档"],
  archived: ["归档"],
};

export function useContractPricing(
  options: () => ContractPricingFormOptions,
): ContractPricingForm {
  const assetIDs = ref<string[]>(initialAssetIDs());
  const deposit = ref<string>(initialDeposit());
  const previewState = ref<ContractPreviewState>({
    error: "",
    warnings: [],
    pending: false,
    items: [],
  });

  const formLocked = computed(() => {
    const { mode, contract } = options();
    return mode === "edit" && contract !== null && contract.status !== "draft";
  });

  const renewalPricingMode = computed(() => {
    const { mode, renewal } = options();
    return mode === "create" && renewal ? renewal.source.pricing_mode : null;
  });

  const manualPricing = computed(() => {
    const { mode, contract } = options();
    if (mode === "edit") {
      return (contract?.pricing_mode ?? "manual") !== "assets";
    }
    if (renewalPricingMode.value !== null) {
      return renewalPricingMode.value === "manual";
    }
    return false;
  });

  const autoPriced = computed(() => {
    const { mode } = options();
    if (mode === "edit") {
      return !manualPricing.value;
    }
    if (renewalPricingMode.value !== null) {
      return renewalPricingMode.value === "assets";
    }
    return assetIDs.value.length > 0;
  });

  const assetMax = computed(() => (manualPricing.value ? 1 : 0));

  const fallbackAssets = computed(() =>
    dedupeByID([
      ...(options().detail?.assets ?? []),
      ...(options().detail?.contract.assets ?? []).map((link) => link.asset),
    ]),
  );

  const statusOptions = computed<string[] | undefined>(() => {
    const current = options().contract?.status;
    return STATUS_FORWARD[current ?? "draft"];
  });

  const amountHint = computed(() => {
    if (formLocked.value) {
      return "";
    }
    if (autoPriced.value) {
      const state = previewState.value;
      if (state.pending) {
        return "正在按资产租金计算金额…";
      }
      if (state.error) {
        return `金额无法计算：${state.error}`;
      }
      if (state.warnings.length) {
        return state.warnings.join("；");
      }
      const source = amountSourceSummary(state.items);
      const base = source
        ? `金额按资产租金自动计算（只读）：${source}`
        : "金额按资产租金自动计算（只读）";
      const renewalAmount = options().renewal?.source.amount;
      return renewalAmount === undefined
        ? base
        : `${base}（来源合同金额 ¥${renewalAmount.toFixed(2)}）`;
    }
    if (manualPricing.value) {
      if (options().mode === "create") {
        const renewalAmount = options().renewal?.source.amount;
        return renewalAmount === undefined
          ? "手工金额合同：金额手工填写，续签沿用原合同金额"
          : `手工金额合同：金额手工填写，续签沿用原合同金额（来源合同金额 ¥${renewalAmount.toFixed(2)}）`;
      }
      return "历史合同：金额手工填写";
    }
    return "未选择资产：金额手工填写；选择资产后转为按资产自动计算";
  });

  function onPreviewState(state: ContractPreviewState): void {
    previewState.value = state;
  }

  /** 编辑：优先合同资产快照（按 position），其次兼容 asset_id；续签取草稿资产。 */
  function initialAssetIDs(): string[] {
    const { mode, contract, detail, renewal } = options();
    if (mode === "edit") {
      const links = [...(detail?.contract.assets ?? contract?.assets ?? [])].sort(
        (a, b) => a.position - b.position,
      );
      const ids = links.map((link) => link.asset_id).filter((id) => id !== "");
      if (ids.length) {
        return ids;
      }
      const legacy = contract?.asset_id ?? detail?.asset?.id ?? "";
      return legacy ? [legacy] : [];
    }
    if (renewal) {
      const assets = renewal.input.assets ?? [];
      if (assets.length) {
        return assets.map((item) => item.asset_id);
      }
      const legacy = renewal.input.asset_id ?? "";
      return legacy ? [legacy] : [];
    }
    return [];
  }

  /** 编辑/续签带出押金；新建默认 0（空串显示占位）。 */
  function initialDeposit(): string {
    const { mode, contract, renewal } = options();
    const value = mode === "edit" ? (contract?.deposit ?? 0) : (renewal?.input.deposit ?? 0);
    return value ? String(value) : "";
  }

  return {
    assetIDs,
    deposit,
    formLocked,
    manualPricing,
    autoPriced,
    assetMax,
    fallbackAssets,
    statusOptions,
    amountHint,
    previewState,
    onPreviewState,
  };
}
