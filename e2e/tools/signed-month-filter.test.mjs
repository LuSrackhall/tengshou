// 合同台账签订月份筛选纯函数单测（issue #262）：Node 24 `node --test`，
// 零第三方依赖、纯内存、确定性、毫秒级；不启动浏览器/服务、不监听端口、
// 不发起网络请求（CI `e2e` 与 `business-acceptance` job 的 `npm run test:tools`
// 为 PR/main blocking 门禁）。直接 import 前端唯一事实源 signedMonth.ts。
import test from "node:test";
import assert from "node:assert/strict";

import {
  deriveSignedMonthOptions,
  normalizeSignedMonth,
  signedMonthLabel,
} from "../../frontend/src/components/contracts/signedMonth.ts";

const make = (signed_on) => ({ signed_on });

test("normalizeSignedMonth 只接受严格 YYYY-MM（月份 01-12）", () => {
  assert.equal(normalizeSignedMonth("2026-11"), "2026-11");
  assert.equal(normalizeSignedMonth(" 2026-11 "), "2026-11");
  assert.equal(normalizeSignedMonth("2025-01"), "2025-01");
  assert.equal(normalizeSignedMonth("2026-12"), "2026-12");
  for (const raw of ["", "   ", undefined, null, "2026-13", "2026-00", "2026-1", "2026-11-22", "2026/11", "abc"]) {
    assert.equal(normalizeSignedMonth(raw), "", `raw=${String(raw)}`);
  }
});

test("signedMonthLabel 输出「YYYY 年 M 月」，非法输入返回空串", () => {
  assert.equal(signedMonthLabel("2026-11"), "2026 年 11 月");
  assert.equal(signedMonthLabel("2025-01"), "2025 年 1 月");
  assert.equal(signedMonthLabel("2026-12"), "2026 年 12 月");
  assert.equal(signedMonthLabel(""), "");
  assert.equal(signedMonthLabel(undefined), "");
  assert.equal(signedMonthLabel("2026-13"), "");
  assert.equal(signedMonthLabel("abc"), "");
});

test("deriveSignedMonthOptions B-1：乱序去重并按月份严格降序（输入无 2026-12）", () => {
  const options = deriveSignedMonthOptions([
    make("2026-11-22"),
    make("2025-01-05"),
    make("2026-11-03"),
    make("2025-12-31"),
  ]);
  assert.deepEqual(options, [
    { value: "2026-11", label: "2026 年 11 月" },
    { value: "2025-12", label: "2025 年 12 月" },
    { value: "2025-01", label: "2025 年 1 月" },
  ]);
});

test("deriveSignedMonthOptions B-2：12 月与跨年降序边界", () => {
  const options = deriveSignedMonthOptions([
    make("2025-12-31"),
    make("2026-12-31"),
    make("2026-12-01"),
    make("2027-01-01"),
  ]);
  assert.deepEqual(options, [
    { value: "2027-01", label: "2027 年 1 月" },
    { value: "2026-12", label: "2026 年 12 月" },
    { value: "2025-12", label: "2025 年 12 月" },
  ]);
});

test("deriveSignedMonthOptions 忽略非法或缺失 signed_on，空数组返回空数组", () => {
  assert.deepEqual(deriveSignedMonthOptions([]), []);
  assert.deepEqual(
    deriveSignedMonthOptions([
      make(""),
      make(undefined),
      {},
      make("2026/11/22"),
      make("2026-13-01"),
      make("2026-11abc"),
      make("abc"),
    ]),
    [],
  );
  // 混入非法项不影响合法月份的去重降序结果。
  assert.deepEqual(
    deriveSignedMonthOptions([
      make("2026/11/22"),
      make("2026-11-22"),
      make("2026-11abc"),
      make("2025-01-05"),
    ]),
    [
      { value: "2026-11", label: "2026 年 11 月" },
      { value: "2025-01", label: "2025 年 1 月" },
    ],
  );
});
