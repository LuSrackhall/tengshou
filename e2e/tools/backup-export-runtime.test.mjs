// 备份导出可定位信息的负路径与分支运行时测试（issue #265，CI blocking）。
// 由 e2e/package.json 的 npm run test:tools（node --test tools/*.test.mjs）执行。
// 用 Node 24 内置 stripTypeScriptTypes 加载 frontend 真实源码并在 vm 中以 DOM stub
// 执行，不复制实现逻辑、不依赖浏览器/固定端口/外网。
import test from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { stripTypeScriptTypes } from "node:module";
import { createContext, runInContext } from "node:vm";
import { fileURLToPath } from "node:url";

const ROOT = fileURLToPath(new URL("../..", import.meta.url));
const DOWNLOAD_SRC = `${ROOT}/frontend/src/ui/download.ts`;
const VIEW_SRC = `${ROOT}/frontend/src/components/data/DataSecurityView.vue`;

function stripAndRun(source, sandbox) {
  const stripped = stripTypeScriptTypes(source, { mode: "strip" })
    .replace(/^\s*import\s+.*?;\s*$/gm, "")
    .replace(/^export\s+function\s+/gm, "function ");
  const context = createContext(sandbox);
  runInContext(stripped, context, { filename: "real-source.ts" });
  return context;
}

function makeDownloadHarness() {
  const source = readFileSync(DOWNLOAD_SRC, "utf8");
  const links = [];
  const revoked = [];
  const timers = [];
  const sandbox = {
    URL: {
      createObjectURL: (blob) => `blob:mock/${blob.size}`,
      revokeObjectURL: (url) => revoked.push(url),
    },
    document: {
      createElement: (tag) => {
        assert.equal(tag, "a");
        const link = {
          href: "",
          download: "",
          appended: false,
          clicked: false,
          removed: false,
          appendChild() {},
          click() {
            this.clicked = true;
          },
          remove() {
            this.removed = true;
          },
        };
        links.push(link);
        return link;
      },
      body: {
        appendChild: (link) => {
          link.appended = true;
        },
      },
    },
    setTimeout: (fn, ms) => {
      timers.push({ fn, ms });
      return timers.length;
    },
  };
  const ctx = stripAndRun(source, sandbox);
  return {
    saveDownloadedFile: ctx.saveDownloadedFile,
    links,
    revoked,
    timers,
  };
}

function makeBlob(size) {
  return { size };
}

test("saveDownloadedFile 真实源码：逐字返回落盘文件名且与 a[download] 一致", () => {
  const cases = [
    { file: { blob: makeBlob(516431), filename: "tengshou-backup-20261231-011146.zip" }, fallback: "tengshou-backup.zip", force: false, want: "tengshou-backup-20261231-011146.zip" },
    { file: { blob: makeBlob(1024), filename: null }, fallback: "tengshou-backup.zip", force: false, want: "tengshou-backup.zip" },
    { file: { blob: makeBlob(0), filename: "" }, fallback: "tengshou-backup.zip", force: false, want: "tengshou-backup.zip" },
    { file: { blob: makeBlob(2048), filename: "tengshou-backup-20261231-011146.zip" }, fallback: "tengshou-backup.zip", force: true, want: "tengshou-backup.zip" },
  ];
  for (const c of cases) {
    const h = makeDownloadHarness();
    const got = h.saveDownloadedFile(c.file, c.fallback, c.force);
    assert.equal(got, c.want);
    assert.equal(h.links.length, 1);
    assert.equal(h.links[0].download, got);
    assert.equal(h.links[0].appended, true);
    assert.equal(h.links[0].clicked, true);
    assert.equal(h.links[0].removed, true);
    assert.match(got, /^[^/\\]+$/);
    assert.equal(h.timers.length, 1);
    assert.equal(h.timers[0].ms, 2000);
    assert.equal(h.revoked.length, 0);
    h.timers[0].fn();
    assert.deepEqual(h.revoked, [`blob:mock/${c.file.blob.size}`]);
  }
});

/** 从 DataSecurityView.vue 真实 <script setup> 抽取 exportBackup 函数体。 */
function extractExportBackup(script) {
  const start = script.indexOf("async function exportBackup()");
  assert.notEqual(start, -1, "DataSecurityView.vue 缺少 exportBackup");
  let depth = 0;
  let end = -1;
  for (let i = script.indexOf("{", start); i < script.length; i += 1) {
    if (script[i] === "{") depth += 1;
    if (script[i] === "}") {
      depth -= 1;
      if (depth === 0) {
        end = i + 1;
        break;
      }
    }
  }
  assert.notEqual(end, -1, "exportBackup 函数体未闭合");
  return script.slice(start, end);
}

function makeExportBackupHarness(downloadBackupImpl) {
  const script = readFileSync(VIEW_SRC, "utf8").match(/<script setup[^>]*>([\s\S]*?)<\/script>/)?.[1];
  assert.ok(script, "DataSecurityView.vue 缺少 <script setup>");
  const exportBackupSrc = extractExportBackup(script);
  const viewSandbox = {
    ref: (initial) => ({ value: initial }),
    toast: (...args) => viewSandbox.toasts.push(args),
    toasts: [],
    errorMessage: (error) => `错误：${error.message}`,
    downloadBackup: downloadBackupImpl,
    loadStatus: async () => {
      viewSandbox.loadStatusCalls += 1;
    },
    loadStatusCalls: 0,
    lastExport: { value: null },
    exporting: { value: false },
  };
  const dl = makeDownloadHarness();
  viewSandbox.saveDownloadedFile = dl.saveDownloadedFile;
  stripAndRun(
    `${exportBackupSrc}\nglobalThis.runExport = exportBackup;`,
    viewSandbox,
  );
  return { viewSandbox, dl };
}

test("DataSecurityView.vue 真实 exportBackup：成功展示同一文件名，失败清空 lastExport 并复位 exporting", async () => {
  const ok = makeExportBackupHarness(async () => ({
    blob: makeBlob(516431),
    filename: "tengshou-backup-20261231-011146.zip",
  }));
  await ok.viewSandbox.runExport();
  assert.equal(ok.viewSandbox.lastExport.value.filename, "tengshou-backup-20261231-011146.zip");
  assert.equal(ok.viewSandbox.lastExport.value.size, 516431);
  assert.match(ok.viewSandbox.lastExport.value.exportedAt, /^\d{4}-\d{2}-\d{2}T/);
  assert.equal(ok.viewSandbox.toasts.length, 1);
  assert.equal(ok.viewSandbox.toasts[0][0], "已下载 tengshou-backup-20261231-011146.zip；导出记录已写入变更记录");
  assert.equal(ok.viewSandbox.exporting.value, false);
  assert.equal(ok.viewSandbox.loadStatusCalls, 1);

  // EX-004：先成功一次，再让 downloadBackup reject，断言旧文件名不残留。
  const fail = makeExportBackupHarness(async () => {
    throw new Error("导出失败");
  });
  fail.viewSandbox.lastExport.value = {
    filename: "tengshou-backup-20261230-000000.zip",
    exportedAt: "2026-12-30T00:00:00.000Z",
    size: 1024,
  };
  await fail.viewSandbox.runExport();
  assert.equal(fail.viewSandbox.lastExport.value, null);
  assert.equal(fail.viewSandbox.toasts.length, 1);
  assert.equal(fail.viewSandbox.toasts[0][0], "错误：导出失败");
  assert.equal(fail.viewSandbox.toasts[0][1], true);
  assert.equal(fail.viewSandbox.exporting.value, false);
  assert.equal(fail.viewSandbox.loadStatusCalls, 0);
  assert.equal(fail.dl.links.length, 0);
});
