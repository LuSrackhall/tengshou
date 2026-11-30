// 房产表单的取值与提交：
//   - 控件值统一按字符串处理（input / textarea / select 的 value 语义）；
//   - 内置字段（名称/房号/地址/面积/备注）映射固定列；自定义字段进 data，
//     空值同样提交，服务端据此清除该键；
//   - 面积留空提交 undefined（清空选填面积），负数由后端校验拦截；
//   - asset_type 固定 house（v0.2 只有房产），启用状态不在表单里改。

import type {
  ApiFieldError,
  Asset,
  AssetInput,
  FieldDefinition,
} from "../../api/types";

export type AssetFormValues = Record<string, string>;

/** 单个字段的控件初始值（新建时取字段默认值）。 */
export function assetControlValue(
  field: FieldDefinition,
  asset: Asset | null,
): string {
  if (!asset) {
    return field.default_value ?? "";
  }
  switch (field.key) {
    case "name":
      return asset.name;
    case "address":
      return asset.address ?? "";
    case "room_no":
      return asset.room_no ?? "";
    case "area_sqm":
      return asset.area_sqm === undefined ? "" : String(asset.area_sqm);
    case "note":
      return asset.note ?? "";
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
    if (!field.built_in) {
      data[field.key] = value;
      continue;
    }
    switch (field.key) {
      case "name":
        input.name = value;
        break;
      case "address":
        input.address = value;
        break;
      case "room_no":
        input.room_no = value;
        break;
      case "area_sqm":
        if (value !== "") {
          const area = Number(value);
          input.area_sqm = Number.isFinite(area) ? area : undefined;
        }
        break;
      case "note":
        input.note = value;
        break;
    }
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
 * 自定义字段 data 不回传：服务端更新会保留未提交的 data，回传反而会把
 * 已归档字段的旧键当成未知键。
 */
export function toggleAssetInput(asset: Asset, enabled: boolean): AssetInput {
  return {
    asset_type: asset.asset_type,
    name: asset.name,
    address: asset.address ?? "",
    room_no: asset.room_no ?? "",
    area_sqm: asset.area_sqm,
    note: asset.note ?? "",
    enabled,
  };
}
