// settlementConclusionText 纯函数单测（issue #209 / plan §4(c) 步骤 7）：
// 三分支与判定优先顺序。Node --test 直接 import 前端 TS 纯函数（仅 import type）。
import test from "node:test";
import assert from "node:assert/strict";
import { registerHooks } from "node:module";

// settlement.ts 的 amountText 是前端打包器习惯的无扩展名相对 import，
// Node ESM 不认；这里只在解析失败时补 .ts 后缀（不影响生产构建）。
registerHooks({
  resolve(specifier, context, nextResolve) {
    try {
      return nextResolve(specifier, context);
    } catch (error) {
      if (error?.code === "ERR_MODULE_NOT_FOUND" && specifier.startsWith(".")) {
        return nextResolve(`${specifier}.ts`, context);
      }
      throw error;
    }
  },
});

const { settlementConclusionText } = await import(
  "../../frontend/src/components/contracts/settlement.ts"
);

const base = {
  contract_id: "ctr_1",
  contract_no: "HT-1",
  terminated_on: "2026-01-20",
  contract_amount: 1000,
  receivable: 1000,
  received: 500,
  outstanding: 500,
  refund_due: 0,
  deposit_received: 3100,
  settled: false,
};

test("settlementConclusionText：应补缴分支与完整文案", () => {
  assert.equal(
    settlementConclusionText(base),
    "应收 ¥1,000.00，已收（租金净额）¥500.00，应补缴 ¥500.00，押金已收（参考）¥3,100.00；押金单独统计、不并入应收，退还请到收款区块开退款收据",
  );
});

test("settlementConclusionText：应退分支", () => {
  const text = settlementConclusionText({
    ...base,
    received: 1200,
    outstanding: 0,
    refund_due: 200,
  });
  assert.match(text, /应退 ¥200\.00/);
  assert.doesNotMatch(text, /应补缴/);
});

test("settlementConclusionText：已结清分支", () => {
  const text = settlementConclusionText({
    ...base,
    received: 1000,
    outstanding: 0,
    refund_due: 0,
    settled: true,
  });
  assert.match(text, /，已结清，/);
});

test("settlementConclusionText：outstanding 优先于 refund_due，否则已结清", () => {
  const both = settlementConclusionText({ ...base, outstanding: 1, refund_due: 1 });
  assert.match(both, /应补缴 ¥1\.00/);
  assert.doesNotMatch(both, /应退/);
  const none = settlementConclusionText({ ...base, outstanding: 0, refund_due: 0 });
  assert.match(none, /，已结清，/);
});
