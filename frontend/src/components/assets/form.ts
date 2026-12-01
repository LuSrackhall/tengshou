// 房产表单的取值与提交：
//   - 控件值统一按字符串处理（input / textarea / select 的 value 语义）；
//   - 只有名称是内核字段，映射固定列；地址、房号、面积、备注等普通字段与
//     用户自定义字段一样进 data，空值同样提交，服务端据此清除该键；
//   - asset_type 固定 house（v0.2 只有房产），启用状态不在表单里改。

import type {
  ApiFieldError,
  Asset,
  AssetInput,
  FieldDefinition,
} from "../../api/types";

export type AssetFormValues = Record<string, string>;

/**
 * 「适用资产类型」过滤：空/缺省 = 全部类型，具体值只给该类型渲染。
 * 目前只有 house；合同表单内联新建房产也用同一规则（te-oirel）。
 */
export function applicableAssetFields(
  fields: FieldDefinition[],
  assetType: string,
): FieldDefinition[] {
  return fields.filter(
    (field) => !field.applies_to || field.applies_to === assetType,
  );
}

/** 单个字段的控件初始值（新建时取字段默认值）。 */
export function assetControlValue(
  field: FieldDefinition,
  asset: Asset | null,
): string {
  if (!asset) {
    return field.default_value ?? "";
  }
  if (field.key === "name") {
    return asset.name;
  }
  return rawToControlValue(field, asset.data?.[field.key]);
}

/** 存储值（bool 为 true/false）转成 select 能匹配的「是 / 否」。 */
function rawToControlValue(field: FieldDefinition, value: unknown): string {
  if (value === null || value === undefined) {
    return "";
  }
  if (field.type === "bool") {
    if (value === true || value === "是") {
      return "是";
    }
    if (value === false || value === "否") {
      return "否";
    }
    return "";
  }
  return String(value);
}

/** 打开表单时补充尚无值的字段；已有输入保持不变。 */
export function syncAssetControlValues(
  values: AssetFormValues,
  fields: FieldDefinition[],
  asset: Asset | null,
): void {
  for (const field of fields) {
    if (!(field.key in values)) {
      values[field.key] = assetControlValue(field, asset);
    }
  }
}

/** 表单值转 AssetInput。 */
export function collectAssetInput(
  fields: FieldDefinition[],
  values: AssetFormValues,
): AssetInput {
  // <input type="number"> 的 v-model 在 Vue 里会把输入转成 number，
  // 这里统一按字符串归一，避免对数字调用 trim()。
  const input: AssetInput = { asset_type: "house", name: "", data: {} };
  const data: Record<string, unknown> = {};
  for (const field of fields) {
    const value = String(values[field.key] ?? "").trim();
    if (field.key === "name" && field.built_in) {
      input.name = value;
      continue;
    }
    data[field.key] = value;
  }
  input.data = data;
  return input;
}

/**
 * 必填前端校验（服务端仍会 422 复核）。名称沿用后端「不能为空」文案，
 * 其余必填字段统一「必填」。
 */
export function missingRequiredFields(
  fields: FieldDefinition[],
  values: AssetFormValues,
): ApiFieldError[] {
  const errors: ApiFieldError[] = [];
  for (const field of fields) {
    if (!field.required) {
      continue;
    }
    if (String(values[field.key] ?? "").trim() !== "") {
      continue;
    }
    errors.push({
      field: field.key,
      label: field.label,
      message: field.key === "name" ? "不能为空" : "必填",
    });
  }
  return errors;
}

/**
 * 停用/启用只切换 enabled，其余字段按当前档案回填，避免清空已有信息。
 * 普通字段 data 不回传：服务端更新会保留未提交的 data，回传反而会把
 * 已归档字段的旧键当成未知键。
 */
export function toggleAssetInput(asset: Asset, enabled: boolean): AssetInput {
  return {
    asset_type: asset.asset_type,
    name: asset.name,
    enabled,
  };
}
