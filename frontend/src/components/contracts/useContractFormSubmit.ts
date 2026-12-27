// 合同表单的保存/删除动作（S2 拆分）：弹窗只保留取值与渲染，提交路径
// 放在这里，守住 ContractFormModal ≤600 行的结构预算。
//
// 行为与拆分前一致：客户端必填预校验 → 续签早终止本地确认 → 服务端保存
// （422 字段错误回到汇总条）→ 风险警告 toast → 档案复用与刷新；删除含二次
// 确认与变更记录（服务端写入）。
import { computed, ref, type Ref } from "vue";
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
import type { RenewalTerminationSource } from "./useContractTermination";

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

export function useContractFormSubmit(options: ContractFormSubmitOptions) {
  const saving = ref(false);
  const allowedLifecycleDirty = computed(() =>
    options.lifecycleDirtyOptions
      ? hasAllowedLifecycleDirty(options.lifecycleDirtyOptions())
      : false,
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
    const renewal = options.renewal();
    extras.pricingMode = renewal?.source.pricing_mode;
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

  return { saving, submit, remove, allowedLifecycleDirty };
}
