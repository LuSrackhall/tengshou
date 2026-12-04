<script setup lang="ts">
// 租赁房产选择器：从资产档案搜索/选择，显示空置/在租、租金方案与金额
// （S1）与启用状态；
// 没有档案时可在合同表单内「新建房产档案」（te-oirel：与资产档案页同款
// 动态字段，必填直出、非必填收进「更多字段（可选）」，applies_to=house
// 字段才会出现）。选中后可用「查看档案信息」只读查看完整档案。
// 在租/空置由后端按生效合同派生；地址、房号是普通资产字段，值从 data 读取。
import { computed, ref } from "vue";
import type { Asset, FieldDefinition } from "../../api/types";
import { leaseStatusLabel, rentSummary } from "../assets/format";
import ArchiveInfoDetails from "./ArchiveInfoDetails.vue";
import InlineArchiveForm from "./InlineArchiveForm.vue";

const props = defineProps<{
  modelValue: string;
  assets: Asset[];
  fields: FieldDefinition[];
  fallback?: Asset | null;
  invalid?: boolean;
}>();

const emit = defineEmits<{
  "update:modelValue": [value: string];
  created: [asset: Asset];
}>();

const query = ref("");
const open = ref(false);
const creating = ref(false);
const createdAssets = ref<Asset[]>([]);

/** 读取普通资产字段的展示值（地址 / 房号等）。 */
function dataText(asset: Asset, key: string): string {
  const value = asset.data ? asset.data[key] : undefined;
  return value === null || value === undefined ? "" : String(value);
}

const allAssets = computed(() => {
  const seen = new Set<string>();
  const merged: Asset[] = [];
  for (const asset of [...props.assets, props.fallback, ...createdAssets.value]) {
    if (asset && !seen.has(asset.id)) {
      seen.add(asset.id);
      merged.push(asset);
    }
  }
  return merged;
});

const selected = computed(
  () => allAssets.value.find((asset) => asset.id === props.modelValue) ?? null,
);

const filtered = computed(() => {
  const keyword = query.value.trim().toLowerCase();
  if (!keyword) {
    return allAssets.value.slice(0, 20);
  }
  return allAssets.value
    .filter((asset) =>
      [asset.name, dataText(asset, "address"), dataText(asset, "room_no")]
        .some((value) => value.toLowerCase().includes(keyword)),
    )
    .slice(0, 20);
});

function describe(asset: Asset): string {
  // 租赁状态 · 租金方案与金额（S1）· 地址 · 房号，列表项与已选卡片共用。
  const parts = [leaseStatusLabel(asset.lease_status), rentSummary(asset)];
  const address = dataText(asset, "address");
  if (address) {
    parts.push(address);
  }
  const roomNo = dataText(asset, "room_no");
  if (roomNo) {
    parts.push(roomNo);
  }
  if (!asset.enabled) {
    parts.push("已停用");
  }
  return parts.join(" · ");
}

function choose(asset: Asset): void {
  emit("update:modelValue", asset.id);
  open.value = false;
  query.value = "";
}

function clear(): void {
  emit("update:modelValue", "");
  open.value = true;
}

function onCreated(asset: Asset): void {
  createdAssets.value = [asset, ...createdAssets.value];
  choose(asset);
  creating.value = false;
  emit("created", asset);
}
</script>

<template>
  <div
    class="field picker-field"
    :class="{ 'field-invalid': invalid }"
    data-key="asset"
  >
    <label for="f_contract_asset">租赁房产</label>

    <template v-if="selected">
      <div class="picker-selected">
        <div class="picker-selected-head">
          <strong>{{ selected.name }}</strong>
          <span class="badge" :class="selected.lease_status === 'rented' ? 'active' : 'archived'">
            {{ leaseStatusLabel(selected.lease_status) }}
          </span>
          <button type="button" class="link" @click="clear">更换</button>
        </div>
        <span class="help">{{ describe(selected) }}</span>
        <ArchiveInfoDetails
          info-id="assetInfo"
          entity="asset"
          :fields="fields"
          :asset="selected"
        />
        <span v-if="selected.lease_status === 'rented'" class="help warn">
          该房产当前在租（存在生效中的合同），请确认新租期不与现有合同重叠。
        </span>
      </div>
    </template>

    <template v-else>
      <input
        id="f_contract_asset"
        v-model="query"
        type="search"
        placeholder="搜索房产名称 / 地址 / 房号"
        autocomplete="off"
        @focus="open = true"
      >
      <ul v-if="open" id="assetPickerList" class="picker-list">
        <li v-for="asset in filtered" :key="asset.id">
          <button type="button" :data-asset-id="asset.id" @click="choose(asset)">
            <span>{{ asset.name }}</span>
            <span class="picker-meta">{{ describe(asset) }}</span>
          </button>
        </li>
        <li v-if="!filtered.length" class="picker-empty">
          没有匹配的资产档案
        </li>
      </ul>
      <div class="picker-actions">
        <button type="button" id="quickCreateAssetBtn" class="link" @click="creating = !creating">
          {{ creating ? "收起新建房产档案" : "新建房产档案" }}
        </button>
      </div>
      <div v-if="creating" class="picker-create">
        <InlineArchiveForm
          entity="asset"
          id-prefix="assetInline"
          :fields="fields"
          @created-asset="onCreated"
        />
      </div>
    </template>

    <span class="help">空闲/在租由「生效中且未终止的合同」自动派生；历史合同可不选房产。</span>
  </div>
</template>
