<script setup lang="ts">
// 租赁资产多选器（S2 / CONTRACT-1）：从资产档案搜索/多选，已选列表按选择
// 顺序展示；每件资产显示计价方案与签约租金（S1）、在租/空置与停用状态。
// 没有档案时可在合同表单内「新建房产档案」（InlineArchiveForm，与资产档案
// 页同款动态字段），新建后自动选中。
//
// 多选时列表不自动收起：继续勾选，或点「完成」/点击外部收起。E2E 约定：
// 保留 #f_contract_asset / #assetPickerList / button[data-asset-id] /
// .picker-selected 选择器，新增 data-selected 标记选中项。
import { computed, onBeforeUnmount, onMounted, ref } from "vue";
import type { Asset, FieldDefinition } from "../../api/types";
import { leaseStatusLabel, rentSummary } from "../assets/format";
import ArchiveInfoDetails from "./ArchiveInfoDetails.vue";
import { dedupeByID } from "./archiveOptions";
import InlineArchiveForm from "./InlineArchiveForm.vue";

const props = withDefaults(
  defineProps<{
    modelValue: string[];
    assets: Asset[];
    fields: FieldDefinition[];
    /** 编辑/续签详情页回带的资产（不在当前列表时仍显示）。 */
    fallback?: Asset | null;
    fallbackAssets?: Asset[];
    invalid?: boolean;
    /** 合同已签订：只读，不允许增删资产。 */
    disabled?: boolean;
    /** 最多可选数量（手工金额合同只允许 1 件）；0 表示不限。 */
    max?: number;
  }>(),
  {
    fallback: null,
    fallbackAssets: () => [],
    invalid: false,
    disabled: false,
    max: 0,
  },
);

const emit = defineEmits<{
  "update:modelValue": [value: string[]];
  created: [asset: Asset];
}>();

const query = ref("");
const open = ref(false);
const creating = ref(false);
const createdAssets = ref<Asset[]>([]);
const rootEl = ref<HTMLDivElement | null>(null);

/** 读取普通资产字段的展示值（地址 / 房号等）。 */
function dataText(asset: Asset, key: string): string {
  const value = asset.data ? asset.data[key] : undefined;
  return value === null || value === undefined ? "" : String(value);
}

const allAssets = computed(() =>
  dedupeByID([...props.assets, ...props.fallbackAssets, props.fallback, ...createdAssets.value]),
);

const selected = computed(() =>
  props.modelValue
    .map((id) => allAssets.value.find((asset) => asset.id === id) ?? null)
    .filter((asset): asset is Asset => asset !== null),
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

function isSelected(id: string): boolean {
  return props.modelValue.includes(id);
}

function toggle(asset: Asset): void {
  if (props.disabled) {
    return;
  }
  if (isSelected(asset.id)) {
    emit("update:modelValue", props.modelValue.filter((id) => id !== asset.id));
    return;
  }
  let next = [...props.modelValue, asset.id];
  if (props.max > 0 && next.length > props.max) {
    // 超出上限（手工金额合同最多一件）：保留最新一次选择。
    next = next.slice(next.length - props.max);
  }
  emit("update:modelValue", next);
}

function onCreated(asset: Asset): void {
  createdAssets.value = [asset, ...createdAssets.value];
  creating.value = false;
  emit("created", asset);
  if (!props.disabled) {
    let next = [...props.modelValue, asset.id];
    if (props.max > 0 && next.length > props.max) {
      next = next.slice(next.length - props.max);
    }
    emit("update:modelValue", next);
  }
}

/** 点击选择器外部时收起列表（列表内点击保持打开以便多选）。 */
function onDocumentClick(event: MouseEvent): void {
  if (!open.value || props.disabled) {
    return;
  }
  const root = rootEl.value;
  if (root && event.target instanceof Node && !root.contains(event.target)) {
    open.value = false;
  }
}

onMounted(() => document.addEventListener("click", onDocumentClick, true));
onBeforeUnmount(() => document.removeEventListener("click", onDocumentClick, true));
</script>

<template>
  <div
    ref="rootEl"
    class="field picker-field"
    :class="{ 'field-invalid': invalid }"
    data-key="asset"
  >
    <label for="f_contract_asset">租赁资产<span class="req-note">可多选</span></label>

    <input
      id="f_contract_asset"
      v-model="query"
      type="search"
      placeholder="搜索房产名称 / 地址 / 房号"
      autocomplete="off"
      :disabled="disabled"
      @focus="open = !disabled"
    >
    <ul v-if="open && !disabled" id="assetPickerList" class="picker-list">
      <li v-for="asset in filtered" :key="asset.id">
        <button
          type="button"
          :data-asset-id="asset.id"
          :data-selected="isSelected(asset.id) ? 'true' : 'false'"
          @click="toggle(asset)"
        >
          <span>{{ isSelected(asset.id) ? "✓ " : "" }}{{ asset.name }}</span>
          <span class="picker-meta">{{ describe(asset) }}</span>
        </button>
      </li>
      <li v-if="!filtered.length" class="picker-empty">
        没有匹配的资产档案
      </li>
    </ul>
    <div class="picker-actions">
      <button v-if="open && !disabled" type="button" id="assetPickerDone" class="link" @click="open = false">
        完成
      </button>
      <button
        v-if="!disabled"
        type="button"
        id="quickCreateAssetBtn"
        class="link"
        @click="creating = !creating"
      >
        {{ creating ? "收起新建房产档案" : "新建房产档案" }}
      </button>
    </div>
    <div v-if="creating && !disabled" class="picker-create">
      <InlineArchiveForm
        entity="asset"
        id-prefix="assetInline"
        :fields="fields"
        @created-asset="onCreated"
      />
    </div>

    <div v-if="selected.length" class="picker-selected">
      <div v-for="(asset, index) in selected" :key="asset.id" class="picker-selected-item">
        <div class="picker-selected-head">
          <strong>{{ asset.name }}</strong>
          <span class="badge" :class="asset.lease_status === 'rented' ? 'active' : 'archived'">
            {{ leaseStatusLabel(asset.lease_status) }}
          </span>
          <span class="help">{{ describe(asset) }}</span>
          <button v-if="!disabled" type="button" class="link" @click="toggle(asset)">移除</button>
        </div>
        <ArchiveInfoDetails
          :info-id="index === 0 ? 'assetInfo' : `assetInfo-${asset.id}`"
          entity="asset"
          :fields="fields"
          :asset="asset"
        />
      </div>
    </div>

    <span class="help">
      空闲/在租由「生效中且未终止的合同」自动派生；选择资产后合同金额按资产租金自动计算，旧单资产合同可不选房产。
    </span>
  </div>
</template>
