<script setup lang="ts">
// 合同新建/编辑弹窗（阶段 1 迁移 + v0.2 三方选择 + te-oirel 内联建档）：
// 甲方档案默认带出、乙方从租户档案选择（搜索/最近使用/内联新建）、租赁
// 房产从资产档案选择，三方内联新建与档案页同款动态字段（必填直出、非必填
// 折叠、查看档案信息）；租期默认一年；其余字段仍由动态字段定义驱动，422
// 逐字段错误与续签草稿语义不变。校验失败统一为顶部汇总条 + 字段红框 +
// 滚动定位第一个错误（客户端预校验与服务端 422 同一路径）。
//
// 跨域：扫码签名与签名摘要已迁到 Vue——摘要由 components/signatures 的
// SignatureSummary 在本组件内渲染，扫码签名对话框由合同台账岛打开。
// 「生成 PDF」面板与批量生成对话框已迁到 Vue
// （ContractGenerationPanel / BatchGenerateDialog），「已关联公章」摘要用
// 公章域的 SealSummary 渲染。
import { computed, nextTick, onBeforeUnmount, onMounted, reactive, ref, watch } from "vue";
import { ApiError } from "../../api/client";
import {
  createContract,
  deleteContract as deleteContractRequest,
  updateContract,
} from "../../api/endpoints";
import type {
  Asset,
  Contract,
  ContractDetail,
  FieldDefinition,
  Party,
  RenewalDraft,
} from "../../api/types";
import {
  errorMessage,
  refreshAfterWrite,
  subscribeChange,
  toast,
  type AppChangeNotice,
  type PartyRef,
} from "../../bridge/app";
import SealSummary from "../seals/SealSummary.vue";
import SignatureSummary from "../signatures/SignatureSummary.vue";
import FormErrors from "../../ui/FormErrors.vue";
import { useFieldErrors } from "../../ui/useFieldErrors";
import AssetPicker from "./AssetPicker.vue";
import { dedupeByID } from "./archiveOptions";
import ContractArchiveReusePair from "./ContractArchiveReusePair.vue";
import ContractAuditHistory from "./ContractAuditHistory.vue";
import ContractFieldControl from "./ContractFieldControl.vue";
import ContractFormSection from "./ContractFormSection.vue";
import ContractGenerationPanel from "./ContractGenerationPanel.vue";
import ContractRenewalBanners from "./ContractRenewalBanners.vue";
import PartyAPicker from "./PartyAPicker.vue";
import PartyBPicker from "./PartyBPicker.vue";
import TerminationFields from "./TerminationFields.vue";
import { missingContractRequiredFields } from "./contractFormValidation";
import {
  CONTRACT_GROUP_BASIC,
  contractFormEntryKey,
  groupContractFields,
} from "./fieldGroups";
import {
  defaultPartyAID,
  oneYearLeaseEnd,
  rememberPartyA,
  todayISO,
} from "./lease";
import { isAgentActor } from "../../ui/format";
import { partyName } from "./format";
import {
  collectContractInput,
  renewalSeed,
  syncContractValues,
  syncWordsValues,
  type ContractSeed,
} from "./form";
import { moneyWordsKey } from "./moneyWords";
import { useContractTermination, useRenewalSource } from "./useContractTermination";
import { usePartyIDBackfill } from "./usePartyIDBackfill";

const props = defineProps<{
  mode: "create" | "edit";
  contract: Contract | null;
  detail: ContractDetail | null;
  renewal: RenewalDraft | null;
  partyB: PartyRef | null;
  fields: FieldDefinition[];
  /** 相对方 / 资产字段定义：内联新建与「查看档案信息」与档案页同源。 */
  partyFields: FieldDefinition[];
  assetFields: FieldDefinition[];
  parties: Party[];
  assets: Asset[];
  currentYear: number | null;
  focusGenerate: boolean;
}>();

const emit = defineEmits<{
  close: [];
  renew: [contract: Contract];
  created: [contract: Contract];
  "open-contract": [contract: Contract];
}>();

const values = reactive<Record<string, string>>({});
const saving = ref(false);
const bodyEl = ref<HTMLDivElement | null>(null);
// 汇总条 + 字段红框 + 滚动定位（合同自身的错误不滚进内联新建块）。
const { fieldErrors, errorText, showErrors, showError } = useFieldErrors(bodyEl, {
  exclude: ".picker-create",
});
let unsubscribe: (() => void) | null = null;

const contractId = computed(() => props.contract?.id ?? "");

// 终止三件套与续签来源在 useContractTermination（含早终止预确认）。
const {
  terminatedOn,
  terminationReason,
  terminationNote,
  inputExtras: terminationExtras,
  confirmEarlyRenewal,
} = useContractTermination(() => props.contract);
const { renewalSource, renewalSourceMissing, loadRenewalSource } = useRenewalSource(
  () => props.contract,
);

const seed = computed<ContractSeed | null>(() => {
  if (props.mode === "edit") {
    return props.contract;
  }
  if (props.renewal) {
    return renewalSeed(props.renewal);
  }
  return null;
});

const createdParties = ref<Party[]>([]);
const createdAssets = ref<Asset[]>([]);

const allParties = computed(() =>
  dedupeByID([...props.parties, ...createdParties.value, props.detail?.party_b, props.detail?.party_a]),
);

const allAssets = computed(() =>
  dedupeByID([...props.assets, ...createdAssets.value, props.detail?.asset]),
);

function initialPartyAID(): string {
  if (props.mode === "edit") {
    return props.contract?.party_a_id ?? "";
  }
  if (props.renewal) {
    return props.renewal.input.party_a_id ?? "";
  }
  return defaultPartyAID(props.parties);
}

const partyAID = ref(initialPartyAID());

// 甲方固定档案默认带出；档案异步到达时补一次默认值，用户已选择不覆盖。
watch(
  () => props.parties,
  (parties) => {
    if (props.mode === "create" && !props.renewal && !partyAID.value) {
      partyAID.value = defaultPartyAID(parties);
    }
  },
);

watch(partyAID, (id) => {
  if (props.mode === "create" && !props.renewal) {
    rememberPartyA(id);
  }
});

function initialPartyBID(): string {
  if (props.mode === "edit") {
    return props.detail?.party_b?.id ?? props.contract?.party_b_id ?? "";
  }
  if (props.renewal) {
    return props.renewal.input.party_b_id ?? "";
  }
  return props.partyB?.id ?? "";
}

const partyBID = ref(initialPartyBID());

/** 当前选中的乙方档案：档案复用区块据此显示可复用的签名/公章。 */
const partyBArchive = computed(
  () => allParties.value.find((item) => item.id === partyBID.value) ?? null,
);

/** 出租方（甲方）档案：Q5 同样默认复用其档案签名/签名章与公章。 */
const partyAArchive = computed(
  () => allParties.value.find((item) => item.id === partyAID.value) ?? null,
);

const archiveReuseRef = ref<{ apply: (contractId: string) => Promise<void> } | null>(null);

const partyBName = computed(() => {
  const party = allParties.value.find((item) => item.id === partyBID.value);
  if (party) {
    return party.name;
  }
  if (props.mode === "edit") {
    return (
      props.detail?.party_b?.name ??
      partyName(props.parties, props.contract?.party_b_id)
    );
  }
  if (props.renewal) {
    return (
      props.renewal.input.party_b ||
      partyName(props.parties, props.renewal.input.party_b_id)
    );
  }
  return props.partyB?.name ?? "";
});

watch(
  partyBName,
  (name) => {
    values.party_b = name;
  },
  { immediate: true },
);

// v0.2：选中（或打开）缺少证件号的存量档案时提示一次补录（usePartyIDBackfill）。
usePartyIDBackfill(
  () => partyBID.value,
  () => allParties.value,
);

function initialAssetID(): string {
  if (props.mode === "edit") {
    return props.contract?.asset_id ?? props.detail?.asset?.id ?? "";
  }
  if (props.renewal) {
    return props.renewal.input.asset_id ?? "";
  }
  return "";
}

const assetID = ref(initialAssetID());

const title = computed(() => {
  if (props.mode === "edit" && props.contract) {
    return `编辑合同 · ${props.contract.contract_no}`;
  }
  if (props.renewal) {
    return `新建合同 · 续签自 ${props.renewal.source.contract_no}`;
  }
  return "新建合同";
});

const reusedCount = computed(() => props.renewal?.reused?.length ?? 0);

/** 表单分组（te-bzqhx）：内置字段固定归组，动态字段按 group 归位。 */
const formGroups = computed(() => groupContractFields(props.fields));

/** 校验失败字段键：字段红框与甲方/乙方/房产选择器高亮共用。 */
const invalidKeys = computed(
  () => new Set(fieldErrors.value.map((problem) => problem.field)),
);

syncContractValues(values, props.fields, seed.value, partyBName.value, props.currentYear);
syncWordsValues(values, props.fields, seed.value);

// 租期默认一年：新建（含续签）时带出今天 → 一年后的前一天，用户可改。
const leaseAutoEnd = ref("");
function applyLeaseDefaults(): void {
  if (props.mode !== "create" || !("lease_start" in values) || values.lease_start) {
    return;
  }
  values.lease_start = todayISO();
  values.lease_end = oneYearLeaseEnd(values.lease_start);
  leaseAutoEnd.value = values.lease_end;
}
applyLeaseDefaults();

function setFieldValue(key: string, value: string): void {
  if (key === "lease_start") {
    const previousAuto = leaseAutoEnd.value;
    values.lease_start = value;
    if (!values.lease_end || values.lease_end === previousAuto) {
      values.lease_end = value ? oneYearLeaseEnd(value) : "";
      leaseAutoEnd.value = values.lease_end;
    }
    return;
  }
  if (key === "lease_end") {
    leaseAutoEnd.value = "";
  }
  values[key] = value;
}

function onPartyCreated(party: Party): void {
  createdParties.value = [party, ...createdParties.value];
}

function onAssetCreated(asset: Asset): void {
  createdAssets.value = [asset, ...createdAssets.value];
}

function onKeydown(event: KeyboardEvent): void {
  if (event.key === "Escape") {
    emit("close");
  }
}

// 外部写入本合同时提示核对；审计区块负责自身刷新。
function onChange(notice: AppChangeNotice): void {
  if (
    props.mode === "edit" &&
    contractId.value &&
    notice.entity === "contract" &&
    notice.entity_id === contractId.value &&
    isAgentActor(notice.actor)
  ) {
    toast("Agent（MCP）修改了当前打开的记录，变更记录已刷新；请核对后再保存");
  }
}

async function submit(confirmRenewal = false): Promise<void> {
  if (saving.value) {
    return;
  }
  // 客户端必填预校验（te-oirel）：与服务端 422 同一套汇总条 + 红框 + 定位。
  const missing = missingContractRequiredFields(props.fields, values, {
    create: props.mode === "create",
  });
  if (missing.length) {
    showErrors(missing, "");
    return;
  }
  // 续签起租日早于原合同到期日：先在本地确认，避免一次注定失败的请求；
  // 服务端仍会校验同样的规则，数据在确认后变化时回退到错误确认。
  if (!confirmRenewal && values.status === "生效") {
    const confirmed = confirmEarlyRenewal(
      values.lease_start ?? "",
      props.renewal?.source ?? renewalSource.value ?? null,
    );
    if (confirmed === null) {
      return;
    }
    confirmRenewal = confirmed;
  }
  saving.value = true;
  fieldErrors.value = [];
  errorText.value = "";
  const input = collectContractInput(props.fields, values, seed.value, {
    partyAID: partyAID.value,
    partyBID: partyBID.value,
    partyBName: partyBName.value,
    assetID: assetID.value,
    ...terminationExtras(confirmRenewal),
  });
  try {
    if (props.mode === "edit" && props.contract) {
      const result = await updateContract(props.contract.id, input);
      emit("close");
      toast("合同已保存");
      const warnings = result.warnings ?? [];
      if (warnings.length) {
        window.setTimeout(() => toast(warnings.join("；")), 350);
      }
      await refreshAfterWrite();
      return;
    }
    if (props.renewal) {
      input.source_contract_id = props.renewal.source.id;
    }
    const result = await createContract(input);
    if (props.renewal) {
      toast(`合同已创建（续签自 ${props.renewal.source.contract_no}）`);
      const warnings = result.warnings ?? [];
      if (warnings.length) {
        window.setTimeout(() => toast(warnings.join("；")), 350);
      }
      await archiveReuseRef.value?.apply(result.item.id);
      await refreshAfterWrite();
      emit("created", result.item);
      return;
    }
    // 先取到复用任务再关弹窗：弹窗关闭会卸载子组件，但已开始的 Promise 不受影响。
    const reusePromise = archiveReuseRef.value?.apply(result.item.id) ?? Promise.resolve();
    emit("close");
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
    showError(error);
  }
}

async function remove(): Promise<void> {
  const contract = props.contract;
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
    emit("close");
    toast("合同已删除");
    await refreshAfterWrite();
  } catch (error) {
    toast(errorMessage(error), true);
  }
}

function renew(): void {
  if (props.contract) {
    emit("renew", props.contract);
  }
}

function openSource(): void {
  if (renewalSource.value) {
    emit("open-contract", renewalSource.value);
  }
}

// 行内「生成 PDF」入口：生成面板完成首次渲染（模板加载后高度稳定）再滚动。
function onGenerationReady(): void {
  if (!props.focusGenerate) {
    return;
  }
  void nextTick(() => {
    const panel = bodyEl.value?.querySelector("#contractGeneration");
    if (panel instanceof HTMLElement) {
      panel.scrollIntoView({ block: "start", behavior: "smooth" });
    }
  });
}

onMounted(() => {
  document.addEventListener("keydown", onKeydown);
  unsubscribe = subscribeChange(onChange);
  void loadRenewalSource();
});

onBeforeUnmount(() => {
  document.removeEventListener("keydown", onKeydown);
  unsubscribe?.();
  unsubscribe = null;
});
</script>

<template>
  <Teleport to="body">
    <div class="modal-backdrop">
      <div class="modal wide" role="dialog" aria-modal="true">
        <div class="modal-head">
          <h2>{{ title }}</h2>
          <button type="button" class="close" aria-label="关闭" @click="emit('close')">×</button>
        </div>
        <div ref="bodyEl" class="modal-body">
          <div id="contractErrors">
            <FormErrors :field-errors="fieldErrors" :error-text="errorText" />
          </div>

          <ContractRenewalBanners
            :show-source="mode === 'edit' && Boolean(contract?.source_contract_id)"
            :source="renewalSource"
            :source-missing="renewalSourceMissing"
            :renewal="renewal"
            :party-b="partyB"
            :reused-count="reusedCount"
            @open-source="openSource"
          />

          <div v-if="mode === 'edit'" class="warning-list">
            合同编号创建后不可修改。修改会写入变更记录。
          </div>

          <div v-if="detail && detail.signatures && detail.signatures.length" id="contractSignatures">
            <SignatureSummary :detail="detail" />
          </div>
          <div v-if="detail && detail.seals && detail.seals.length" id="contractSealSummary">
            <SealSummary :seals="detail.seals" />
          </div>

          <ContractFormSection
            v-for="group in formGroups"
            :key="group.name"
            :title="group.name"
            :data-group="group.name"
          >
            <template v-for="entry in group.entries" :key="contractFormEntryKey(entry)">
              <PartyAPicker
                v-if="entry.kind === 'party_a'"
                v-model="partyAID"
                :parties="allParties"
                :fields="partyFields"
                :fallback="detail?.party_a ?? null"
                :invalid="invalidKeys.has('party_a')"
                @created="onPartyCreated"
              />
              <PartyBPicker
                v-else-if="entry.kind === 'party_b'"
                v-model="partyBID"
                :parties="allParties"
                :fields="partyFields"
                :fallback="detail?.party_b ?? null"
                :invalid="invalidKeys.has('party_b')"
                @created="onPartyCreated"
              />
              <AssetPicker
                v-else-if="entry.kind === 'asset'"
                v-model="assetID"
                :assets="allAssets"
                :fields="assetFields"
                :fallback="detail?.asset ?? null"
                :invalid="invalidKeys.has('asset')"
                @created="onAssetCreated"
              />
              <ContractFieldControl
                v-else
                :field="entry.field"
                :mode="mode"
                :model-value="values[entry.field.key] ?? ''"
                :words-value="values[moneyWordsKey(entry.field.key)] ?? ''"
                :readonly="mode === 'edit' && entry.field.key === 'contract_no'"
                :invalid="invalidKeys.has(entry.field.key)"
                @update:model-value="setFieldValue(entry.field.key, $event)"
                @update:words-value="values[moneyWordsKey(entry.field.key)] = $event"
              />
            </template>
            <TerminationFields
              v-if="group.name === CONTRACT_GROUP_BASIC && values.status === '已终止'"
              v-model:terminated-on="terminatedOn"
              v-model:reason="terminationReason"
              v-model:note="terminationNote"
              :invalid-keys="invalidKeys"
            />
          </ContractFormSection>

          <ContractArchiveReusePair
            v-if="mode === 'create'"
            ref="archiveReuseRef"
            :party-a="partyAArchive"
            :party-b="partyBArchive"
          />

          <ContractGenerationPanel
            v-if="mode === 'edit' && contract && detail"
            :contract="contract"
            :detail="detail"
            @ready="onGenerationReady"
          />
          <div v-if="mode === 'edit'" id="contractHistory" class="audit-host">
            <ContractAuditHistory :contract-id="contractId" />
          </div>
        </div>
        <div class="modal-foot">
          <button v-if="mode === 'edit'" type="button" @click="renew">续签</button>
          <button type="button" @click="emit('close')">取消</button>
          <button v-if="mode === 'edit'" type="button" class="danger" @click="remove">删除</button>
          <button type="button" class="primary" :disabled="saving" @click="submit()">保存</button>
        </div>
      </div>
    </div>
  </Teleport>
</template>
