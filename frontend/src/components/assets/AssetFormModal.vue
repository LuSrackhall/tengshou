<script setup lang="ts">
// 房产新建/编辑弹窗：由资产字段定义（entity=asset）动态渲染。
// 内置字段（名称/房号/地址/面积/备注）仍绑定固定列，自定义字段存 data；
// 名称系统必填、其余字段的必填由用户在「字段」页配置，前端先校验、服务端
// 422 复核。在租/空置由合同派生，不在表单里维护；停用/启用是列表行上的
// 独立动作。
import { computed, nextTick, onBeforeUnmount, onMounted, reactive, ref, watch } from "vue";
import { ApiError } from "../../api/client";
import { createAsset, updateAsset } from "../../api/endpoints";
import type { ApiFieldError, Asset, AssetInput, FieldDefinition } from "../../api/types";
import { errorMessage, refreshAfterWrite, toast } from "../../bridge/app";
import DynamicFieldControl from "../../ui/DynamicFieldControl.vue";
import {
  collectAssetInput,
  missingRequiredFields,
  syncAssetControlValues,
  type AssetFormValues,
} from "./form";
import { formTitle } from "./format";

const props = defineProps<{
  asset: Asset | null;
  /** 资产字段定义（AssetsView 已过滤掉已归档字段）。 */
  fields: FieldDefinition[];
}>();

const emit = defineEmits<{ close: [] }>();

const assetType = props.asset?.asset_type ?? "house";
// 「适用资产类型」为空 = 全部类型；目前只有房产。
const applicableFields = computed(() =>
  props.fields.filter(
    (field) => !field.applies_to || field.applies_to === assetType,
  ),
);

const values = reactive<AssetFormValues>({});
syncAssetControlValues(values, applicableFields.value, props.asset);
watch(
  () => props.fields,
  () => syncAssetControlValues(values, applicableFields.value, props.asset),
);

const saving = ref(false);
const fieldErrors = ref<ApiFieldError[]>([]);
const errorText = ref("");
const bodyEl = ref<HTMLDivElement | null>(null);

const title = computed(() => formTitle(props.asset));

function setValue(key: string, value: string): void {
  values[key] = value;
}

function onKeydown(event: KeyboardEvent): void {
  if (event.key === "Escape") {
    emit("close");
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
  void nextTick(() => {
    if (bodyEl.value) {
      bodyEl.value.scrollTop = 0;
    }
  });
}

async function submit(): Promise<void> {
  if (saving.value) {
    return;
  }
  // 必填前端先拦截：名称与后端同文案「不能为空」，自定义必填字段「必填」。
  const missing = missingRequiredFields(applicableFields.value, values);
  if (missing.length) {
    fieldErrors.value = missing;
    errorText.value = "";
    void nextTick(() => {
      if (bodyEl.value) {
        bodyEl.value.scrollTop = 0;
      }
    });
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
    toast("房产档案已保存");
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
            <DynamicFieldControl
              v-for="field in applicableFields"
              :key="field.key"
              :field="field"
              id-prefix="asset"
              :full-keys="['address', 'note']"
              :min-zero-keys="['area_sqm']"
              :id-overrides="{ area_sqm: 'area' }"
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
