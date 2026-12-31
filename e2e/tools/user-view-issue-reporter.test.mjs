import test from "node:test";
import assert from "node:assert/strict";
import { createServer } from "node:http";
import { mkdtemp, readFile, rm, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import path from "node:path";

import {
  DESIGN_QUESTION_FINGERPRINT_PREFIX,
  buildDesignQuestionIssueBody,
  buildDesignQuestionIssueTitle,
  buildIssueBody,
  buildIssueTitle,
  buildSearchQuery,
  designQuestionIssueMarker,
  fingerprintDesignQuestion,
  fingerprintFinding,
  issueMarker,
  reportFindings,
} from "./user-view-issue-reporter.mjs";

async function withServer(handler) {
  const server = createServer((req, res) => {
    Promise.resolve(handler(req, res)).catch((error) => {
      res.writeHead(500, { "content-type": "text/plain" });
      res.end(String(error));
    });
  });
  await new Promise((resolve) => server.listen(0, "127.0.0.1", resolve));
  const { port } = server.address();
  return { url: `http://127.0.0.1:${port}`, close: () => new Promise((resolve) => server.close(resolve)) };
}

async function readBody(req) {
  let raw = "";
  for await (const chunk of req) raw += chunk;
  return raw ? JSON.parse(raw) : null;
}

test("issue reporter：GitHub search 命中指纹则去重，未命中才建 issue", async () => {
  const dir = await mkdtemp(path.join(tmpdir(), "uvr-reporter-"));
  const findingA = { title: "找不到入口", severity: "high", area: "合同", description: "我点很久", expected: "能直接新建", actual: "没找到", evidence: "screens/step-001.png" };
  const findingB = { title: "文案看不懂", severity: "low", area: "设置", description: "看不明白", expected: "说得清楚", actual: "很绕", evidence: "screens/step-002.png" };
  const reportPath = path.join(dir, "report.json");
  const issuesPath = path.join(dir, "issues.json");
  await writeFile(reportPath, JSON.stringify({ scenario: "场景原文", findings: [findingA, findingB] }));
  const fpA = fingerprintFinding(findingA);
  const seen = [];
  const server = await withServer(async (req, res) => {
    const body = await readBody(req);
    seen.push({ method: req.method, url: req.url, body });
    if (req.method === "POST" && req.url.endsWith("/labels")) {
      res.writeHead(422, { "content-type": "application/json" });
      res.end(JSON.stringify({ message: "already exists" }));
      return;
    }
    if (req.method === "GET" && req.url.startsWith("/search/issues")) {
      const query = new URL(req.url, "http://x").searchParams.get("q") ?? "";
      const hitA = query.includes(fpA);
      res.writeHead(200, { "content-type": "application/json" });
      res.end(JSON.stringify(hitA ? { total_count: 1, items: [{ number: 7, html_url: "https://github.com/x/y/issues/7", body: `x ${issueMarker(fpA)}` }] } : { total_count: 0, items: [] }));
      return;
    }
    if (req.method === "POST" && req.url.endsWith("/issues")) {
      res.writeHead(201, { "content-type": "application/json" });
      res.end(JSON.stringify({ number: 8, html_url: "https://github.com/x/y/issues/8", title: body.title }));
      return;
    }
    res.writeHead(404);
    res.end();
  });
  try {
    const out = await reportFindings({
      reportPath,
      issuesPath,
      token: "test-token",
      repo: "acme/tengshou",
      runUrl: "https://github.com/acme/tengshou/actions/runs/99",
      maxIssues: 5,
      apiBase: server.url,
      fetchImpl: fetch,
    });
    assert.equal(out.created, 1);
    assert.equal(out.duplicates, 1);
    assert.equal(out.items[0].status, "duplicate");
    assert.equal(out.items[1].status, "created");
    const created = seen.find((entry) => entry.method === "POST" && entry.url.endsWith("/issues"));
    assert.ok(created);
    assert.equal(created.body.title, "[用户视角] 文案看不懂");
    assert.deepEqual(created.body.labels, ["user-view-review"]);
    assert.ok(created.body.body.includes("## 场景"));
    assert.ok(created.body.body.includes(issueMarker(fingerprintFinding(findingB))));
    const saved = JSON.parse(await readFile(issuesPath, "utf8"));
    assert.equal(saved.total, 2);
  } finally {
    await server.close();
    await rm(dir, { recursive: true, force: true });
  }
});

test("issue reporter：design_questions 生成 [用户视角] Issue 与独立指纹", async () => {
  const dir = await mkdtemp(path.join(tmpdir(), "uvr-reporter-design-"));
  const question = { title: "流程太绕", why: "多绕了两步", steps: "点合同 → 新建", repro: "重走一遍" };
  const reportPath = path.join(dir, "report.json");
  const issuesPath = path.join(dir, "issues.json");
  await writeFile(reportPath, JSON.stringify({ scenario: "场景原文", findings: [], design_questions: [question] }));
  const fp = fingerprintDesignQuestion(question);
  const seen = [];
  const server = await withServer(async (req, res) => {
    const body = await readBody(req);
    seen.push({ method: req.method, url: req.url, body });
    if (req.method === "POST" && req.url.endsWith("/labels")) {
      res.writeHead(422, { "content-type": "application/json" });
      res.end(JSON.stringify({ message: "already exists" }));
      return;
    }
    if (req.method === "GET" && req.url.startsWith("/search/issues")) {
      const query = new URL(req.url, "http://x").searchParams.get("q") ?? "";
      assert.ok(query.includes(`${DESIGN_QUESTION_FINGERPRINT_PREFIX}:${fp}`));
      res.writeHead(200, { "content-type": "application/json" });
      res.end(JSON.stringify({ total_count: 0, items: [] }));
      return;
    }
    if (req.method === "POST" && req.url.endsWith("/issues")) {
      res.writeHead(201, { "content-type": "application/json" });
      res.end(JSON.stringify({ number: 12, html_url: "https://github.com/x/y/issues/12", title: body.title }));
      return;
    }
    res.writeHead(404);
    res.end();
  });
  try {
    const out = await reportFindings({ reportPath, issuesPath, token: "test-token", repo: "acme/tengshou", runUrl: "https://github.com/acme/tengshou/actions/runs/99", maxIssues: 5, apiBase: server.url, fetchImpl: fetch });
    assert.equal(out.created, 1); assert.equal(out.items[0].status, "created"); assert.equal(out.items[0].kind, "design_question"); assert.equal(out.items[0].title, "[用户视角] 流程太绕");
    const created = seen.find((entry) => entry.method === "POST" && entry.url.endsWith("/issues"));
    assert.equal(created.body.title, "[用户视角] 流程太绕"); assert.ok(created.body.body.includes("- 发现类型：设计/体验质疑")); assert.ok(created.body.body.includes(designQuestionIssueMarker(fp)));
  } finally {
    await server.close();
    await rm(dir, { recursive: true, force: true });
  }
});

test("issue reporter：design_questions 独立指纹 search 命中即去重", async () => {
  const dir = await mkdtemp(path.join(tmpdir(), "uvr-reporter-design-dup-"));
  const question = { title: "流程太绕", why: "多绕了两步", steps: "点合同 → 新建", repro: "重走一遍" };
  const reportPath = path.join(dir, "report.json");
  const issuesPath = path.join(dir, "issues.json");
  await writeFile(reportPath, JSON.stringify({ scenario: "场景原文", findings: [], design_questions: [question] }));
  const fp = fingerprintDesignQuestion(question);
  let issuePosts = 0;
  const server = await withServer(async (req, res) => {
    if (req.method === "POST" && req.url.endsWith("/labels")) {
      res.writeHead(422, { "content-type": "application/json" });
      res.end(JSON.stringify({ message: "already exists" }));
      return;
    }
    if (req.method === "GET" && req.url.startsWith("/search/issues")) {
      res.writeHead(200, { "content-type": "application/json" });
      res.end(JSON.stringify({ total_count: 1, items: [{ number: 7, html_url: "https://github.com/x/y/issues/7", body: `x ${designQuestionIssueMarker(fp)}` }] }));
      return;
    }
    if (req.method === "POST" && req.url.endsWith("/issues")) issuePosts += 1;
    res.writeHead(404);
    res.end();
  });
  try {
    const out = await reportFindings({ reportPath, issuesPath, token: "test-token", repo: "acme/tengshou", runUrl: "https://github.com/acme/tengshou/actions/runs/99", maxIssues: 5, apiBase: server.url, fetchImpl: fetch });
    assert.equal(out.duplicates, 1); assert.equal(out.items[0].status, "duplicate"); assert.equal(out.items[0].number, 7); assert.equal(issuePosts, 0);
  } finally {
    await server.close();
    await rm(dir, { recursive: true, force: true });
  }
});

test("issue reporter：design_questions 与 findings 共用 max_issues 预算与合并序号", async () => {
  const dir = await mkdtemp(path.join(tmpdir(), "uvr-reporter-design-budget-"));
  const finding = { title: "找不到入口", severity: "high", area: "合同", description: "d", expected: "e", actual: "a", evidence: "screens/step-001.png" };
  const q1 = { title: "流程太绕", why: "w1", steps: "s1", repro: "r1" };
  const q2 = { title: "步骤太多", why: "w2", steps: "s2", repro: "r2" };
  const reportPath = path.join(dir, "report.json");
  const issuesPath = path.join(dir, "issues.json");
  await writeFile(reportPath, JSON.stringify({ scenario: "场景原文", findings: [finding], design_questions: [q1, q2] }));
  let issuePosts = 0;
  const server = await withServer(async (req, res) => {
    const body = await readBody(req);
    if (req.method === "POST" && req.url.endsWith("/labels")) {
      res.writeHead(422, { "content-type": "application/json" });
      res.end(JSON.stringify({ message: "already exists" }));
      return;
    }
    if (req.method === "GET" && req.url.startsWith("/search/issues")) {
      res.writeHead(200, { "content-type": "application/json" });
      res.end(JSON.stringify({ total_count: 0, items: [] }));
      return;
    }
    if (req.method === "POST" && req.url.endsWith("/issues")) {
      issuePosts += 1;
      res.writeHead(201, { "content-type": "application/json" });
      res.end(JSON.stringify({ number: 100 + issuePosts, html_url: `https://github.com/x/y/issues/${100 + issuePosts}`, title: body?.title }));
      return;
    }
    res.writeHead(404);
    res.end();
  });
  try {
    const out = await reportFindings({ reportPath, issuesPath, token: "test-token", repo: "acme/tengshou", runUrl: "https://github.com/acme/tengshou/actions/runs/99", maxIssues: 2, apiBase: server.url, fetchImpl: fetch });
    assert.equal(out.total, 3); assert.equal(out.created, 2); assert.equal(out.skipped, 1); assert.equal(out.items.length, 2);
    assert.equal(out.items[0].index, 0); assert.equal(out.items[0].title, "[用户视角] 找不到入口");
    assert.equal(out.items[1].index, 1); assert.equal(out.items[1].kind, "design_question"); assert.equal(out.items[1].title, "[用户视角] 流程太绕");
  } finally {
    await server.close();
    await rm(dir, { recursive: true, force: true });
  }
});


test("issue reporter：需求范围外场景的发现只留痕不自动开 Issue，交人判断", async () => {
  const dir = await mkdtemp(path.join(tmpdir(), "uvr-oos-"));
  const finding = { title: "扫描件导入格式不清", severity: "medium", area: "模板", description: "看说明", expected: "支持图片", actual: "只支持 Word/PDF", evidence: "step-1.png" };
  const question = { title: "应准备 PDF 还是图片？", why: "场景说扫描件", steps: "打开模板页", repro: "看说明" };
  const reportPath = path.join(dir, "report.json");
  const issuesPath = path.join(dir, "issues.json");
  await writeFile(reportPath, JSON.stringify({ scenario: "你手上只有纸合同的扫描件，想把它当模板导入并在上面标位置。", findings: [finding], design_questions: [question] }));
  let called = 0;
  const result = await reportFindings({
    reportPath,
    issuesPath,
    token: "t",
    repo: "LuSrackhall/tengshou",
    runUrl: "https://github.com/LuSrackhall/tengshou/actions/runs/1",
    scenarioId: "UV-14",
    fetchImpl: () => { called++; throw new Error("不应访问 GitHub"); },
  });
  assert.equal(called, 0);
  assert.equal(result.created, 0);
  assert.equal(result.deferred, 2);
  assert.equal(result.outOfScope, true);
  assert.ok(result.items.every((i) => i.status === "deferred_for_human_judgment"));
  const saved = JSON.parse(await readFile(issuesPath, "utf8"));
  assert.equal(saved.outOfScope, true);
  await rm(dir, { recursive: true, force: true });
});

test("issue reporter：常态场景的 Issue 正文带场景 ID 与 fix/新功能口径判定提示", async () => {
  const dir = await mkdtemp(path.join(tmpdir(), "uvr-hint-"));
  const finding = { title: "找不到入口", severity: "low", area: "合同", description: "点很久", expected: "能直接新建", actual: "没找到", evidence: "step-1.png" };
  const reportPath = path.join(dir, "report.json");
  const issuesPath = path.join(dir, "issues.json");
  await writeFile(reportPath, JSON.stringify({ scenario: "你想给资产单独配几个字段。", findings: [finding], design_questions: [] }));
  const seen = [];
  const server = createServer(async (req, res) => {
    const body = await readBody(req);
    seen.push({ method: req.method, url: req.url, body });
    if (req.method === "POST" && req.url.endsWith("/labels")) {
      res.writeHead(422, { "content-type": "application/json" });
      res.end(JSON.stringify({ message: "already exists" }));
      return;
    }
    if (req.method === "GET" && req.url.startsWith("/search/issues")) {
      res.writeHead(200, { "content-type": "application/json" });
      res.end(JSON.stringify({ items: [] }));
      return;
    }
    res.writeHead(201, { "content-type": "application/json" });
    res.end(JSON.stringify({ number: 999, title: "[用户视角] 找不到入口", html_url: "https://github.com/LuSrackhall/tengshou/issues/999" }));
  });
  await new Promise((resolve) => server.listen(0, "127.0.0.1", resolve));
  const { port } = server.address();
  try {
    const result = await reportFindings({
      reportPath,
      issuesPath,
      token: "t",
      repo: "LuSrackhall/tengshou",
      runUrl: "https://github.com/LuSrackhall/tengshou/actions/runs/1",
      scenarioId: "UV-17",
      apiBase: `http://127.0.0.1:${port}`,
    });
    assert.equal(result.created, 1);
    const created = seen.find((s) => s.method === "POST" && s.url.endsWith("/issues"));
    assert.ok(created.body.body.includes("**场景 ID**：UV-17"));
    assert.ok(created.body.body.includes("**口径判定提示**"));
    assert.ok(created.body.body.includes("疑似新功能，须由人判断"));
  } finally {
    await new Promise((resolve) => server.close(resolve));
    await rm(dir, { recursive: true, force: true });
  }
});
