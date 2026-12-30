// 校验公章页首屏说明、高级说明与公章↔模板引导新入口文案已同步进前端
// 构建产物（issue #245 / #246）。由 CI frontend job 在 `npm run build`
// 之后执行；只使用 Node 内置模块。
import { readFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

const here = dirname(fileURLToPath(import.meta.url));
const sourcePath = join(here, "..", "src", "components", "seals", "SealsView.vue");
const templatesSourcePath = join(
  here,
  "..",
  "src",
  "components",
  "templates",
  "TemplatesView.vue",
);
const distPath = join(
  here,
  "..",
  "..",
  "internal",
  "httpapi",
  "web",
  "app",
  "dist",
  "tengshou-ui.js",
);

// 与 internal/httpapi/seal_hint_copy_test.go 的 oldSealHint 字面一致。
const oldSealHint =
  "记录文件路径与 SHA-256 摘要，不塞进数据库单元格。可关联到单位与多份合同；模板中的盖章占位决定它在 PDF 中的位置与大小。";

function fail(message) {
  console.error(`公章页说明构建产物检查失败：${message}`);
  process.exit(1);
}

function normalizeWhitespace(raw) {
  return String(raw ?? "").replace(/\s+/g, " ").trim();
}

/** 提取 id 指定按钮的内部文本；必须恰好命中 1 次且非空。 */
function extractButtonText(fileLabel, raw, id) {
  const pattern = new RegExp(`<button[^>]*id="${id}"[^>]*>([\\s\\S]*?)</button>`, "g");
  const matches = [...raw.matchAll(pattern)];
  if (matches.length !== 1) {
    fail(
      `${fileLabel} 中 id="${id}" 的 <button> 应恰好命中 1 次，实际 ${matches.length} 次`,
    );
  }
  const text = normalizeWhitespace(matches[0][1]);
  if (!text) {
    fail(`从 ${fileLabel} 提取的 #${id} 按钮文案为空，无法做构建产物同步断言`);
  }
  return text;
}

const source = readFileSync(sourcePath, "utf8");
const templatesSource = readFileSync(templatesSourcePath, "utf8");
const hintMatches = [
  ...source.matchAll(/<p[^>]*id="sealHint"[^>]*>([\s\S]*?)<\/p>/g),
];
if (hintMatches.length !== 1) {
  fail(
    `SealsView.vue 中 id="sealHint" 的 <p> 应恰好命中 1 次，实际 ${hintMatches.length} 次`,
  );
}
const hintText = normalizeWhitespace(hintMatches[0][1]);
if (!hintText) {
  fail("从 SealsView.vue 提取的 #sealHint 文本为空，无法做构建产物同步断言");
}
const nextText = extractButtonText("SealsView.vue", source, "sealNextTemplatesBtn");
const goSealsText = extractButtonText(
  "TemplatesView.vue",
  templatesSource,
  "templateEmptyGoSealsBtn",
);

let dist;
try {
  dist = readFileSync(distPath, "utf8");
} catch (error) {
  fail(
    `无法读取构建产物 ${distPath}，请先执行 npm run build（${error?.message ?? error}）`,
  );
}

if (dist.includes(oldSealHint)) {
  fail("构建产物仍包含旧的公章页技术化说明原句");
}
const normalizedDist = normalizeWhitespace(dist);
if (!normalizedDist.includes(hintText)) {
  fail(`构建产物未包含当前 #sealHint 文案，请重新执行 npm run build：${hintText}`);
}
if (!dist.includes("SHA-256 摘要")) {
  fail("构建产物未包含高级说明中的「SHA-256 摘要」，高级存储信息可能丢失");
}
if (!normalizedDist.includes(nextText)) {
  fail(
    `构建产物未包含公章页下一步入口文案，请重新执行 npm run build：${nextText}`,
  );
}
if (!normalizedDist.includes(goSealsText)) {
  fail(
    `构建产物未包含模板页空态公章入口文案，请重新执行 npm run build：${goSealsText}`,
  );
}

console.log(
  "公章页说明构建产物检查通过：旧句已移除，新业务化文案、高级说明与新入口文案均已进入 bundle。",
);
