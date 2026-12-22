import test from "node:test";
import assert from "node:assert/strict";
import { createServer } from "node:http";
import { mkdtemp, readFile, rm, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import path from "node:path";

import {
  MAX_STEPS_LIMIT,
  appendJournalEntry,
  buildReportMarkdown,
  buildRequestMessages,
  buildSystemPrompt,
  callChatCompletion,
  countJournalRounds,
  normalizeDesignConclusion,
  normalizeDesignQuestion,
  normalizeFinding,
  parseActionResponse,
  parseBoundedInt,
  stepHistoryMessage,
} from "./user-view-agent.mjs";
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

test("系统提示：长期使用的用户 + 设计/体验评审者 + 场景原文 + 可做动作，无步骤字段", () => {
  const scenario = "我是第一次开店的王老板，想给新店办一份租赁合同。";
  const prompt = buildSystemPrompt({ scenario, visitCount: 0 });
  assert.ok(prompt.includes(scenario));
  assert.match(prompt, /长期使用的用户/);
  assert.match(prompt, /设计\/体验评审者/);
  assert.match(prompt, /设计是否合理/);
  assert.match(prompt, /是否复杂/);
  assert.match(prompt, /你可以做的动作/);
  for (const term of ["selector", "选择器", "data-testid", "预期答案"]) {
    assert.equal(prompt.includes(term), false, `系统提示不应包含 ${term}`);
  }
  for (const action of ["click", "type", "key", "scroll", "finish"]) {
    assert.ok(prompt.includes(`"${action}"`), `缺少动作 ${action}`);
  }
});

test("系统提示：设计/体验评价要求含维度词与 design 指引", () => {
  const prompt = buildSystemPrompt({ scenario: "场景" });
  assert.match(prompt, /评价要求/);
  const dims = ["绕路", "步骤数", "术语", "冗余确认"].filter((term) => prompt.includes(term));
  assert.ok(dims.length >= 3, `评价维度词不足 3 项：${dims.join("、")}`);
  assert.ok(prompt.includes("design_questions"));
  assert.ok(prompt.includes("design_conclusion"));
  assert.ok(prompt.includes("设计/体验质疑"));
});

test("长期用户记忆：之前来过 N 次时提示带上 journal", () => {
  const prompt = buildSystemPrompt({ scenario: "续租场景", visitCount: 2, journal: "## 第 1 轮\n- 场景：上次的" });
  assert.match(prompt, /你之前来过 2 次/);
  assert.ok(prompt.includes("上次的"));
});

test("系统提示：finish 模板含 design_questions 与 design_conclusion 取值提示", () => {
  const prompt = buildSystemPrompt({ scenario: "场景" });
  for (const term of ["design_questions", "design_conclusion", "verdict", "complexity", "reasonable", "not_evaluated"]) {
    assert.ok(prompt.includes(term), `缺 ${term}`);
  }
});

test("动作解析：纯 JSON 与代码围栏都能解析并校验字段", () => {
  assert.deepEqual(parseActionResponse('{"action":"click","x":10,"y":20}'), { action: "click", x: 10, y: 20 });
  assert.deepEqual(parseActionResponse('```json\n{"action":"type","text":"王小明"}\n```'), { action: "type", text: "王小明" });
  assert.deepEqual(parseActionResponse('前缀 {"action":"scroll","dy":-320} 后缀'), { action: "scroll", dy: -320 });
  assert.deepEqual(parseActionResponse('{"action":"key","key":"Enter"}'), { action: "key", key: "Enter" });
  const finish = parseActionResponse('{"action":"finish","summary":"看完了","findings":[{"title":"找不到入口","severity":"high"}]}');
  assert.equal(finish.action, "finish");
  assert.equal(finish.findings.length, 1);
  assert.equal(finish.findings[0].severity, "high");
  assert.throws(() => parseActionResponse("不是 JSON"), /无法从模型响应中解析/);
  assert.throws(() => parseActionResponse('{"action":"move"}'), /未知动作/);
});

test("design 规范化：normalizeDesignQuestion 返回四个字符串并容错", () => {
  assert.deepEqual(normalizeDesignQuestion({ title: " 流程绕 ", why: " 为什么 ", steps: " 步骤 ", repro: " 复现 " }), {
    title: "流程绕", why: "为什么", steps: "步骤", repro: "复现",
  });
  assert.deepEqual(normalizeDesignQuestion(null, 1), { title: "设计/体验质疑 2", why: "", steps: "", repro: "" });
  assert.deepEqual(normalizeDesignQuestion({ title: 7, why: 8, steps: 9, repro: 10 }, 0), { title: "7", why: "8", steps: "9", repro: "10" });
  assert.deepEqual(normalizeDesignQuestion("非对象", 2), { title: "设计/体验质疑 3", why: "", steps: "", repro: "" });
});

test("design 结论：normalizeDesignConclusion 枚举校验与 not_evaluated 缺省", () => {
  assert.deepEqual(normalizeDesignConclusion({ verdict: "reasonable", complexity: "simple", reason: " 合理 " }), { verdict: "reasonable", complexity: "simple", reason: "合理" });
  assert.deepEqual(normalizeDesignConclusion({ verdict: "questionable", complexity: "complex", reason: "步骤多" }), { verdict: "questionable", complexity: "complex", reason: "步骤多" });
  assert.deepEqual(normalizeDesignConclusion({ verdict: "maybe", complexity: "huge" }), { verdict: "not_evaluated", complexity: "not_evaluated", reason: "" });
  assert.deepEqual(normalizeDesignConclusion(null), { verdict: "not_evaluated", complexity: "not_evaluated", reason: "" });
});

test("动作解析：finish 接受 design_questions / design_conclusion 并规范化", () => {
  const finish = parseActionResponse(JSON.stringify({
    action: "finish",
    summary: "看完了",
    findings: [],
    design_questions: [{ title: " 入口难找 ", why: " 绕路 ", steps: " 先点 A ", repro: " 再点 B " }, "脏数据"],
    design_conclusion: { verdict: "questionable", complexity: "complex", reason: " 步骤偏多 " },
  }));
  assert.deepEqual(finish.design_questions[0], { title: "入口难找", why: "绕路", steps: "先点 A", repro: "再点 B" });
  assert.deepEqual(finish.design_questions[1], { title: "设计/体验质疑 2", why: "", steps: "", repro: "" });
  assert.deepEqual(finish.design_conclusion, { verdict: "questionable", complexity: "complex", reason: "步骤偏多" });

  const bare = parseActionResponse('{"action":"finish","summary":"看完了"}');
  assert.deepEqual(bare.design_questions, []);
  assert.deepEqual(bare.design_conclusion, { verdict: "not_evaluated", complexity: "not_evaluated", reason: "" });
  const nonArray = parseActionResponse('{"action":"finish","design_questions":"x","design_conclusion":null}');
  assert.deepEqual(nonArray.design_questions, []);
  assert.equal(nonArray.design_conclusion.verdict, "not_evaluated");
});

test("预算上限：MAX_STEPS 默认 60，超过 100 报错", () => {
  assert.equal(parseBoundedInt(undefined, "MAX_STEPS", 60, MAX_STEPS_LIMIT), 60);
  assert.equal(parseBoundedInt("100", "MAX_STEPS", 60, MAX_STEPS_LIMIT), 100);
  assert.throws(() => parseBoundedInt("101", "MAX_STEPS", 60, MAX_STEPS_LIMIT), /不能超过 100/);
  assert.throws(() => parseBoundedInt("0", "MAX_STEPS", 60, MAX_STEPS_LIMIT), /正整数/);
});

test("journal：每轮追加场景/轮次/findings，并可按轮数计数", async () => {
  const dir = await mkdtemp(path.join(tmpdir(), "uvr-journal-"));
  try {
    const text1 = await appendJournalEntry(dir, {
      round: 1,
      scenario: "第一次来的场景",
      summary: "总结一",
      findings: [{ severity: "high", title: "找不到入口" }],
    });
    assert.equal(countJournalRounds(text1), 1);
    const text2 = await appendJournalEntry(dir, { round: 2, scenario: "回访场景", summary: "总结二", findings: [] });
    assert.equal(countJournalRounds(text2), 2);
    assert.ok(text2.includes("- 轮次：2"));
    assert.ok(text2.includes("回访场景"));
    assert.ok(text2.includes("找不到入口"));
    assert.equal(countJournalRounds(await readFile(path.join(dir, "journal.md"), "utf8")), 2);
  } finally {
    await rm(dir, { recursive: true, force: true });
  }
});

test("report.md 含场景、尝试过程、原话感受与严重度", () => {
  const md = buildReportMarkdown(
    {
      scenario: "场景文字",
      steps: 1,
      summary: "我的感受",
      findings: [{ title: "标题", severity: "high", area: "合同", description: "d", expected: "e", actual: "a", evidence: "screens/step-001.png" }],
    },
    [{ action: { action: "click", x: 1, y: 2 }, screenshot: "screens/step-001.png" }],
  );
  for (const heading of ["## 场景", "## 尝试过程", "## 原话感受", "## 发现"]) assert.ok(md.includes(heading));
  assert.ok(md.includes("严重度：high"));
  assert.ok(md.includes("我的感受"));
});

test("report.md 设计/体验质疑：空占位、逐条渲染与结论行", () => {
  const base = { scenario: "场景文字", steps: 1, summary: "我的感受", findings: [] };
  const empty = buildReportMarkdown(base, []);
  assert.ok(empty.includes("## 设计/体验质疑"));
  assert.ok(empty.includes("（本次走查未提出）"));
  assert.ok(empty.includes("设计结论：not_evaluated（复杂度：not_evaluated）"));
  const order = ["## 场景", "## 尝试过程", "## 原话感受", "## 发现", "## 设计/体验质疑", "## 证据截图"].map((h) => empty.indexOf(h));
  assert.deepEqual([...order].sort((a, b) => a - b), order);
  assert.ok(order.every((i) => i >= 0));

  const md = buildReportMarkdown({
    ...base,
    design_questions: [{ title: "流程绕", why: "多绕了两步", steps: "点合同 → 新建", repro: "再走一遍" }],
    design_conclusion: { verdict: "questionable", complexity: "complex", reason: "步骤偏多" },
  }, []);
  assert.ok(md.includes("### 1. 流程绕"));
  assert.ok(md.includes("- 为什么：多绕了两步"));
  assert.ok(md.includes("- 步骤：点合同 → 新建"));
  assert.ok(md.includes("- 复现：再走一遍"));
  assert.ok(md.includes("设计结论：questionable（复杂度：complex） — 步骤偏多"));
  assert.ok(md.indexOf("## 发现") < md.indexOf("## 设计/体验质疑"));
  assert.ok(md.indexOf("## 设计/体验质疑") < md.indexOf("## 证据截图"));
});

test("report.json roundtrip：design 字段一致，旧报告缺字段兼容", () => {
  const report = {
    schema: "user-view-review-report.v1",
    scenario: "场景文字",
    steps: 1,
    summary: "我的感受",
    findings: [],
    design_questions: [{ title: "流程绕", why: "多绕了两步", steps: "点合同 → 新建", repro: "再走一遍" }],
    design_conclusion: { verdict: "unreasonable", complexity: "complex", reason: "太复杂" },
  };
  const roundtrip = JSON.parse(JSON.stringify(report));
  assert.deepEqual(roundtrip.design_questions, report.design_questions);
  assert.deepEqual(roundtrip.design_conclusion, report.design_conclusion);
  assert.equal(buildReportMarkdown(roundtrip, []), buildReportMarkdown(report, []));

  const old = { schema: "user-view-review-report.v1", scenario: "旧场景", steps: 0, summary: "旧报告", findings: [] };
  const oldMd = buildReportMarkdown(old, []);
  assert.ok(oldMd.includes("## 设计/体验质疑"));
  assert.ok(oldMd.includes("（本次走查未提出）"));
  assert.ok(oldMd.includes("设计结论：not_evaluated（复杂度：not_evaluated）"));
});

test("指纹稳定：同样内容同指纹，内容变化指纹变", () => {
  const finding = { title: "看不到新建合同入口", area: "合同台账", description: "d", expected: "e", actual: "a" };
  const fp = fingerprintFinding(finding);
  assert.equal(fp, fingerprintFinding({ ...finding }));
  assert.match(fp, /^[0-9a-f]{64}$/);
  assert.notEqual(fp, fingerprintFinding({ ...finding, title: "别的" }));
  assert.equal(issueMarker(fp), `<!-- user-view-review:${fp} -->`);
  assert.ok(buildSearchQuery("acme/tengshou", fp).includes(fp));
  assert.equal(buildIssueTitle(finding), "[用户视角] 看不到新建合同入口");
});

test("issue 模板：七段齐全并带隐藏指纹", () => {
  const finding = { title: "找不到入口", severity: "high", area: "合同台账", description: "我点了很久", expected: "能直接新建", actual: "没找到按钮", evidence: "screens/step-003.png" };
  const body = buildIssueBody({ finding, scenario: "场景原文", runUrl: "https://github.com/acme/tengshou/actions/runs/9" });
  for (const heading of ["## 场景", "## 我做了什么", "## 我看到", "## 我以为", "## 证据", "## 严重度", "## run 链接"]) {
    assert.ok(body.includes(heading), `缺 ${heading}`);
  }
  assert.ok(body.includes(issueMarker(fingerprintFinding(finding))));
  assert.ok(body.includes("https://github.com/acme/tengshou/actions/runs/9"));
});

test("design question issue 模板：独立指纹、发现类型与四字段正文", () => {
  const question = { title: "流程太绕", why: "多绕了两步", steps: "点合同 → 新建", repro: "重走一遍" };
  const fp = fingerprintDesignQuestion(question);
  assert.match(fp, /^[0-9a-f]{64}$/);
  assert.equal(fp, fingerprintDesignQuestion({ ...question }));
  assert.notEqual(fp, fingerprintDesignQuestion({ ...question, why: "换个理由" }));
  assert.notEqual(fp, fingerprintFinding(question));
  assert.equal(designQuestionIssueMarker(fp), `<!-- user-view-review-design-question:${fp} -->`);
  assert.ok(buildSearchQuery("acme/tengshou", fp, DESIGN_QUESTION_FINGERPRINT_PREFIX).includes(`${DESIGN_QUESTION_FINGERPRINT_PREFIX}:${fp}`));
  assert.equal(buildDesignQuestionIssueTitle(question), "[用户视角] 流程太绕");
  const body = buildDesignQuestionIssueBody({ question, scenario: "场景原文", runUrl: "https://github.com/acme/tengshou/actions/runs/9" });
  assert.ok(body.includes("- 发现类型：设计/体验质疑"));
  for (const part of ["为什么", "步骤", "复现", question.why, question.steps, question.repro]) assert.ok(body.includes(part), `缺 ${part}`);
  assert.ok(body.includes(designQuestionIssueMarker(fp)));
  assert.ok(body.includes("https://github.com/acme/tengshou/actions/runs/9"));
});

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

test("网关调用：POST /v1/chat/completions 带 Bearer 与 model", async () => {
  let captured;
  const server = await withServer(async (req, res) => {
    captured = { url: req.url, headers: req.headers, body: await readBody(req) };
    res.writeHead(200, { "content-type": "application/json" });
    res.end(JSON.stringify({ choices: [{ message: { content: '{"action":"finish"}' } }] }));
  });
  try {
    const content = await callChatCompletion({
      baseUrl: server.url,
      apiKey: "test-key",
      model: "test-model",
      messages: [{ role: "user", content: "hi" }],
    });
    assert.equal(content, '{"action":"finish"}');
    assert.equal(captured.url, "/v1/chat/completions");
    assert.equal(captured.headers.authorization, "Bearer test-key");
    assert.equal(captured.body.model, "test-model");
  } finally {
    await server.close();
  }
});

test("多步 messages 只带当前步截图：历史截图 data URL 不残留", () => {
  const firstShot = `data:image/png;base64,${"A".repeat(2048)}`;
  const secondShot = `data:image/png;base64,${"B".repeat(2048)}`;
  const history = [
    stepHistoryMessage(1, "第一屏文字"),
    { role: "assistant", content: '{"action":"click","x":1,"y":2}' },
  ];
  const messages = buildRequestMessages({ systemPrompt: "系统提示", history, step: 2, panelText: "第二屏文字", screenshotDataUrl: secondShot });
  const serialized = JSON.stringify(messages);
  assert.equal(serialized.includes(firstShot), false);
  assert.equal(serialized.includes(secondShot), true);
  assert.ok(serialized.includes("第一屏文字"));
  const images = messages.flatMap((message) => Array.isArray(message.content) ? message.content.filter((part) => part.type === "image_url") : []);
  assert.equal(images.length, 1);
  assert.equal(images[0].image_url.url, secondShot);
});

test("请求体尺寸：20 步后仍 <1MB，不随步数线性累积截图", () => {
  const shot = `data:image/png;base64,${"x".repeat(120 * 1024)}`;
  const panel = "页面文字".repeat(100);
  const history = [];
  const sizes = [];
  for (let step = 1; step <= 20; step++) {
    const messages = buildRequestMessages({ systemPrompt: "S", history, step, panelText: panel, screenshotDataUrl: shot });
    sizes.push(Buffer.byteLength(JSON.stringify({ model: "m", messages, temperature: 0 }), "utf8"));
    history.push(stepHistoryMessage(step, panel), { role: "assistant", content: '{"action":"scroll","dy":100}' });
  }
  assert.ok(sizes[13] < 1_000_000, `第 14 步请求体 ${sizes[13]} 应小于 1MB`);
  assert.ok(Math.max(...sizes) < 1_000_000);
  assert.ok(sizes[19] < sizes[0] * 1.5, `文本摘要增长有限：${sizes[0]} -> ${sizes[19]}`);
});

test("网关 5xx 有限重试：失败两次后第三次成功", async () => {
  let hits = 0;
  const server = await withServer(async (req, res) => {
    hits += 1;
    await readBody(req);
    if (hits < 3) {
      res.writeHead(502, { "content-type": "text/plain" });
      res.end("bad gateway");
      return;
    }
    res.writeHead(200, { "content-type": "application/json" });
    res.end(JSON.stringify({ choices: [{ message: { content: '{"action":"finish"}' } }] }));
  });
  try {
    const content = await callChatCompletion({
      baseUrl: server.url,
      apiKey: "k",
      model: "m",
      messages: [{ role: "user", content: "hi" }],
      retryDelayMs: 1,
    });
    assert.equal(content, '{"action":"finish"}');
    assert.equal(hits, 3);
  } finally {
    await server.close();
  }
});

test("网关重试边界：4xx 不重试；5xx 与网络错误有限重试后抛错", async () => {
  let hits = 0;
  const server = await withServer(async (req, res) => {
    hits += 1;
    await readBody(req);
    res.writeHead(400, { "content-type": "text/plain" });
    res.end("bad request");
  });
  try {
    await assert.rejects(callChatCompletion({ baseUrl: server.url, apiKey: "k", model: "m", messages: [], retryDelayMs: 1 }), /HTTP 400/);
    assert.equal(hits, 1);
  } finally {
    await server.close();
  }
  let flakyHits = 0;
  const flakyServer = await withServer(async (req, res) => {
    flakyHits += 1;
    await readBody(req);
    res.writeHead(503, { "content-type": "text/plain" });
    res.end("unavailable");
  });
  try {
    await assert.rejects(callChatCompletion({ baseUrl: flakyServer.url, apiKey: "k", model: "m", messages: [], retryDelayMs: 1 }), /HTTP 503/);
    assert.equal(flakyHits, 3);
  } finally {
    await flakyServer.close();
  }
  let networkAttempts = 0;
  await assert.rejects(
    callChatCompletion({
      baseUrl: "http://127.0.0.1:1", apiKey: "k", model: "m", messages: [], retryDelayMs: 1,
      fetchImpl: async () => { networkAttempts += 1; throw new TypeError("fetch failed"); },
    }),
    /fetch failed/,
  );
  assert.equal(networkAttempts, 3);
});

test("workflow 与文档：workflow_dispatch、windows-latest、timeout 30、跨轮输入齐全", async () => {
  const wf = await readFile(new URL("../../.github/workflows/user-view-review.yml", import.meta.url), "utf8");
  for (const term of ["workflow_dispatch:", "runs-on: windows-latest", "timeout-minutes: 30", "user_id:", "round:", "actions/cache@v4", "user-view-state-", "GITHUB_STEP_SUMMARY"]) {
    assert.ok(wf.includes(term), `workflow 缺 ${term}`);
  }
  assert.equal(/^\s*push:/m.test(wf), false);
  assert.equal(/^\s*pull_request:/m.test(wf), false);
  assert.ok(wf.includes("issues: write"));
  assert.ok(wf.includes("contents: read"));
});

test("场景地图：覆盖全部功能域且只给场景", async () => {
  const doc = await readFile(new URL("../../docs/user-view-scenarios.md", import.meta.url), "utf8");
  for (const domain of ["工作台", "合同台账", "模板", "字段", "公章", "相对方", "资产档案", "履约看板", "收款", "变更记录", "数据安全", "设置", "新手引导"]) {
    assert.ok(doc.includes(domain), `场景地图缺 ${domain}`);
  }
});

test("docs 同步：设计/体验质疑定义与全链路说明", async () => {
  const review = await readFile(new URL("../../docs/user-view-review.md", import.meta.url), "utf8");
  const scenarios = await readFile(new URL("../../docs/user-view-scenarios.md", import.meta.url), "utf8");
  assert.ok(review.includes("设计/体验质疑"));
  assert.ok(review.includes("设计结论："));
  assert.ok(scenarios.includes("设计/体验质疑"));
});
