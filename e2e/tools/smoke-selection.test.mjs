import test from "node:test";
import assert from "node:assert/strict";

import {
  loadSmokeList,
  parseSmokeList,
  selectSmokeTests,
  smokeEntryMatches,
  smokeSelectionConfig,
} from "../tests/support/smoke-selection.ts";
import { parseQuarantine } from "../tests/support/quarantine.ts";

const QUARANTINE = parseQuarantine(
  "tests/a.spec.ts | flaky one | 7 天 2 次 | te-1\n",
);

test("smoke.list.json 白名单可读且条目数/文件在预算内", () => {
  const list = loadSmokeList();
  assert.equal(list.schemaVersion, 1);
  assert.ok(list.entries.length > 0 && list.entries.length <= 10);
  assert.ok(list.entries.some((entry) => entry.file === "tests/contract-flow.spec.ts"));
});

test("parseSmokeList 拒绝 schemaVersion 错误或空 entries", () => {
  assert.throws(() => parseSmokeList(JSON.stringify({ schemaVersion: 2, entries: [] })));
  assert.throws(() => parseSmokeList(JSON.stringify({ schemaVersion: 1, entries: [] })));
});

test("smokeEntryMatches 支持 file 与 titleRegex", () => {
  assert.equal(smokeEntryMatches({ file: "tests/a.spec.ts" }, "tests/a.spec.ts", "任意标题"), true);
  assert.equal(
    smokeEntryMatches({ file: "tests/a.spec.ts", titleRegex: "^核心" }, "tests/a.spec.ts", "核心流程"),
    true,
  );
  assert.equal(
    smokeEntryMatches({ file: "tests/a.spec.ts", titleRegex: "^核心" }, "tests/a.spec.ts", "其他"),
    false,
  );
  assert.equal(smokeEntryMatches({ file: "tests/a.spec.ts" }, "tests/b.spec.ts", "任意"), false);
});

test("selectSmokeTests 应用白名单并排除 quarantine 命中", () => {
  const list = { schemaVersion: 1, entries: [{ file: "tests/a.spec.ts" }] };
  const picked = selectSmokeTests(
    [
      { file: "tests/a.spec.ts", title: "flaky one" },
      { file: "tests/a.spec.ts", title: "good one" },
      { file: "tests/b.spec.ts", title: "not listed" },
    ],
    list,
    QUARANTINE,
  );
  assert.deepEqual(picked.map((item) => item.title), ["good one"]);
});

test("smokeSelectionConfig 带 quarantine regex", () => {
  const config = smokeSelectionConfig();
  assert.ok(config.testMatch.includes("**/contract-flow.spec.ts"));
  assert.equal(String(config.grep), "/@smoke/");
  assert.ok(config.grepInvert.some((re) => re.test("表单切换、台账摘要、合同自动计价与缺金额拦截")));
});
