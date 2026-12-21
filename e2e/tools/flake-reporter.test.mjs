import test from "node:test";
import assert from "node:assert/strict";
import { spawnSync } from "node:child_process";
import { existsSync, mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import path from "node:path";
import { fileURLToPath } from "node:url";

import FlakeReporter, {
  FLAKE_REPORT_SCHEMA_VERSION,
  buildFlakeReport,
  flakeReportBaseDir,
  resolveFlakeOutputPath,
  writeFlakeReport,
} from "../tests/support/flake-reporter.ts";

function makeTest({
  id = "t-1",
  file = "/tmp/e2e/tests/sample.spec.ts",
  line = 1,
  title = "用例",
  titlePath = ["描述", title],
  projectName = "webkit",
} = {}) {
  return {
    id,
    title,
    location: { file, line, column: 1 },
    titlePath: () => titlePath,
    parent: { project: () => ({ name: projectName }) },
  };
}

test("buildFlakeReport 的 flaky 判定、attempts、status 与 durationMs", () => {
  const baseDir = "/tmp/e2e";
  const report = buildFlakeReport(
    [
      { test: makeTest({ title: "flaky 用例" }), statuses: ["failed", "passed"], durations: [100, 200] },
      { test: makeTest({ title: "一次通过" }), statuses: ["passed"], durations: [50] },
      { test: makeTest({ title: "两次失败" }), statuses: ["failed", "failed"], durations: [1, 2] },
    ],
    baseDir,
    "2026-12-21T00:00:00.000Z",
  );
  assert.equal(report.schemaVersion, FLAKE_REPORT_SCHEMA_VERSION);
  assert.equal(report.generatedAt, "2026-12-21T00:00:00.000Z");
  const byTitle = Object.fromEntries(report.tests.map((item) => [item.title, item]));
  assert.deepEqual(
    {
      attempts: byTitle["flaky 用例"].attempts,
      firstAttemptStatus: byTitle["flaky 用例"].firstAttemptStatus,
      finalStatus: byTitle["flaky 用例"].finalStatus,
      flaky: byTitle["flaky 用例"].flaky,
      durationMs: byTitle["flaky 用例"].durationMs,
    },
    { attempts: 2, firstAttemptStatus: "failed", finalStatus: "passed", flaky: true, durationMs: 300 },
  );
  assert.equal(byTitle["一次通过"].attempts, 1);
  assert.equal(byTitle["一次通过"].flaky, false);
  assert.equal(byTitle["两次失败"].flaky, false);
  assert.equal(byTitle["两次失败"].finalStatus, "failed");
});

test("buildFlakeReport 以 baseDir 归一 file，按 file+line 排序并过滤空 titlePath", () => {
  const baseDir = "/tmp/e2e";
  const report = buildFlakeReport(
    [
      { test: makeTest({ file: "/tmp/e2e/tests/z.spec.ts", line: 2, titlePath: ["", "z.spec.ts", "", "z"] }), statuses: ["passed"], durations: [1] },
      { test: makeTest({ file: "/tmp/e2e/tests/a.spec.ts", line: 20, titlePath: ["a.spec.ts", "描述", "用例"] }), statuses: ["passed"], durations: [1] },
      { test: makeTest({ file: "/tmp/e2e/tests/a.spec.ts", line: 5, titlePath: ["a.spec.ts", "描述", "用例"] }), statuses: ["passed"], durations: [1] },
    ],
    baseDir,
  );
  assert.deepEqual(
    report.tests.map((item) => `${item.file}:${item.line}`),
    ["tests/a.spec.ts:5", "tests/a.spec.ts:20", "tests/z.spec.ts:2"],
  );
  assert.deepEqual(report.tests[2].titlePath, ["z.spec.ts", "z"]);
  assert.equal(report.tests[0].projectName, "webkit");
});

test("writeFlakeReport 创建不存在的父目录并写入带末尾换行的 JSON", () => {
  const dir = mkdtempSync(path.join(tmpdir(), "flake-write-"));
  try {
    const outputPath = path.join(dir, "nested", "report.json");
    const report = { schemaVersion: 1, generatedAt: "x", tests: [] };
    writeFlakeReport(report, outputPath);
    const raw = readFileSync(outputPath, "utf8");
    assert.ok(raw.endsWith("\n"));
    assert.deepEqual(JSON.parse(raw), report);
  } finally {
    rmSync(dir, { recursive: true, force: true });
  }
});

test("flakeReportBaseDir 与 resolveFlakeOutputPath 以 configFile 的 dirname 为基准", () => {
  const config = { rootDir: "/x/e2e/tests", configFile: "/x/e2e/playwright.config.ts" };
  assert.equal(flakeReportBaseDir(config), path.dirname(config.configFile));
  assert.equal(flakeReportBaseDir({ rootDir: "/x/e2e/tests" }), "/x/e2e/tests");
  assert.equal(
    resolveFlakeOutputPath("test-results/e2e-flake-report.json", config),
    path.resolve("/x/e2e", "test-results", "e2e-flake-report.json"),
  );
  assert.equal(resolveFlakeOutputPath("/abs/report.json", config), "/abs/report.json");
});

test("FlakeReporter 将相对 outputFile 写到 configFile 所在目录的 e2e/test-results", () => {
  const dir = mkdtempSync(path.join(tmpdir(), "flake-reporter-"));
  try {
    const e2eDir = path.join(dir, "e2e");
    mkdirSync(path.join(e2eDir, "tests"), { recursive: true });
    const configFile = path.join(e2eDir, "playwright.config.ts");
    writeFileSync(configFile, "");
    const reporter = new FlakeReporter({ outputFile: "test-results/e2e-flake-report.json" });
    reporter.onBegin({ rootDir: path.join(e2eDir, "tests"), configFile });
    const t = makeTest({
      id: "a1",
      file: path.join(e2eDir, "tests", "a.spec.ts"),
      line: 7,
      title: "用例",
    });
    reporter.onTestEnd(t, { status: "failed", duration: 111 });
    reporter.onTestEnd(t, { status: "passed", duration: 222 });
    reporter.onEnd();

    const reportPath = path.join(e2eDir, "test-results", "e2e-flake-report.json");
    assert.ok(existsSync(reportPath), "报告应落在 e2e/test-results/e2e-flake-report.json");
    assert.ok(!existsSync(path.join(e2eDir, "tests", "test-results")), "不应写到 e2e/tests/test-results");
    const report = JSON.parse(readFileSync(reportPath, "utf8"));
    assert.equal(report.schemaVersion, 1);
    assert.equal(report.tests[0].file, "tests/a.spec.ts");
    assert.equal(report.tests[0].attempts, 2);
    assert.equal(report.tests[0].flaky, true);
    assert.equal(report.tests[0].durationMs, 333);
  } finally {
    rmSync(dir, { recursive: true, force: true });
  }
});

test("FlakeReporter 的绝对 outputFile 原样使用", () => {
  const dir = mkdtempSync(path.join(tmpdir(), "flake-abs-"));
  try {
    const outputFile = path.join(dir, "custom", "report.json");
    const reporter = new FlakeReporter({ outputFile });
    reporter.onBegin({ rootDir: path.join(dir, "tests"), configFile: path.join(dir, "playwright.config.ts") });
    reporter.onTestEnd(makeTest({ id: "abs1", file: path.join(dir, "tests", "a.spec.ts") }), { status: "passed", duration: 5 });
    reporter.onEnd();
    assert.ok(existsSync(outputFile));
  } finally {
    rmSync(dir, { recursive: true, force: true });
  }
});

test("Playwright --list 后 flake 报告落在 e2e/test-results/e2e-flake-report.json 且不在 e2e/tests/test-results", () => {
  const e2eDir = fileURLToPath(new URL("..", import.meta.url));
  assert.ok(
    existsSync(path.join(e2eDir, "node_modules", "@playwright", "test")),
    "未找到 e2e/node_modules/@playwright/test，请先在 e2e 目录执行 npm ci",
  );
  const result = spawnSync(
    "npx",
    ["playwright", "test", "--config", "playwright.smoke.config.ts", "--list"],
    { cwd: e2eDir, encoding: "utf8", timeout: 120_000, shell: process.platform === "win32" },
  );
  assert.equal(result.status, 0, result.stderr || result.stdout);
  const reportPath = path.join(e2eDir, "test-results", "e2e-flake-report.json");
  assert.ok(existsSync(reportPath), "e2e/test-results/e2e-flake-report.json 应存在");
  const report = JSON.parse(readFileSync(reportPath, "utf8"));
  assert.equal(report.schemaVersion, 1);
  assert.ok(Array.isArray(report.tests));
  assert.ok(!existsSync(path.join(e2eDir, "tests", "test-results")));
});
