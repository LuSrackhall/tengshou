# B6 MCP 数据连接器（读 + 写 + 生成）

本文说明腾手的 MCP 连接器：形态、工具、注册方式、安全边界与验收证据。
对应 bead `te-h7l.16`；合同 PDF 生成与文档查询工具对应 `te-h7l.49`。

## 定位

腾手是**基层数据中心**：合同、相对方、字段、签名与模板版本由本机录入并
保存；外部部门要求的固定格式表由用户侧 agent 自行按格式填写。MCP 只负责
把结构化数据安全地交给用户侧 agent，**不解析、不生成、不代填外部表**，
也不做平台登录 / 自动填报。

## 形态与架构

MCP 连接器内置于桌面客户端：`tengshou-windows-amd64.exe mcp` 就是 stdio
连接器，客户只需要这一个 exe。`tengshou-cli mcp` 调用**同一份实现**
（`internal/mcpconn`），保留给高级用途——开发、测试与发布走同一条代码
路径，不存在两份连接器。完整 CLI 不随发布页分发，需要时从源码构建或取
CI 构建产物。

```
Claude Code / Claude Desktop / WorkBuddy / 用户侧 agent
        │  MCP（JSON-RPC over stdio）
        ▼
tengshou-windows-amd64.exe mcp   （桌面客户端内置，客户交付形态）
tengshou-cli mcp                 （同一实现，独立 CLI 资产）
        │  本机 HTTP（仅回环）
        ├─ GET  /api/v1/*         只读数据（令牌保护）
        └─ POST /app/api/v1/*     写操作（X-Tengshou-App + X-Tengshou-MCP）
                        │
                        ▼
             腾手桌面应用 / tengshou-cli serve
                        │  internal/service（校验、编号、变更记录）
                        ▼
                   SQLite（本机）
```

- MCP 进程**不打开 SQLite**；所有数据经由正在运行的本地 HTTP 服务。
- 因此使用前必须启动腾手桌面应用（或 `tengshou-cli serve`）。连不上时工具
  返回明确错误，不会静默失败。
- 配置中的端口被占用时，桌面应用会回退到后续 9 个端口；连接器在不带
  `--api-url` 时会自动探测这段端口。
- 桌面客户端带 `mcp` 参数启动时**不初始化窗口、不监听新端口、不打开
  数据库**，只把 stdin/stdout 接到共享连接器；桌面应用本体的行为不变。

## 快速开始

1. 启动腾手桌面应用（或在终端运行 `tengshou-cli serve`），确认数据目录。
2. 在 MCP 客户端注册下面的 stdio 命令。各平台交付形态不同，请按下表选择；
   桌面应用「设置 → MCP 接入」页会自动生成可直接复制的配置片段（含
   WorkBuddy / 豆包 / DeepSeek Harness）：

| 平台 | 连接器命令 | 说明 |
| --- | --- | --- |
| Windows | `tengshou-windows-amd64.exe mcp` | 分发包内桌面 exe（GUI + `mcp` 两种用法），客户唯一需要下载的文件 |
| macOS | `tengshou-darwin-arm64 mcp` | 桌面二进制（`腾手.app/Contents/MacOS/tengshou` 同），内置 `mcp` |
| Linux | `tengshou-cli mcp` | Linux 不构建桌面壳，连接器使用独立 CLI 资产 |

macOS 的 `tengshou-darwin-arm64.tar.gz` 解压后双击 `腾手.app` 启动桌面应用；
包内可执行文件路径为 `腾手.app/Contents/MacOS/tengshou`，独立
`tengshou-darwin-arm64` 资产仍可作 MCP 连接器。

```bash
tengshou-windows-amd64.exe mcp --data-dir "C:\Users\<用户名>\AppData\Local\Tengshou"
# 等价：tengshou-cli mcp --data-dir "/path/to/data"
```

`--data-dir` 用于读取 `config.json` 中的端口与只读数据接口令牌，不会打开
数据库。省略时使用平台默认数据目录：

| 平台 | 默认数据目录 |
| --- | --- |
| Windows | `%LOCALAPPDATA%\Tengshou` |
| macOS | `~/Library/Application Support/Tengshou` |
| Linux | `$XDG_DATA_HOME/tengshou` 或 `~/.local/share/tengshou` |

可选参数：

| 参数 / 环境变量 | 说明 |
| --- | --- |
| `--api-url` / `TENGHSHOU_API_URL` | 本机服务地址；默认 `http://127.0.0.1:<配置端口>`。只接受回环地址 |
| `--token` / `TENGHSHOU_API_TOKEN` | 只读接口令牌；默认读取 `config.json` 的 `http.token` |
| `--data-dir` | 数据目录；与全局参数含义一致 |

## 注册到 Claude Code

命令行注册（二进制路径换成实际位置；桌面 exe 与 `tengshou-cli` 等价）：

```bash
claude mcp add --transport stdio tengshou -- \
  /path/to/tengshou-darwin-arm64 mcp --data-dir "/path/to/data"
```

项目级 `.mcp.json`：

```json
{
  "mcpServers": {
    "tengshou": {
      "type": "stdio",
      "command": "/path/to/tengshou-darwin-arm64",
      "args": ["mcp", "--data-dir", "/path/to/data"]
    }
  }
}
```

## 注册到 Claude Desktop

macOS 配置：`~/Library/Application Support/Claude/claude_desktop_config.json`

```json
{
  "mcpServers": {
    "tengshou": {
      "command": "/path/to/tengshou-darwin-arm64",
      "args": ["mcp", "--data-dir", "/path/to/data"]
    }
  }
}
```

Windows 配置：`%APPDATA%\Claude\claude_desktop_config.json`

```json
{
  "mcpServers": {
    "tengshou": {
      "command": "C:\\Users\\<用户名>\\tengshou\\tengshou-windows-amd64.exe",
      "args": ["mcp", "--data-dir", "C:\\Users\\<用户名>\\AppData\\Local\\Tengshou"]
    }
  }
}
```

Windows 注意：

- JSON 中的反斜杠要写成 `\\`，且 **不会展开 `%LOCALAPPDATA%` 等环境变量**，
  请写完整路径；
- `command` 指向解压后的 `tengshou-windows-amd64.exe`（桌面客户端本身
  就是连接器）；`--data-dir` 指向桌面应用实际使用的数据目录（默认即
  `C:\Users\<用户名>\AppData\Local\Tengshou`）；
- 连接只走本机回环，不触发 Windows 防火墙对外放行。

## 注册到 WorkBuddy / 豆包 / DeepSeek Harness

桌面应用「设置 → MCP 接入」会根据当前运行位置自动填好可执行文件完整路径
与实际数据目录，并生成下列片段，可直接复制。各家字段依据公开文档整理，
**均未实机验证**，请以客户端当前界面为准。三家的接入方式都只用 stdio；
豆包与 DeepSeek Harness 另支持 HTTP 连接器，但腾手 v0.1 不提供 HTTP 形态。

### WorkBuddy（JSON · stdio）

写入 WorkBuddy 的 `mcpServers` 配置（常见 `~/.workbuddy/mcp.json`），或在
「技能 → 连接器 → 自定义连接器」添加：

```json
{
  "mcpServers": {
    "tengshou": {
      "type": "stdio",
      "command": "D:\\tengshou\\tengshou-windows-amd64.exe",
      "args": ["mcp", "--data-dir", "C:\\Users\\<用户名>\\AppData\\Local\\Tengshou"]
    }
  }
}
```

### 豆包（STDIO 表单）

在「技能 · 连接器」添加自定义连接器并选择 STDIO，命令与参数逐个填写
（每个参数一行）：

```
服务器名称：tengshou
传输类型：STDIO
命令：C:\Users\<用户名>\tengshou\tengshou-windows-amd64.exe
参数：mcp
参数：--data-dir
参数：C:\Users\<用户名>\AppData\Local\Tengshou
```

### DeepSeek Harness（插件 YAML）

通过官方插件 `@deepseek-ai/dsh-mcp-client` 接入，写入
`~/.dsh/profiles/web/cordis.patch.yml`（Windows 为
`%USERPROFILE%\.dsh\profiles\web\cordis.patch.yml`），保留 `- insert:` 行：

```yaml
- insert:
    - id: mcp-tengshou
      name: '@deepseek-ai/dsh-mcp-client'
      config:
        serverName: tengshou
        transport: stdio
        command: 'D:\tengshou\tengshou-windows-amd64.exe'
        args: ['mcp', '--data-dir', 'C:\Users\<用户名>\AppData\Local\Tengshou']
```

启动顺序不变：先启动桌面应用，再让 agent 启动连接器。

## Windows 分发包说明

Windows 预发布版提供一个分发包 `tengshou-windows-amd64.zip`，解压后只有
1 个文件：

| 文件 | 用途 |
| --- | --- |
| `tengshou-windows-amd64.exe` | 腾手客户端：桌面应用 + MCP 连接器（`mcp` 子命令），MCP 接入说明在应用「设置 → MCP 接入」页内 |

两条使用路径：

- **只用桌面应用**：双击 `tengshou-windows-amd64.exe`。
- **接入 MCP**：先启动桌面应用，打开「设置 → MCP 接入」，复制页面生成的
  配置片段（WorkBuddy / 豆包 / DeepSeek Harness，或 Claude Desktop /
  Claude Code）；连接器由 agent 以
  `tengshou-windows-amd64.exe mcp --data-dir "<数据目录>"` 启动。连接器不
  打开数据库，只连本机正在运行的腾手服务；桌面应用未启动时工具返回明确的
  连接错误。

默认数据目录为 `C:\Users\<用户名>\AppData\Local\Tengshou`
（即 `%LOCALAPPDATA%\Tengshou`）。Claude Desktop 配置见上一节的 Windows
示例：`command` 填桌面 exe 的完整路径，反斜杠写成 `\\`。

发布资产按版本号（唯一事实源 = git tag，清单由
`go run ./tools/tengshoubuild release-plan` 推导）分两档：

| 版本 | 资产数 | 内容 |
| --- | --- | --- |
| 正式版 `vX.Y.Z` | 5 | 上述 zip、独立的 Windows 桌面 exe、macOS 桌面二进制与 tar.gz、使用教程包 `tengshou-tutorial-<tag>.zip`（教程 HTML、过程录像、示例 PDF 与 SHA256SUMS） |
| 预发布 `vX.Y.Z-(alpha\|beta\|rc).N` | 8 | 上述 5 个 + 三端各一个业务验收包 `tengshou-acceptance-<tag>-<platform>.zip`（验收报告 HTML、过程录像、示例 PDF 与 SHA256SUMS） |

预发布验收包来自 main 上同一 commit 的 CI 工件，不重跑 E2E；发布任务会
等待该 run 全绿，把「打 tag 前 main 已全绿」的发版前提变成机制。macOS 三件
资产（`tengshou-darwin-arm64`、`tengshou-darwin-arm64.tar.gz`、
`tengshou-acceptance-<tag>-macos-webkit.zip`）由 `.github/workflows/build-macos.yml`
异步构建并附加到同 commit 的 Release，可能比主门禁的发布晚到。完整 CLI
（`serve` / `backup` / `restore` / `demo` 等运维用途）**不进发布页**，需要
时用 `go run ./tools/tengshoubuild build` 从源码构建，或从 CI 构建产物
获取；Linux 用户没有桌面壳，只能以这种方式获得 CLI。客户只需要桌面 exe。

本地复现同一个包（Windows，dev 与 CI 调用同一 Go 工具）：

```bash
make frontend
go run ./tools/tengshoubuild build -goos windows -goarch amd64  # Windows 桌面 exe + CLI
go run ./tools/tengshoubuild package-windows-zip dist
```

`unzip -l dist/tengshou-windows-amd64.zip` 应只列出上表中的 1 个文件；
CI 的 tag 发布任务用同一工具打包，并在发布前断言 zip 内容与资产总数。

## 工具清单

工具 schema 由 MCP `tools/list` 直接提供（JSON Schema，`additionalProperties:
false`）。共 39 个：22 个只读、17 个写；其中终止合同、删除字段、删除相对方、
删除房产、作废收据、作废账单 6 个破坏性写工具标注 `destructiveHint=true`，其余写工具标注
`readOnlyHint=false, destructiveHint=false`。

### 只读工具

| 工具 | 参数 | 用途 |
| --- | --- | --- |
| `tengshou_status` | 无 | 服务是否可用、版本 / schema、统计、年度计数、MCP 写开关 |
| `tengshou_get_data_schema` | 无 | `tengshou.data.v1` 字段说明（机器可读） |
| `tengshou_list_fields` | `entity`（contract / party / asset） | 动态字段定义：类型、必填、选项、默认值、台账 / 模板开关、适用资产类型 |
| `tengshou_list_parties` | `q`、`limit`、`offset` | 搜索档案 |
| `tengshou_get_party` | `id` | 单个档案（含 `data`） |
| `tengshou_list_contracts` | `year`、`status`、`q`、`limit`、`offset` | 合同列表；`status` 支持 draft/active/terminated/archived；`year` 省略即跨年查询 |
| `tengshou_get_contract` | `id` | 合同详情：双方、模板版本、签名资产、公章关联、PDF 记录，以及收款摘要 `payment_summary`（receivable 合同应收 / due_receivable 到期应收 / rent_received / deposit_received / outstanding 到期欠款 / prepaid 预收 / overpaid 应退 / state）与收据列表 `payments`（含作废收据） |
| `tengshou_list_signature_assets` | `contract_id`、`q`、`limit`、`offset` | 签名状态与 `content_sha256`（不含图片内容） |
| `tengshou_list_templates` | `q`、`limit`、`offset` | 模板列表与版本号（HTML / PDF 两类；不含正文） |
| `tengshou_get_template` | `id` | 模板详情（含 kind、变量；HTML 模板含正文，PDF 模板含 pdf_path / page_count / placements） |
| `tengshou_list_documents` | `contract_id`、`status`、`limit`、`offset` | 已生成 PDF 记录：合同编号、模板名称与版本、生成类型（initial / regenerate）、状态、时间与下载路径 |
| `tengshou_preflight_generation` | `template_id`、`contract_id` | 生成前只读预检：`ready`、`issues`、`warnings`、`preview_sha256`、`signatures`、`previous_documents` |
| `tengshou_list_assets` | `q`、`limit`、`offset` | 资产档案列表：名称 / 地址 / 房号搜索，含启用、租赁状态与字段值 `data`（地址、房号、面积、备注等普通字段都在 `data` 中） |
| `tengshou_get_asset` | `id` | 单个资产档案（含 `data`） |
| `tengshou_list_asset_revenue` | `q`、`asset_id`、`year`、`lease_start`、`lease_end`、`status`、`lease_status`、`limit`、`offset`、`ranking_limit` | 资产收益明细（合同口径）：按资产聚合 `contract_assets.amount` 签约应收快照的累计签约应收（整数分与元文本）、当前在租合同数、最近租期与来源合同号、无快照标记，支持筛选与排行 |
| `tengshou_list_payments` | `contract_id`、`category`、`direction`、`date_from`、`date_to`、`q`、`include_voided`、`limit`、`offset` | 收款 / 退款收据列表（最新在前）：收据号、方向、科目、日期、金额、方式、作废标记与关联原收据；默认不含作废，`include_voided=true` 时一并返回 |
| `tengshou_get_contract_settlement` | `contract_id`、`terminated_on` | 终止前结算预览：截至终止日应收、净收、应补缴 `outstanding`、应退 `refund_due`、押金已收与是否结清；与终止时留存的结算金额同一口径 |
| `tengshou_get_billing_rules` | 无 | 全局默认计费规则（7 项可配置枚举 + 默认单价 `rate_cents` 整数分）与来源 `source`（global / builtin） |
| `tengshou_get_contract_billing` | `contract_id` | 合同当前生效计费规则与来源（global / contract）、`prefill_cents` / `prefill_found` 单价预填建议与来源 `prefill_state`（contract_field / assets_monthly / assets_estimated / assets_unconvertible，空 = 无来源） |
| `tengshou_list_bills` | `contract_id`、`include_voided` | 合同账单列表（期次 / 账单号 / 周期 / 金额 / 状态 / 生成时间 / 明细 / 规则快照）；默认含已作废，`include_voided=false` 只返回未作废 |
| `tengshou_get_bill` | `id` | 单张账单：逐行计算过程（规则行 / 整月部分 / 折算部分 / 尾差调整 / 合计）与冻结规则快照 |
| `tengshou_generate_bills` | `contract_id`、`mode`、`start`、`end`、`rate_cents`、`rules` / `rule_overrides`、`persist_rules`、`note` | 按规则生成账单：`mode=whole`（默认整段一张）/ `monthly`（按月批量，末期吸收尾差）；金额由服务端计费引擎计算，不接受客户端指定金额 |

### 写工具

| 工具 | 主要参数 | 用途 |
| --- | --- | --- |
| `tengshou_create_field` | `entity`、`key`、`label`、`type`、`required`、`default_value`、`options`、`applies_to`、`group`、`in_ledger`、`in_template`、`note` | 新建动态字段，立即用于表单 / Excel / 模板；`group` 指定合同表单分组（留空归「其他约定」）；`applies_to` 限定资产字段的适用类型（空 = 全部类型，house = 房产专属） |
| `tengshou_delete_field`（破坏性） | `id`、`confirm=true` | 删除普通（非系统）字段定义；只删定义，`data` 中已录入的历史值保留（同键重建会再次看到），系统字段拒绝删除 |
| `tengshou_create_party` | `name`、`kind`、`documents[]`（`type` / `number` / `primary`）、`id_number`（兼容单值）、`rep_party_id`、`data` | 新建档案；证件类型为内置枚举，`documents` 省略时按 `id_number` 写入一条默认类型主证件；单位可用 `rep_party_id` 关联个人负责人；电话、地址、备注等普通字段随 `data` 提交 |
| `tengshou_update_party` | `id` + 可选 `kind`、`name`、`documents`、`id_number`、`rep_party_id`、`data` | 修改档案；只覆盖提供的字段，`documents` 提供时整体替换证件列表，`data` 浅合并、值为 `null` 删除该键（电话、地址、备注等普通字段也在 `data`） |
| `tengshou_delete_party`（破坏性） | `id`、`confirm=true` | 删除未被合同引用的档案；被引用返回 `in_use` |
| `tengshou_update_asset` | `id` + 可选 `asset_type`、`name`、`data`、`enabled` | 修改资产档案；只覆盖提供的字段，`data` 浅合并、值为 `null` 删除该键（地址、房号、面积、备注等普通字段都在 `data`） |
| `tengshou_delete_asset`（破坏性） | `id`、`confirm=true` | 删除未被合同引用的房产；被引用返回 `in_use` |
| `tengshou_import_template` | `file_path`（本机绝对路径，.docx / .pdf）、`name` | 导入模板；docx 由服务端转换，文件上限 40MB，同名自动升版本 |
| `tengshou_create_contract_draft` | `title`、`year`、`party_b_id` / `party_b`、`amount`、`template_id`、日期、`contract_no`、`asset_ids`、`deposit`、`data` | 新建合同草稿（状态固定 `draft`）；合同类型等普通字段随 `data` 提交。`asset_ids` 非空即按资产自动计价（S2）：金额由服务端按资产租金计算，`amount` 被忽略；`deposit` 是押金（不计入金额/应收） |
| `tengshou_renew_contract` | `contract_id` + 可选 `lease_start`、`lease_end`、`amount`、`year`、`title`、`data`、`renewal_termination_confirm` | 基于源合同新建续签**草稿**，保留 `source_contract_id` 并带出资产清单与押金；租期默认整体平移一年、签订日期为当天；计价口径沿用来源合同：手工金额合同复制原金额（`amount` 可覆盖），自动计价合同由服务端重新计算；名称中的来源年度替换为续签年度 |
| `tengshou_terminate_contract`（破坏性） | `contract_id`、`terminated_on`、`reason`、`note`、`confirm=true` | 终止生效中的合同（提前退租 / 作废 / 其他），保留台账并释放房产 |
| `tengshou_record_payment` | `contract_id`、`paid_on`、`amount`、`direction`、`category`、`method`、`note`、`related_payment_id` | 记录收款或退款；收据号由服务端按本册连续编号（如 `SJ-01-000001`），不接受客户端指定。退款必须关联同一合同、同科目、未作废的原收据，且不得超过其尚未退完的余额；收款方式限 现金 / 微信 / 支付宝 / 银行转账 / 其他（可留空） |
| `tengshou_void_payment`（破坏性） | `id`、`note`、`confirm=true` | 作废收据：号码保留、不删除、不复用，打印显示「作废」；原收据还有未作废退款时需先作废退款 |
| `tengshou_update_billing_rules` | `unit`、`month_basis`、`prorate_denominator`、`boundary`、`day_to_month`、`termination_prorate`、`rate_cents` | 保存全局默认计费规则（部分字段合并，未传字段沿用当前值）：7 项可配置枚举与默认单价 `rate_cents`（整数分，必须 > 0） |
| `tengshou_update_contract_billing` | `contract_id` + 同上计费规则字段 | 保存合同级计费规则覆盖（从全局默认继承、部分字段合并，来源变为「合同覆盖」） |
| `tengshou_void_bill`（破坏性） | `id`、`note`、`confirm=true` | 作废一张生成的账单：状态 generated → voided，账单号 / 明细 / 规则快照保留，同周期可重新生成新账单；必须用户确认后 `confirm=true` 才可调用 |
| `tengshou_generate_contract` | `template_id`、`contract_id`、`allow_stale_signature`、`kind` | 套用 PDF 模板生成合同文件；内部先预检，未通过不写记录、不产文件 |

写工具的共同约束：

- 全部复用桌面应用的 `internal/service` 校验、合同编号分配与变更记录；不接受
  绕过校验的裸 SQL。
- 变更记录 actor 固定为 `tengshou-mcp`（`X-Tengshou-MCP` 标记），与桌面 UI
  操作者、`config.json` 的 `operator` 区分。
- 终止合同、删除字段、删除相对方、删除房产、作废收据、作废账单是破坏性操作，必须由用户确认后传 `confirm=true`；缺少或
  为 `false` 时工具直接返回 `isError`，不会发出写请求。
- 被合同引用的相对方 / 房产不能删除，服务端返回 `in_use` 中文说明，应改用
  停用（房产）或改名标注（档案）。
- 合同续签与新建合同都只产生 `draft`；源合同在草稿激活前不会被终止。
  合同激活、签名采集、替换公章、字段归档与批量操作仍不在 MCP 范围。
- 模板导入由 MCP 进程直接读取本机文件（不接收 base64），`file_path` 必须是
  绝对路径且为 `.docx` / `.pdf`；`.docx` 转换需要先在「设置 → 转换器」选择
  Word 转换器。

### 计费规则与账单工具（REQ-016）

- 计费规则共 7 项可配置字段：`unit`（month / day / night）、`month_basis`（calendar / contract）、
  `prorate_denominator`（actual / 30）、`boundary`（head_only / head_tail）、
  `day_to_month`（`enabled` + `month_days` 1～31）、`termination_prorate`、`rate_cents`（整数分）。
  全局默认与合同级覆盖都用部分字段合并：未提供的字段沿用当前值；合同级覆盖按
  「合同覆盖 → 全局默认 → 内置默认」的解析链生效，`tengshou_get_contract_billing`
  的 `source` 标出全局默认或合同覆盖。
- `tengshou_generate_bills` 的 `mode` 默认 `whole`（整段一张），`monthly` 按月批量
  （末期吸收尾差，Σ 各期 == 全段一次性总额）；`start` / `end` 可限定期间。
  账单金额由服务端计费引擎以整数分计算（`amount_cents`），不接受 `amount` /
  `amount_cents` / `bill_no` 等客户端字段；同合同同周期已有 `generated` 账单会被拒。
  生成时冻结 `rule_snapshot_json`，之后改规则不影响已生成账单。
- 账单明细 `detail` 逐行展示：规则行（`rule`）、整月部分（`full_month`）、
  折算部分（`prorated`）、按日累计（`daily`）、退租末期（`termination_full_month`）、
  尾差调整（`tail_adjustment`）与合计（`total`）。
- `tengshou_void_bill` 是破坏性写工具：状态 generated → voided，账单号、明细与规则
  快照保留，同周期可重新生成新账单（新记录、新号码）。必须用户确认后传 `confirm=true`。

### 生成工具的共同约束

- `tengshou_generate_contract` 内部先执行与服务端一致的预检：未通过时返回
  `isError=true` 并逐条列出阻断项，**不写 `output_documents` 记录、不产生
  文件**；通过后才用预检返回的 `preview_sha256` 调用生成接口（服务端要求
  回传该摘要，防止预览后数据被改动）。
- `allow_stale_signature` 默认 `false`。只有用户明确确认「合同内容未实质
  变化、可复用旧签名」时才可置 `true`；它只放行 `content_changed`，其余
  阻断项仍然生效，确认行为会写入变更记录。
- 生成成功后合同可能被固定为所选模板版本；生成工具不涉及签名采集或合同激活。

## 典型 agent 流程

### 生成合同 PDF

1. `tengshou_list_templates` / `tengshou_get_template`：确认 PDF 模板与版本。
2. `tengshou_get_contract`：确认合同字段、相对方、签名状态与已生成记录。
3. `tengshou_create_contract_draft`（如尚无草稿）：录入合同数据。
4. `tengshou_preflight_generation`：确认 `ready=true`；否则把 `issues`
   转告用户先行处理。
5. `tengshou_generate_contract`：生成并返回 `{item, warnings}`。
6. `tengshou_list_documents`：核对记录；成功记录的 `download_path`
   （`/app/api/v1/documents/{id}/file`）可交给用户下载 / 打印。

### 导入模板 → 建合同 → 终止 / 续签

1. `tengshou_import_template`：用本机 `.docx` / `.pdf` 绝对路径导入模板；
   同名文件生成新版本。`.docx` 转换较慢，工具单次等待 4 分钟。
2. `tengshou_list_templates` / `tengshou_get_template`：确认新模板与版本。
3. `tengshou_create_contract_draft`：用新模板新建草稿。
4. `tengshou_renew_contract`：需要续签时基于源合同新建续签草稿；新合同激活前
   源合同保持生效。
5. `tengshou_terminate_contract`：用户要求提前结束时，先向用户复述合同编号、
   终止日期与原因，确认后传 `confirm=true`。

### 维护档案与房产

1. `tengshou_get_party` / `tengshou_get_asset`：先读取现有值。
2. `tengshou_update_party` / `tengshou_update_asset`：只传需要修改的字段；
   未提供的字段保持原值。房产的地址、房号、面积、备注等普通字段都走 `data`
   （键由 `tengshou_list_fields` 的 asset 实体给出，值为 `null` 删除该键）。
3. `tengshou_delete_party` / `tengshou_delete_asset`：仅在用户明确要求并确认后
   传 `confirm=true`；被合同引用时服务端返回 `in_use`，应改用停用 / 改名。

签名采集、合同激活、替换公章、批量操作不在 MCP 范围内；遇到时提示用户
在桌面应用内完成。

## 生成被阻断：排查表

`tengshou_preflight_generation` 与 `tengshou_generate_contract` 的
`issues[].code` 对应下列阻断项。所有处理都在桌面应用内由用户完成，
agent 不代为签名或激活。

| 阻断项 code | 含义 | 人工处理方式 |
| --- | --- | --- |
| `missing_signature` | 模板有签名位，但合同没有对应签名，或签名图片文件缺失 | 打开该合同，用手机扫码重新采集签名后再试 |
| `missing_seal` | 模板有公章位，但没有可用公章，或公章图片文件缺失 | 在「公章」页导入 / 重新导入公章，并在模板标定中指定 |
| `content_changed` | 签名采集后合同内容被修改，旧签名不能自动复用 | 重新采集签名；若确认内容未实质变化且用户明确同意，可用 `allow_stale_signature=true` |
| `missing_field` | 合同或相对方的必填字段为空 | 补齐字段后重新预检 |
| `missing_party` | 合同缺少相对方（乙方）档案，或模板引用甲方但合同未关联甲方 | 关联或新建档案，或补齐甲方信息 |
| 其它 `code` | 服务端新增的阻断项 | 按 `message` 提示处理，不要绕过预检直接生成 |

## 返回结构

`tools/call` 的 `result.content[0].text` 是 UTF-8 JSON（已缩进）：

- 列表：`{"items":[...],"total":n,"limit":50,"offset":0}`；
- 预检：直接返回服务端预检报告（`ready`、`issues`、`warnings`、
  `preview_sha256`、`signatures`、`previous_documents` 等）；
- 写操作：`{"item":{...},"warnings":[...]}`；生成 PDF 时 `item` 为新增的
  `output_documents` 记录，`warnings` 为版式提示对象数组；
- 模板导入：`{"item":{模板},"usage":{...},"warnings":[...]}`；
- 终止合同：`{"item":{合同}}`；修改档案 / 房产：`{"item":{...},"warnings":[...]}`；
  删除档案 / 房产：`{"deleted":true}`；
- 工具执行错误：`result.isError=true`，文本为中文说明 + 本地接口原始错误
  JSON，例如：

```json
{
  "error": {
    "code": "validation",
    "message": "合同名称：不能为空",
    "fields": [{"field": "title", "label": "合同名称", "message": "不能为空"}]
  }
}
```

未知工具、未知方法等协议错误使用 JSON-RPC error（`-32602` / `-32601`），
不会伪装成工具结果。

## 写开关

`config.json`：

```json
{
  "mcp": {
    "write_enabled": true
  }
}
```

- 默认 `true`；旧配置没有 `mcp` 段时按开启处理。
- 关闭后：只读工具（含生成预检与文档查询）正常；写工具（含生成合同 PDF、模板
  导入、合同终止 / 续签、档案与房产修改删除）返回 HTTP 403
  `mcp_write_disabled`，桌面 UI 的写入不受影响。预检虽然走 POST，但属于只读
  动作，不带 `X-Tengshou-MCP` 标记，因此不受写开关影响。
- **即时生效（B18）**：桌面应用「设置」页提供读写开关。写开关由 HTTP 服务的
  运行时设置持有，切换后下一次请求立即按新值判定；连接器在每次写工具调用前
  也会重新读取 `config.json`，因此无需重启 MCP 进程或桌面应用。
- 开关变更本身会以 `entity=settings`、actor=当前操作者写入变更记录；MCP
  agent 不能通过接口修改该开关（返回 403 `settings_ui_only`）。
- 状态查询：`GET /app/api/v1/mcp/status` 返回写开关、读/写工具数、agent
  操作次数与连接说明；`PUT|POST /app/api/v1/settings/mcp` 仅接受本机界面
  （回环 + `X-Tengshou-App: 1`）修改 `{"write_enabled": true|false}`。

## 安全边界

- **仅本机 stdio + 回环 HTTP**：连接器只接受 `http://127.0.0.1:<端口>` /
  `localhost`；`--api-url` 传非回环地址会在启动时报错退出。不监听端口、不
  暴露公网。
- 只读请求走 `/api/v1`，带 `Authorization: Bearer <token>`；令牌来自
  `config.json`（0600），不打印、不写日志。房产读取复用 `/app/api/v1/assets`
  的 `GET`（`/api/v1` 暂无资产端点）：仅回环可达、无写副作用，不需要
  `X-Tengshou-App`。
- 写请求走 `/app/api/v1`，必须同时满足：本机回环、`X-Tengshou-App: 1`、
  JSON 请求体，以及（MCP 请求）写开关开启。Windows / macOS 的桌面 UI 路径
  不受影响。
- MCP 进程的日志只写 stderr；stdout 仅承载 MCP 协议消息。
- 不解析、不生成、不代填外部台账模板；不做平台登录 / 自动填报。外部表由
  用户侧 agent 用本连接器提供的数据自行填写。

## 返回值示例

只读合同详情（节选）：

```json
{
  "contract": {
    "id": "ctr_...",
    "contract_no": "HT-2026-0001",
    "year": 2026,
    "title": "幸福村房屋租赁合同",
    "status": "active",
    "party_b_id": "pty_...",
    "data": {"rent": 1200}
  },
  "party_b": {"id": "pty_...", "kind": "person", "name": "张三"},
  "template": {"id": "tpl_...", "name": "租赁模板", "version": 1},
  "signatures": [
    {
      "signer_name": "张三",
      "content_sha256": "…",
      "captured_at": "2026-11-22T12:00:00Z",
      "asset_path": "assets/signatures/…png"
    }
  ],
  "seals": [],
  "documents": []
}
```

新建合同草稿：

```json
{
  "item": {
    "id": "ctr_...",
    "contract_no": "HT-2027-0001",
    "year": 2027,
    "title": "MCP 起草合同",
    "status": "draft",
    "party_b_id": "pty_..."
  },
  "warnings": ["已新建档案「王五」，可在档案页补充信息"]
}
```

预检通过后生成合同 PDF（节选）：

```json
{
  "item": {
    "id": "doc_...",
    "contract_id": "ctr_...",
    "template_id": "tpl_...",
    "template_version": 2,
    "file_path": "outputs/ctr_...-v2-20261124-080000-123456.pdf",
    "sha256": "…",
    "page_count": 1,
    "operator": "tengshou-mcp",
    "kind": "initial",
    "status": "success",
    "created_at": "2026-11-24T08:00:00Z"
  },
  "warnings": []
}
```

查询已生成文档：

```json
{
  "items": [
    {
      "id": "doc_...",
      "contract_id": "ctr_...",
      "contract_no": "HT-2026-0001",
      "template_id": "tpl_...",
      "template_name": "租赁模板",
      "template_version": 2,
      "kind": "initial",
      "status": "success",
      "created_at": "2026-11-24T08:00:00Z",
      "download_path": "/app/api/v1/documents/doc_.../file"
    }
  ],
  "total": 1,
  "limit": 50,
  "offset": 0
}
```

预检阻断时 `tengshou_generate_contract` 返回 `isError=true`，文本示例：

```
生成前置检查未通过（1 项），未生成文件、未写入 PDF 记录：
- [missing_signature] 签名位置「sig」没有乙方签名，请先扫码采集
请转告用户先在腾手桌面应用内处理这些问题，然后重试。
```

## 验收与排查

自动化测试：

```bash
go vet ./...
go test -count=1 ./...
go test -count=1 ./internal/mcp/ -v
```

`internal/mcp` 的测试会启动真实的本地 HTTP 服务（含中间件、service 校验与
变更记录），再通过 stdio 协议的进程内调用验证：

- 初始化、`tools/list`、`ping`、未知方法；
- 全部只读工具（合同 / 相对方 / 房产 / 动态字段 / 签名状态 / 模板版本 / schema）；
- 建字段、建档案、建合同草稿；变更记录 actor = `tengshou-mcp`；
- 房产读取、修改与删除：只覆盖提供的字段、`data` 浅合并（值为 `null`
  删除键）、被合同引用时 `in_use`、缺少 `confirm` 被拒；
- 相对方修改与删除：浅合并 `data`、值为 `null` 删除键、未定义键报错、
  `in_use` 与 `confirm` 校验；
- 模板导入：PDF 导入成功并返回 `usage` / `warnings`；文件不存在、非绝对路径、
  扩展名不符、空文件、超过 40MB 均返回明确错误；`PostWithTimeout` 覆盖默认
  30s 超时用于 Word 转换；
- 合同终止 / 续签：`confirm` 校验、终止后状态与二次终止冲突、续签草稿保留
  `source_contract_id` 且源合同保持生效；
- 预检通过 → 生成 PDF → 文档可查询、可经 `download_path` 下载；变更记录
  actor = `tengshou-mcp`；
- 预检阻断（模板含签名位但合同未签名）→ 生成返回 `isError`，且不产生
  `output_documents` 记录；
- `tengshou_list_documents` 的合同 / 状态过滤与分页；
- 写开关关闭时预检与文档查询仍可用、生成返回 403 `mcp_write_disabled`；
- 校验错误、重复键、未知参数、只读模式下写工具被拒绝；
- 写开关关闭时只读仍可用、桌面 UI 写入不受影响；
- 服务未启动时的清晰错误、端口回退探测、非回环地址拒绝。

`internal/mcpconn` 的测试从桌面与 CLI 共用的 `Run` 出发，用真实本地服务
验证 initialize、`tools/list`、只读与写工具，并锁定非回环地址拒绝——两个
入口只有这一条实现。

发布形态冒烟（CI 的 windows-latest 与 build-macos.yml 的 macos-15，二进制即发布形态；
三端同一命令 `go run ./tools/tengshoubuild smoke-mcp <被测二进制> <tengshou-cli>`）：

```bash
# Windows（GUI 子系统 exe，真实 stdin/stdout 管道）
go run ./tools/tengshoubuild smoke-mcp dist/tengshou-windows-amd64.exe dist/tengshou-cli-windows-amd64.exe
# macOS
go run ./tools/tengshoubuild smoke-mcp dist/tengshou-darwin-arm64 dist/tengshou-cli-darwin-arm64
# Linux（CLI 同时作为连接器与 serve 实例）
go run ./tools/tengshoubuild smoke-mcp dist/tengshou-cli-linux-amd64 dist/tengshou-cli-linux-amd64
```

两步都用桌面二进制：先在本地服务未启动时断言 `initialize` / `tools/list`，
再启动同版 `tengshou-cli serve` 后调用一次写工具成功。

手工冒烟（桌面二进制；发布资产名为 `dist/tengshou-darwin-arm64`，
本地默认 `go run ./tools/tengshoubuild build` 的产物为 `dist/tengshou`）：

```bash
tengshou-cli demo --data-dir /tmp/ts-mcp
tengshou-cli serve --data-dir /tmp/ts-mcp --port 18765 --loopback
# 另开终端：
printf '%s\n' \
  '{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"smoke","version":"0"}}}' \
  '{"jsonrpc":"2.0","method":"notifications/initialized"}' \
  '{"jsonrpc":"2.0","id":2,"method":"tools/list"}' \
  '{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"tengshou_list_contracts","arguments":{"year":2026}}}' \
  | ./dist/tengshou mcp --data-dir /tmp/ts-mcp --api-url http://127.0.0.1:18765
```

常见问题：

| 现象 | 处理 |
| --- | --- |
| `无法连接腾手本地服务` | 启动桌面应用；确认 `--data-dir` 与桌面端一致；未带 `--api-url` 时会自动探测端口回退 |
| `401 unauthorized` | 令牌不匹配：使用同一数据目录，或显式传 `--token` |
| `403 mcp_write_disabled` | `mcp.write_enabled=false`；在桌面应用「设置」页打开写开关即即时生效（也可修改 `config.json`） |
| 返回 `in_use` | 相对方 / 房产被合同引用，不能删除；改用停用（房产）或改名标注（档案） |
| 提示需要 `confirm=true` | 终止合同或删除档案是破坏性操作：先向用户复述对象并取得确认，再传 `confirm=true` |
| 导入返回 `converter_selection_required` | `.docx` 需要先在桌面应用「设置 → 转换器」选择 Word 转换器 |
| 模板导入报文件不存在 / 过大 / 扩展名不符 | `file_path` 必须是本机绝对路径的 `.docx` / `.pdf`，且不超过 40MB |
| Windows 配置不生效 | 反斜杠写成 `\\`，使用完整路径，确认 `command` 指向 `tengshou-windows-amd64.exe`（桌面客户端内置 mcp） |
| 工具列表为空 | 客户端未完成 `initialize`，或连接的是其它 MCP 服务 |

## 明确不做

- 不解析 / 生成 / 代填外部部门表格；不内置外部表模板引擎。
- 不做平台登录、自动填报、爬取或对外提交。自动填报是未来付费插件。
- 不提供签名采集、合同激活、替换公章、字段归档或批量操作：签名采集与合同激活
  仍由人在桌面应用完成。修改 / 删除只覆盖相对方与资产档案；合同只支持新建 /
  续签为草稿与显式终止（均受 `confirm` 与写开关约束）。
- 不代填外部部门表格；不承诺自动填报。
- 不通过局域网或公网提供 MCP 服务；只有本机 stdio 客户端可用。
