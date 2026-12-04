<script setup lang="ts">
// 乙方（租户）选择器：从租户档案搜索/最近使用中选择，选中即带出档案信息；
// 没有档案时可在合同表单内「新建乙方档案」（te-oirel：与档案页同款动态字段，
// 必填直出、非必填收进「更多字段（可选）」）。证件号判重与档案页规则一致：
// 重复只提示，不阻断（判重以证件号为准）。选中后可用「查看档案信息」只读
// 查看完整档案。
import { computed, ref } from "vue";
import type { FieldDefinition, Party } from "../../api/types";
import { kindLabel } from "../../ui/format";
import { partyPrimaryDocumentText } from "../parties/documents";
import ArchiveInfoDetails from "./ArchiveInfoDetails.vue";
import InlineArchiveForm from "./InlineArchiveForm.vue";

const RECENT_KEY = "tengshou:recent-party-b";
const RECENT_LIMIT = 5;

const props = defineProps<{
  modelValue: string;
  parties: Party[];
  fields: FieldDefinition[];
  fallback?: Party | null;
  invalid?: boolean;
  /** 合同已签订：只读，不允许更换乙方或内联新建。 */
  disabled?: boolean;
}>();

const emit = defineEmits<{
  "update:modelValue": [value: string];
  created: [party: Party];
}>();

const query = ref("");
const open = ref(false);
const creating = ref(false);
const createdParties = ref<Party[]>([]);

const allParties = computed(() => {
  const seen = new Set<string>();
  const merged: Party[] = [];
  for (const party of [
    ...props.parties,
    props.fallback,
    ...createdParties.value,
  ]) {
    if (party && !seen.has(party.id)) {
      seen.add(party.id);
      merged.push(party);
    }
  }
  return merged;
});

const selected = computed(
  () => allParties.value.find((party) => party.id === props.modelValue) ?? null,
);

/** 本次在表单内建档且仍被选中：提示可稍后到档案页补充证件照/签名。 */
const quickCreatedSelected = computed(() =>
  createdParties.value.some((party) => party.id === props.modelValue),
);

function readRecent(): string[] {
  try {
    const raw = JSON.parse(window.localStorage.getItem(RECENT_KEY) ?? "[]");
    return Array.isArray(raw) ? raw.filter((id): id is string => typeof id === "string") : [];
  } catch {
    return [];
  }
}

function rememberRecent(id: string): void {
  const ids = [id, ...readRecent().filter((item) => item !== id)].slice(0, RECENT_LIMIT);
  try {
    window.localStorage.setItem(RECENT_KEY, JSON.stringify(ids));
  } catch {
    /* 隐私模式禁用 localStorage 时仍可选择，只是不记最近 */
  }
}

const recentParties = computed(() => {
  const byID = new Map(allParties.value.map((party) => [party.id, party]));
  return readRecent()
    .map((id) => byID.get(id))
    .filter((party): party is Party => Boolean(party));
});

const filtered = computed(() => {
  const keyword = query.value.trim().toLowerCase();
  if (!keyword) {
    return allParties.value.slice(0, 20);
  }
  return allParties.value
    .filter((party) =>
      [
        party.name,
        ...(party.documents ?? []).map((doc) => doc.number),
        party.id_number ?? "",
        String(party.data.phone ?? ""),
      ].some((value) => value.toLowerCase().includes(keyword)),
    )
    .slice(0, 20);
});

/** 选中档案还没有任何证件（类型化列表与派生单值都为空）。 */
const missingDocument = computed(() => {
  const party = selected.value;
  if (!party) {
    return false;
  }
  return (party.documents ?? []).length === 0 && (party.id_number ?? "").trim() === "";
});

const duplicate = computed(() => {
  const party = selected.value;
  if (!party) {
    return null;
  }
  const docs = (party.documents ?? []).filter((doc) => doc.number.trim() !== "");
  const ownKeys = new Set(docs.map((doc) => `${doc.type}\u0000${doc.number.trim()}`));
  const legacyNumber = (party.id_number ?? "").trim();
  if (!ownKeys.size && !legacyNumber) {
    return null;
  }
  const other = allParties.value.find((item) => {
    if (item.id === party.id) {
      return false;
    }
    const itemDocs = (item.documents ?? []).filter((doc) => doc.number.trim() !== "");
    if (ownKeys.size && itemDocs.length) {
      return itemDocs.some((doc) => ownKeys.has(`${doc.type}\u0000${doc.number.trim()}`));
    }
    return legacyNumber !== "" && (item.id_number ?? "").trim() === legacyNumber;
  });
  return other ?? null;
});

function choose(party: Party): void {
  if (props.disabled) {
    return;
  }
  emit("update:modelValue", party.id);
  rememberRecent(party.id);
  open.value = false;
  query.value = "";
}

function clear(): void {
  if (props.disabled) {
    return;
  }
  emit("update:modelValue", "");
  open.value = true;
}

function onCreated(party: Party): void {
  createdParties.value = [party, ...createdParties.value];
  choose(party);
  creating.value = false;
  emit("created", party);
}
</script>

<template>
  <div
    class="field picker-field"
    :class="{ 'field-invalid': invalid }"
    data-key="party_b"
  >
    <label for="f_contract_party_b">乙方（租户）<span class="req">*</span></label>

    <template v-if="selected">
      <div class="picker-selected">
        <div class="picker-selected-head">
          <strong>{{ selected.name }}</strong>
          <span class="badge">{{ kindLabel(selected.kind) }}</span>
          <span v-if="selected.is_self" class="badge self">本方</span>
          <button v-if="!disabled" type="button" class="link" @click="clear">更换</button>
        </div>
        <span class="help">
          证件号：{{ partyPrimaryDocumentText(selected) || "未补录" }}
          <template v-if="selected.data.phone"> · 电话：{{ selected.data.phone }}</template>
        </span>
        <ArchiveInfoDetails
          info-id="partyBInfo"
          entity="party"
          :fields="fields"
          :party="selected"
        />
        <span v-if="missingDocument" class="help warn">
          该档案还没有证件号，请在「档案」页补录一次，补录后长期有效。
        </span>
        <span v-if="quickCreatedSelected" id="partyBArchiveHint" class="help">
          可稍后到「档案」补充证件照/签名。
        </span>
        <span v-if="duplicate" class="help warn">
          证件 {{ partyPrimaryDocumentText(selected) }} 同时存在于档案「{{ duplicate.name }}」，
          判重以证件类型与号码为准，请确认选择正确。
        </span>
      </div>
    </template>

    <template v-else>
      <input
        id="f_contract_party_b"
        v-model="query"
        type="search"
        placeholder="搜索姓名 / 证件号 / 电话，或选择最近使用"
        autocomplete="off"
        :disabled="disabled"
        @focus="open = !disabled"
      >
      <ul v-if="open && !disabled" id="partyBPickerList" class="picker-list">
        <template v-if="!query && recentParties.length">
          <li class="picker-caption">最近使用</li>
          <li v-for="party in recentParties" :key="`recent-${party.id}`">
            <button type="button" :data-party-id="party.id" @click="choose(party)">
              <span>{{ party.name }}<span v-if="party.is_self" class="badge self">本方</span></span>
              <span class="picker-meta">{{ kindLabel(party.kind) }} · {{ partyPrimaryDocumentText(party) || "无证件号" }}</span>
            </button>
          </li>
          <li class="picker-caption">全部档案</li>
        </template>
        <li v-for="party in filtered" :key="party.id">
          <button type="button" :data-party-id="party.id" @click="choose(party)">
            <span>{{ party.name }}<span v-if="party.is_self" class="badge self">本方</span></span>
            <span class="picker-meta">{{ kindLabel(party.kind) }} · {{ party.id_number || "无证件号" }}</span>
          </button>
        </li>
        <li v-if="!filtered.length" class="picker-empty">没有匹配的档案</li>
      </ul>
      <span v-if="!allParties.length" id="partyBEmptyHint" class="help">
        暂无档案，可新建一条
      </span>
      <div v-if="!disabled" class="picker-actions">
        <button type="button" id="quickCreatePartyBtn" class="link" @click="creating = !creating">
          {{ creating ? "收起新建乙方档案" : "新建乙方档案" }}
        </button>
      </div>
      <div v-if="creating && !disabled" class="picker-create">
        <InlineArchiveForm
          entity="party"
          id-prefix="partyB"
          :fields="fields"
          @created-party="onCreated"
        />
      </div>
    </template>

    <span class="help">从租户档案选择，选中即带出档案信息，不需要重复手输。</span>
  </div>
</template>
