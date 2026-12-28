import { normalizeDesignConclusion, normalizeDesignQuestion } from "./user-view-agent.mjs";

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
    ...(report.status ? [`结束状态：${report.status}${report.stall_reason ? `（${report.stall_reason}）` : ""}`] : []),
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
