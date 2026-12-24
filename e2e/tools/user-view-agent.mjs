#!/usr/bin/env node
// 用户视角体验评审 agent：只给场景，不给步骤。
// Playwright 打开真实发布形态的腾手界面，由网关返回的 JSON 动作自由探索，
// 写 trace.jsonl / report.json / report.md / screens，并在用户 journal 记一轮。

import { spawn, spawnSync } from "node:child_process";
import { createServer } from "node:net";
import { existsSync } from "node:fs";
import { appendFile, mkdir, mkdtemp, readFile, rm, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import path from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";

import { collectPanelText, stepHistoryMessage } from "./user-view-panel-text.mjs";
export { stepHistoryMessage };

const TOOL_DIR = path.dirname(fileURLToPath(import.meta.url));
export const REPO_ROOT = path.resolve(TOOL_DIR, "../..");
export const MAX_STEPS_LIMIT = 100;
export const DEFAULT_MAX_STEPS = 60;
export const DEFAULT_MAX_ISSUES = 5;
const DEFAULT_VIEWPORT = { width: 1440, height: 900 };

export function parseBoundedInt(raw, name, fallback, max) {
  if (raw === undefined || raw === null || String(raw).trim() === "") return fallback;
  const n = Number(String(raw).trim());
  if (!Number.isInteger(n) || n < 1) throw new Error(`${name} 必须是正整数，收到 ${JSON.stringify(raw)}`);
  if (n > max) throw new Error(`${name} 不能超过 ${max}（收到 ${n}）`);
  return n;
}

export function buildSystemPrompt({ scenario, visitCount = 0, journal = "" } = {}) {
  const text = String(scenario ?? "").trim();
  if (!text) throw new Error("buildSystemPrompt 需要 scenario");
  const identity = "你是一位长期使用的用户，长期使用「腾手」，同时也是一位设计/体验评审者。";
  const memory = visitCount > 0
    ? `你之前来过 ${visitCount} 次。以下是你之前的使用记忆：\n${String(journal ?? "").trim()}`
    : "";
  return [
    `${identity}你没有任何操作说明，也没有既定路线，请只凭自己的直觉在界面上自由探索。`,
    ...(memory ? [memory] : []),
    "",
    "本次场景：",
    text,
    "",
    "评价要求（3 条）：",
    "- 评价这条流程的设计是否合理、是否复杂：是否绕路、步骤数是否相称、术语是否易懂、是否有冗余确认。",
    "- 把设计/体验质疑写入 design_questions。",
    "- 在 design_conclusion 给出结论。",
    "",
    "你可以做的动作（每次只返回一个 JSON 对象，不要输出其它文字）：",
    '{"action":"click","x":<数字>,"y":<数字>} 点击屏幕坐标',
    '{"action":"type","text":"<文字>"} 向当前焦点输入文字',
    '{"action":"key","key":"<按键>"} 按一个键，如 Enter、Tab、Escape',
    '{"action":"scroll","dy":<数字>} 在当前鼠标位置滚动，正数向下（弹窗打开时滚的是弹窗内部区域，不是页面整体）',
    '滚动提示：滚动发生在当前鼠标所在位置；弹窗打开时如需滚动表单，请先移动鼠标到弹窗中部，固定底栏按钮（如取消、保存）不随弹窗内容滚动。',
    '{"action":"finish","summary":"<一句话总结>","findings":[{"title":"<标题>","severity":"high|medium|low","area":"<区域>","description":"<你做了什么>","expected":"<你本以为会怎样>","actual":"<你实际看到什么>","evidence":"<证据截图>"}],"design_questions":[{"title":"<设计/体验质疑标题>","why":"<为什么>","steps":"<步骤>","repro":"<复现>"}],"design_conclusion":{"verdict":"reasonable|questionable|unreasonable|not_evaluated","complexity":"simple|acceptable|complex|not_evaluated","reason":"<原因>"}} 结束探索并汇报发现（没有发现就给空数组）',
    "",
    "description 写你做了什么；expected 写你本以为会发生什么；actual 写你实际看到什么；evidence 写证据（截图文件名）。",
    "design_questions 写你在流程中发现的设计/体验质疑（没有就给空数组）；design_conclusion 的 verdict 取 reasonable|questionable|unreasonable|not_evaluated，complexity 取 simple|acceptable|complex|not_evaluated，reason 写原因。",
  ].join("\n");
}

export function extractJsonObject(text) {
  if (typeof text !== "string") throw new Error("模型响应不是文本");
  let source = text.trim();
  const fenced = source.match(/```(?:json)?\s*([\s\S]*?)```/i);
  if (fenced) source = fenced[1].trim();
  try {
    return JSON.parse(source);
  } catch {
    /* 继续在正文里找第一个完整的 JSON 对象 */
  }
  const start = source.indexOf("{");
  if (start >= 0) {
    let depth = 0;
    let inString = false;
    let escaped = false;
    for (let i = start; i < source.length; i++) {
      const ch = source[i];
      if (inString) {
        if (escaped) escaped = false;
        else if (ch === "\\") escaped = true;
        else if (ch === '"') inString = false;
      } else if (ch === '"') {
        inString = true;
      } else if (ch === "{") {
        depth++;
      } else if (ch === "}") {
        depth--;
        if (depth === 0) {
          try {
            return JSON.parse(source.slice(start, i + 1));
          } catch {
            break;
          }
        }
      }
    }
  }
  throw new Error(`无法从模型响应中解析 JSON 动作：${source.slice(0, 300)}`);
}

export function normalizeFinding(raw, index = 0) {
  const obj = raw && typeof raw === "object" ? raw : {};
  const str = (value, fallback = "") =>
    typeof value === "string" ? value.trim() : value == null ? fallback : String(value);
  const sev = str(obj.severity).toLowerCase();
  const severity = ["high", "medium", "low"].includes(sev) ? sev : "medium";
  const evidence = Array.isArray(obj.evidence) ? obj.evidence.join("; ") : str(obj.evidence);
  return {
    title: str(obj.title) || `发现 ${index + 1}`,
    severity,
    area: str(obj.area),
    description: str(obj.description),
    expected: str(obj.expected),
    actual: str(obj.actual),
    evidence,
  };
}

export function normalizeDesignQuestion(raw, index = 0) {
  const obj = raw && typeof raw === "object" ? raw : {};
  const str = (value) =>
    typeof value === "string" ? value.trim() : value == null ? "" : String(value).trim();
  return {
    title: str(obj.title) || `设计/体验质疑 ${index + 1}`,
    why: str(obj.why),
    steps: str(obj.steps),
    repro: str(obj.repro),
  };
}

export function normalizeDesignConclusion(raw) {
  const obj = raw && typeof raw === "object" ? raw : {};
  const str = (value) =>
    typeof value === "string" ? value.trim() : value == null ? "" : String(value).trim();
  const verdict = str(obj.verdict).toLowerCase();
  const complexity = str(obj.complexity).toLowerCase();
  return {
    verdict: ["reasonable", "questionable", "unreasonable", "not_evaluated"].includes(verdict) ? verdict : "not_evaluated",
    complexity: ["simple", "acceptable", "complex", "not_evaluated"].includes(complexity) ? complexity : "not_evaluated",
    reason: str(obj.reason),
  };
}

export function parseActionResponse(text) {
  const obj = extractJsonObject(text);
  if (!obj || typeof obj !== "object" || Array.isArray(obj)) throw new Error("动作必须是一个 JSON 对象");
  switch (obj.action) {
    case "click": {
      const x = Number(obj.x);
      const y = Number(obj.y);
      if (!Number.isFinite(x) || !Number.isFinite(y)) throw new Error("click 需要数字 x/y");
      return { action: "click", x, y };
    }
    case "type":
      if (typeof obj.text !== "string") throw new Error("type 需要 text");
      return { action: "type", text: obj.text };
    case "key":
      if (typeof obj.key !== "string" || !obj.key) throw new Error("key 需要 key");
      return { action: "key", key: obj.key };
    case "scroll": {
      const dy = Number(obj.dy);
      if (!Number.isFinite(dy)) throw new Error("scroll 需要数字 dy");
      return { action: "scroll", dy };
    }
    case "finish": {
      const findings = Array.isArray(obj.findings) ? obj.findings.map((f, i) => normalizeFinding(f, i)) : [];
      const designQuestions = Array.isArray(obj.design_questions)
        ? obj.design_questions.map((q, i) => normalizeDesignQuestion(q, i))
        : [];
      return {
        action: "finish",
        summary: typeof obj.summary === "string" ? obj.summary : "",
        findings,
        design_questions: designQuestions,
        design_conclusion: normalizeDesignConclusion(obj.design_conclusion),
      };
    }
    default:
      throw new Error(`未知动作：${JSON.stringify(obj.action)}`);
  }
}

export function countJournalRounds(text) {
  if (!text) return 0;
  return (text.match(/^##\s+第\s*\d+\s*轮\s*$/gm) || []).length;
}

export function resolveRound(raw, journalText) {
  const value = raw === undefined || raw === null ? "" : String(raw).trim();
  if (value) {
    const n = Number(value);
    if (!Number.isInteger(n) || n < 1) throw new Error(`ROUND 必须是正整数，收到 ${JSON.stringify(raw)}`);
    return n;
  }
  return countJournalRounds(journalText) + 1;
}

function oneLine(value) {
  return String(value ?? "").replace(/\s+/g, " ").trim();
}

export async function appendJournalEntry(stateDir, { round, scenario, summary = "", findings = [] }) {
  const journalPath = path.join(stateDir, "journal.md");
  let text = "";
  try {
    text = await readFile(journalPath, "utf8");
  } catch {
    text = "# 用户视角体验记录\n";
  }
  if (!text.endsWith("\n")) text += "\n";
  const lines = [
    `## 第 ${round} 轮`,
    `- 轮次：${round}`,
    `- 场景：${oneLine(scenario)}`,
    `- 摘要：${oneLine(summary) || "（无）"}`,
    "- 发现：",
    ...(findings.length
      ? findings.map((f) => `  - [${f.severity || "medium"}] ${oneLine(f.title)}`)
      : ["  - 无"]),
    "",
  ];
  const next = text + lines.join("\n");
  await writeFile(journalPath, next, "utf8");
  return next;
}

function describeAction(action) {
  switch (action?.action) {
    case "click": return `click (${action.x}, ${action.y})`;
    case "type": return `type ${JSON.stringify(action.text)}`;
    case "key": return `key ${action.key}`;
    case "scroll": return `scroll dy=${action.dy}`;
    case "finish": return "finish";
    default: return JSON.stringify(action);
  }
}

export function buildReportMarkdown(report, traceRows = []) {
  const findings = Array.isArray(report.findings) ? report.findings : [];
  const lines = [
    "# 用户视角体验评审报告",
    "",
    "## 场景",
    "",
    report.scenario || "",
    "",
    "## 尝试过程",
    "",
    `共探索 ${report.steps ?? traceRows.length} 步，完整记录见 trace.jsonl。`,
    "",
    ...traceRows.map((row, i) => `${i + 1}. ${describeAction(row.action)} — ${row.screenshot || ""}`),
    "",
    "## 原话感受",
    "",
    report.summary || "（无）",
    "",
    "## 发现",
    "",
  ];
  if (!findings.length) lines.push("（本轮没有发现）");
  findings.forEach((f, i) => {
    lines.push(
      `### ${i + 1}. ${f.title}`,
      "",
      `- 严重度：${f.severity}`,
      `- 区域：${f.area || "（未填）"}`,
      `- 描述：${f.description || "（未填）"}`,
      `- 我以为：${f.expected || "（未填）"}`,
      `- 我看到：${f.actual || "（未填）"}`,
      `- 证据：${f.evidence || "（未填）"}`,
      "",
    );
  });
  const designQuestions = Array.isArray(report.design_questions) ? report.design_questions : [];
  lines.push("## 设计/体验质疑", "");
  if (!designQuestions.length) lines.push("（本次走查未提出）", "");
  designQuestions.forEach((q, i) => {
    const question = normalizeDesignQuestion(q, i);
    lines.push(
      `### ${i + 1}. ${question.title}`,
      "",
      `- 为什么：${question.why}`,
      `- 步骤：${question.steps}`,
      `- 复现：${question.repro}`,
      "",
    );
  });
  const designConclusion = normalizeDesignConclusion(report.design_conclusion);
  lines.push(`设计结论：${designConclusion.verdict}（复杂度：${designConclusion.complexity}） — ${designConclusion.reason}`, "");
  lines.push("## 证据截图", "", ...(traceRows.length ? traceRows.map((r) => `- ${r.screenshot || ""}`) : ["（无）"]), "");
  return lines.join("\n");
}

export function buildStepUserMessage(step, panelText, screenshotDataUrl) {
  return {
    role: "user",
    content: [
      { type: "text", text: `第 ${step} 步的屏幕截图如下（页面文字：${panelText}）。请返回恰好一个 JSON 动作。` },
      { type: "image_url", image_url: { url: screenshotDataUrl } },
    ],
  };
}

export function buildRequestMessages({ systemPrompt, history = [], step, panelText = "", screenshotDataUrl = "" }) {
  return [{ role: "system", content: systemPrompt }, ...history, buildStepUserMessage(step, panelText, screenshotDataUrl)];
}

export function isRetryableGatewayError(error) {
  if (Number.isInteger(error?.status)) return error.status >= 500 || error.status === 429;
  return ["TimeoutError", "AbortError", "TypeError"].includes(error?.name);
}

export async function callChatCompletion({
  baseUrl,
  apiKey,
  model,
  messages,
  fetchImpl = fetch,
  timeoutMs = 180000,
  maxAttempts = 3,
  retryDelayMs = 500,
  sleepImpl = (ms) => new Promise((resolve) => setTimeout(resolve, ms)),
}) {
  const url = `${String(baseUrl).replace(/\/+$/, "")}/v1/chat/completions`;
  for (let attempt = 1; ; attempt++) {
    try {
      const response = await fetchImpl(url, {
        method: "POST",
        headers: { "Content-Type": "application/json", Authorization: `Bearer ${apiKey}` },
        body: JSON.stringify({ model, messages, temperature: 0 }),
        signal: AbortSignal.timeout(timeoutMs),
      });
      const body = await response.text();
      if (!response.ok) {
        const error = new Error(`magpie 网关请求失败（HTTP ${response.status}）：${body.slice(0, 500)}`);
        error.status = response.status;
        throw error;
      }
      let data;
      try {
        data = JSON.parse(body);
      } catch {
        throw new Error(`magpie 网关响应不是 JSON：${body.slice(0, 300)}`);
      }
      const content = data?.choices?.[0]?.message?.content;
      if (typeof content === "string") return content;
      if (Array.isArray(content)) return content.map((part) => part?.text ?? "").join("");
      throw new Error("magpie 网关响应缺少 choices[0].message.content");
    } catch (error) {
      if (attempt >= maxAttempts || !isRetryableGatewayError(error)) throw error;
      await sleepImpl(retryDelayMs * 2 ** (attempt - 1));
    }
  }
}

export function resolveCliPath(env = process.env) {
  const explicit = String(env.TENGHSHOU_CLI ?? "").trim();
  if (explicit) {
    if (!existsSync(explicit)) throw new Error(`TENGHSHOU_CLI 指向的文件不存在：${explicit}`);
    return explicit;
  }
  const candidates = [
    path.join(REPO_ROOT, "dist", "tengshou-cli-windows-amd64.exe"),
    path.join(REPO_ROOT, "dist", "tengshou-cli"),
  ];
  for (const candidate of candidates) if (existsSync(candidate)) return candidate;
  throw new Error("找不到 tengshou-cli 构建产物，请设置 TENGHSHOU_CLI 或先构建");
}

function freePort() {
  return new Promise((resolve, reject) => {
    const server = createServer();
    server.unref();
    server.on("error", reject);
    server.listen(0, "127.0.0.1", () => {
      const address = server.address();
      const port = typeof address === "object" && address !== null ? address.port : 0;
      server.close(() => resolve(port));
    });
  });
}

function runDemo(cliPath, dataDir) {
  const result = spawnSync(cliPath, ["demo", "--data-dir", dataDir], {
    encoding: "utf8",
    windowsHide: true,
    timeout: 180000,
  });
  if (result.error) throw result.error;
  if (result.status !== 0) {
    throw new Error(`tengshou-cli demo 失败（code=${result.status}）：\n${result.stderr || result.stdout}`);
  }
}

async function waitForReady(baseUrl, child, logs) {
  const deadline = Date.now() + 30000;
  for (;;) {
    if (child && child.exitCode !== null) {
      throw new Error(`tengshou-cli serve 提前退出（code=${child.exitCode}）：\n${logs()}`);
    }
    try {
      const response = await fetch(`${baseUrl}/app/api/v1/bootstrap`);
      if (response.ok) return;
    } catch {
      /* 服务还没起来，继续轮询 */
    }
    if (Date.now() > deadline) throw new Error(`等待本地服务超时：${baseUrl}\n${logs()}`);
    await new Promise((resolve) => setTimeout(resolve, 120));
  }
}

async function stopChild(child) {
  if (child.exitCode !== null) return;
  const exited = new Promise((resolve) => child.once("exit", () => resolve()));
  child.kill("SIGTERM");
  const timeout = new Promise((resolve) => {
    setTimeout(() => {
      if (child.exitCode === null) child.kill("SIGKILL");
      resolve();
    }, 5000);
  });
  await Promise.race([exited, timeout]);
}

export async function executeAction(page, action) {
  if (action.action === "click") await page.mouse.click(action.x, action.y);
  else if (action.action === "type") await page.keyboard.type(action.text);
  else if (action.action === "key") await page.keyboard.press(action.key);
  else if (action.action === "scroll") await page.mouse.wheel(0, action.dy);
  else throw new Error(`不支持的动作：${JSON.stringify(action.action)}`);
}

async function loadChromium() {
  const mod = await import("@playwright/test");
  return mod.chromium;
}

export async function runAgent(env = process.env) {
  const scenario = String(env.SCENARIO ?? "").trim();
  if (!scenario) throw new Error("SCENARIO 必填（场景文本）");
  const maxSteps = parseBoundedInt(env.MAX_STEPS, "MAX_STEPS", DEFAULT_MAX_STEPS, MAX_STEPS_LIMIT);
  const maxIssues = parseBoundedInt(env.MAX_ISSUES, "MAX_ISSUES", DEFAULT_MAX_ISSUES, 1000);
  const model = String(env.MODEL ?? "").trim() || String(env.MAGPIE_MODEL ?? "").trim();
  if (!model) throw new Error("MODEL / MAGPIE_MODEL 至少需要一个");
  const baseUrl = String(env.MAGPIE_BASE_URL ?? "").trim();
  const apiKey = String(env.MAGPIE_GATEWAY_KEY ?? "").trim();
  if (!baseUrl || !apiKey) throw new Error("MAGPIE_BASE_URL 与 MAGPIE_GATEWAY_KEY 必填");
  const seed = String(env.SEED ?? "demo").trim().toLowerCase();
  if (!["demo", "none"].includes(seed)) throw new Error(`SEED 只能是 demo 或 none，收到 ${seed}`);
  const userId = String(env.USER_ID ?? "default").trim() || "default";
  if (!/^[A-Za-z0-9._-]+$/.test(userId)) throw new Error(`USER_ID 只能含字母、数字、点、下划线和短横线：${userId}`);
  const stateDir = String(env.USER_VIEW_STATE_DIR ?? "").trim()
    ? path.resolve(String(env.USER_VIEW_STATE_DIR))
    : await mkdtemp(path.join(tmpdir(), "tengshou-user-view-"));
  const outDir = path.resolve(String(env.USER_VIEW_OUT_DIR ?? path.join(REPO_ROOT, "e2e", "user-view-review-out")));
  const cliPath = resolveCliPath(env);

  await mkdir(stateDir, { recursive: true });
  let journalBefore = "";
  try { journalBefore = await readFile(path.join(stateDir, "journal.md"), "utf8"); } catch { /* 首次没有 journal */ }
  const visitCount = countJournalRounds(journalBefore);
  const round = resolveRound(env.ROUND, journalBefore);

  await rm(outDir, { recursive: true, force: true });
  await mkdir(path.join(outDir, "screens"), { recursive: true });
  const tracePath = path.join(outDir, "trace.jsonl");
  await writeFile(tracePath, "", "utf8");

  if (seed === "demo") runDemo(cliPath, stateDir);
  const port = await freePort();
  const localUrl = `http://127.0.0.1:${port}`;
  const child = spawn(cliPath, ["serve", "--data-dir", stateDir, "--port", String(port), "--loopback"], {
    stdio: ["ignore", "pipe", "pipe"],
    windowsHide: true,
  });
  let logs = "";
  child.stdout?.setEncoding("utf8");
  child.stderr?.setEncoding("utf8");
  child.stdout?.on("data", (chunk) => { logs += chunk; });
  child.stderr?.on("data", (chunk) => { logs += chunk; });
  let browser = null;
  const startedAt = new Date().toISOString();
  const traceRows = [];
  try {
    await waitForReady(localUrl, child, () => logs);
    const chromium = await loadChromium();
    browser = await chromium.launch({ headless: true });
    const context = await browser.newContext({ viewport: DEFAULT_VIEWPORT, locale: "zh-CN" });
    const page = await context.newPage();
    await page.goto(`${localUrl}/app/`, { waitUntil: "domcontentloaded" });
    await page.waitForLoadState("load").catch(() => {});
    await page.waitForTimeout(800);

    const systemPrompt = buildSystemPrompt({ scenario, visitCount, journal: journalBefore });
    const history = [];
    let summary = "";
    let findings = [];
    let designQuestions = [];
    let designConclusion = { verdict: "not_evaluated", complexity: "not_evaluated", reason: "" };
    let finished = false;
    let steps = 0;

    for (let step = 1; step <= maxSteps; step++) {
      steps = step;
      const screenshot = `screens/step-${String(step).padStart(3, "0")}.png`;
      const shot = await page.screenshot({ type: "png" });
      await writeFile(path.join(outDir, screenshot), shot);
      let panelText = "";
      let hasDialog = false;
      try { ({ text: panelText, hasDialog } = await collectPanelText(page)); } catch { /* 页面可能尚未渲染出文本 */ }
      const dataUrl = `data:image/png;base64,${shot.toString("base64")}`;
      const messages = buildRequestMessages({ systemPrompt, history, step, panelText, screenshotDataUrl: dataUrl });
      let raw;
      try {
        raw = await callChatCompletion({ baseUrl, apiKey, model, messages });
      } catch (error) {
        const row = { step, action: { action: "error" }, panelText, screenshot, error: String(error), url: page.url(), time: new Date().toISOString() };
        traceRows.push(row);
        await appendFile(tracePath, `${JSON.stringify(row)}\n`, "utf8");
        history.push({ role: "user", content: `第 ${step} 步的模型请求失败，已跳过该步：${error.message}` });
        continue;
      }
      history.push(stepHistoryMessage(step, panelText, { hasDialog }));
      history.push({ role: "assistant", content: raw });

      let action;
      try {
        action = parseActionResponse(raw);
      } catch (error) {
        const row = { step, action: { action: "invalid" }, panelText, screenshot, error: String(error), url: page.url(), time: new Date().toISOString() };
        traceRows.push(row);
        await appendFile(tracePath, `${JSON.stringify(row)}\n`, "utf8");
        history.push({ role: "user", content: `上一条不是合法的 JSON 动作：${error.message}。请只返回一个 JSON 动作。` });
        continue;
      }
      const row = { step, action, panelText, screenshot, url: page.url(), time: new Date().toISOString() };
      traceRows.push(row);
      await appendFile(tracePath, `${JSON.stringify(row)}\n`, "utf8");
      if (action.action === "finish") {
        summary = action.summary;
        findings = action.findings;
        designQuestions = action.design_questions;
        designConclusion = action.design_conclusion;
        finished = true;
        break;
      }
      try {
        await executeAction(page, action);
        await page.waitForTimeout(350);
      } catch (error) {
        row.error = String(error);
        history.push({ role: "user", content: `这个动作执行失败：${error.message}。可以换一个动作。` });
      }
    }

    const report = {
      schema: "user-view-review-report.v1",
      scenario,
      user_id: userId,
      round,
      started_at: startedAt,
      finished_at: new Date().toISOString(),
      status: finished ? "finished" : "budget_exhausted",
      steps,
      max_steps: maxSteps,
      max_issues: maxIssues,
      summary: summary || (finished ? "（模型未给出总结）" : "达到最大步数上限，未收到 finish。"),
      findings,
      design_questions: designQuestions,
      design_conclusion: designConclusion,
    };
    await writeFile(path.join(outDir, "report.json"), `${JSON.stringify(report, null, 2)}\n`, "utf8");
    await writeFile(path.join(outDir, "report.md"), buildReportMarkdown(report, traceRows), "utf8");
    await appendJournalEntry(stateDir, { round, scenario, summary: report.summary, findings });
    console.log(`用户视角体验评审完成：${findings.length} 个发现，报告在 ${outDir}`);
    return report;
  } finally {
    if (browser) await browser.close().catch(() => {});
    await stopChild(child);
  }
}

const isMain = process.argv[1] && pathToFileURL(path.resolve(process.argv[1])).href === import.meta.url;
if (isMain) {
  runAgent(process.env).catch((error) => {
    console.error("用户视角体验评审失败：", error?.stack || error);
    process.exitCode = 1;
  });
}
