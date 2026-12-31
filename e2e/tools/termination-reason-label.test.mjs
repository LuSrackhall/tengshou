// 终止原因中文标签口径单测（issue #273 / PR-272-M1）：Node 24 `node --test`，
// 无第三方依赖、无浏览器/网络；直接 import 前端唯一事实源 ui/format.ts
// （仅 import type），锁定与后端 service.TerminationReasonLabel 同口径的映射。
import test from "node:test";
import assert from "node:assert/strict";

import { terminationReasonLabel } from "../../frontend/src/ui/format.ts";

test("终止原因枚举映射为中文标签（与 service.TerminationReasonLabel 同口径）", () => {
  assert.equal(terminationReasonLabel("early"), "提前退租");
  assert.equal(terminationReasonLabel("void"), "作废");
  assert.equal(terminationReasonLabel("renewal"), "续签");
  assert.equal(terminationReasonLabel("other"), "其他");
});

test("终止原因未知或空值回退为 —（模板另有 v-if 空值守卫）", () => {
  assert.equal(terminationReasonLabel(undefined), "—");
  assert.equal(terminationReasonLabel(""), "—");
  assert.equal(terminationReasonLabel("unknown"), "—");
});
