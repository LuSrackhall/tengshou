// 共享文案与 e2e 护栏常量：前端 shell/lanMode.ts、后端 onboarding.go 与本文件
// 保持同一口径，测试负责互校关键词不漂移。
import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { test } from "node:test";
import assert from "node:assert/strict";

const root = fileURLToPath(new URL("../..", import.meta.url));

test("loopback guidance keywords stay consistent across frontend, backend and docs", () => {
  const files = [
    "frontend/src/shell/lanMode.ts",
    "internal/service/onboarding.go",
    "docs/b8-onboarding.md",
    "docs/b5-signature.md",
    "docs/architecture.md",
    "docs/api.md",
  ];
  for (const file of files) {
    const text = readFileSync(`${root}${file}`, "utf8");
    assert.ok(text.includes("http.allow_lan"), `${file} missing http.allow_lan`);
    assert.ok(text.includes("--loopback"), `${file} missing --loopback`);
    assert.ok(text.includes("重启"), `${file} missing 重启`);
  }
});

test("useQrSession lan_required feedback contract", () => {
  const source = readFileSync(
    `${root}frontend/src/components/signatures/useQrSession.ts`,
    "utf8",
  );
  assert.match(source, /lanBlocked = computed\(\(\) => errorCode\.value === "lan_required"\)/);
  assert.match(source, /if \(lanBlocked\.value\) \{\s*return;/);
  assert.match(source, /const firstBlock = code === "lan_required" && !lanBlocked\.value/);

  for (const file of [
    "frontend/src/components/parties/EnrollSessionDialog.vue",
    "frontend/src/components/signatures/SignatureDialog.vue",
    "frontend/src/components/parties/PartySignatureDialog.vue",
  ]) {
    const text = readFileSync(`${root}${file}`, "utf8");
    assert.ok(text.includes(':disabled="starting || lanBlocked"'), `${file} missing lanBlocked disable`);
    assert.ok(text.includes("LAN_MODE_STEPS"), `${file} missing shared guidance`);
  }
});

test("bootstrap contract exposes allow_lan on both sides", () => {
  const backend = readFileSync(`${root}internal/httpapi/appapi.go`, "utf8");
  const frontend = readFileSync(
    `${root}frontend/src/api/types/bootstrap.ts`,
    "utf8",
  );
  assert.match(backend, /"allow_lan":\s+s\.opts\.Config\.HTTP\.AllowLAN/);
  assert.match(frontend, /allow_lan: boolean;/);
  assert.ok(!frontend.includes("any"));
});
