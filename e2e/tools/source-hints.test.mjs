// 合同来源提示口径的纯函数单测（issue #158 / plan §5.3）：Node 24 `node --test`，
// 无第三方依赖、无浏览器/网络；直接 import sourceHints.ts（仅 import type）。
import test from "node:test";
import assert from "node:assert/strict";

import {
  LEASE_DEFAULT_HINT,
  LEASE_DEFAULT_TEXT,
  OPTIONAL_FIELD_NOTE,
  amountSourceSummary,
  amountSourceText,
  contractAmountSource,
  draftCompleteness,
  optionalFieldNote,
  plainMoney,
  sourceLine,
} from "../../frontend/src/components/contracts/sourceHints.ts";

test("常量字面量固定（口径唯一来源）", () => {
  assert.equal(LEASE_DEFAULT_TEXT, "默认一年");
  assert.equal(
    LEASE_DEFAULT_HINT,
    "租期默认一年：起租日默认今天，到期日默认一年后前一天（可改）",
  );
  assert.equal(OPTIONAL_FIELD_NOTE, "非必填 / 可后补");
});

test("plainMoney 输出千分位两位小数且不带 ¥", () => {
  assert.equal(plainMoney(1000), "1,000.00");
  assert.equal(plainMoney("12000"), "12,000.00");
  assert.equal(plainMoney(0), "0.00");
  assert.equal(plainMoney(undefined), "0.00");
  assert.equal(plainMoney(12548.39), "12,548.39");
});

test("sourceLine 唯一规则：金额 <= 0 返回空串", () => {
  assert.equal(
    sourceLine({
      name: "甲",
      scheme: "natural_month",
      monthlyRent: 1000,
      months: 12,
      partialDays: 0,
      amount: 0,
      formula: "",
    }),
    "",
  );
  assert.equal(
    sourceLine({
      name: "甲",
      scheme: "natural_month",
      monthlyRent: 1000,
      months: 12,
      partialDays: 0,
      amount: -1,
      formula: "12 个月 × 1,000.00",
    }),
    "",
  );
});

test("sourceLine：自然月整年走月租形式，名称缺失回退资产", () => {
  assert.equal(
    sourceLine({
      name: "幸福村 2 组 8 号",
      scheme: "natural_month",
      monthlyRent: 1000,
      months: 12,
      partialDays: 0,
      amount: 12000,
      formula: "12 个月 × 1,000.00",
    }),
    "幸福村 2 组 8 号 月租 1,000.00 × 12 个月 = ¥12,000.00",
  );
  assert.equal(
    sourceLine({
      name: "",
      scheme: "",
      monthlyRent: 1000,
      months: 12,
      partialDays: 0,
      amount: 12000,
      formula: "",
    }),
    "资产 月租 1,000.00 × 12 个月 = ¥12,000.00",
  );
});

test("sourceLine：残月/非自然月只走服务端 formula 原文，不反推月数", () => {
  assert.equal(
    sourceLine({
      name: "甲",
      scheme: "natural_month",
      monthlyRent: 1000,
      months: 12,
      partialDays: 17,
      amount: 12548.39,
      formula: "12 个月 × 1,000.00 + 17/31 × 1,000.00",
    }),
    "甲 12 个月 × 1,000.00 + 17/31 × 1,000.00 = ¥12,548.39",
  );
  assert.equal(
    sourceLine({
      name: "甲",
      scheme: "daily_to_month",
      monthlyRent: 0,
      months: 0,
      partialDays: 365,
      amount: 54750,
      formula: "365 天 × 150.00",
    }),
    "甲 365 天 × 150.00 = ¥54,750.00",
  );
  assert.equal(
    sourceLine({
      name: "甲",
      scheme: "annual_average",
      monthlyRent: 0,
      months: 12,
      partialDays: 0,
      amount: 36000,
      formula: "1 年 × 36,000.00",
    }),
    "甲 1 年 × 36,000.00 = ¥36,000.00",
  );
  assert.equal(
    sourceLine({
      name: "甲",
      scheme: "daily_to_month",
      monthlyRent: 0,
      months: 0,
      partialDays: 365,
      amount: 54750,
      formula: "",
    }),
    "",
  );
  assert.equal(
    sourceLine({
      name: "甲",
      scheme: "natural_month",
      monthlyRent: 0,
      months: 12,
      partialDays: 0,
      amount: 12000,
      formula: "",
    }),
    "",
  );
  assert.equal(
    sourceLine({
      name: "甲",
      scheme: "natural_month",
      monthlyRent: 1000,
      months: 12,
      partialDays: 5,
      amount: 12000,
      formula: "",
    }),
    "",
  );
});

test("sourceLine：无 months 且无 formula 不反推月数（即使金额能被月租整除）", () => {
  assert.equal(
    sourceLine({
      name: "甲",
      scheme: "natural_month",
      monthlyRent: 1000,
      months: 0,
      partialDays: 0,
      amount: 12000,
      formula: "",
    }),
    "",
  );
});

function contractWith(overrides) {
  return {
    id: "ctr_1",
    contract_no: "HT-2026-0001",
    year: 2026,
    title: "样例",
    status: "draft",
    amount: 12000,
    data: {},
    created_at: "2026-12-23T00:00:00Z",
    updated_at: "2026-12-23T00:00:00Z",
    ...overrides,
  };
}

test("contractAmountSource：手工合同或 assets 缺失/为空 → 空串", () => {
  assert.equal(contractAmountSource(contractWith({ pricing_mode: "manual" })), "");
  assert.equal(contractAmountSource(contractWith({ pricing_mode: "assets" })), "");
  assert.equal(
    contractAmountSource(contractWith({ pricing_mode: "assets", assets: [] })),
    "",
  );
  assert.equal(contractAmountSource(contractWith({})), "");
});

test("contractAmountSource：自然月整年（JSON 实际形状 partial_days 键缺席）仍得月租形式", () => {
  const link = {
    asset_id: "ast_1",
    position: 0,
    rent_scheme: "natural_month",
    monthly_rent: 1000,
    amount: 12000,
    asset_name: "幸福村 2 组 8 号",
    months: 12,
    formula: "12 个月 × 1,000.00",
  };
  assert.equal("partial_days" in link, false);
  assert.equal(
    contractAmountSource(contractWith({ pricing_mode: "assets", assets: [link] })),
    "幸福村 2 组 8 号 月租 1,000.00 × 12 个月 = ¥12,000.00",
  );
});

test("contractAmountSource：多资产逐条用「；」连接", () => {
  const contract = contractWith({
    pricing_mode: "assets",
    assets: [
      {
        asset_id: "ast_1",
        position: 0,
        rent_scheme: "natural_month",
        monthly_rent: 1000,
        amount: 12000,
        asset_name: "甲",
        months: 12,
        partial_days: 0,
        formula: "12 个月 × 1,000.00",
      },
      {
        asset_id: "ast_2",
        position: 1,
        rent_scheme: "natural_month",
        monthly_rent: 2500,
        amount: 30000,
        asset_name: "乙",
        months: 12,
        formula: "12 个月 × 2,500.00",
      },
    ],
  });
  assert.equal(
    contractAmountSource(contract),
    "甲 月租 1,000.00 × 12 个月 = ¥12,000.00；乙 月租 2,500.00 × 12 个月 = ¥30,000.00",
  );
});

test("contractAmountSource：残月/日租用服务端 formula 原文，asset_name 缺失回退 asset_id", () => {
  const residual = contractWith({
    pricing_mode: "assets",
    assets: [
      {
        asset_id: "ast_r",
        position: 0,
        rent_scheme: "natural_month",
        monthly_rent: 1000,
        amount: 12548.39,
        asset_name: "残月",
        months: 12,
        partial_days: 17,
        formula: "12 个月 × 1,000.00 + 17/31 × 1,000.00",
      },
    ],
  });
  assert.equal(
    contractAmountSource(residual),
    "残月 12 个月 × 1,000.00 + 17/31 × 1,000.00 = ¥12,548.39",
  );
  const daily = contractWith({
    pricing_mode: "assets",
    assets: [
      {
        asset_id: "ast_d",
        position: 0,
        rent_scheme: "daily_to_month",
        daily_rent: 150,
        amount: 54750,
        asset_name: "日租",
        partial_days: 365,
        formula: "365 天 × 150.00",
      },
    ],
  });
  assert.equal(contractAmountSource(daily), "日租 365 天 × 150.00 = ¥54,750.00");
  const fallbackName = contractWith({
    pricing_mode: "assets",
    assets: [
      {
        asset_id: "ast_x",
        position: 0,
        rent_scheme: "natural_month",
        monthly_rent: 1000,
        amount: 12000,
        months: 12,
        formula: "12 个月 × 1,000.00",
      },
    ],
  });
  assert.equal(
    contractAmountSource(fallbackName),
    "ast_x 月租 1,000.00 × 12 个月 = ¥12,000.00",
  );
});

test("contractAmountSource：无 months 且无 formula 不反推；amount 0 跳过；全无效返回空串", () => {
  const noInfer = contractWith({
    pricing_mode: "assets",
    assets: [
      {
        asset_id: "ast_1",
        position: 0,
        rent_scheme: "natural_month",
        monthly_rent: 1000,
        amount: 12000,
        asset_name: "甲",
      },
    ],
  });
  assert.equal(contractAmountSource(noInfer), "");
  const zeroAmount = contractWith({
    pricing_mode: "assets",
    assets: [
      {
        asset_id: "ast_1",
        position: 0,
        rent_scheme: "natural_month",
        monthly_rent: 1000,
        months: 12,
        formula: "12 个月 × 1,000.00",
      },
    ],
  });
  assert.equal(contractAmountSource(zeroAmount), "");
  const mixed = contractWith({
    pricing_mode: "assets",
    assets: [
      {
        asset_id: "ast_1",
        position: 0,
        rent_scheme: "natural_month",
        monthly_rent: 1000,
        amount: 12000,
        asset_name: "甲",
        months: 12,
        formula: "12 个月 × 1,000.00",
      },
      {
        asset_id: "ast_2",
        position: 1,
        rent_scheme: "daily_to_month",
        amount: 54750,
        asset_name: "乙",
        formula: "",
      },
    ],
  });
  assert.equal(
    contractAmountSource(mixed),
    "甲 月租 1,000.00 × 12 个月 = ¥12,000.00",
  );
  const allInvalid = contractWith({
    pricing_mode: "assets",
    assets: [
      {
        asset_id: "ast_1",
        position: 0,
        rent_scheme: "natural_month",
        monthly_rent: 0,
        amount: 0,
        asset_name: "甲",
      },
    ],
  });
  assert.equal(contractAmountSource(allInvalid), "");
});

test("amountSourceText / amountSourceSummary：预览项来源与多条连接", () => {
  const natural = {
    asset_id: "ast_1",
    asset_name: "幸福村 2 组 8 号",
    rent_scheme: "natural_month",
    monthly_rent: 1000,
    months: 12,
    partial_days: 0,
    amount: 12000,
    formula: "12 个月 × 1,000.00",
  };
  assert.equal(
    amountSourceText(natural),
    "幸福村 2 组 8 号 月租 1,000.00 × 12 个月 = ¥12,000.00",
  );
  assert.equal(
    amountSourceText({
      ...natural,
      asset_name: "残月",
      partial_days: 17,
      amount: 12548.39,
      formula: "12 个月 × 1,000.00 + 17/31 × 1,000.00",
    }),
    "残月 12 个月 × 1,000.00 + 17/31 × 1,000.00 = ¥12,548.39",
  );
  assert.equal(
    amountSourceText({
      asset_id: "ast_2",
      asset_name: "日租",
      rent_scheme: "daily_to_month",
      daily_rent: 150,
      months: 0,
      partial_days: 365,
      amount: 54750,
      formula: "365 天 × 150.00",
    }),
    "日租 365 天 × 150.00 = ¥54,750.00",
  );
  assert.equal(amountSourceText({ ...natural, amount: 0 }), "");
  assert.equal(amountSourceSummary([]), "");
  assert.equal(
    amountSourceSummary([
      natural,
      {
        asset_id: "ast_2",
        asset_name: "乙",
        rent_scheme: "natural_month",
        monthly_rent: 2500,
        months: 12,
        partial_days: 0,
        amount: 30000,
        formula: "12 个月 × 2,500.00",
      },
    ]),
    "幸福村 2 组 8 号 月租 1,000.00 × 12 个月 = ¥12,000.00；乙 月租 2,500.00 × 12 个月 = ¥30,000.00",
  );
});

function fieldOf(key, required, builtIn = false) {
  return {
    id: `fd_${key}`,
    entity: "contract",
    key,
    label: key,
    type: "text",
    required,
    in_ledger: true,
    in_template: true,
    built_in: builtIn,
    archived: false,
    sort_order: 0,
    created_at: "2026-11-22T00:00:00Z",
    updated_at: "2026-11-22T00:00:00Z",
  };
}

const FIELDS = [
  fieldOf("contract_no", true, true),
  fieldOf("year", true, true),
  fieldOf("title", true, true),
  fieldOf("party_b", true, true),
  fieldOf("type", false, true),
  fieldOf("amount", false, true),
  fieldOf("signed_on", false, true),
  fieldOf("status", false, true),
  fieldOf("lease_start", false, true),
  fieldOf("lease_end", false, true),
];

test("draftCompleteness：初始 1/3 · 3，随输入更新，contract_no 空不计入分母", () => {
  const initial = {
    contract_no: "",
    year: "2026",
    title: "",
    party_b: "",
    type: "",
    amount: "",
    signed_on: "",
    status: "草稿",
    lease_start: "2026-12-23",
    lease_end: "2027-12-22",
  };
  assert.equal(
    draftCompleteness(FIELDS, initial),
    "草稿完整度：必填 1/3 已填 · 3 项选填可后补",
  );
  assert.equal(
    draftCompleteness(FIELDS, { ...initial, title: "合同", party_b: "张三", amount: "12000" }),
    "草稿完整度：必填 3/3 已填 · 2 项选填可后补",
  );
  assert.equal(
    draftCompleteness(
      [fieldOf("contract_no", true, true), fieldOf("title", true, true)],
      { contract_no: "", title: "合同" },
    ),
    "草稿完整度：必填 1/1 已填 · 0 项选填可后补",
  );
});

test("optionalFieldNote：可选为空显示说明，填值或必填不显示", () => {
  const optionalField = fieldOf("type", false, true);
  const requiredField = fieldOf("title", true, true);
  assert.equal(optionalFieldNote(optionalField, ""), "非必填 / 可后补");
  assert.equal(optionalFieldNote(optionalField, "   "), "非必填 / 可后补");
  assert.equal(optionalFieldNote(optionalField, "住宅租赁"), "");
  assert.equal(optionalFieldNote(requiredField, ""), "");
});
