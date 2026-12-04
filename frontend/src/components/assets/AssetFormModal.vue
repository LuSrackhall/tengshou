<script setup lang="ts">
// 房产新建/编辑弹窗：由资产字段定义（entity=asset）动态渲染。
// 只有名称是内核字段（系统必填）；地址、房号、面积、备注与用户自定义字段
// 一样是普通字段，值存 data，必填由用户在「字段」页配置，前端先校验、
// 服务端 422 复核。在租/空置由合同派生，不在表单里维护；停用/启用是列表
// 行上的独立动作。租金方案与金额（S1）是内核字段，由 AssetRentFields
// 渲染在动态字段之前，切换方案不丢已填金额。
import { computed, onBeforeUnmount, onMounted, reactive, ref, watch } from "vue";
import { createAsset, updateAsset } from "../../api/endpoints";
import type { Asset, AssetInput, FieldDefinition } from "../../api/types";
import { refreshAfterWrite, toast } from "../../bridge/app";
import DynamicFieldControl from "../../ui/DynamicFieldControl.vue";
import { requiredNoteFor } from "../../ui/fieldNotes";
import { useFieldErrors } from "../../ui/useFieldErrors";
import {
  applicableAssetFields,
  collectAssetInput,
  missingRequiredFields,
  rentFieldErrors,
  syncAssetControlValues,
  type AssetFormValues,
} from "./form";
import { formTitle } from "./format";
import AssetRentFields from "./AssetRentFields.vue";

const props = defineProps<{
  asset: Asset | null;
  /** 资产字段定义（AssetsView 已过滤掉已归档字段）。 */
  fields: FieldDefinition[];
}>();

const emit = defineEmits<{ close: [] }>();

const assetType = props.asset?.asset_type ?? "house";
// 「适用资产类型」为空 = 全部类型；目前只有房产。
const applicableFields = computed(() => applicableAssetFields(props.fields, assetType));

/** 系统级必填标注（与字段页 / 合同表单内联新建同一套规则）。 */
function requiredNote(field: FieldDefinition): string {
  return requiredNoteFor(field, { isNew: !props.asset });
}

const values = reactive<AssetFormValues>({});
syncAssetControlValues(values, applicableFields.value, props.asset);
watch(
  () => props.fields,
  () => syncAssetControlValues(values, applicableFields.value, props.asset),
);

const saving = ref(false);
const bodyEl = ref<HTMLDivElement | null>(null);
const { fieldErrors, errorText, showErrors, showError } = useFieldErrors(bodyEl);

/** 校验失败字段键：字段红框高亮（汇总条仍由 #assetErrors 渲染）。 */
const invalidKeys = computed(
  () => new Set(fieldErrors.value.map((problem) => problem.field)),
);

const title = computed(() => formTitle(props.asset));

function setValue(key: string, value: string): void {
  values[key] = value;
}

function onKeydown(event: KeyboardEvent): void {
  if (event.key === "Escape") {
    emit("close");
  }
}

async function submit(): Promise<void> {
  if (saving.value) {
    return;
  }
  // 必填前端先拦截：名称与后端同文案「不能为空」，自定义必填字段「必填」；
  // 租金金额非负数字同口径（服务端仍会 422 复核）。
  const missing = [
    ...missingRequiredFields(applicableFields.value, values),
    ...rentFieldErrors(values),
  ];
  if (missing.length) {
    showErrors(missing, "");
    return;
  }
  saving.value = true;
  fieldErrors.value = [];
  errorText.value = "";
  try {
    const input: AssetInput = collectAssetInput(applicableFields.value, values);
    const result = props.asset
      ? await updateAsset(props.asset.id, input)
      : await createAsset(input);
    emit("close");
    toast("资产档案已保存");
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

onMounted(() => {
  document.addEventListener("keydown", onKeydown);
});

onBeforeUnmount(() => {
  document.removeEventListener("keydown", onKeydown);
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
          <div id="assetErrors">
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
            <AssetRentFields
              id-prefix="asset"
              :invalid="invalidKeys"
              v-model:scheme="values.rent_scheme"
              v-model:monthly-rent="values.monthly_rent"
              v-model:daily-rent="values.daily_rent"
              v-model:annual-rent="values.annual_rent"
            />
            <DynamicFieldControl
              v-for="field in applicableFields"
              :key="field.key"
              :field="field"
              id-prefix="asset"
              :invalid="invalidKeys.has(field.key)"
              :required-note="requiredNote(field)"
              :placeholders="{
                name: '如：幸福里 3 号院 2 单元 501',
                address: '如：幸福路 3 号',
                area_sqm: '选填',
              }"
              :model-value="values[field.key] ?? ''"
              @update:model-value="setValue(field.key, $event)"
            />
          </div>
          <p v-if="!fields.length" class="hint">正在加载字段定义…</p>
          <p class="hint">
            在租 / 空置由「生效中且未终止的合同」自动派生，不需要手工维护；
            停用请使用列表行上的「停用」按钮。
          </p>
        </div>
        <div class="modal-foot">
          <button type="button" @click="emit('close')">取消</button>
          <button
            type="button"
            class="primary"
            :disabled="saving || !fields.length"
            @click="submit"
          >保存</button>
        </div>
      </div>
    </div>
  </Teleport>
</template>
