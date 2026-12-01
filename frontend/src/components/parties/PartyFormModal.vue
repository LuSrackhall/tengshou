<script setup lang="ts">
// 相对方新建/编辑弹窗：DOM 结构与存量 app.js openPartyForm 一致
// （toolbar 之外的 modal-backdrop / modal / form-grid / audit-host 类名不变），
// 含动态字段控件、删除确认、历史合同与审计历史区块、422 逐字段错误。
import { computed, onBeforeUnmount, onMounted, reactive, ref, watch } from "vue";
import { createParty, deleteParty as deletePartyRequest, updateParty } from "../../api/endpoints";
import type { Contract, FieldDefinition, Party, PartyInput, PartyKind } from "../../api/types";
import {
  errorMessage,
  refreshAfterWrite,
  subscribeChange,
  toast,
  type AppChangeNotice,
} from "../../bridge/app";
import PartyAuditHistory from "./PartyAuditHistory.vue";
import PartyAssetsPanel from "./PartyAssetsPanel.vue";
import PartyDocumentsEditor from "./PartyDocumentsEditor.vue";
import DynamicFieldControl from "../../ui/DynamicFieldControl.vue";
import { requiredNoteFor } from "../../ui/fieldNotes";
import { useFieldErrors } from "../../ui/useFieldErrors";
import PartyHistoryList from "./PartyHistoryList.vue";
import { isAgentActor } from "../../ui/format";
import { collectPartyInput, missingPartyRequiredFields, syncControlValues } from "./form";
import {
  collectPartyDocuments,
  defaultPartyDocType,
  missingPartyDocumentErrors,
  partyDocumentRows,
  primaryDocumentNumber,
  type PartyDocumentRow,
} from "./documents";

const props = defineProps<{
  party: Party | null;
  fields: FieldDefinition[];
  /** 档案页当前列表：单位负责人只能从个人档案中选。 */
  parties?: Party[];
}>();

const emit = defineEmits<{
  close: [];
  "open-contract": [contract: Contract, renew: boolean];
}>();

const values = reactive<Record<string, string>>({});
const saving = ref(false);
// 本方标记（te-piwjf）：新建默认不勾选，编辑回显档案值。
const isSelf = ref(props.party?.is_self ?? false);
// 证件列表（te-x3jvk）：新建给一条默认类型的主证件行。
const documentRows = ref<PartyDocumentRow[]>(partyDocumentRows(props.party, props.party?.kind ?? "person"));
const repPartyID = ref(props.party?.rep_party_id ?? "");
const bodyEl = ref<HTMLDivElement | null>(null);
const { fieldErrors, errorText, showErrors, showError } = useFieldErrors(bodyEl);
const localParty = ref<Party | null>(props.party ? { ...props.party } : null);
let unsubscribe: (() => void) | null = null;

const title = computed(() =>
  props.party ? `编辑相对方 · ${props.party.name}` : "新建相对方",
);

// v0.2：新建档案时证件号必填（服务端同样校验）；v0.5（te-x3jvk）起「证件号」
// 内核字段由证件列表取代，表单不再渲染单值输入，必填规则落在证件列表上。
const displayFields = computed(() =>
  props.fields.filter((field) => field.key !== "id_number"),
);

/** 当前档案类型：控件值「单位」→ organization，否则 person。 */
const currentKind = computed<PartyKind>(() => {
  const label = (values["kind"] ?? "").trim();
  if (label === "单位") {
    return "organization";
  }
  if (label === "个人") {
    return "person";
  }
  return props.party?.kind ?? "person";
});

/** 单位负责人候选：只能是个人档案，且不能指向自身。 */
const representativeOptions = computed(() =>
  (props.parties ?? []).filter((item) => item.kind === "person" && item.id !== props.party?.id),
);
const repOptionMissing = computed(
  () =>
    repPartyID.value !== "" &&
    !representativeOptions.value.some((item) => item.id === repPartyID.value),
);

// 类型切换时证件默认类型跟随（仅当只有一行、尚未填号码、且仍是旧默认类型）。
watch(currentKind, (kind, previous) => {
  const rows = documentRows.value;
  const first = rows[0];
  if (
    rows.length === 1 &&
    first !== undefined &&
    first.number.trim() === "" &&
    first.type === defaultPartyDocType(previous)
  ) {
    documentRows.value = [{ ...first, type: defaultPartyDocType(kind) }];
  }
});

/** 校验失败字段键：字段红框高亮（汇总条仍由 #partyErrors 渲染）。 */
const invalidKeys = computed(
  () => new Set(fieldErrors.value.map((problem) => problem.field)),
);

/** 系统级必填标注（与字段页 / 合同表单内联新建同一套规则）。 */
function requiredNote(field: FieldDefinition): string {
  return requiredNoteFor(field, { isNew: !props.party });
}

function onAssetsUpdated(updated: Party): void {
  localParty.value = updated;
}

syncControlValues(values, props.fields, props.party);
watch(
  () => props.fields,
  () => syncControlValues(values, props.fields, props.party),
);

function setValue(key: string, value: string): void {
  values[key] = value;
}

function onKeydown(event: KeyboardEvent): void {
  if (event.key === "Escape") {
    emit("close");
  }
}

// 外部写入本档案时提示核对；审计区块负责自身刷新。
function onChange(notice: AppChangeNotice): void {
  if (!props.party) {
    return;
  }
  if (
    notice.entity === "party" &&
    notice.entity_id === props.party.id &&
    isAgentActor(notice.actor)
  ) {
    toast("Agent（MCP）修改了当前打开的记录，变更记录已刷新；请核对后再保存");
  }
}

async function submit(): Promise<void> {
  if (saving.value) {
    return;
  }
  // 客户端必填预校验（te-oirel）：名称与建档规则证件号先在本机拦截；
  // 证件列表（te-x3jvk）按「新建至少一条、至多一条主证件」复核。
  const missing = [
    ...missingPartyRequiredFields(displayFields.value, values, !props.party),
    ...missingPartyDocumentErrors(documentRows.value, !props.party),
  ];
  if (missing.length) {
    showErrors(missing, "");
    return;
  }
  saving.value = true;
  fieldErrors.value = [];
  errorText.value = "";
  try {
    const input: PartyInput = collectPartyInput(displayFields.value, values);
    input.documents = collectPartyDocuments(documentRows.value);
    input.id_number = primaryDocumentNumber(documentRows.value);
    input.is_self = isSelf.value;
    input.rep_party_id = currentKind.value === "organization" ? repPartyID.value : "";
    const result = props.party
      ? await updateParty(props.party.id, input)
      : await createParty(input);
    emit("close");
    toast("档案已保存");
    const warnings = result.warnings ?? [];
    if (warnings.length) {
      window.setTimeout(() => toast(warnings.join("；")), 350);
    }
    await refreshAfterWrite();
  } catch (error) {
    saving.value = false;
    showError(error);
  }
}

async function remove(): Promise<void> {
  const party = props.party;
  if (!party) {
    return;
  }
  if (!window.confirm(`确定删除相对方「${party.name}」吗？`)) {
    return;
  }
  try {
    await deletePartyRequest(party.id);
    emit("close");
    toast("相对方已删除");
    await refreshAfterWrite();
  } catch (error) {
    toast(errorMessage(error), true);
  }
}

function onOpenContract(contract: Contract, renew: boolean): void {
  emit("open-contract", contract, renew);
}

onMounted(() => {
  document.addEventListener("keydown", onKeydown);
  unsubscribe = subscribeChange(onChange);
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
      <div class="modal" role="dialog" aria-modal="true">
        <div class="modal-head">
          <h2>{{ title }}</h2>
          <button type="button" class="close" aria-label="关闭" @click="emit('close')">×</button>
        </div>
        <div ref="bodyEl" class="modal-body">
          <div id="partyErrors">
            <div v-if="fieldErrors.length" class="form-errors">
              请修正以下问题：<ul>
                <li v-for="problem in fieldErrors" :key="problem.field">
                  {{ problem.label || problem.field }}：{{ problem.message }}
                </li>
              </ul>
            </div>
            <div v-else-if="errorText" class="form-errors">{{ errorText }}</div>
          </div>
          <div class="form-grid">
            <DynamicFieldControl
              v-for="field in displayFields"
              :key="field.key"
              :field="field"
              id-prefix="party"
              :invalid="invalidKeys.has(field.key)"
              :required-note="requiredNote(field)"
              :model-value="values[field.key] ?? ''"
              @update:model-value="setValue(field.key, $event)"
            />
            <PartyDocumentsEditor
              v-model="documentRows"
              :kind="currentKind"
              id-prefix="party"
              :invalid="invalidKeys.has('documents')"
            />
            <div v-if="currentKind === 'organization'" class="field">
              <label for="f_party_rep_party_id">负责人（法定代表人 / 经营者）</label>
              <select id="f_party_rep_party_id" v-model="repPartyID">
                <option value="">不设置</option>
                <option v-for="person in representativeOptions" :key="person.id" :value="person.id">
                  {{ person.name }}
                </option>
                <option v-if="repOptionMissing" :value="repPartyID">当前负责人（不在当前列表中）</option>
              </select>
              <span class="help">仅可从个人档案选择；模板可按类型绑定负责人姓名与证件。</span>
            </div>
            <div class="field check-field full">
              <label class="check" for="f_party_is_self">
                <input id="f_party_is_self" v-model="isSelf" type="checkbox">
                本方档案（我方主体，通常作为合同甲方）
              </label>
              <span class="help">勾选后新建合同时优先作为甲方带出，仍可随时切换。</span>
            </div>
          </div>
          <template v-if="party && localParty">
            <PartyAssetsPanel :party="localParty" @updated="onAssetsUpdated" />
            <div class="audit-host">
              <PartyHistoryList :party-id="party.id" @open-contract="onOpenContract" />
            </div>
            <div class="audit-host">
              <PartyAuditHistory :party-id="party.id" />
            </div>
          </template>
        </div>
        <div class="modal-foot">
          <button type="button" @click="emit('close')">取消</button>
          <button v-if="party" type="button" class="danger" @click="remove">删除</button>
          <button type="button" class="primary" :disabled="saving" @click="submit">保存</button>
        </div>
      </div>
    </div>
  </Teleport>
</template>
