<script setup lang="ts">
// 甲方（本方）选择器（te-o0hlu / te-oirel）：下拉选择已有档案；档案为空或
// 想现场建档时，在合同表单内「新建甲方档案」并选中。内联表单与「档案」页
// 同款动态字段（InlineArchiveForm）：必填直出、非必填收进「更多字段（可选）」，
// 校验失败显示汇总条 + 红框 + 滚动定位。选中后可用「查看档案信息」只读
// 查看完整档案。建档后提示可稍后到「档案」上传公章/签名章。
import { computed, ref } from "vue";
import type { FieldDefinition, Party } from "../../api/types";
import { kindLabel } from "../../ui/format";
import ArchiveInfoDetails from "./ArchiveInfoDetails.vue";
import InlineArchiveForm from "./InlineArchiveForm.vue";

const props = defineProps<{
  modelValue: string;
  parties: Party[];
  fields: FieldDefinition[];
  fallback?: Party | null;
  invalid?: boolean;
  /** 合同已签订：只读，不允许更换甲方或内联新建。 */
  disabled?: boolean;
}>();

const emit = defineEmits<{
  "update:modelValue": [value: string];
  created: [party: Party];
}>();

const creating = ref(false);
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

/** 本方档案置顶（te-piwjf），其余保持原顺序。 */
const orderedParties = computed(() => [
  ...allParties.value.filter((party) => party.is_self),
  ...allParties.value.filter((party) => !party.is_self),
]);

const selectedParty = computed(
  () => allParties.value.find((party) => party.id === props.modelValue) ?? null,
);

/** 编辑时甲方档案已删除（不在任何候选）也显示可读名称。 */
const missingLabel = computed(
  () => props.fallback?.name ?? props.modelValue,
);

/** 本次在表单内建档且仍被选中：提示可稍后到档案页上传公章/签名章。 */
const quickCreatedSelected = computed(() =>
  createdParties.value.some((party) => party.id === props.modelValue),
);

function toggleCreate(): void {
  if (props.disabled) {
    return;
  }
  creating.value = !creating.value;
}

function onCreated(party: Party): void {
  createdParties.value = [party, ...createdParties.value];
  emit("update:modelValue", party.id);
  creating.value = false;
  emit("created", party);
}
</script>

<template>
  <div
    class="field picker-field"
    :class="{ 'field-invalid': invalid }"
    data-key="party_a"
  >
    <label for="f_contract_party_a">甲方（本方）</label>
    <select id="f_contract_party_a" v-model="partyAID" :disabled="disabled">
      <option value="">（未设置）</option>
      <option v-if="modelValue && !inList" :value="modelValue">{{ missingLabel }}</option>
      <option v-for="party in orderedParties" :key="party.id" :value="party.id">
        <template v-if="party.is_self">【本方】</template>{{ party.name }}（{{ kindLabel(party.kind) }}）
      </option>
    </select>
    <span v-if="!allParties.length" id="partyAEmptyHint" class="help">
      暂无档案，可新建一条
    </span>
    <div v-if="!disabled" class="picker-actions">
      <button type="button" id="quickCreatePartyABtn" class="link" @click="toggleCreate">
        {{ creating ? "收起新建甲方档案" : "新建甲方档案" }}
      </button>
    </div>
    <div v-if="creating && !disabled" class="picker-create">
      <InlineArchiveForm
        entity="party"
        id-prefix="partyA"
        :fields="fields"
        show-self-flag
        @created-party="onCreated"
      />
    </div>
    <ArchiveInfoDetails
      v-if="selectedParty"
      info-id="partyAInfo"
      entity="party"
      :fields="fields"
      :party="selectedParty"
    />
    <span v-if="quickCreatedSelected" id="partyASealHint" class="help">
      如需合同使用甲方公章/签名章，可稍后到「档案」上传。
    </span>
    <span class="help">新建合同时，本方档案在未手动选择过其他甲方时默认带出，可切换；模板里的甲方名称、证件号与甲方公章按此档案取用。</span>
  </div>
</template>
