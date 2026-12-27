<script setup lang="ts">
// 合同资产区（S2 / CONTRACT-1、S2.9）：资产多选器 + 已选资产小计表 + 合计。
// 计价预览走服务端 /contracts/price-preview（前端不复制计费算法），资产、
// 租期变化后 200ms 防抖重算；金额写回合同金额字段（自动计价时只读）。
// 缺租期显示「待补全租期后计算」；缺租金等错误由父表单在金额区显示原因。
import { computed, onBeforeUnmount, ref, watch } from "vue";
import { previewContractPrice } from "../../api/endpoints";
import type {
  Asset,
  ContractPricePreview,
  ContractPricePreviewItem,
  FieldDefinition,
  RentScheme,
} from "../../api/types";
import { errorMessage } from "../../bridge/app";
import { money } from "../../ui/format";
import { RENT_SCHEME_LABELS } from "../assets/format";
import AssetMultiPicker from "./AssetMultiPicker.vue";
import { amountSourceSummary } from "./sourceHints";

const props = withDefaults(
  defineProps<{
    modelValue: string[];
    /** 资产档案列表（当前页加载的候选）。 */
    assets: Asset[];
    /** 详情/续签回带的资产档案（不在当前列表时仍显示）。 */
    fallback?: Asset | null;
    fallbackAssets?: Asset[];
    fields: FieldDefinition[];
    leaseStart: string;
    leaseEnd: string;
    /** 编辑草稿合同时传入，服务端按草稿语义重新取当前租金。 */
    contractId?: string;
    invalid?: boolean;
    disabled?: boolean;
    max?: number;
    /** 自动计价合同才请求预览；手工合同金额可编辑。 */
    autoPriced: boolean;
    /** 已签订锁定态且手工计价时隐藏无预览依据的资产小计。 */
    formLocked?: boolean;
  }>(),
  {
    fallback: null,
    fallbackAssets: () => [],
    contractId: "",
    invalid: false,
    disabled: false,
    max: 0,
    formLocked: false,
  },
);

const emit = defineEmits<{
  "update:modelValue": [value: string[]];
  created: [asset: Asset];
  /** 预览成功后的合同金额（自动计价时写回金额字段）。 */
  "amount-preview": [amount: number];
  /** 预览状态：错误原因 / 非阻断提示 / 是否计算中 / 每件资产明细。 */
  "preview-state": [
    state: {
      error: string;
      warnings: string[];
      pending: boolean;
      items: ContractPricePreviewItem[];
    },
  ];
}>();

const pickerValue = computed({
  get: () => props.modelValue,
  set: (value: string[]) => emit("update:modelValue", value),
});

const preview = ref<ContractPricePreview | null>(null);
const previewError = ref("");
const pending = ref(false);
let timer: ReturnType<typeof setTimeout> | undefined;
let seq = 0;

const previewItems = computed(() => preview.value?.items ?? []);
const totalLabel = computed(() =>
  props.formLocked && !props.autoPriced ? "" : money(preview.value?.amount ?? 0),
);

const allAssets = computed(() => {
  const seen = new Set<string>();
  const merged: Asset[] = [];
  for (const asset of [...props.assets, ...props.fallbackAssets, props.fallback]) {
    if (asset && !seen.has(asset.id)) {
      seen.add(asset.id);
      merged.push(asset);
    }
  }
  return merged;
});

function rentText(scheme: RentScheme, item: ContractPricePreviewItem | null): string {
  if (item) {
    switch (item.rent_scheme) {
      case "daily_to_month":
        return `${RENT_SCHEME_LABELS.daily_to_month} ${money(item.daily_rent)} 元/天`;
      case "annual_average":
        return `${RENT_SCHEME_LABELS.annual_average} ${money(item.annual_rent)} 元/年`;
      default:
        return `${RENT_SCHEME_LABELS.natural_month} ${money(item.monthly_rent)} 元`;
    }
  }
  return RENT_SCHEME_LABELS[scheme] ?? RENT_SCHEME_LABELS.natural_month;
}

interface SubtotalRow {
  id: string;
  name: string;
  rent: string;
  formula: string;
  amount: number;
  hasAmount: boolean;
}

const rows = computed<SubtotalRow[]>(() => {
  if (props.formLocked && !props.autoPriced) {
    return [];
  }
  return props.modelValue.map((id) => {
    const asset = allAssets.value.find((item) => item.id === id) ?? null;
    const item = previewItems.value.find((entry) => entry.asset_id === id) ?? null;
    const scheme = item?.rent_scheme ?? asset?.rent_scheme ?? "natural_month";
    return {
      id,
      name: item?.asset_name ?? asset?.name ?? id,
      rent: rentText(scheme, item),
      formula: item?.formula ?? "",
      amount: item?.amount ?? 0,
      hasAmount: item !== null && item.formula !== "",
    };
  });
});

const warningsText = computed(() => (preview.value?.warnings ?? []).join("；"));

const amountSource = computed(() =>
  props.autoPriced ? amountSourceSummary(preview.value?.items ?? []) : "",
);

async function runPreview(): Promise<void> {
  if (!props.autoPriced || props.modelValue.length === 0) {
    preview.value = null;
    previewError.value = "";
    pending.value = false;
    emit("amount-preview", 0);
    emit("preview-state", { error: "", warnings: [], pending: false, items: [] });
    return;
  }
  const current = ++seq;
  pending.value = true;
  emit("preview-state", { error: "", warnings: [], pending: true, items: [] });
  try {
    const result = await previewContractPrice({
      contract_id: props.contractId || undefined,
      lease_start: props.leaseStart,
      lease_end: props.leaseEnd,
      assets: props.modelValue.map((id) => ({ asset_id: id })),
    });
    if (current !== seq) {
      return;
    }
    preview.value = result;
    previewError.value = "";
    emit("amount-preview", result.amount);
    emit("preview-state", {
      error: "",
      warnings: result.warnings ?? [],
      pending: false,
      items: result.items ?? [],
    });
  } catch (error) {
    if (current !== seq) {
      return;
    }
    preview.value = null;
    previewError.value = errorMessage(error);
    emit("amount-preview", 0);
    emit("preview-state", {
      error: previewError.value,
      warnings: [],
      pending: false,
      items: [],
    });
  } finally {
    if (current === seq) {
      pending.value = false;
    }
  }
}

watch(
  () => [props.modelValue, props.leaseStart, props.leaseEnd, props.autoPriced] as const,
  () => {
    if (timer !== undefined) {
      clearTimeout(timer);
    }
    timer = setTimeout(() => {
      timer = undefined;
      void runPreview();
    }, 200);
  },
  { immediate: true, deep: true },
);

onBeforeUnmount(() => {
  if (timer !== undefined) {
    clearTimeout(timer);
    timer = undefined;
  }
});
</script>

<template>
  <div class="contract-asset-section">
    <AssetMultiPicker
      v-model="pickerValue"
      :assets="assets"
      :fallback="fallback"
      :fallback-assets="fallbackAssets"
      :fields="fields"
      :invalid="invalid"
      :disabled="disabled"
      :max="max"
      @created="emit('created', $event)"
    />

    <div v-if="rows.length" id="contractAssetSummary" class="asset-subtotal">
      <table class="data-table asset-subtotal-table">
        <thead>
          <tr>
            <th>资产</th>
            <th>签约租金</th>
            <th>小计</th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="row in rows" :key="row.id" :data-asset-id="row.id">
            <td>{{ row.name }}</td>
            <td>
              {{ row.rent }}
              <span v-if="row.formula" class="picker-meta">{{ row.formula }}</span>
            </td>
            <td class="money">
              <template v-if="row.hasAmount">{{ money(row.amount) }}</template>
              <template v-else>待计算</template>
            </td>
          </tr>
        </tbody>
        <tfoot>
          <tr>
            <td colspan="2">合同金额合计</td>
            <td class="money" id="contractAssetTotal">
              <template v-if="pending">计算中…</template>
              <template v-else>{{ totalLabel }}</template>
            </td>
          </tr>
        </tfoot>
      </table>
      <p v-if="warningsText" id="contractAssetWarnings" class="help">
        {{ warningsText }}
      </p>
      <p
        v-if="amountSource"
        id="contractAmountSource"
        class="help source-note"
        data-source-kind="auto"
      >自动来源：{{ amountSource }}</p>
    </div>
  </div>
</template>
