// 房产表单的取值与提交：
//   - 控件值统一按字符串处理（input / textarea / select 的 value 语义）；
//   - 只有名称是内核字段，映射固定列；地址、房号、面积、备注等普通字段与
//     用户自定义字段一样进 data，空值同样提交，服务端据此清除该键；
//   - 租金方案与三种金额（S1）也是内核字段：方案 + monthly_rent /
//     daily_rent / annual_rent，提交时转成数字（空输入按 0）；
//   - asset_type 固定 house（v0.2 只有房产），启用状态不在表单里改。

import type {
  ApiFieldError,
  Asset,
  AssetInput,
  FieldDefinition,
  RentScheme,
} from "../../api/types";

export type AssetFormValues = Record<string, string>;

/** 表单里租金方案与金额的控件键（不是动态字段，不进 data）。 */
export const RENT_SCHEME_KEY = "rent_scheme";
export const RENT_AMOUNT_KEYS = ["monthly_rent", "daily_rent", "annual_rent"] as const;

export const DEFAULT_RENT_SCHEME: RentScheme = "natural_month";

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
  syncRentControlValues(values, asset);
}

/**
 * 租金方案与三种金额的控件初值（S1）：方案缺省标准月租，金额 0 显示为
 * 空（占位 0.00），切换方案时已填值原样保留。
 */
export function syncRentControlValues(
  values: AssetFormValues,
  asset: Asset | null,
): void {
  const defaults: AssetFormValues = {
    [RENT_SCHEME_KEY]: asset?.rent_scheme ?? DEFAULT_RENT_SCHEME,
    monthly_rent: rentControlValue(asset?.monthly_rent),
    daily_rent: rentControlValue(asset?.daily_rent),
    annual_rent: rentControlValue(asset?.annual_rent),
  };
  for (const [key, value] of Object.entries(defaults)) {
    if (!(key in values)) {
      values[key] = value;
    }
  }
}

function rentControlValue(value: number | undefined): string {
  return value === undefined || value === null || value === 0 ? "" : String(value);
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
  // 租金四项总是提交：切换方案后未展示的金额也原样回传，服务端保存全部
  // 已填金额（不因当前方案隐藏而丢失）。
  input.rent_scheme = rentSchemeValue(values[RENT_SCHEME_KEY]);
  input.monthly_rent = rentAmountValue(values.monthly_rent);
  input.daily_rent = rentAmountValue(values.daily_rent);
  input.annual_rent = rentAmountValue(values.annual_rent);
  return input;
}

function rentSchemeValue(raw: string | undefined): RentScheme {
  const text = String(raw ?? "").trim();
  if (text === "daily_to_month" || text === "annual_average") {
    return text;
  }
  return DEFAULT_RENT_SCHEME;
}

/** 金额控件值转数字：空输入按 0，非法值也按 0（提交前由 rentFieldErrors 拦截）。 */
function rentAmountValue(raw: string | undefined): number {
  const text = String(raw ?? "").trim();
  if (text === "") {
    return 0;
  }
  const value = Number(text);
  return Number.isFinite(value) ? value : 0;
}

/** 租金金额前端校验：非负数字（服务端仍会 422 复核并保留两位小数）。 */
export function rentFieldErrors(values: AssetFormValues): ApiFieldError[] {
  const errors: ApiFieldError[] = [];
  const labels: Record<(typeof RENT_AMOUNT_KEYS)[number], string> = {
    monthly_rent: "月租金",
    daily_rent: "日租金",
    annual_rent: "年租金",
  };
  for (const key of RENT_AMOUNT_KEYS) {
    const text = String(values[key] ?? "").trim();
    if (text === "") {
      continue;
    }
    const value = Number(text);
    if (!Number.isFinite(value) || value < 0) {
      errors.push({ field: key, label: labels[key], message: "必须是非负数字" });
    }
  }
  return errors;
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
 * 已归档字段的旧键当成未知键。租金字段同理不回传，服务端保留原值。
 */
export function toggleAssetInput(asset: Asset, enabled: boolean): AssetInput {
  return {
    asset_type: asset.asset_type,
    name: asset.name,
    enabled,
  };
}
