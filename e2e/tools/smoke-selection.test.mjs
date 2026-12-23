import test from "node:test";
import assert from "node:assert/strict";
import { spawnSync } from "node:child_process";
import { existsSync } from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";

import {
  MAX_SMOKE_TESTS,
  assertSmokeBudget,
  escapeRegExp,
  fileScopedTitleRegex,
  grepFilePattern,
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

test("grepFilePattern 归一 tests/ 前缀并转义正则元字符", () => {
  assert.equal(escapeRegExp("a.b[c]"), "a\\.b\\[c\\]");
  assert.equal(grepFilePattern("tests/sub/x.spec.ts"), "sub/x\\.spec\\.ts");
  assert.equal(grepFilePattern("./tests/a.spec.ts"), "a\\.spec\\.ts");
});

test("fileScopedTitleRegex 按文件与标题限定，不波及其他文件", () => {
  const re = fileScopedTitleRegex("tests/a.spec.ts", "工作台首页");
  assert.ok(re.test("webkit a.spec.ts 工作台首页 @smoke"));
  assert.ok(re.test("webkit a.spec.ts 场景 工作台首页 列表 @smoke"));
  assert.ok(!re.test("webkit workbench-home.spec.ts 工作台首页 @smoke"));
  assert.ok(!re.test("webkit b.spec.ts 工作台首页 @smoke"));
});

test("smokeSelectionConfig 带 quarantine regex（文件级）", () => {
  const config = smokeSelectionConfig();
  assert.ok(config.testMatch.includes("**/contract-flow.spec.ts"));
  assert.ok(
    config.grepInvert.some((re) =>
      re.test("webkit asset-rent-schemes.spec.ts 表单切换、台账摘要、合同自动计价与缺金额拦截 @smoke"),
    ),
  );
  assert.ok(
    !config.grepInvert.some((re) =>
      re.test("webkit workbench-home.spec.ts 表单切换、台账摘要、合同自动计价与缺金额拦截 @smoke"),
    ),
  );
});

test("smokeSelectionConfig 的 quarantine 排除不波及其他文件的同词标题", () => {
  const quarantine = parseQuarantine("tests/asset-rent-schemes.spec.ts | 工作台首页 | 临时 | te-dknqz\n");
  const config = smokeSelectionConfig(loadSmokeList(), quarantine);
  assert.ok(
    config.grepInvert.some((re) =>
      re.test("webkit asset-rent-schemes.spec.ts 工作台首页 @smoke 某个用例"),
    ),
  );
  assert.ok(
    !config.grepInvert.some((re) =>
      re.test("webkit workbench-home.spec.ts 工作台首页 @smoke 默认落地工作台：业务组首位、两个主按钮、核心数字对 summary、待办点击"),
    ),
  );
});

test("smokeSelectionConfig 的 grep 按文件限定并纳入条目 titleRegex", () => {
  const list = loadSmokeList();
  const config = smokeSelectionConfig();
  assert.ok(
    config.grep.test(
      " webkit contract-flow.spec.ts 场景 A：合同主流程 @smoke 导入模板 → 新建字段 → 新建三方档案 → 三方选合同 → 预检 → 生成并下载 PDF",
    ),
  );
  assert.ok(!config.grep.test(" webkit contract-flow.spec.ts 场景 A：合同主流程 没有标签"));
  assert.ok(!config.grep.test(" webkit not-listed.spec.ts 场景 A：合同主流程 @smoke 某标题"));
  assert.equal(list.entries.some((entry) => entry.titleRegex !== undefined), false);

  const withTitle = smokeSelectionConfig({
    schemaVersion: 1,
    entries: [{ file: "tests/workbench-home.spec.ts", titleRegex: "默认落地工作台" }],
  }, []);
  assert.ok(
    withTitle.grep.test(
      " webkit workbench-home.spec.ts 工作台首页 @smoke 默认落地工作台：业务组首位、两个主按钮、核心数字对 summary、待办点击",
    ),
  );
  assert.ok(
    !withTitle.grep.test(
      " webkit workbench-home.spec.ts 工作台首页 @smoke 空数据：全新目录先进新手引导，工作台显示起步指引",
    ),
  );
  assert.ok(!withTitle.grep.test(" webkit contract-flow.spec.ts 场景 A：合同主流程 @smoke 默认落地工作台"));
});

test("assertSmokeBudget 超过 MAX_SMOKE_TESTS 时抛中文错误", () => {
  assert.doesNotThrow(() => assertSmokeBudget(MAX_SMOKE_TESTS));
  assert.throws(() => assertSmokeBudget(MAX_SMOKE_TESTS + 1), /核心冒烟用例数 11 超过预算 10/);
});

test("Playwright 实际列出的核心冒烟用例数 ≤ MAX_SMOKE_TESTS", () => {
  const e2eDir = fileURLToPath(new URL("..", import.meta.url));
  assert.ok(
    existsSync(path.join(e2eDir, "node_modules", "@playwright", "test")),
    "未找到 e2e/node_modules/@playwright/test，请先在 e2e 目录执行 npm ci",
  );
  const result = spawnSync(
    "npx",
    ["playwright", "test", "--config", "playwright.smoke.config.ts", "--list", "--reporter=json"],
    { cwd: e2eDir, encoding: "utf8", timeout: 120_000, shell: process.platform === "win32" },
  );
  assert.equal(result.status, 0, result.stderr || result.stdout);
  const report = JSON.parse(result.stdout);
  let count = 0;
  const walk = (suite) => {
    count += (suite.specs ?? []).length;
    for (const child of suite.suites ?? []) walk(child);
  };
  for (const suite of report.suites ?? []) walk(suite);
  assert.ok(count > 0, "Playwright 没有列出任何核心冒烟用例");
  assert.ok(count <= MAX_SMOKE_TESTS, `核心冒烟用例数 ${count} 超过预算 ${MAX_SMOKE_TESTS}`);
  assert.equal(count, 8);
});
