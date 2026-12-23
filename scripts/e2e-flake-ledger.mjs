#!/usr/bin/env node
// E2E flake 台账脚本：读 e2e-flake-report.json，把 flaky / first-attempt 失败
// 的用例写进 docs/e2e-flake-ledger.md，并可为 GitHub Step Summary 生成表。
//
// 用法：
//   node scripts/e2e-flake-ledger.mjs \
//     --report e2e/test-results/e2e-flake-report.json \
//     --ledger docs/e2e-flake-ledger.md
//   node scripts/e2e-flake-ledger.mjs --report ... --summary >> "$GITHUB_STEP_SUMMARY"

import { existsSync, readFileSync, writeFileSync } from "node:fs";
import path from "node:path";
import { pathToFileURL } from "node:url";

export const DEFAULT_REPORT_PATH = "e2e/test-results/e2e-flake-report.json";
export const DEFAULT_LEDGER_PATH = "docs/e2e-flake-ledger.md";
export const LEDGER_START = "<!-- e2e-flake-ledger:start -->";
export const LEDGER_END = "<!-- e2e-flake-ledger:end -->";
export const LEDGER_HEADER = [
  "| 日期 | Run | 用例（file:line） | 标题 | first attempt | attempts | final | 处置 |",
  "| --- | --- | --- | --- | --- | --- | --- | --- |",
].join("\n");

export function isFlakyTest(test) {
  return test.flaky === true;
}

export function summarizeReport(report) {
  const tests = Array.isArray(report?.tests) ? report.tests : [];
  const flaky = tests.filter(isFlakyTest).length;
  const firstAttemptFailed = tests.filter((test) => test.firstAttemptStatus !== "passed" && test.firstAttemptStatus !== "skipped").length;
  const finalFailed = tests.filter((test) => test.finalStatus !== "passed" && test.finalStatus !== "skipped").length;
  return { total: tests.length, flaky, firstAttemptFailed, finalFailed };
}

function shortTitle(test) {
  const pathParts = Array.isArray(test.titlePath) ? test.titlePath : [];
  return test.title || pathParts[pathParts.length - 1] || "";
}

function escapeCell(value) {
  return String(value ?? "").replaceAll("|", "\\|").replaceAll("\n", " ");
}

export function dispositionFor(test) {
  if (test.flaky) return "flaky：首轮失败、重试通过";
  if (test.finalStatus === "failed" || test.finalStatus === "timedOut") return "仍失败";
  if (test.firstAttemptStatus === "skipped" || test.finalStatus === "skipped") return "跳过";
  return "通过";
}

export function formatLedgerRows(report, { date = new Date().toISOString().slice(0, 10), run = "local" } = {}) {
  const tests = Array.isArray(report?.tests) ? report.tests : [];
  const interesting = tests.filter(
    (test) => test.flaky || (test.firstAttemptStatus !== "passed" && test.firstAttemptStatus !== "skipped"),
  );
  return interesting.map((test) => {
    const location = `${test.file}:${test.line ?? ""}`;
    return `| ${escapeCell(date)} | ${escapeCell(run)} | ${escapeCell(location)} | ${escapeCell(shortTitle(test))} | ${escapeCell(test.firstAttemptStatus)} | ${escapeCell(test.attempts)} | ${escapeCell(test.finalStatus)} | ${escapeCell(dispositionFor(test))} |`;
  });
}

export function formatFlakeSummary(report) {
  const s = summarizeReport(report);
  const lines = [
    "### E2E Flake 报告",
    "",
    `- 用例总数：${s.total}`,
    `- first attempt 失败：${s.firstAttemptFailed}`,
    `- flaky（first attempt 失败、retry 通过）：${s.flaky}`,
    `- 最终失败：${s.finalFailed}`,
    "",
    "| 用例（file:line） | 项目 | attempts | first attempt | final | flaky |",
    "| --- | --- | --- | --- | --- | --- |",
  ];
  const rows = (report?.tests ?? [])
    .filter((test) => test.flaky || (test.firstAttemptStatus !== "passed" && test.firstAttemptStatus !== "skipped"))
    .map(
      (test) =>
        `| ${escapeCell(`${test.file}:${test.line ?? ""}`)} | ${escapeCell(test.projectName ?? "")} | ${test.attempts ?? ""} | ${escapeCell(test.firstAttemptStatus ?? "")} | ${escapeCell(test.finalStatus ?? "")} | ${test.flaky ? "是" : "否"} |`,
    );
  lines.push(...(rows.length > 0 ? rows : ["| （无） | | | | | |"]));
  return `${lines.join("\n")}\n`;
}

export function appendLedgerRows(ledgerText, rows) {
  if (rows.length === 0) return ledgerText;
  const start = ledgerText.indexOf(LEDGER_START);
  const end = ledgerText.indexOf(LEDGER_END);
  if (start < 0 || end < 0 || end < start) {
    throw new Error("docs/e2e-flake-ledger.md 缺少 e2e-flake-ledger 标记块");
  }
  const block = ledgerText.slice(start + LEDGER_START.length, end);
  const existing = new Set(block.split(/\r?\n/).filter((line) => line.startsWith("| ") && !line.includes("---") && !line.includes("日期 | Run")));
  const fresh = rows.filter((row) => !existing.has(row));
  if (fresh.length === 0) return ledgerText;
  const insertAt = end - 1;
  // Insert before the (possibly absent) trailing newline ahead of the end marker.
  let prefix = ledgerText.slice(0, insertAt);
  if (!prefix.endsWith("\n")) prefix += "\n";
  const next = `${prefix}${fresh.join("\n")}\n${ledgerText.slice(insertAt)}`;
  return next;
}

export function parseArgs(argv) {
  const args = { report: DEFAULT_REPORT_PATH, ledger: DEFAULT_LEDGER_PATH, summary: false, date: undefined, run: "local" };
  for (let i = 0; i < argv.length; i += 1) {
    const arg = argv[i];
    if (arg === "--summary") args.summary = true;
    else if (arg === "--report") args.report = argv[++i];
    else if (arg === "--ledger") args.ledger = argv[++i];
    else if (arg === "--date") args.date = argv[++i];
    else if (arg === "--run") args.run = argv[++i];
    else if (arg === "--help" || arg === "-h") args.help = true;
    else throw new Error(`未知参数：${arg}`);
  }
  return args;
}

export function main(argv = process.argv.slice(2)) {
  const args = parseArgs(argv);
  if (args.help) {
    console.log("用法：node scripts/e2e-flake-ledger.mjs [--report PATH] [--ledger PATH] [--summary] [--date YYYY-MM-DD] [--run RUN_ID]");
    return 0;
  }
  if (!existsSync(args.report)) {
    console.log(`未找到 E2E flake 报告：${args.report}（跳过；先运行 E2E 才会生成）`);
    return 0;
  }
  const report = JSON.parse(readFileSync(args.report, "utf8"));
  if (report.schemaVersion !== 1) throw new Error(`不支持的 e2e flake 报告 schemaVersion：${report.schemaVersion}`);
  if (!Array.isArray(report.tests)) throw new Error("e2e flake 报告缺少 tests 数组");
  if (args.summary) {
    process.stdout.write(formatFlakeSummary(report));
    return 0;
  }
  const date = args.date ?? new Date().toISOString().slice(0, 10);
  const rows = formatLedgerRows(report, { date, run: args.run });
  if (!existsSync(args.ledger)) throw new Error(`ledger 不存在：${args.ledger}`);
  const before = readFileSync(args.ledger, "utf8");
  const after = appendLedgerRows(before, rows);
  if (after !== before) writeFileSync(args.ledger, after, "utf8");
  console.log(`E2E flake 台账已更新：${args.ledger}（新增 ${rows.length} 行候选，实际去重后写入）`);
  return 0;
}

const isMain = process.argv[1] && pathToFileURL(path.resolve(process.argv[1])).href === import.meta.url;
if (isMain) {
  try {
    process.exitCode = main();
  } catch (error) {
    console.error("e2e-flake-ledger 失败：", error?.stack || error);
    process.exitCode = 1;
  }
}
