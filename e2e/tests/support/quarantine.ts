// E2E quarantine 清单解析：e2e/quarantine.txt 每行 `file | title regex | reason | issue`。
// smoke-selection 用它对核心冒烟选择做排除；full suite 不读本清单，仍跑全量。
import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";

export interface QuarantineEntry {
  file: string;
  titleRegex: string;
  reason: string;
  issue: string;
}

export const QUARANTINE_PATH = fileURLToPath(
  new URL("../../quarantine.txt", import.meta.url),
);

export function normalizeTestFile(file: string): string {
  return file.replaceAll("\\", "/").replace(/^\.\//, "").trim();
}

export function parseQuarantine(text: string): QuarantineEntry[] {
  const entries: QuarantineEntry[] = [];
  const lines = text.split(/\r?\n/);
  for (let index = 0; index < lines.length; index += 1) {
    const line = lines[index].trim();
    if (line === "" || line.startsWith("#")) continue;
    const cells = line.split("|").map((cell) => cell.trim());
    if (cells.length !== 4 || cells.some((cell) => cell === "")) {
      throw new Error(
        `e2e/quarantine.txt 第 ${index + 1} 行格式错误（应为 file | title regex | reason | issue）：${line}`,
      );
    }
    const [file, titleRegex, reason, issue] = cells;
    try {
      new RegExp(titleRegex, "i");
    } catch {
      throw new Error(
        `e2e/quarantine.txt 第 ${index + 1} 行 title regex 无法解析：${titleRegex}`,
      );
    }
    entries.push({ file, titleRegex, reason, issue });
  }
  return entries;
}

export function loadQuarantine(path: string = QUARANTINE_PATH): QuarantineEntry[] {
  return parseQuarantine(readFileSync(path, "utf8"));
}

export function quarantineEntryMatches(
  entry: QuarantineEntry,
  file: string,
  title: string,
): boolean {
  const normalizedFile = normalizeTestFile(file);
  const wanted = normalizeTestFile(entry.file);
  const fileMatches =
    normalizedFile === wanted || normalizedFile.endsWith(`/${wanted}`);
  return fileMatches && new RegExp(entry.titleRegex, "i").test(title);
}

export function isQuarantined(
  file: string,
  title: string,
  entries: QuarantineEntry[],
): boolean {
  return entries.some((entry) => quarantineEntryMatches(entry, file, title));
}
