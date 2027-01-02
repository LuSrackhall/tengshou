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
import type {
  Asset,
  Contract,
  ContractDetail,
  FieldDefinition,
  Party,
  RenewalDraft,
} from "../../api/types";
import {
  subscribeChange,
  toast,
  type AppChangeNotice,
  type PartyRef,
} from "../../bridge/app";
import SealSummary from "../seals/SealSummary.vue";
import SignatureSummary from "../signatures/SignatureSummary.vue";
import FormErrors from "../../ui/FormErrors.vue";
import { useFieldErrors } from "../../ui/useFieldErrors";
import ContractAssetSection from "./ContractAssetSection.vue";
import ContractBillingBadge from "./ContractBillingBadge.vue";
import ContractBillsSection from "./ContractBillsSection.vue";
import ContractPricingSummary from "./ContractPricingSummary.vue";
import { dedupeByID } from "./archiveOptions";
import ContractArchiveReusePair from "./ContractArchiveReusePair.vue";
import ContractAuditHistory from "./ContractAuditHistory.vue";
import ContractFieldControl from "./ContractFieldControl.vue";
import ContractFormSection from "./ContractFormSection.vue";
import ContractGenerationPanel from "./ContractGenerationPanel.vue";
import ContractPaymentsSection from "./ContractPaymentsSection.vue";
import ContractRenewalBanners from "./ContractRenewalBanners.vue";
import PartyAPicker from "./PartyAPicker.vue";
import PartyBPicker from "./PartyBPicker.vue";
import TerminationFields from "./TerminationFields.vue";
import { useContractPricing } from "./useContractPricing";
import { useContractFormSubmit, type RenewalBannerState } from "./useContractFormSubmit";
import { snapshotContractValues } from "./useAllowedLifecycleDirty";
import { CONTRACT_GROUP_BASIC, CONTRACT_GROUP_LEASE, CONTRACT_GROUP_MONEY, contractFormEntryKey, groupContractFields } from "./fieldGroups";
import { draftCompleteness, LEASE_DEFAULT_HINT, LEASE_DEFAULT_TEXT } from "./sourceHints";
import {
  defaultPartyAID,
  oneYearLeaseEnd,
  rememberPartyA,
  todayISO,
} from "./lease";
import { isAgentActor, statusValueFromLabel } from "../../ui/format";
import { partyName } from "./format";
import {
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
  terminate: [contract: Contract];
}>();

const values = reactive<Record<string, string>>({});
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

const allParties = computed(() =>
  dedupeByID([...props.parties, ...createdParties.value, props.detail?.party_b, props.detail?.party_a]),
);

// S2 计价接线：资产多选、押金、自动/手工计价与内容锁（useContractPricing）。
const {
  assetIDs,
  deposit,
  formLocked,
  autoPriced,
  assetMax,
  fallbackAssets,
  statusOptions,
  amountHint,
  onPreviewState, previewState,
} = useContractPricing(() => ({
  mode: props.mode,
  contract: props.contract,
  detail: props.detail,
  renewal: props.renewal,
}));
function onAmountPreview(amount: number): void {
  if (autoPriced.value) {
    values.amount = amount > 0 ? String(amount) : "";
  }
}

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

const title = computed(() => {
  if (props.mode === "edit" && props.contract) {
    return `编辑合同 · ${props.contract.contract_no}`;
  }
  if (props.renewal) {
    return `新建合同 · 续签自 ${props.renewal.source.contract_no}`;
  }
  return "新建合同";
});

const currentStatusLabel = computed(() => (values.status ?? "").trim());
const currentStatusValue = computed(() => statusValueFromLabel(currentStatusLabel.value));

const reusedCount = computed(() => props.renewal?.reused?.length ?? 0);

/** 表单分组（te-bzqhx）：内置字段固定归组，动态字段按 group 归位。 */
const formGroups = computed(() => groupContractFields(props.fields));

/** 校验失败字段键：字段红框与甲方/乙方/房产选择器高亮共用。 */
const invalidKeys = computed(
  () => new Set(fieldErrors.value.map((problem) => problem.field)),
);

syncContractValues(values, props.fields, seed.value, partyBName.value, props.currentYear);
syncWordsValues(values, props.fields, seed.value);
const formBaseline = snapshotContractValues(props.fields, seed.value, partyBName.value, props.currentYear, values);

// 租期默认一年：新建（含续签）时带出今天 → 一年后的前一天，用户可改。
const leaseAutoStart = ref("");
const leaseAutoEnd = ref("");
function applyLeaseDefaults(): void {
  if (props.mode !== "create" || !("lease_start" in values) || values.lease_start) {
    return;
  }
  values.lease_start = todayISO();
  values.lease_end = oneYearLeaseEnd(values.lease_start);
  leaseAutoStart.value = values.lease_start;
  leaseAutoEnd.value = values.lease_end;
}
applyLeaseDefaults();

// 默认一年提示只在新建且起止日仍为系统默认值时显示（issue #158）：
// leaseAutoEnd 非空守卫让「清空到期日」同样退场（"" === "" 不算默认）。
const leaseDefaultActive = computed(
  () =>
    props.mode === "create" &&
    leaseAutoStart.value !== "" &&
    leaseAutoEnd.value !== "" &&
    values.lease_start === leaseAutoStart.value &&
    values.lease_end === leaseAutoEnd.value,
);
const leaseDefaultHint = LEASE_DEFAULT_HINT;

function sourceHintFor(key: string): string {
  return leaseDefaultActive.value && (key === "lease_start" || key === "lease_end")
    ? LEASE_DEFAULT_TEXT
    : "";
}

const draftCompletenessText = computed(() => draftCompleteness(props.fields, values));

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
const bannerRef = reactive<RenewalBannerState>({ items: [], sourceAmount: 0, currentAmount: 0 });
const { saving, blockedByPreview, submit, remove, allowedLifecycleDirty } = useContractFormSubmit({
  mode: () => props.mode,
  contract: () => props.contract,
  renewal: () => props.renewal,
  fields: () => props.fields,
  values,
  seed: () => seed.value,
  fieldErrors,
  errorText,
  showErrors,
  showError,
  formLocked: () => formLocked.value,
  lifecycleDirtyOptions: () => ({
    contract: props.contract, fields: props.fields, baseline: formBaseline, values,
    partyAID: partyAID.value, partyBID: partyBID.value, assetIDs: assetIDs.value,
    deposit: Number(deposit.value) || 0, terminatedOn: terminatedOn.value,
    terminationReason: terminationReason.value, terminationNote: terminationNote.value,
  }),
  partyAID: () => partyAID.value,
  partyBID: () => partyBID.value,
  partyBName: () => partyBName.value,
  assetIDs: () => assetIDs.value,
  deposit: () => Number(deposit.value) || 0,
  previewState: () => previewState.value,
  onDiffChange: (banner) => Object.assign(bannerRef, banner),
  terminationExtras,
  confirmEarlyRenewal,
  renewalSource: () => renewalSource.value,
  archiveReuse: () => archiveReuseRef.value,
  close: () => emit("close"),
  created: (contract) => emit("created", contract),
});

function renew(): void {
  if (props.contract) {
    emit("renew", props.contract);
  }
}

function requestTerminate(): void {
  if (props.contract?.status === "active") {
    emit("terminate", props.contract);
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
      <div class="modal wide" :class="{ 'contract-locked': formLocked }" role="dialog" aria-modal="true">
        <div class="modal-head">
          <h2>{{ title }}</h2>
          <span v-if="mode === 'edit' && props.contract && currentStatusLabel" id="contractCurrentStatusBadge" class="badge" :class="currentStatusValue" :aria-label="`当前状态：${currentStatusLabel}`">{{ currentStatusLabel }}</span>
          <button type="button" class="close" aria-label="关闭" @click="emit('close')">×</button>
        </div>
        <div ref="bodyEl" class="modal-body">
          <div id="contractErrors">
            <FormErrors :field-errors="fieldErrors" :error-text="errorText" />
          </div>
          <p
            v-if="mode === 'create'"
            id="contractDraftCompleteness"
            class="help source-note"
            data-source-kind="optional"
          >{{ draftCompletenessText }}</p>

          <ContractRenewalBanners
            :show-source="mode === 'edit' && Boolean(contract?.source_contract_id)"
            :source="renewalSource"
            :source-missing="renewalSourceMissing"
            :renewal="renewal"
            :party-b="partyB"
            :reused-count="reusedCount"
            :diff-items="bannerRef.items"
            :source-amount="bannerRef.sourceAmount"
            :current-amount="bannerRef.currentAmount"
            @open-source="openSource"
          />

          <div v-if="mode === 'edit'" class="warning-list">
            合同编号创建后不可修改。修改会写入变更记录。
          </div>
          <div v-if="formLocked" id="contractLockNotice" class="warning-list">
            已签订，内容锁定；仅可更换模板生成不同格式，或点击「终止合同」。需要修改内容请终止后重新签订。
          </div>

          <div v-if="mode === 'edit' && detail && detail.signatures && detail.signatures.length" id="contractSignatures">
            <SignatureSummary :detail="detail" />
          </div>
          <div v-if="mode === 'edit' && detail && detail.seals && detail.seals.length" id="contractSealSummary">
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
                :disabled="formLocked"
                @created="onPartyCreated"
              />
              <PartyBPicker
                v-else-if="entry.kind === 'party_b'"
                v-model="partyBID"
                :parties="allParties"
                :fields="partyFields"
                :fallback="detail?.party_b ?? null"
                :invalid="invalidKeys.has('party_b')"
                :disabled="formLocked"
                @created="onPartyCreated"
              />
              <ContractAssetSection
                v-else-if="entry.kind === 'asset'"
                v-model="assetIDs"
                :assets="assets"
                :fallback="detail?.asset ?? null"
                :fallback-assets="fallbackAssets"
                :fields="assetFields"
                :lease-start="values.lease_start ?? ''"
                :lease-end="values.lease_end ?? ''"
                :contract-id="mode === 'edit' ? contract?.id ?? '' : ''"
                :invalid="invalidKeys.has('assets') || invalidKeys.has('asset')"
                :disabled="formLocked"
                :max="assetMax"
                :auto-priced="autoPriced"
                :form-locked="formLocked"
                @amount-preview="onAmountPreview"
                @preview-state="onPreviewState"
              />
              <ContractFieldControl
                v-else
                :field="entry.field"
                :mode="mode"
                :model-value="values[entry.field.key] ?? ''"
                :words-value="values[moneyWordsKey(entry.field.key)] ?? ''"
                :readonly="
                  (mode === 'edit' && entry.field.key === 'contract_no') ||
                  (formLocked && entry.field.key !== 'status') ||
                  (entry.field.key === 'amount' && autoPriced)
                "
                :option-override="entry.field.key === 'status' ? statusOptions : undefined"
                :invalid="invalidKeys.has(entry.field.key)"
                :form-locked="formLocked"
                :source-hint="sourceHintFor(entry.field.key)"
                @update:model-value="setFieldValue(entry.field.key, $event)"
                @update:words-value="values[moneyWordsKey(entry.field.key)] = $event"
              />
            </template>
            <ContractPricingSummary
              v-if="group.name === CONTRACT_GROUP_MONEY"
              v-model:deposit="deposit"
              :amount-hint="amountHint"
              :disabled="formLocked"
              :invalid="invalidKeys.has('deposit')"
            />
            <TerminationFields
              v-if="group.name === CONTRACT_GROUP_BASIC && values.status === '已终止'"
              v-model:terminated-on="terminatedOn"
              v-model:reason="terminationReason"
              v-model:note="terminationNote"
              :invalid-keys="invalidKeys"
            />
            <p
              v-if="group.name === CONTRACT_GROUP_LEASE && leaseDefaultActive"
              id="contractLeaseDefaultHint"
              class="help source-note"
              data-source-kind="default"
            >{{ leaseDefaultHint }}</p>
          </ContractFormSection>

          <ContractArchiveReusePair
            v-if="mode === 'create'"
            ref="archiveReuseRef"
            :party-a="partyAArchive"
            :party-b="partyBArchive"
          />

          <ContractBillingBadge :contract-id="contract?.id ?? ''" />

          <ContractPaymentsSection
            v-if="mode === 'edit' && contract && detail"
            :detail="detail"
          />

          <ContractBillsSection
            v-if="mode === 'edit' && contract && detail"
            :contract="contract"
            :detail="detail"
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
          <button
            v-if="mode === 'edit' && contract?.status === 'active'"
            id="openTerminateContractBtn"
            type="button"
            class="danger"
            @click="requestTerminate"
          >终止合同</button>
          <button type="button" @click="emit('close')">取消</button>
          <button v-if="mode === 'edit'" type="button" class="danger" @click="remove">删除</button>
          <button v-if="!formLocked || allowedLifecycleDirty" type="button" class="primary" :disabled="saving || blockedByPreview" @click="submit()">保存</button>
        </div>
      </div>
    </div>
  </Teleport>
</template>
