// E2E flake 报告器：Playwright Reporter，每次运行结束把每条用例的
// first-attempt 结果与 retry 次数写入 e2e/test-results/e2e-flake-report.json。
//
// 关键口径（见 docs/e2e-reliability.md）：firstAttemptStatus 是第一次 attempt
// 的 status（retry 前的真实结果），finalStatus 是最后一次 attempt 的 status；
// flaky = firstAttemptStatus 非 passed 且 finalStatus passed。attempts 含首次。
// 全程同步写文件：Playwright 不会等待异步 reporter 钩子。
import { mkdirSync, writeFileSync } from "node:fs";
import { dirname, isAbsolute, relative, resolve } from "node:path";
import type {
  FullConfig,
  Reporter,
  TestCase,
  TestResult,
} from "@playwright/test/reporter";

export const FLAKE_REPORT_SCHEMA_VERSION = 1;
export const FLAKE_REPORT_DEFAULT_FILE = "test-results/e2e-flake-report.json";

export interface FlakeTestRecord {
  file: string;
  titlePath: string[];
  title: string;
  projectName: string;
  line: number;
  attempts: number;
  firstAttemptStatus: string;
  finalStatus: string;
  flaky: boolean;
  durationMs: number;
}

export interface FlakeReport {
  schemaVersion: number;
  generatedAt: string;
  tests: FlakeTestRecord[];
}

export interface FlakeReporterOptions {
  /** 相对配置文件所在目录（e2e/）的报告路径。 */
  outputFile?: string;
}

interface InFlight {
  test: TestCase;
  statuses: string[];
  durations: number[];
}

function toPosix(value: string): string {
  return value.replaceAll("\\", "/");
}

function normalizeFile(baseDir: string, file: string): string {
  if (!file) return "";
  const absolute = isAbsolute(file) ? file : resolve(file);
  const rel = toPosix(relative(baseDir, absolute));
  return rel.startsWith("..") ? toPosix(file) : rel;
}

// Playwright 的 FullConfig.rootDir 是 pathResolve(configDir, testDir)（e2e/tests），
// 不是配置文件所在目录；相对 outputFile 的基准用 configFile 的 dirname（e2e/）。
export function flakeReportBaseDir(
  config: Pick<FullConfig, "rootDir" | "configFile">,
): string {
  return config.configFile ? dirname(config.configFile) : config.rootDir;
}

export function resolveFlakeOutputPath(
  outputFile: string,
  config: Pick<FullConfig, "rootDir" | "configFile">,
): string {
  return isAbsolute(outputFile)
    ? outputFile
    : resolve(flakeReportBaseDir(config), outputFile);
}

export function buildFlakeReport(
  entries: Array<{
    test: TestCase;
    statuses: string[];
    durations: number[];
  }>,
  baseDir: string,
  generatedAt: string = new Date().toISOString(),
): FlakeReport {
  const tests: FlakeTestRecord[] = entries.map(({ test, statuses, durations }) => {
    const firstAttemptStatus = statuses[0] ?? "passed";
    const finalStatus = statuses[statuses.length - 1] ?? "passed";
    return {
      file: normalizeFile(baseDir, test.location.file),
      titlePath: test.titlePath().filter((part) => part.length > 0),
      title: test.title,
      projectName: test.parent.project()?.name ?? "",
      line: test.location.line,
      attempts: statuses.length,
      firstAttemptStatus,
      finalStatus,
      flaky: firstAttemptStatus !== "passed" && finalStatus === "passed",
      durationMs: durations.reduce((total, value) => total + value, 0),
    };
  });
  tests.sort((a, b) =>
    a.file === b.file ? a.line - b.line : a.file.localeCompare(b.file),
  );
  return { schemaVersion: FLAKE_REPORT_SCHEMA_VERSION, generatedAt, tests };
}

export function writeFlakeReport(report: FlakeReport, outputPath: string): void {
  mkdirSync(dirname(outputPath), { recursive: true });
  writeFileSync(outputPath, `${JSON.stringify(report, null, 2)}\n`, "utf8");
}

export default class FlakeReporter implements Reporter {
  private readonly outputFile: string;
  private config: Pick<FullConfig, "rootDir" | "configFile"> = {
    rootDir: process.cwd(),
  };
  private readonly inFlight = new Map<string, InFlight>();

  constructor(options: FlakeReporterOptions = {}) {
    this.outputFile = options.outputFile ?? FLAKE_REPORT_DEFAULT_FILE;
  }

  onBegin(config: FullConfig): void {
    this.config = { rootDir: config.rootDir, configFile: config.configFile };
  }

  onTestEnd(test: TestCase, result: TestResult): void {
    const existing = this.inFlight.get(test.id);
    if (existing) {
      existing.statuses.push(result.status);
      existing.durations.push(result.duration);
      return;
    }
    this.inFlight.set(test.id, {
      test,
      statuses: [result.status],
      durations: [result.duration],
    });
  }

  onEnd(): void {
    const report = buildFlakeReport(
      [...this.inFlight.values()],
      flakeReportBaseDir(this.config),
    );
    writeFlakeReport(report, resolveFlakeOutputPath(this.outputFile, this.config));
  }
}
