import test from "node:test";
import assert from "node:assert/strict";
import { mkdtemp, readFile, rm, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import path from "node:path";

import {
  LEDGER_END,
  LEDGER_START,
  appendLedgerRows,
  formatFlakeSummary,
  formatLedgerRows,
  main,
  parseArgs,
  summarizeReport,
} from "../../scripts/e2e-flake-ledger.mjs";

function reportWith(tests) {
  return { schemaVersion: 1, generatedAt: "2026-12-21T00:00:00.000Z", tests };
}

const flakyTest = {
  file: "tests/receipt-pdf.spec.ts",
  titlePath: ["收据三联 PDF 文件层断言", "真实生成 PDF 并校验正常 / 作废 / 退款收据三联内容"],
  title: "真实生成 PDF 并校验正常 / 作废 / 退款收据三联内容",
  projectName: "chromium",
  line: 182,
  attempts: 2,
  firstAttemptStatus: "failed",
  finalStatus: "passed",
  flaky: true,
  durationMs: 1000,
};

const passTest = {
  ...flakyTest,
  file: "tests/contract-flow.spec.ts",
  line: 14,
  attempts: 1,
  firstAttemptStatus: "passed",
  finalStatus: "passed",
  flaky: false,
};

test("summarizeReport 统计 total / flaky / firstAttemptFailed", () => {
  const summary = summarizeReport(reportWith([flakyTest, passTest]));
  assert.equal(summary.total, 2);
  assert.equal(summary.flaky, 1);
  assert.equal(summary.firstAttemptFailed, 1);
  assert.equal(summary.finalFailed, 0);
});

test("formatLedgerRows 只写 flaky 或 first attempt 失败的行，带 file:line 与处置", () => {
  const rows = formatLedgerRows(reportWith([flakyTest, passTest]), { date: "2026-12-21", run: "123" });
  assert.equal(rows.length, 1);
  assert.match(rows[0], /2026-12-21/);
  assert.match(rows[0], /tests\/receipt-pdf\.spec\.ts:182/);
  assert.match(rows[0], /\| failed \| 2 \| passed \| flaky/);
});

test("first attempt fail 后 retry passed 才是 flaky；first attempt pass 不算", () => {
  assert.equal(flakyTest.flaky, true);
  assert.equal(passTest.flaky, false);
  const summary = formatFlakeSummary(reportWith([flakyTest, passTest]));
  assert.match(summary, /flaky（first attempt 失败、retry 通过）：1/);
  assert.match(summary, /tests\/receipt-pdf\.spec\.ts:182/);
  assert.doesNotMatch(summary, /tests\/contract-flow\.spec\.ts:14 \|/);
});

test("appendLedgerRows 在标记块内追加且幂等（重复调用不重复）", () => {
  const base = `# ledger\n\n${LEDGER_START}\n| 日期 | Run | 用例（file:line） | 标题 | first attempt | attempts | final | 处置 |\n| --- | --- | --- | --- | --- | --- | --- | --- |\n${LEDGER_END}\n`;
  const rows = formatLedgerRows(reportWith([flakyTest]), { date: "2026-12-21", run: "123" });
  const once = appendLedgerRows(base, rows);
  assert.ok(once.includes("tests/receipt-pdf.spec.ts:182"));
  assert.equal(appendLedgerRows(once, rows), once);
});

test("main 对不存在的 report 优雅提示并返回 0", async () => {
  const dir = await mkdtemp(path.join(tmpdir(), "e2e-flake-"));
  try {
    const missing = path.join(dir, "nope.json");
    const logs = [];
    const original = console.log;
    console.log = (...args) => logs.push(args.join(" "));
    try {
      const code = main(["--report", missing]);
      assert.equal(code, 0);
    } finally {
      console.log = original;
    }
    assert.match(logs.join("\n"), /未找到 E2E flake 报告/);
  } finally {
    await rm(dir, { recursive: true, force: true });
  }
});

test("main 把 flaky 行写进 ledger 文件", async () => {
  const dir = await mkdtemp(path.join(tmpdir(), "e2e-flake-"));
  try {
    const reportPath = path.join(dir, "report.json");
    const ledgerPath = path.join(dir, "ledger.md");
    await writeFile(reportPath, JSON.stringify(reportWith([flakyTest, passTest])));
    await writeFile(ledgerPath, `${LEDGER_START}\n| 日期 | Run | 用例（file:line） | 标题 | first attempt | attempts | final | 处置 |\n| --- | --- | --- | --- | --- | --- | --- | --- |\n${LEDGER_END}\n`);
    assert.equal(main(["--report", reportPath, "--ledger", ledgerPath, "--date", "2026-12-21", "--run", "r1"]), 0);
    const text = await readFile(ledgerPath, "utf8");
    assert.match(text, /tests\/receipt-pdf\.spec\.ts:182/);
  } finally {
    await rm(dir, { recursive: true, force: true });
  }
});

test("parseArgs 支持 --report / --ledger / --summary", () => {
  const args = parseArgs(["--report", "a.json", "--ledger", "b.md", "--summary"]);
  assert.equal(args.report, "a.json");
  assert.equal(args.ledger, "b.md");
  assert.equal(args.summary, true);
});
