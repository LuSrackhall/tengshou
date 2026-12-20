// E2E 核心冒烟选择：e2e/smoke.list.json 是唯一白名单（file + 可选 titleRegex），
// 读取时应用 e2e/quarantine.txt 的排除；full suite 不走本文件，仍跑全量。
import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";
import {
  isQuarantined,
  loadQuarantine,
  type QuarantineEntry,
} from "./quarantine.ts";

export const MAX_SMOKE_TESTS = 10;

export interface SmokeEntry {
  file: string;
  titleRegex?: string;
}

export interface SmokeList {
  schemaVersion: number;
  description?: string;
  entries: SmokeEntry[];
}

export const SMOKE_LIST_PATH = fileURLToPath(
  new URL("../../smoke.list.json", import.meta.url),
);

export function parseSmokeList(text: string): SmokeList {
  const data = JSON.parse(text) as Partial<SmokeList>;
  if (data.schemaVersion !== 1) {
    throw new Error("e2e/smoke.list.json: schemaVersion 必须为 1");
  }
  if (!Array.isArray(data.entries) || data.entries.length === 0) {
    throw new Error("e2e/smoke.list.json: entries 必须为非空数组");
  }
  for (const [index, entry] of data.entries.entries()) {
    if (typeof entry?.file !== "string" || entry.file.trim() === "") {
      throw new Error(`e2e/smoke.list.json: entries[${index}].file 必须为非空字符串`);
    }
    if (entry.titleRegex !== undefined) {
      if (typeof entry.titleRegex !== "string" || entry.titleRegex.trim() === "") {
        throw new Error(`e2e/smoke.list.json: entries[${index}].titleRegex 必须为非空字符串`);
      }
      try {
        new RegExp(entry.titleRegex);
      } catch {
        throw new Error(`e2e/smoke.list.json: entries[${index}].titleRegex 无法解析`);
      }
    }
  }
  return { schemaVersion: data.schemaVersion, description: data.description, entries: data.entries };
}

export function loadSmokeList(path: string = SMOKE_LIST_PATH): SmokeList {
  return parseSmokeList(readFileSync(path, "utf8"));
}

export function smokeEntryMatches(entry: SmokeEntry, file: string, title: string): boolean {
  const normalized = file.replaceAll("\\", "/").replace(/^\.\//, "");
  const wanted = entry.file.replaceAll("\\", "/");
  const fileMatches = normalized === wanted || normalized.endsWith(`/${wanted}`);
  return fileMatches && (entry.titleRegex === undefined || new RegExp(entry.titleRegex).test(title));
}

/** 对 candidates 应用核心冒烟选择：白名单命中、且不在 quarantine 中才通过。 */
export function selectSmokeTests<T extends { file: string; title: string }>(
  candidates: T[],
  list: SmokeList,
  quarantine: QuarantineEntry[],
): T[] {
  return candidates.filter(
    (candidate) =>
      list.entries.some((entry) => smokeEntryMatches(entry, candidate.file, candidate.title)) &&
      !isQuarantined(candidate.file, candidate.title, quarantine),
  );
}

export interface SmokeSelectionConfig {
  testMatch: string[];
  grep: RegExp;
  grepInvert: RegExp[];
}

/** Playwright 配置片段：核心冒烟只跑 smoke.list.json 的 whitelist，并应用 quarantine 排除。 */
export function smokeSelectionConfig(): SmokeSelectionConfig {
  const list = loadSmokeList();
  const quarantine = loadQuarantine();
  return {
    testMatch: list.entries.map((entry) => `**/${entry.file.split("/").pop()}`),
    grep: /@smoke/,
    grepInvert: quarantine.map((entry) => new RegExp(entry.titleRegex, "i")),
  };
}
