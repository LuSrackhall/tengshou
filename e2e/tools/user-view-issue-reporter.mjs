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

export function buildIssueBody({ finding, scenario, runUrl }) {
  const fingerprint = fingerprintFinding(finding);
  return [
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

export function buildDesignQuestionIssueBody({ question, scenario, runUrl }) {
  const fingerprint = fingerprintDesignQuestion(question);
  const text = (value, fallback) => String(value ?? "").trim() || fallback;
  return [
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
}) {
  const report = JSON.parse(await readFile(reportPath, "utf8"));
  const findings = Array.isArray(report.findings) ? report.findings : [];
  const designQuestions = Array.isArray(report.design_questions) ? report.design_questions : [];
  const candidates = [
    ...findings.map((finding) => ({ kind: "finding", value: finding })),
    ...designQuestions.map((question) => ({ kind: "design_question", value: question })),
  ];
  const limited = candidates.slice(0, maxIssues);
  await ensureLabel({ apiBase, repo, token, fetchImpl });
  const items = [];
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
          body: buildDesignQuestionIssueBody({ question, scenario: report.scenario, runUrl }),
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
      issue: { title: buildIssueTitle(finding), body: buildIssueBody({ finding, scenario: report.scenario, runUrl }), labels: [LABEL] },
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
  const result = await reportFindings({
    reportPath,
    issuesPath,
    token,
    repo,
    runUrl,
    maxIssues: parseMaxIssues(env.MAX_ISSUES),
    apiBase: String(env.GITHUB_API_URL ?? "https://api.github.com").replace(/\/+$/, ""),
    fetchImpl,
  });
  console.log(`用户视角体验评审：发现 ${result.total} 条，创建 ${result.created} 条，重复 ${result.duplicates} 条`);
  if (env.GITHUB_STEP_SUMMARY) {
    await appendFile(
      env.GITHUB_STEP_SUMMARY,
      `用户视角体验评审发现数：${result.total}（新建 issue ${result.created} 条，重复 ${result.duplicates} 条）\n`,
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
