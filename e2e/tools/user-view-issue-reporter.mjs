#!/usr/bin/env node
// 用户视角体验评审 issue reporter：把 report.json 的 findings 与 design_questions 逐条开成 GitHub Issue。
// 统一模板 + 隐藏指纹去重 + label 幂等创建；只建 Issue，不改代码、不建珠。

import { createHash } from "node:crypto";
import { appendFile, mkdir, readFile, writeFile } from "node:fs/promises";
import path from "node:path";
import { pathToFileURL } from "node:url";

export const LABEL = "user-view-review";
export const FINGERPRINT_PREFIX = "user-view-review";
export const DESIGN_QUESTION_FINGERPRINT_PREFIX = "user-view-review-design-question";
export const NEW_FEATURE_LABEL = "new-feature-proposal";

// 需求范围外场景（假设产品尚未提供的能力）：其发现只作为新功能建议记录，不自动开 Issue。
export const OUT_OF_SCOPE_SCENARIO_IDS = ["UV-14", "UV-21", "UV-40"];

export function isOutOfScopeScenario(scenario, excludedIds = OUT_OF_SCOPE_SCENARIO_IDS, entries = []) {
  const text = String(scenario ?? "").trim();
  if (excludedIds.some((id) => text.includes(id))) return true;
  const normalize = (value) => String(value ?? "")
    .replace(/（[^（）]*）/g, "")
    .replace(/走完后请回答.*$/s, "")
    .replace(/[。.\s]+$/g, "")
    .trim();
  const normalizedText = normalize(text);
  for (const entry of entries) {
    const phrase = normalize(entry?.text);
    if (phrase.length >= 8 && normalizedText && (normalizedText.includes(phrase) || phrase.includes(normalizedText))) return true;
  }
  return false;
}

export function parseOutOfScopeScenarios(markdown) {
  const lines = String(markdown ?? "").split("\n");
  const start = lines.findIndex((line) => line.startsWith("## 需求范围外场景"));
  if (start < 0) return [];
  const end = lines.findIndex((line, i) => i > start && line.startsWith("## "));
  const section = lines.slice(start + 1, end < 0 ? undefined : end);
  const entries = [];
  for (const line of section) {
    const id = line.match(/UV-\d+/)?.[0];
    const text = line.split("—")[1]?.trim();
    if (id && text) entries.push({ id, text });
  }
  return entries;
}

export function fingerprintFinding(finding) {
  const basis = [
    finding?.title,
    finding?.area,
    finding?.description,
    finding?.expected,
    finding?.actual,
  ]
    .map((value) => String(value ?? "").trim())
    .join("\n");
  return createHash("sha256").update(basis, "utf8").digest("hex");
}

export function issueMarker(fingerprint) {
  return `<!-- ${FINGERPRINT_PREFIX}:${fingerprint} -->`;
}

export function fingerprintDesignQuestion(question) {
  const basis = [question?.title, question?.why, question?.steps, question?.repro]
    .map((value) => String(value ?? "").trim())
    .join("\n");
  return createHash("sha256").update(basis, "utf8").digest("hex");
}

export function designQuestionIssueMarker(fingerprint) {
  return `<!-- ${DESIGN_QUESTION_FINGERPRINT_PREFIX}:${fingerprint} -->`;
}

export function buildIssueTitle(finding) {
  const title = String(finding?.title ?? "").trim() || "（无标题）";
  return `[用户视角] ${title}`;
}

export function buildDesignQuestionIssueTitle(question) {
  const title = String(question?.title ?? "").trim() || "（无标题）";
  return `[用户视角] ${title}`;
}

export function buildIssueBody({ finding, scenario, runUrl, scenarioId = "", triageHint = "" }) {
  const fingerprint = fingerprintFinding(finding);
  return [
    ...(scenarioId ? [`**场景 ID**：${scenarioId}`, ""] : []),
    ...(triageHint ? [`**口径判定提示**：${triageHint}`, ""] : []),
    "## 场景",
    "",
    String(scenario ?? "").trim() || "（未提供）",
    "",
    `**区域**：${String(finding?.area ?? "").trim() || "（未填）"}`,
    "",
    "## 我做了什么",
    "",
    String(finding?.description ?? "").trim() || "（未提供）",
    "",
    "## 我看到",
    "",
    String(finding?.actual ?? "").trim() || "（未提供）",
    "",
    "## 我以为",
    "",
    String(finding?.expected ?? "").trim() || "（未提供）",
    "",
    "## 证据",
    "",
    String(finding?.evidence ?? "").trim() || "（无）",
    "",
    "## 严重度",
    "",
    String(finding?.severity ?? "").trim() || "medium",
    "",
    "## run 链接",
    "",
    String(runUrl ?? "").trim() || "（无）",
    "",
    issueMarker(fingerprint),
    "",
  ].join("\n");
}

export function buildDesignQuestionIssueBody({ question, scenario, runUrl, scenarioId = "", triageHint = "" }) {
  const fingerprint = fingerprintDesignQuestion(question);
  const text = (value, fallback) => String(value ?? "").trim() || fallback;
  return [
    ...(scenarioId ? [`**场景 ID**：${scenarioId}`, ""] : []),
    ...(triageHint ? [`**口径判定提示**：${triageHint}`, ""] : []),
    "## 场景",
    "",
    text(scenario, "（未提供）"),
    "",
    "- 发现类型：设计/体验质疑",
    "",
    "## 设计/体验质疑",
    "",
    `### ${text(question?.title, "（无标题）")}`,
    "",
    `- 为什么：${text(question?.why, "（未填）")}`,
    "",
    `- 步骤：${text(question?.steps, "（未填）")}`,
    "",
    `- 复现：${text(question?.repro, "（未填）")}`,
    "",
    "## run 链接",
    "",
    text(runUrl, "（无）"),
    "",
    designQuestionIssueMarker(fingerprint),
    "",
  ].join("\n");
}

export function buildSearchQuery(repo, fingerprint, prefix = FINGERPRINT_PREFIX) {
  return `repo:${repo} is:issue label:${LABEL} \"${prefix}:${fingerprint}\" in:body`;
}

function headers(token) {
  return {
    Authorization: `Bearer ${token}`,
    Accept: "application/vnd.github+json",
    "X-GitHub-Api-Version": "2022-11-28",
    "User-Agent": "tengshou-user-view-review",
    "Content-Type": "application/json",
  };
}

export async function ensureLabel({ apiBase, repo, token, fetchImpl = fetch }) {
  const response = await fetchImpl(`${apiBase}/repos/${repo}/labels`, {
    method: "POST",
    headers: headers(token),
    body: JSON.stringify({ name: LABEL, color: "1d76db", description: "用户视角体验评审发现" }),
  });
  if (response.status === 422) return false;
  if (!response.ok) {
    throw new Error(`创建 label 失败（HTTP ${response.status}）：${(await response.text()).slice(0, 300)}`);
  }
  return true;
}

export async function searchExisting({ apiBase, repo, token, fingerprint, prefix = FINGERPRINT_PREFIX, fetchImpl = fetch }) {
  const query = buildSearchQuery(repo, fingerprint, prefix);
  const url = `${apiBase}/search/issues?q=${encodeURIComponent(query)}&per_page=100`;
  const response = await fetchImpl(url, { headers: headers(token) });
  if (!response.ok) {
    throw new Error(`GitHub search 失败（HTTP ${response.status}）：${(await response.text()).slice(0, 300)}`);
  }
  const data = await response.json();
  const items = Array.isArray(data.items) ? data.items : [];
  return items.filter((item) => String(item?.body ?? "").includes(`${prefix}:${fingerprint}`));
}

export async function createIssue({ apiBase, repo, token, issue, fetchImpl = fetch }) {
  const response = await fetchImpl(`${apiBase}/repos/${repo}/issues`, {
    method: "POST",
    headers: headers(token),
    body: JSON.stringify(issue),
  });
  if (!response.ok) {
    throw new Error(`创建 issue 失败（HTTP ${response.status}）：${(await response.text()).slice(0, 300)}`);
  }
  return response.json();
}

export async function reportFindings({
  reportPath,
  issuesPath,
  token,
  repo,
  runUrl,
  maxIssues = 5,
  apiBase = "https://api.github.com",
  fetchImpl = fetch,
  scenarioId = "",
  excludedScenarioIds = OUT_OF_SCOPE_SCENARIO_IDS,
  excludedScenarioEntries = [],
}) {
  const report = JSON.parse(await readFile(reportPath, "utf8"));
  const findings = Array.isArray(report.findings) ? report.findings : [];
  const designQuestions = Array.isArray(report.design_questions) ? report.design_questions : [];
  const candidates = [
    ...findings.map((finding) => ({ kind: "finding", value: finding })),
    ...designQuestions.map((question) => ({ kind: "design_question", value: question })),
  ];
  const outOfScope = isOutOfScopeScenario(scenarioId || report.scenario, excludedScenarioIds, excludedScenarioEntries);
  const triageHint = "先判口径再分诊：现有已交付能力内的断点/文案与实现不符 → fix；产品尚未支持的能力/入口/格式/流程 → 疑似新功能，须由人判断，不自动进 fix 队列。";
  const items = [];
  if (outOfScope) {
    // 疑似新功能建议必须由人判断：只写入 issues.json 留痕，不自动开 Issue、不进 triage/fix 队列。
    for (let i = 0; i < candidates.length; i++) {
      const candidate = candidates[i];
      const title = candidate.kind === "design_question"
        ? buildDesignQuestionIssueTitle(candidate.value)
        : buildIssueTitle(candidate.value);
      items.push({
        index: i,
        kind: candidate.kind,
        title,
        status: "deferred_for_human_judgment",
        reason: "out_of_scope_scenario: 疑似新功能，须由人判断，不自动开 Issue",
        scenarioId: scenarioId || "（未提供）",
      });
    }
    const deferred = {
      schema: "user-view-review-issues.v1",
      total: candidates.length,
      created: 0,
      duplicates: 0,
      deferred: items.length,
      skipped: 0,
      outOfScope: true,
      scenarioId: scenarioId || "（未提供）",
      items,
    };
    await mkdir(path.dirname(path.resolve(issuesPath)), { recursive: true });
    await writeFile(issuesPath, `${JSON.stringify(deferred, null, 2)}\n`, "utf8");
    return deferred;
  }
  const limited = candidates.slice(0, maxIssues);
  await ensureLabel({ apiBase, repo, token, fetchImpl });
  for (let i = 0; i < limited.length; i++) {
    const candidate = limited[i];
    if (candidate.kind === "design_question") {
      const question = candidate.value;
      const fingerprint = fingerprintDesignQuestion(question);
      const existing = await searchExisting({
        apiBase,
        repo,
        token,
        fingerprint,
        prefix: DESIGN_QUESTION_FINGERPRINT_PREFIX,
        fetchImpl,
      });
      if (existing.length > 0) {
        items.push({
          index: i,
          kind: "design_question",
          title: buildDesignQuestionIssueTitle(question),
          fingerprint,
          status: "duplicate",
          number: existing[0].number,
          url: existing[0].html_url,
        });
        continue;
      }
      const created = await createIssue({
        apiBase,
        repo,
        token,
        issue: {
          title: buildDesignQuestionIssueTitle(question),
          body: buildDesignQuestionIssueBody({ question, scenario: report.scenario, runUrl, scenarioId, triageHint }),
          labels: [LABEL],
        },
        fetchImpl,
      });
      items.push({
        index: i,
        kind: "design_question",
        title: created.title ?? buildDesignQuestionIssueTitle(question),
        fingerprint,
        status: "created",
        number: created.number,
        url: created.html_url,
      });
      continue;
    }
    const finding = candidate.value;
    const fingerprint = fingerprintFinding(finding);
    const existing = await searchExisting({ apiBase, repo, token, fingerprint, fetchImpl });
    if (existing.length > 0) {
      items.push({
        index: i,
        title: buildIssueTitle(finding),
        fingerprint,
        status: "duplicate",
        number: existing[0].number,
        url: existing[0].html_url,
      });
      continue;
    }
    const created = await createIssue({
      apiBase,
      repo,
      token,
      issue: { title: buildIssueTitle(finding), body: buildIssueBody({ finding, scenario: report.scenario, runUrl, scenarioId, triageHint }), labels: [LABEL] },
      fetchImpl,
    });
    items.push({
      index: i,
      title: created.title ?? buildIssueTitle(finding),
      fingerprint,
      status: "created",
      number: created.number,
      url: created.html_url,
    });
  }
  const output = {
    schema: "user-view-review-issues.v1",
    total: candidates.length,
    created: items.filter((item) => item.status === "created").length,
    duplicates: items.filter((item) => item.status === "duplicate").length,
    skipped: candidates.length - limited.length,
    items,
  };
  await mkdir(path.dirname(path.resolve(issuesPath)), { recursive: true });
  await writeFile(issuesPath, `${JSON.stringify(output, null, 2)}\n`, "utf8");
  return output;
}

function parseMaxIssues(raw) {
  const value = Number(String(raw ?? "5").trim());
  if (!Number.isInteger(value) || value < 1) throw new Error(`MAX_ISSUES 必须是正整数，收到 ${JSON.stringify(raw)}`);
  return value;
}

export async function main(env = process.env, fetchImpl = fetch) {
  const reportPath = String(env.REPORT_PATH ?? "").trim();
  if (!reportPath) throw new Error("REPORT_PATH 必填");
  const token = String(env.GITHUB_TOKEN ?? "").trim();
  const repo = String(env.GITHUB_REPOSITORY ?? "").trim();
  if (!token || !repo) throw new Error("GITHUB_TOKEN 与 GITHUB_REPOSITORY 必填");
  const server = String(env.GITHUB_SERVER_URL ?? "https://github.com").replace(/\/+$/, "");
  const runUrl = String(env.GITHUB_RUN_URL ?? "").trim() || `${server}/${repo}/actions/runs/${env.GITHUB_RUN_ID ?? ""}`;
  const issuesPath = String(env.ISSUES_PATH ?? "").trim() || path.join(path.dirname(path.resolve(reportPath)), "issues.json");
  const excludedIds = String(env.UVR_EXCLUDED_SCENARIOS ?? "")
    .split(",")
    .map((s) => s.trim())
    .filter(Boolean);
  const result = await reportFindings({
    reportPath,
    issuesPath,
    token,
    repo,
    runUrl,
    maxIssues: parseMaxIssues(env.MAX_ISSUES),
    scenarioId: String(env.UVR_SCENARIO_ID ?? "").trim(),
    excludedScenarioIds: excludedIds.length > 0 ? excludedIds : OUT_OF_SCOPE_SCENARIO_IDS,
    excludedScenarioEntries: parseOutOfScopeScenarios(await readFile("docs/user-view-scenarios.md", "utf8").catch(() => "")),
    apiBase: String(env.GITHUB_API_URL ?? "https://api.github.com").replace(/\/+$/, ""),
    fetchImpl,
  });
  console.log(`用户视角体验评审：发现 ${result.total} 条，创建 ${result.created} 条，重复 ${result.duplicates} 条${result.deferred ? `，待人工判断 ${result.deferred} 条（疑似新功能）` : ""}`);
  if (env.GITHUB_STEP_SUMMARY) {
    await appendFile(
      env.GITHUB_STEP_SUMMARY,
      `用户视角体验评审发现数：${result.total}（新建 issue ${result.created} 条，重复 ${result.duplicates} 条${result.deferred ? `，待人工判断 ${result.deferred} 条` : ""}）\n`,
      "utf8",
    );
  }
  return result;
}

const isMain = process.argv[1] && pathToFileURL(path.resolve(process.argv[1])).href === import.meta.url;
if (isMain) {
  main(process.env, fetch).catch((error) => {
    console.error("用户视角体验评审 issue reporter 失败：", error?.stack || error);
    process.exitCode = 1;
  });
}
