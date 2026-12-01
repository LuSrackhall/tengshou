<script setup lang="ts">
// 主体证件列表编辑器（te-x3jvk）：类型下拉 + 号码输入 + 主证件单选 + 增删行。
// 档案页与合同内联新建共用同一套规则（见 parties/documents.ts）；自助录入页
// （internal/httpapi/web/enroll.html）是独立静态页，按同一枚举镜像实现，两处需同步。
// DOM id 约定：f_<prefix>_doc_type_<n> / f_<prefix>_doc_number_<n>，
// 兼容既有 E2E 选择器风格（原 f_<prefix>_id_number）。
import { computed, watch } from "vue";
import type { PartyDocType, PartyKind } from "../../api/types";
import {
  PARTY_DOC_TYPE_OPTIONS,
  defaultPartyDocType,
  type PartyDocumentRow,
} from "./documents";

const props = defineProps<{
  modelValue: PartyDocumentRow[];
  kind: PartyKind;
  idPrefix: string;
  invalid?: boolean;
}>();

const emit = defineEmits<{
  "update:modelValue": [rows: PartyDocumentRow[]];
}>();

// 档案类型切换时证件默认类型跟随（仅当只有一行、尚未填号码、且仍是旧默认类型）。
// 规则收在这里，档案页与合同内联新建两个调用方不再各写一份 watch。
watch(
  () => props.kind,
  (kind, previous) => {
    const rows = props.modelValue;
    const first = rows[0];
    if (
      rows.length === 1 &&
      first !== undefined &&
      first.number.trim() === "" &&
      first.type === defaultPartyDocType(previous)
    ) {
      emit("update:modelValue", [{ ...first, type: defaultPartyDocType(kind) }]);
    }
  },
);

const rows = computed(() => props.modelValue);

function update(index: number, patch: Partial<PartyDocumentRow>): void {
  emit("update:modelValue", rows.value.map((row, i) => (i === index ? { ...row, ...patch } : row)));
}

function updateType(index: number, event: Event): void {
  update(index, { type: (event.target as HTMLSelectElement).value as PartyDocType });
}

function updateNumber(index: number, event: Event): void {
  update(index, { number: (event.target as HTMLInputElement).value });
}

function setPrimary(index: number): void {
  emit("update:modelValue", rows.value.map((row, i) => ({ ...row, primary: i === index })));
}

function addRow(): void {
  emit("update:modelValue", [
    ...rows.value,
    { id: "", type: defaultPartyDocType(props.kind), number: "", primary: rows.value.length === 0 },
  ]);
}

function removeRow(index: number): void {
  const next = rows.value.filter((_, i) => i !== index);
  const first = next[0];
  // 删除主证件行后，第一行接任主证件，保证「恰有一条主证件」。
  if (first !== undefined && !next.some((row) => row.primary)) {
    next[0] = { ...first, primary: true };
  }
  emit("update:modelValue", next);
}
</script>

<template>
  <div class="field full doc-editor" :class="{ 'field-invalid': invalid }" data-key="documents">
    <label>证件列表<span class="req">*</span></label>
    <div
      v-for="(row, index) in rows"
      :key="index"
      class="doc-row"
      :data-doc-index="index"
    >
      <select
        :id="`f_${idPrefix}_doc_type_${index}`"
        :value="row.type"
        :aria-label="`证件 ${index + 1} 类型`"
        @change="updateType(index, $event)"
      >
        <option v-for="option in PARTY_DOC_TYPE_OPTIONS" :key="option.value" :value="option.value">
          {{ option.label }}
        </option>
      </select>
      <input
        :id="`f_${idPrefix}_doc_number_${index}`"
        :value="row.number"
        type="text"
        maxlength="120"
        autocomplete="off"
        :placeholder="index === 0 ? '证件号码（必填）' : '证件号码'"
        :aria-label="`证件 ${index + 1} 号码`"
        @input="updateNumber(index, $event)"
      >
      <label class="check doc-primary">
        <input
          :id="`f_${idPrefix}_doc_primary_${index}`"
          type="radio"
          :name="`${idPrefix}_doc_primary`"
          :checked="row.primary"
          @change="setPrimary(index)"
        >
        主证件
      </label>
      <button
        type="button"
        class="link"
        :disabled="rows.length <= 1"
        :title="rows.length <= 1 ? '至少保留一条证件' : '删除该证件'"
        @click="removeRow(index)"
      >删除</button>
    </div>
    <button type="button" :id="`${idPrefix}AddDocBtn`" class="link" @click="addRow">+ 添加证件</button>
    <span class="help">
      模板可按证件类型分别取号（如「证件：统一社会信用代码」「证件：居民身份证」）；
      主证件号供旧「证件号」绑定使用。
    </span>
  </div>
</template>
