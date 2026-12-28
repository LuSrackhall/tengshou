// 续签差异纯函数单测（issue #193 / plan §5）：Node `node --test`，
// 无浏览器/网络依赖，直接 import 仅 import type 依赖的 renewalDiff.ts。
import test from "node:test";
import assert from "node:assert/strict";

import {
  renewalDiffBaseline,
  renewalDiffItems,
  renewalDiffPrompt,
} from "../../frontend/src/components/contracts/renewalDiff.ts";

function draft(overrides = {}) {
  const base = {
    source: {
      id: "ctr_src",
      contract_no: "HT-2025-0001",
      title: "房屋租赁合同（2025 年）",
      year: 2025,
      status: "active",
      lease_start: "2025-01-10",
      lease_end: "2025-12-31",
      pricing_mode: "assets",
      amount: 1000,
      deposit: 500,
      assets: [{ asset_id: "ast_a" }, { asset_id: "ast_b" }],
    },
    input: {
      year: 2026,
      title: "房屋租赁合同（2026 年）",
      lease_start: "2026-01-10",
      lease_end: "2026-12-31",
      amount: 0,
      deposit: 500,
      assets: [{ asset_id: "ast_a" }, { asset_id: "ast_b" }],
      asset_id: "ast_a",
      status: "draft",
    },
    reused: ["title"],
  };
  return {
    ...base,
    ...overrides,
    source: { ...base.source, ...(overrides.source ?? {}) },
    input: { ...base.input, ...(overrides.input ?? {}) },
  };
}

function snapshot(d, overrides = {}) {
  const baseline = renewalDiffBaseline(d);
  return { ...baseline, ...overrides };
}

test("固有平移后五项全同返回空差异", () => {
  const d = draft();
  assert.deepEqual(renewalDiffItems(d, snapshot(d)), []);
  // 金额基线取来源实际金额，而非 assets 预填的 input.amount=0。
  assert.equal(renewalDiffBaseline(d).amount, 1000);
});

test("金额两位小数容差（含浮点误差）与实质变化", () => {
  const d = draft();
  assert.deepEqual(
    renewalDiffItems(d, snapshot(d, { amount: 1000.004 })),
    [],
  );
  const diff = renewalDiffItems(d, snapshot(d, { amount: 11709.68 }));
  assert.equal(diff.length, 1);
  assert.equal(diff[0].key, "amount");
  assert.equal(diff[0].before, "¥1000.00");
  assert.equal(diff[0].after, "¥11709.68");
});

test("标题主体与年度偏离均被列出（含改回来源旧年度）", () => {
  const d = draft();
  const body = renewalDiffItems(d, snapshot(d, { title: "变更名称（2026 年）" }));
  assert.equal(body.length, 1);
  assert.equal(body[0].key, "title");
  assert.equal(body[0].before, "房屋租赁合同（2026 年）（2026）");
  assert.equal(body[0].after, "变更名称（2026 年）（2026）");

  const year = renewalDiffItems(d, snapshot(d, { year: 2025 }));
  assert.equal(year.length, 1);
  assert.equal(year[0].key, "title");
  assert.equal(year[0].after, "房屋租赁合同（2026 年）（2025）");

  const old = renewalDiffItems(
    draft({ input: { title: "房屋租赁合同（2025 年）", year: 2026 } }),
    snapshot(draft({ input: { title: "房屋租赁合同（2025 年）", year: 2026 } }), {
      title: "房屋租赁合同（2026 年）",
      year: 2026,
    }),
  );
  assert.equal(old.length, 1);
  assert.equal(old[0].key, "title");
});

test("租期起止任一变化、押金变化", () => {
  const d = draft();
  const start = renewalDiffItems(d, snapshot(d, { lease_start: "2026-02-01" }));
  assert.equal(start.length, 1);
  assert.equal(start[0].key, "lease");
  assert.equal(start[0].after, "2026-02-01 ~ 2026-12-31");

  const end = renewalDiffItems(d, snapshot(d, { lease_end: "2027-01-31" }));
  assert.equal(end.length, 1);
  assert.equal(end[0].key, "lease");
  assert.equal(end[0].after, "2026-01-10 ~ 2027-01-31");

  const deposit = renewalDiffItems(d, snapshot(d, { deposit: 1000 }));
  assert.equal(deposit.length, 1);
  assert.equal(deposit[0].key, "deposit");
  assert.equal(deposit[0].after, "¥1000.00");
});

test("资产顺序敏感与空列表兜底", () => {
  const d = draft();
  const reordered = renewalDiffItems(d, snapshot(d, { assetIDs: ["ast_b", "ast_a"] }));
  assert.equal(reordered.length, 1);
  assert.equal(reordered[0].key, "assets");
  assert.equal(reordered[0].before, "ast_a、ast_b");
  assert.equal(reordered[0].after, "ast_b、ast_a");

  const empty = draft({
    source: { assets: undefined },
    input: { assets: undefined, asset_id: "" },
  });
  assert.deepEqual(renewalDiffBaseline(empty).assetIDs, []);
  assert.deepEqual(renewalDiffItems(empty, snapshot(empty)), []);

  const fromSource = draft({
    source: { assets: [{ asset_id: "ast_a" }] },
    input: { assets: undefined, asset_id: "" },
  });
  assert.deepEqual(renewalDiffBaseline(fromSource).assetIDs, ["ast_a"]);
});

test("中文确认文案含来源编号与变化项", () => {
  const d = draft();
  const diff = renewalDiffItems(d, snapshot(d, { amount: 2000, deposit: 800 }));
  const prompt = renewalDiffPrompt(d.source.contract_no, diff);
  assert.ok(prompt.includes("HT-2025-0001"));
  assert.ok(prompt.includes("合同金额：¥1000.00 → ¥2000.00"));
  assert.ok(prompt.includes("押金：¥500.00 → ¥800.00"));
  assert.ok(prompt.includes("确认按以上内容保存新合同吗？"));
  assert.ok(!prompt.includes("金额计算错误"));
});
