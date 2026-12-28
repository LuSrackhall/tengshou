// 合同表单的保存/删除动作（S2 拆分）：弹窗只保留取值与渲染，提交路径
// 放在这里，守住 ContractFormModal ≤600 行的结构预算。
//
// 行为与拆分前一致：客户端必填预校验 → 续签早终止本地确认 → 服务端保存
// （422 字段错误回到汇总条）→ 风险警告 toast → 档案复用与刷新；删除含二次
// 确认与变更记录（服务端写入）。
import { computed, ref, watch, type Ref } from "vue";
import { ApiError } from "../../api/client";
import {
  createContract,
  deleteContract as deleteContractRequest,
  updateContract,
} from "../../api/endpoints";
import type {
  ApiFieldError,
  Contract,
  FieldDefinition,
  RenewalDraft,
} from "../../api/types";
import { errorMessage, refreshAfterWrite, toast } from "../../bridge/app";
import { missingContractRequiredFields } from "./contractFormValidation";
import {
  hasAllowedLifecycleDirty,
  type AllowedLifecycleDirtyOptions,
} from "./useAllowedLifecycleDirty";
import {
  collectContractInput,
  type ContractInputExtras,
  type ContractSeed,
} from "./form";
import {
  renewalDiffItems,
  renewalDiffPrompt,
  type RenewalComparisonSnapshot,
  type RenewalDiffItem,
} from "./renewalDiff";
import type { RenewalTerminationSource } from "./useContractTermination";

export interface RenewalBannerState {
  items: RenewalDiffItem[];
  sourceAmount: number;
  currentAmount: number;
}

export interface ContractFormSubmitOptions {
  mode: () => "create" | "edit";
  contract: () => Contract | null;
  renewal: () => RenewalDraft | null;
  fields: () => FieldDefinition[];
  values: Record<string, string>;
  seed: () => ContractSeed | null;
  fieldErrors: Ref<ApiFieldError[]>;
  errorText: Ref<string>;
  showErrors: (errors: ApiFieldError[], text: string) => void;
  showError: (error: unknown) => void;
  partyAID: () => string;
  partyBID: () => string;
  partyBName: () => string;
  assetIDs: () => string[];
  deposit: () => number;
  /** 自动计价预览当前状态，与金额区提示共用同一状态源。 */
  previewState: () => { pending: boolean; error: string };
  /** 供横幅展示的差异项与来源金额。 */
  onDiffChange?: (banner: RenewalBannerState) => void;
  terminationExtras: (renewalConfirmed: boolean) => Pick<
    ContractInputExtras,
    "terminatedOn" | "terminationReason" | "terminationNote" | "renewalTerminationConfirm"
  >;
  confirmEarlyRenewal: (
    leaseStart: string,
    source: RenewalTerminationSource | null,
  ) => boolean | null;
  /** 已签订且无允许的生命周期 dirty 时静默早退，不展示错误条、不发 PUT。 */
  formLocked: () => boolean;
  /** 生命周期脏检查数据；提供时由 submit 与模板共用同一判定。 */
  lifecycleDirtyOptions?: () => AllowedLifecycleDirtyOptions;
  /** 当前已加载的续签来源（编辑续签合同时异步加载）。 */
  renewalSource: () => RenewalTerminationSource | null;
  /** 保存成功后复用档案签名/公章（可空）。 */
  archiveReuse: () => { apply: (contractId: string) => Promise<void> } | null;
  close: () => void;
  created: (contract: Contract) => void;
}

async function waitForAmountPreview(isPending: () => boolean, timeoutMs: number): Promise<void> {
  const deadline = Date.now() + timeoutMs;
  while (isPending() && Date.now() < deadline) {
    await new Promise((resolve) => window.setTimeout(resolve, 50));
  }
}

export function useContractFormSubmit(options: ContractFormSubmitOptions) {
  const saving = ref(false);
  const diffItems = ref<RenewalDiffItem[]>([]);
  const sourceAmount = ref(0);
  const currentAmount = ref(0);
  const allowedLifecycleDirty = computed(() =>
    options.lifecycleDirtyOptions
      ? hasAllowedLifecycleDirty(options.lifecycleDirtyOptions())
      : false,
  );

  const renewalActive = computed(() => options.mode() === "create" && options.renewal() !== null);
  const previewGated = computed(
    () => renewalActive.value && options.renewal()?.source.pricing_mode === "assets",
  );
  const blockedByPreview = computed(
    () => previewGated.value && options.previewState().pending,
  );

  function currentSnapshot(): RenewalComparisonSnapshot {
    return {
      title: (options.values.title ?? "").trim(),
      year: Number(options.values.year) || 0,
      lease_start: options.values.lease_start ?? "",
      lease_end: options.values.lease_end ?? "",
      amount: Number(options.values.amount) || 0,
      deposit: options.deposit(),
      assetIDs: options.assetIDs(),
    };
  }

  function updateDiff(): void {
    const renewal = options.renewal();
    if (!renewalActive.value || !renewal || blockedByPreview.value) {
      diffItems.value = [];
      sourceAmount.value = renewal?.source.amount ?? 0;
      currentAmount.value = Number(options.values.amount) || 0;
    } else {
      sourceAmount.value = renewal.source.amount;
      currentAmount.value = Number(options.values.amount) || 0;
      diffItems.value = renewalDiffItems(renewal, currentSnapshot());
    }
    options.onDiffChange?.({
      items: diffItems.value,
      sourceAmount: sourceAmount.value,
      currentAmount: currentAmount.value,
    });
  }

  watch(
    () => [
      options.mode(),
      options.renewal(),
      options.values.title,
      options.values.year,
      options.values.lease_start,
      options.values.lease_end,
      options.values.amount,
      options.deposit(),
      options.assetIDs().join("\u0000"),
      blockedByPreview.value,
    ],
    updateDiff,
    { immediate: true, deep: true },
  );

  function currentInput(): ContractInputExtras {
    return {
      partyAID: options.partyAID(),
      partyBID: options.partyBID(),
      partyBName: options.partyBName(),
      assetIDs: options.assetIDs(),
      deposit: options.deposit(),
      ...options.terminationExtras(false),
    };
  }

  async function submit(confirmRenewal = false): Promise<void> {
    if (saving.value) {
      return;
    }
    if (options.formLocked() && !allowedLifecycleDirty.value) {
      return;
    }
    // 客户端必填预校验（te-oirel）：与服务端 422 同一套汇总条 + 红框 + 定位。
    const missing = missingContractRequiredFields(options.fields(), options.values, {
      create: options.mode() === "create",
    });
    if (missing.length) {
      options.showErrors(missing, "");
      return;
    }
    const renewal = options.renewal();
    // 自动计价预览未回填前金额仍为空/旧值，禁止以 0 参与差异比较或保存。
    if (previewGated.value && renewal) {
      const state = options.previewState();
      if (state.pending) {
        return;
      }
      await waitForAmountPreview(() => options.previewState().pending, 5000);
      const settled = options.previewState();
      if (settled.pending) {
        options.showErrors([], "金额计算超时，请稍后重试");
        return;
      }
      if (settled.error) {
        options.showErrors([], `金额无法计算：${settled.error}`);
        return;
      }
      const previewAmount = Number(options.values.amount) || 0;
      if (previewAmount <= 0) {
        options.showErrors([], "金额尚未计算完成，请稍后重试");
        return;
      }
      updateDiff();
    }
    // 保存前差异确认：仅续签新建且非 409 重试时弹出；取消不进入 saving、不发 POST。
    const diff = !confirmRenewal && renewal && renewalActive.value ? diffItems.value : [];
    if (diff.length && renewal && !window.confirm(renewalDiffPrompt(renewal.source.contract_no, diff))) {
      return;
    }
    // 续签起租日早于原合同到期日：先在本地确认，避免一次注定失败的请求；
    // 服务端仍会校验同样的规则，数据在确认后变化时回退到错误确认。
    const status = (options.values.status ?? "").trim();
    if (!confirmRenewal && status === "生效") {
      const confirmed = options.confirmEarlyRenewal(
        options.values.lease_start ?? "",
        options.renewal()?.source ?? options.renewalSource(),
      );
      if (confirmed === null) {
        return;
      }
      confirmRenewal = confirmed;
    }
    saving.value = true;
    options.fieldErrors.value = [];
    options.errorText.value = "";
    const extras = currentInput();
    extras.renewalTerminationConfirm = confirmRenewal || undefined;
    const input = collectContractInput(
      options.fields(),
      options.values,
      options.seed(),
      extras,
    );
    const contract = options.contract();
    try {
      if (options.mode() === "edit" && contract) {
        const result = await updateContract(contract.id, input);
        options.close();
        toast("合同已保存");
        const warnings = result.warnings ?? [];
        if (warnings.length) {
          window.setTimeout(() => toast(warnings.join("；")), 350);
        }
        await refreshAfterWrite();
        return;
      }
      if (renewal) {
        input.source_contract_id = renewal.source.id;
      }
      const result = await createContract(input);
      if (renewal) {
        toast(`合同已创建（续签自 ${renewal.source.contract_no}）`);
        const warnings = result.warnings ?? [];
        if (warnings.length) {
          window.setTimeout(() => toast(warnings.join("；")), 350);
        }
        await options.archiveReuse()?.apply(result.item.id);
        await refreshAfterWrite();
        options.created(result.item);
        return;
      }
      // 先取到复用任务再关弹窗：弹窗关闭会卸载子组件，但已开始的 Promise 不受影响。
      const reusePromise = options.archiveReuse()?.apply(result.item.id) ?? Promise.resolve();
      options.close();
      toast("合同已保存");
      const warnings = result.warnings ?? [];
      if (warnings.length) {
        window.setTimeout(() => toast(warnings.join("；")), 350);
      }
      await reusePromise;
      await refreshAfterWrite();
    } catch (error) {
      // 续签起租日早于原合同到期日：确认后按新起租日前一天终止原合同，重新保存。
      if (
        !confirmRenewal &&
        error instanceof ApiError &&
        error.code === "renewal_termination_confirm"
      ) {
        saving.value = false;
        if (window.confirm(error.message)) {
          await submit(true);
        }
        return;
      }
      saving.value = false;
      options.showError(error);
    }
  }

  async function remove(): Promise<void> {
    const contract = options.contract();
    if (!contract) {
      return;
    }
    if (
      !window.confirm(
        `确定删除合同 ${contract.contract_no}「${contract.title}」吗？删除会记入变更记录。`,
      )
    ) {
      return;
    }
    try {
      await deleteContractRequest(contract.id);
      options.close();
      toast("合同已删除");
      await refreshAfterWrite();
    } catch (error) {
      toast(errorMessage(error), true);
    }
  }

  return { saving, blockedByPreview, diffItems, sourceAmount, currentAmount, submit, remove, allowedLifecycleDirty };
}
