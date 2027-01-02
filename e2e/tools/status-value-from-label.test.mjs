// 编辑弹窗头部状态徽标反向映射单测（issue #263）：Node 24 node --test 直接 import format.ts（仅 import type）。
import test from "node:test";
import assert from "node:assert/strict";
import { statusLabel, statusValueFromLabel } from "../../frontend/src/ui/format.ts";

test("statusValueFromLabel 四态中文标签映射正确", () => {
  assert.equal(statusValueFromLabel("草稿"), "draft");
  assert.equal(statusValueFromLabel("生效"), "active");
  assert.equal(statusValueFromLabel("已终止"), "terminated");
  assert.equal(statusValueFromLabel("归档"), "archived");
});

test("statusValueFromLabel 对空串与未知标签回落 draft", () => {
  assert.equal(statusValueFromLabel(""), "draft");
  assert.equal(statusValueFromLabel("未知"), "draft");
});

test("statusValueFromLabel 与 statusLabel 往返一致且 statusLabel 行为未被改动", () => {
  for (const label of ["草稿", "生效", "已终止", "归档"]) {
    assert.equal(statusLabel(statusValueFromLabel(label)), label);
  }
  assert.equal(statusLabel("draft"), "草稿");
  assert.equal(statusLabel("active"), "生效");
  assert.equal(statusLabel("terminated"), "已终止");
  assert.equal(statusLabel("archived"), "归档");
});
