import test from "node:test";
import assert from "node:assert/strict";

import {
  DIALOG_HISTORY_TEXT_LIMIT,
  HISTORY_TEXT_LIMIT,
  PANEL_TEXT_LIMIT,
  VISIBLE_DIALOG_SELECTOR,
  collapseWhitespace,
  collectPanelText,
  formatPanelText,
  stepHistoryMessage,
  truncateWithEdges,
} from "./user-view-panel-text.mjs";
import { buildRequestMessages, buildSystemPrompt } from "./user-view-agent.mjs";

function makeFakePage({ dialogs = [], bodyText = "" } = {}) {
  return {
    locator(selector) {
      if (selector === "body") return { innerText: async () => bodyText };
      assert.equal(selector, VISIBLE_DIALOG_SELECTOR);
      return {
        count: async () => dialogs.length,
        nth(i) {
          const dialog = dialogs[i];
          return {
            isVisible: async () => dialog.visible !== false,
            innerText: async () => {
              if (dialog.throws) throw new Error("弹窗文本读取失败");
              return dialog.text;
            },
          };
        },
      };
    },
  };
}

test("EX-002 复刻：472 字符背景 + 弹窗长文本后历史含「新建合同」与「取消 保存」且不含背景串", () => {
  const bg = ("腾手 合同数据录一次 台账 编辑 终止 删除 " + "背景字段 ".repeat(90)).slice(0, 472);
  assert.equal(bg.length, 472);
  const dialog =
    "新建合同 × 基本信息 甲方（本方） （未设置） " +
    "基本信息 甲方（本方） ".repeat(40) +
    "租期 租金与押金 取消 保存";
  const text = formatPanelText({ dialogText: dialog, bodyText: bg, hasDialog: true });
  assert.ok(text.startsWith("【当前弹窗】"));
  assert.ok(text.includes("新建合同"));
  assert.ok(text.includes("取消 保存"));
  assert.equal(text.includes("背景字段"), false);
  assert.ok(text.length <= PANEL_TEXT_LIMIT);

  const msg = stepHistoryMessage(9, text, { hasDialog: true });
  assert.ok(msg.content.includes("新建合同"));
  assert.ok(msg.content.includes("取消 保存"));
  assert.ok(msg.content.length <= DIALOG_HISTORY_TEXT_LIMIT + 60);
});

test("US-1 / EX-004：弹窗文本超过 2000 字符时首尾保留并带省略标记", () => {
  const longDialog = "首段标记 新建合同 " + "中间字段内容 ".repeat(900) + " 末段标记 取消 保存";
  assert.ok(longDialog.length > 6000);
  const text = formatPanelText({ dialogText: longDialog, bodyText: "背景", hasDialog: true });
  assert.ok(text.length <= PANEL_TEXT_LIMIT);
  assert.ok(text.includes("首段标记"));
  assert.ok(text.includes("取消 保存"));
  assert.ok(text.includes("中段省略"));

  const msg = stepHistoryMessage(10, text, { hasDialog: true });
  assert.ok(msg.content.includes("首段标记"));
  assert.ok(msg.content.includes("取消 保存"));
  assert.ok(msg.content.length <= DIALOG_HISTORY_TEXT_LIMIT + 60);
  const raw = stepHistoryMessage(10, longDialog, { hasDialog: true });
  assert.ok(raw.content.includes("取消 保存"));
  assert.ok(raw.content.length <= DIALOG_HISTORY_TEXT_LIMIT + 60);
});

test("TR-3：truncateWithEdges 的 limit=12/11/10/1 边界长度不超限", () => {
  const value = "AB" + "x".repeat(100) + "YZ";
  for (const limit of [12, 11, 10, 1]) {
    const out = truncateWithEdges(value, limit);
    assert.ok(out.length <= limit, `limit=${limit} 得到 ${out.length}`);
  }
  assert.equal(truncateWithEdges("abc", 10), "abc");
  assert.ok(truncateWithEdges(value, 12).includes("中段省略"));
});

test("EX-003 / EX-005：无可见弹窗回退 body，非弹窗历史截断有界", () => {
  assert.equal(formatPanelText({ dialogText: "", bodyText: "  工作台\n台账  ", hasDialog: false }), "工作台 台账");
  assert.equal(formatPanelText({ dialogText: "弹窗文本", bodyText: "正文", hasDialog: false }), "正文");
  assert.equal(collapseWhitespace("  a\n b  "), "a b");
  const longBody = "头部标记 " + "页面内容 ".repeat(1200) + " 尾部标记";
  const msg = stepHistoryMessage(3, longBody);
  assert.ok(msg.content.length <= HISTORY_TEXT_LIMIT + 60);
  assert.ok(msg.content.includes("头部标记"));
  assert.ok(msg.content.includes("尾部标记"));
  assert.ok(stepHistoryMessage(1, "第一屏文字").content.includes("第一屏文字"));
});

test("EX-010：collectPanelText 采集异常整体降级", async () => {
  const throwing = { locator() { throw new Error("页面未渲染"); } };
  await assert.doesNotReject(async () => collectPanelText(throwing));
  assert.deepEqual(await collectPanelText(throwing), { text: "", hasDialog: false });
});

test("collectPanelText fake page：可见弹窗优先、隐藏弹窗跳过、空弹窗回退、innerText 抛错降级", async () => {
  const bg = "背景字段 ".repeat(100);
  const visible = makeFakePage({
    dialogs: [{ text: "隐藏弹窗 取消 保存", visible: false }, { text: "新建合同 基本信息 租期 取消 保存", visible: true }],
    bodyText: bg,
  });
  const got = await collectPanelText(visible);
  assert.equal(got.hasDialog, true);
  assert.ok(got.text.includes("取消 保存"));
  assert.equal(got.text.includes("背景字段"), false);
  assert.equal(got.text.startsWith("【当前弹窗】"), true);

  const hiddenOnly = await collectPanelText(makeFakePage({ dialogs: [{ text: "隐藏弹窗", visible: false }], bodyText: "  工作台\n台账  " }));
  assert.deepEqual(hiddenOnly, { text: "工作台 台账", hasDialog: false });

  const throws = await collectPanelText(makeFakePage({ dialogs: [{ text: "x", visible: true, throws: true }], bodyText: bg }));
  assert.deepEqual(throws, { text: "", hasDialog: false });

  const emptyDialog = await collectPanelText(makeFakePage({ dialogs: [{ text: " \n ", visible: true }], bodyText: "  工作台\n台账  " }));
  assert.deepEqual(emptyDialog, { text: "工作台 台账", hasDialog: false });

  const fallback = await collectPanelText(makeFakePage({ dialogs: [], bodyText: "背景".repeat(3000) }));
  assert.equal(fallback.hasDialog, false);
  assert.ok(fallback.text.length <= PANEL_TEXT_LIMIT);
});

test("TR-2：collectPanelText → stepHistoryMessage → buildRequestMessages fake-page 全链路与 { hasDialog } 反证", async () => {
  const bg = ("腾手 合同数据录一次 台账 编辑 终止 删除 " + "背景字段 ".repeat(90)).slice(0, 472);
  const dialogText = "新建合同 " + "基本信息 甲方（本方） ".repeat(200) + " 租期 租金与押金 取消 保存";
  const fakePage = makeFakePage({ dialogs: [{ text: dialogText, visible: true }], bodyText: bg });
  const { text, hasDialog } = await collectPanelText(fakePage);
  assert.equal(hasDialog, true);
  assert.ok(text.length <= PANEL_TEXT_LIMIT);
  assert.ok(text.includes("新建合同"));
  assert.ok(text.includes("取消 保存"));
  assert.equal(text.includes("背景字段"), false);

  const step = 7;
  const msg = stepHistoryMessage(step, text, { hasDialog });
  assert.ok(msg.content.includes("新建合同"));
  assert.ok(msg.content.includes("取消 保存"));
  assert.ok(msg.content.length > HISTORY_TEXT_LIMIT + 60);
  assert.ok(msg.content.length <= DIALOG_HISTORY_TEXT_LIMIT + 60);

  const messages = buildRequestMessages({ systemPrompt: "sys", history: [msg], step, panelText: text, screenshotDataUrl: "" });
  const currentSerialized = JSON.stringify(messages[messages.length - 1]);
  assert.ok(currentSerialized.includes("新建合同"));
  assert.ok(currentSerialized.includes("取消 保存"));
  assert.equal(currentSerialized.includes("背景字段"), false);

  const withoutOption = stepHistoryMessage(step, text);
  assert.ok(withoutOption.content.length < DIALOG_HISTORY_TEXT_LIMIT);
  assert.ok(msg.content.length > withoutOption.content.length);
  assert.ok(withoutOption.content.includes("取消 保存"));
});

test("AC-4：buildSystemPrompt 的 scroll 提示含鼠标与弹窗内部且不含禁用词", () => {
  const prompt = buildSystemPrompt({ scenario: "测试场景" });
  assert.ok(prompt.includes("鼠标"));
  assert.ok(prompt.includes("弹窗内部"));
  assert.ok(prompt.includes("scroll"));
  for (const term of ["selector", "选择器", "data-testid", "预期答案"]) {
    assert.equal(prompt.includes(term), false);
  }
});
