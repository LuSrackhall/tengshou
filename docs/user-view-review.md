# 用户视角体验评审（GitHub Actions 用户 agent）

一条**独立、只手动触发**的 GitHub Actions 工作流：每次只给一个用户场景
（角色、背景、想办成的事），用户视角 agent 在 GitHub-hosted Windows runner
上打开真实发布形态的腾手界面（`tengshou-cli serve` 的 `/app/`）自由探索，
把「找不到入口 / 看不懂 / 多绕了几步 / 文案不清楚」等感受整理成报告，并用
统一模板逐条开成 GitHub Issue 候选。**不是 CI 门禁**：不修改 `ci.yml`，不加
required check，不影响合并与发版。

- 工作流：`.github/workflows/user-view-review.yml`
- agent：`e2e/tools/user-view-agent.mjs`
- issue reporter：`e2e/tools/user-view-issue-reporter.mjs`
- 场景地图：`docs/user-view-scenarios.md`

## 触发

只支持 `workflow_dispatch` 手动触发：

```bash
gh workflow run user-view-review.yml --repo LuSrackhall/tengshou -f scenario='我是第一次开店的王老板，想给新店办一份租赁合同。'
```

或在 GitHub Actions 页面选「用户视角体验评审」→ Run workflow。

### 输入

| 输入 | 默认 | 说明 |
| --- | --- | --- |
| `scenario` | 空 | 场景自由文本：角色、背景、想办成的事。**只给场景，不给步骤、选择器、预期答案**；留空时按 `scenario_dimension` 从维度轮换表取一条 |
| `scenario_dimension` | `none` | 场景维度：`none` / 首次使用 / 日常主流程 / 异常与恢复 / 多角色权限 / 边界场景；`scenario` 非空时原样优先；`scenario` 与 `scenario_dimension` 都为空（默认 `none`）时报错 |
| `max_steps` | `60` | 单轮最多探索步数，上限 100（超过直接报错）；连续 3 步空转时提前结束 |
| `max_issues` | `5` | 每轮最多提交的 Issue 数 |
| `model` | 空 | 模型名，留空用仓库变量 `MAGPIE_MODEL` |
| `seed` | `demo` | `demo` 用 `tengshou-cli demo` 预置示例数据（复用已有状态目录时自动 `--reset` 重播种）；`none` 用空数据目录 |
| `user_id` | `default` | 同一用户画像的 ID，跨轮次复用数据目录与 journal 记忆 |
| `round` | 空 | 轮次编号（可选）；留空按该 user_id 的 journal 自动计数 |

所需仓库配置：secret `MAGPIE_GATEWAY_KEY`，variables `MAGPIE_BASE_URL` /
`MAGPIE_MODEL`（已配置）。workflow 权限：`contents: read`、`issues: write`；
runs-on `windows-latest`，`timeout-minutes: 30`。

## 它做什么

1. 构建 frontend → `go run ./tools/tengshoubuild build cli` → `e2e npm ci` →
   `npx playwright install chromium`（与现有 E2E 同一套发布形态）。
2. `node e2e/tools/user-view-agent.mjs`：spawn `tengshou-cli serve --data-dir
   <状态目录> --port <空闲端口> --loopback`，Playwright chromium 1440×900 /
   locale zh-CN 打开 `/app/`；循环截图 → POST `${MAGPIE_BASE_URL}/v1/chat/completions`
   （`Authorization: Bearer ${MAGPIE_GATEWAY_KEY}`，model=`MAGPIE_MODEL`）→
   解析 JSON 动作（`click` / `type` / `key` / `scroll` / `finish`）并执行，
   每步记 `trace.jsonl`；`finish` 产 `report.json` / `report.md` + `screens/`。
   每次网关请求只带当前步截图（历史步只留文本摘要，不带旧 image_url）；
   存在可见弹窗（`[role="dialog"]` 等）时，页面文字摘要优先取弹窗文本并保留首尾
   （含固定底栏操作按钮）；非弹窗与弹窗场景的历史步文本分别封顶，避免长背景
   文本把弹窗底部按钮挤出摘要。
   网关 5xx / 网络错误最多 3 次尝试（指数退避），耗尽后跳过该步继续。
   系统提示加入「不要反复点击同一位置」提示；连续 3 步点击同一位置（±12px）
   或连续 3 步重复同一动作时判定空转，`report.json` 记 `status=stalled` 与
   `stall_reason`（`repeated_click` / `repeated_action`）并提前结束，避免用满
   `max_steps` 却零发现；正常用满上限仍记 `budget_exhausted`。
   系统提示采用「长期使用的用户 + 设计/体验评审者」双重身份，并附 2-4 条评价
   要求（设计是否合理、是否复杂：是否绕路、步骤数是否相称、术语是否易懂、是否有
   冗余确认）——没有步骤列表、选择器、预期答案或源代码。
3. `node e2e/tools/user-view-issue-reporter.mjs`：读 `report.json`，按 findings 与
   `design_questions`（同一 `max_issues` 预算，findings 在前、design_questions
   在后）逐条开 GitHub Issue：标题 `[用户视角] <title>`、label
   `user-view-review`（不存在自动建）、统一模板（**场景 ID** / **口径判定提示** /
   场景 / 我做了什么 / 我看到 / 我以为 / 证据 / 严重度 / run 链接）+ 隐藏指纹
   `<!-- user-view-review:<sha256> -->`（GitHub search 去重），写 `issues.json`。
   **口径防跑偏**：`docs/user-view-scenarios.md` 的「需求范围外场景」（当前
   UV-14 / UV-21 / UV-40，假设产品尚未提供的能力）不参与维度轮换；即便人工传入
   命中，reporter 也只把发现写入 `issues.json`
   （`status: deferred_for_human_judgment`）留痕、**不自动开 Issue**，交人判断是否
   要做新功能。常态场景的 Issue 正文带「口径判定提示」：先判 fix（现有已交付
   能力内断点）还是疑似新功能（须由人判断，不自动进 fix 队列）。
   `design_questions` 的 Issue 正文带 `- 发现类型：设计/体验质疑` 与独立隐藏指纹
   `<!-- user-view-review-design-question:<sha256> -->`（独立前缀，不与 findings 混用）。
   只建 Issue，不改代码、不建珠。
4. `actions/upload-artifact@v4`（`if: always()`）上传 `e2e/user-view-review-out/`：
   `report.md`、`report.json`、`screens/*.png`、`trace.jsonl`、`issues.json`；
   step summary 写 finding 数。

## 设计/体验质疑

「设计/体验质疑」是 user-view-review 的固定发现维度：走完场景后，除 findings
之外还要评价这条流程的设计是否合理、是否复杂。

- `report.json`：顶层 `design_questions: [{title, why, steps, repro}]`（每项四个
  字符串，无发现为 `[]`）与 `design_conclusion: {verdict, complexity, reason}`
  （verdict：reasonable|questionable|unreasonable|not_evaluated；complexity：
  simple|acceptable|complex|not_evaluated）。
- `report.md`：固定小节 `## 设计/体验质疑`（在 `## 发现` 之后、`## 证据截图`
  之前；空时占位「（本次走查未提出）」），逐条列出 title/why/steps/repro，并
  输出「设计结论：<verdict>（复杂度：<complexity>） — <reason>」。
- issue reporter：为每条 `design_questions` 生成 `[用户视角] <title>` 的 Issue
  草稿，正文 `- 发现类型：设计/体验质疑`，独立隐藏指纹
  `<!-- user-view-review-design-question:<sha256> -->` 去重（不与 findings 混用）。
  `issues.json` 的 `total`/`created`/`duplicates`/`skipped` 计入 findings +
  design_questions 全部候选（同一 `max_issues` 预算，`items[].index` 为合并候选的
  0 起序号；`kind: "design_question"` 标识 design question 条目）。
- 下游进入既有 github-issue-triage → github-issue-fix 流程，不新增 role。
- 口径（2026-12-31 用户明确）：**疑似新功能必须由人判断**，不自动进 fix 队列；现有
  已交付能力内的 bug 定位确认根因后可自行修；口径不清时交人二次确认。每条 Issue 的
  正文必须用明确的中文写清「问题是什么、现有产品怎么表现、希望怎么改」，让人能直接
  看懂。

## 跨轮目录与 journal 记忆

同一 `user_id` 的状态目录 `e2e/.user-view-state/<user_id>/` 既是
`tengshou-cli serve --data-dir` 的数据目录，也存 `journal.md`；工作流用
`actions/cache@v4`（key `user-view-state-<user_id>`）跨轮保存/恢复：

- 该目录里是上一轮的合同、字段、模板等真实数据状态（首次为空 = 首次使用）；
  `seed=demo` 复用已有状态目录时由 `tengshou-cli demo --reset` 重播种（清理数据库、
  配置、资产、输出与示例模板，保留 `journal.md` 与用户导入的模板），避免同
  `user_id` 续跑时旧状态里的已签合同导致重播种失败；
- `journal.md` 每轮末尾追加本轮摘要：场景、轮次、findings；
- 下一轮 `buildSystemPrompt` 读入「你之前来过 N 次」以及之前的 journal。

首次无缓存 = 第一次使用；同一 `user_id` 再次跑 = 回访用户。新增一条用户
画像只需换一个 `user_id`。

## 全功能场景地图

`docs/user-view-scenarios.md` 只描述「什么人、什么背景、想办成什么」，覆盖
工作台、合同台账与新建合同、模板、字段、公章、相对方、资产档案、履约看板、
收款与收据、变更记录、数据安全、设置、新手引导等全部功能域；没有任何
step-by-step 脚本。**规则：新增功能必须同 PR 加 1-2 个场景。**

场景池按五个维度轮换：首次使用 / 日常主流程 / 异常与恢复 / 多角色权限 / 边界场景。
每个维度的场景 ID 轮换顺序见 `docs/user-view-scenarios.md` 的「维度轮换表」
（循环取用）；`user-view-review.yml` 的 `scenario_dimension` 输入选择维度，
`scenario` 留空时按 `github.run_number` 轮换取一条（`scenario` 非空时原样优先）；
`scenario` 与 `scenario_dimension` 都为空（默认 `none`）时 workflow 报错提示。

## 本地验证

```bash
node --check e2e/tools/user-view-agent.mjs
node --check e2e/tools/user-view-issue-reporter.mjs
node --test e2e/tools/user-view-review.test.mjs
python3 -c "import yaml; yaml.safe_load(open('.github/workflows/user-view-review.yml'))"
```

## 边界

- 不在本机运行，也不注册 self-hosted runner。
- 不做定时/自动触发，不接 CI 门禁；不自动修代码、不自动建珠。
- 评审只做建议：Issue 由现有 `github-issue-triage` 公式
  （`tengshou/gc.issue-triager`）分拣，`reproduced` 才进入
  `github-issue-fix` 流程。
