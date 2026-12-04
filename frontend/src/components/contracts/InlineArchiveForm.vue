<script setup lang="ts">
// 合同表单内的档案内联新建（te-oirel）：甲方 / 乙方 / 房产共用。
//
// 与「档案」页同一套字段定义与取值函数（partyControlValue / assetControlValue
// → collectPartyInput / collectAssetInput），不再写死类型、名称、证件号、电话。
// 展示规则：
//   - 必填字段（含系统必填与新建档案必填的证件号）直接展示并标「必填」；
//   - 非必填字段收进「更多字段（可选）」展开块，展开后可填完整档案；
//   - 校验失败统一为 FormErrors 汇总条 + 字段红框 + 滚动定位第一个错误。
import { computed, nextTick, reactive, ref, watch } from "vue";
import { ApiError } from "../../api/client";
import { createAsset, createParty } from "../../api/endpoints";
import type { ApiFieldError, Asset, FieldDefinition, Party, PartyKind } from "../../api/types";
import { errorMessage, refreshAfterWrite, toast } from "../../bridge/app";
import { partyFieldRequiredForCreate, requiredNoteFor } from "../../ui/fieldNotes";
import { scrollToFirstFieldError } from "../../ui/fieldFocus";
import FormErrors from "../../ui/FormErrors.vue";
import DynamicFieldControl from "../../ui/DynamicFieldControl.vue";
import PartyDocumentsEditor from "../parties/PartyDocumentsEditor.vue";
import {
  collectPartyDocuments,
  missingPartyDocumentErrors,
  partyDocumentRows,
  primaryDocumentNumber,
  type PartyDocumentRow,
} from "../parties/documents";
import {
  applicableAssetFields,
  collectAssetInput,
  missingRequiredFields,
  rentFieldErrors,
  syncAssetControlValues,
} from "../assets/form";
import AssetRentFields from "../assets/AssetRentFields.vue";
import {
  collectPartyInput,
  missingPartyRequiredFields,
  syncControlValues,
} from "../parties/form";

const props = defineProps<{
  entity: "party" | "asset";
  /** 该实体的字段定义（父级已过滤归档）；资产会再按 house 过滤适用类型。 */
  fields: FieldDefinition[];
  /** 控件 id 前缀：partyA / partyB / assetInline，避免同屏多个内联表单 id 冲突。 */
  idPrefix: string;
  /** 甲方内联表单显示「本方档案」勾选（te-piwjf）；乙方/资产不需要。 */
  showSelfFlag?: boolean;
}>();

const emit = defineEmits<{
  "created-party": [party: Party];
  "created-asset": [asset: Asset];
}>();

const values = reactive<Record<string, string>>({});
const saving = ref(false);
// 本方标记（te-piwjf）：仅甲方内联表单展示；新建默认不勾选。
const isSelf = ref(false);
const fieldErrors = ref<ApiFieldError[]>([]);
const errorText = ref("");
const optionalOpen = ref(false);
const formEl = ref<HTMLDivElement | null>(null);

/** 当前档案类型（内联新建只可能是档案）。 */
const currentKind = computed<PartyKind>(() =>
  (values["kind"] ?? "").trim() === "单位" ? "organization" : "person",
);
// 证件列表（te-x3jvk）：新建给一条默认类型的主证件行（按字段默认类型）。
// 类型切换时默认类型跟随由 PartyDocumentsEditor 统一处理。
const documentRows = ref<PartyDocumentRow[]>(partyDocumentRows(null, currentKind.value));

/** 档案页同款取值：新建时类型默认「个人」、其余取字段默认值。 */
function initialFields(): FieldDefinition[] {
  return props.entity === "party"
    ? props.fields
    : applicableAssetFields(props.fields, "house");
}

function syncValues(): void {
  if (props.entity === "party") {
    syncControlValues(values, props.fields, null);
  } else {
    syncAssetControlValues(values, applicableAssetFields(props.fields, "house"), null);
  }
}

syncValues();
watch(() => props.fields, syncValues);

/** 新建档案时证件号按建档规则必填；名称是系统必填。 */
function isRequired(field: FieldDefinition): boolean {
  if (field.required || field.key === "name") {
    return true;
  }
  return partyFieldRequiredForCreate(field);
}

/** 展示用字段定义：把建档规则必填的字段 required 抬高，星号随之为必填。
 *  相对方的「证件号」内核字段由证件列表取代（te-x3jvk），不再渲染单值输入。 */
const displayFields = computed(() =>
  initialFields()
    .filter((field) => props.entity !== "party" || field.key !== "id_number")
    .map((field) => (isRequired(field) ? { ...field, required: true } : field)),
);
const requiredFields = computed(() => displayFields.value.filter(isRequired));
const optionalFields = computed(() => displayFields.value.filter((field) => !isRequired(field)));
const invalidKeys = computed(
  () => new Set(fieldErrors.value.map((problem) => problem.field)),
);

/** 必填说明：与档案页 / 合同表单同一套规则（ui/fieldNotes）。 */
function requiredNote(field: FieldDefinition): string {
  return requiredNoteFor(field, { isNew: true });
}

function missingRequired(): ApiFieldError[] {
  if (props.entity === "party") {
    return [
      ...missingPartyRequiredFields(displayFields.value, values, true),
      ...missingPartyDocumentErrors(documentRows.value, true),
    ];
  }
  // 内联新建资产与档案页同口径：租金金额必须是非负数字（S1）。
  return [...missingRequiredFields(displayFields.value, values), ...rentFieldErrors(values)];
}

async function scrollToErrors(): Promise<void> {
  if (
    fieldErrors.value.some((problem) =>
      optionalFields.value.some((field) => field.key === problem.field),
    )
  ) {
    optionalOpen.value = true;
  }
  await nextTick();
  const keys = fieldErrors.value.map((problem) => problem.field);
  if (!scrollToFirstFieldError(formEl.value, keys)) {
    formEl.value?.scrollIntoView({ block: "start", behavior: "auto" });
  }
}

function showErrors(errors: ApiFieldError[], text: string): void {
  fieldErrors.value = errors;
  errorText.value = text;
  void scrollToErrors();
}

function showError(error: unknown): void {
  if (error instanceof ApiError && error.fields.length) {
    showErrors(error.fields, "");
    return;
  }
  showErrors([], errorMessage(error));
}

async function submit(): Promise<void> {
  if (saving.value || !displayFields.value.length) {
    return;
  }
  const missing = missingRequired();
  if (missing.length) {
    showErrors(missing, "");
    return;
  }
  saving.value = true;
  fieldErrors.value = [];
  errorText.value = "";
  try {
    if (props.entity === "party") {
      const input = collectPartyInput(displayFields.value, values);
      input.documents = collectPartyDocuments(documentRows.value);
      input.id_number = primaryDocumentNumber(documentRows.value);
      input.is_self = isSelf.value;
      input.rep_party_id = "";
      const result = await createParty(input);
      toast("档案已新建并选中");
      emit("created-party", result.item);
      const warnings = result.warnings ?? [];
      if (warnings.length) {
        window.setTimeout(() => toast(warnings.join("；"), true), 350);
      }
    } else {
      const result = await createAsset(collectAssetInput(displayFields.value, values));
      toast("资产档案已新建并选中");
      emit("created-asset", result.item);
      const warnings = result.warnings ?? [];
      if (warnings.length) {
        window.setTimeout(() => toast(warnings.join("；"), true), 350);
      }
    }
    await refreshAfterWrite();
  } catch (error) {
    saving.value = false;
    showError(error);
  }
}

function onOptionalToggle(event: Event): void {
  optionalOpen.value = (event.target as HTMLDetailsElement).open;
}
</script>

<template>
  <div ref="formEl" class="inline-archive">
    <FormErrors :field-errors="fieldErrors" :error-text="errorText" />
    <p v-if="!displayFields.length" class="hint">正在加载字段定义…</p>
    <div v-else class="form-grid">
      <DynamicFieldControl
        v-for="field in requiredFields"
        :key="field.key"
        :field="field"
        :id-prefix="idPrefix"
        :invalid="invalidKeys.has(field.key)"
        :required-note="requiredNote(field)"
        :model-value="values[field.key] ?? ''"
        @update:model-value="values[field.key] = $event"
      />
    </div>
    <!-- 内联新建资产也要配租金方案（S1）：否则自动计价合同（S2）无法取价。 -->
    <div v-if="entity === 'asset' && displayFields.length" class="form-grid">
      <AssetRentFields
        :id-prefix="idPrefix"
        :invalid="invalidKeys"
        v-model:scheme="values.rent_scheme"
        v-model:monthly-rent="values.monthly_rent"
        v-model:daily-rent="values.daily_rent"
        v-model:annual-rent="values.annual_rent"
      />
    </div>
    <div v-if="entity === 'party'">
      <PartyDocumentsEditor
        v-model="documentRows"
        :kind="currentKind"
        :id-prefix="idPrefix"
        :invalid="invalidKeys.has('documents')"
      />
    </div>
    <div v-if="entity === 'party' && showSelfFlag" class="field check-field">
      <label class="check" :for="`f_${idPrefix}_is_self`">
        <input
          :id="`f_${idPrefix}_is_self`"
          v-model="isSelf"
          type="checkbox"
        >
        本方档案（我方主体，通常作为合同甲方）
      </label>
    </div>
    <details
      v-if="optionalFields.length"
      :id="`${idPrefix}MoreFields`"
      class="inline-more"
      :open="optionalOpen"
      @toggle="onOptionalToggle"
    >
      <summary>更多字段（可选）</summary>
      <div class="form-grid">
        <DynamicFieldControl
          v-for="field in optionalFields"
          :key="field.key"
          :field="field"
          :id-prefix="idPrefix"
          :invalid="invalidKeys.has(field.key)"
          :model-value="values[field.key] ?? ''"
          @update:model-value="values[field.key] = $event"
        />
      </div>
    </details>
    <div class="inline-archive-actions">
      <button
        type="button"
        class="primary"
        :disabled="saving || !displayFields.length"
        @click="submit"
      >建档并选中</button>
    </div>
  </div>
</template>
