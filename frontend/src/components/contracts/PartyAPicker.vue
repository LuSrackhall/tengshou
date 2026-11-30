<script setup lang="ts">
// 甲方（本方）选择器（te-o0hlu）：下拉选择已有档案；档案为空时可在合同表单内
// 快速新建并选中，交互与乙方/房产快速新建一致。弹层字段：类型（个人/单位，
// 默认单位、可切换）、名称（必填）、证件号（必填，单位=统一社会信用代码）、
// 电话（选填）；建档走与档案页一致的 POST /parties 接口与校验（422 逐字段
// 错误就地展示，变更记录 entity=party 由服务端写入）。建档后提示可稍后到
// 「档案」上传公章/签名章。
import { computed, ref } from "vue";
import { ApiError } from "../../api/client";
import { createParty } from "../../api/endpoints";
import type { ApiFieldError, Party, PartyKind } from "../../api/types";
import { errorMessage, refreshAfterWrite, toast } from "../../bridge/app";
import FormErrors from "../../ui/FormErrors.vue";
import { kindLabel } from "../../ui/format";

const props = defineProps<{
  modelValue: string;
  parties: Party[];
  fallback?: Party | null;
}>();

const emit = defineEmits<{
  "update:modelValue": [value: string];
  created: [party: Party];
}>();

const creating = ref(false);
const saving = ref(false);
const quickKind = ref<PartyKind>("organization");
const quickName = ref("");
const quickIDNumber = ref("");
const quickPhone = ref("");
const fieldErrors = ref<ApiFieldError[]>([]);
const errorText = ref("");
const createdParties = ref<Party[]>([]);

const partyAID = computed({
  get: () => props.modelValue,
  set: (value: string) => emit("update:modelValue", value),
});

const allParties = computed(() => {
  const seen = new Set<string>();
  const merged: Party[] = [];
  for (const party of [...props.parties, props.fallback, ...createdParties.value]) {
    if (party && !seen.has(party.id)) {
      seen.add(party.id);
      merged.push(party);
    }
  }
  return merged;
});

const inList = computed(() =>
  allParties.value.some((party) => party.id === props.modelValue),
);

/** 编辑时甲方档案已删除（不在任何候选）也显示可读名称。 */
const missingLabel = computed(
  () => props.fallback?.name ?? props.modelValue,
);

/** 本次在表单内建档且仍被选中：提示可稍后到档案页上传公章/签名章。 */
const quickCreatedSelected = computed(() =>
  createdParties.value.some((party) => party.id === props.modelValue),
);

const isOrganization = computed(() => quickKind.value === "organization");
const namePlaceholder = computed(() =>
  isOrganization.value ? "单位名称（必填）" : "姓名（必填）",
);
const idNumberPlaceholder = computed(() =>
  isOrganization.value ? "统一社会信用代码（必填）" : "证件号（必填）",
);

function toggleQuick(): void {
  creating.value = !creating.value;
  if (creating.value) {
    fieldErrors.value = [];
    errorText.value = "";
  }
}

function showError(error: unknown): void {
  fieldErrors.value = [];
  errorText.value = "";
  if (error instanceof ApiError && error.fields.length) {
    fieldErrors.value = error.fields;
  } else {
    errorText.value = errorMessage(error);
  }
}

function resetQuick(): void {
  quickKind.value = "organization";
  quickName.value = "";
  quickIDNumber.value = "";
  quickPhone.value = "";
}

async function submitQuick(): Promise<void> {
  if (saving.value) {
    return;
  }
  const name = quickName.value.trim();
  const idNumber = quickIDNumber.value.trim();
  if (!name) {
    toast(isOrganization.value ? "请填写单位名称" : "请填写姓名", true);
    return;
  }
  if (!idNumber) {
    toast(
      isOrganization.value
        ? "证件号必填：新建单位档案必须填写统一社会信用代码"
        : "证件号必填：与档案页规则一致，新建个人档案必须填写证件号",
      true,
    );
    return;
  }
  saving.value = true;
  fieldErrors.value = [];
  errorText.value = "";
  try {
    const result = await createParty({
      kind: quickKind.value,
      name,
      id_number: idNumber,
      data: quickPhone.value.trim() ? { phone: quickPhone.value.trim() } : {},
    });
    createdParties.value = [result.item, ...createdParties.value];
    emit("update:modelValue", result.item.id);
    toast("档案已新建并选中");
    const warnings = result.warnings ?? [];
    if (warnings.length) {
      window.setTimeout(() => toast(warnings.join("；"), true), 350);
    }
    creating.value = false;
    resetQuick();
    emit("created", result.item);
    await refreshAfterWrite();
  } catch (error) {
    showError(error);
  } finally {
    saving.value = false;
  }
}
</script>

<template>
  <div class="field picker-field" data-key="party_a">
    <label for="f_contract_party_a">甲方（本方）</label>
    <select id="f_contract_party_a" v-model="partyAID">
      <option value="">（未设置）</option>
      <option v-if="modelValue && !inList" :value="modelValue">{{ missingLabel }}</option>
      <option v-for="party in allParties" :key="party.id" :value="party.id">
        {{ party.name }}（{{ kindLabel(party.kind) }}）
      </option>
    </select>
    <span v-if="!allParties.length" id="partyAEmptyHint" class="help">
      暂无档案，可快速新建一条
    </span>
    <div class="picker-actions">
      <button type="button" id="quickCreatePartyABtn" class="link" @click="toggleQuick">
        {{ creating ? "收起快速新建" : "快速新建档案" }}
      </button>
    </div>
    <div v-if="creating" class="picker-create">
      <select id="quickPartyAKind" v-model="quickKind" aria-label="甲方档案类型">
        <option value="organization">单位</option>
        <option value="person">个人</option>
      </select>
      <input id="quickPartyAName" v-model="quickName" type="text" :placeholder="namePlaceholder" autocomplete="off">
      <input
        id="quickPartyAIDNumber"
        v-model="quickIDNumber"
        type="text"
        :placeholder="idNumberPlaceholder"
        autocomplete="off"
      >
      <input id="quickPartyAPhone" v-model="quickPhone" type="text" placeholder="电话（选填）" autocomplete="off">
      <div id="quickPartyAErrors">
        <FormErrors :field-errors="fieldErrors" :error-text="errorText" />
      </div>
      <button type="button" class="primary" :disabled="saving" @click="submitQuick">建档并选中</button>
    </div>
    <span v-if="quickCreatedSelected" id="partyASealHint" class="help">
      如需合同使用甲方公章/签名章，可稍后到「档案」上传。
    </span>
    <span class="help">本方档案默认带出，可切换；模板里的甲方名称、证件号与甲方公章按此档案取用。</span>
  </div>
</template>
