# 架构说明（B1 工程地基）

## 设计目标

- **单机离线**：数据与模板都在本机，无对外服务器；电脑可正常上网。
- **一次录入**：合同结构化数据是唯一事实来源，PDF 与台账都由它产出。
- **可替换的壳**：Wails 桌面壳只是窗口；同一套本地 Web UI 与 HTTP 服务
  也可用 CLI 启动，便于测试、演示与无图形环境运行。
- **为后续 bead 留接口**：B2 动态字段、B3 模板管理、B5 签名页、B6 MCP、
  B9 备份恢复、B10 Windows 打包都基于本层扩展。

## 组件

```
┌──────────────────────────────┐
│ cmd/tengshou（Wails v3 壳）   │
│  ├─ 应用窗口（WebView）       │
│  └─ Assets.Handler ───────┐  │
└───────────────────────────┼──┘
                            ▼
┌──────────────────────────────────────────────┐
│ internal/httpapi（本机 HTTP 服务）            │
│  GET /                测试页（公开）          │
│  GET /app/            台账应用（本机界面）    │
│  GET /api/v1/health   健康检查（公开）        │
│  GET /api/v1/*        只读数据（需令牌）      │
│  /app/api/v1/*        应用写入面（仅回环）    │
└───────────────┬──────────────────────────────┘
                │ service：校验 / 编号 / 变更记录
┌───────────────▼──────────────┐   ┌──────────────────────────┐
│ internal/service             │   │ internal/xlsx            │
│  字段 / 档案 / 合同 / Excel  │   │  动态模板 / 台账 / 解析  │
└───────────────┬──────────────┘   └──────────────────────────┘
                │ 只读连接（mode=ro + query_only）
┌───────────────▼──────────────┐   ┌──────────────────────────┐
│ internal/store（SQLite）      │   │ internal/pdfdoc           │
│  迁移 / 写入 / 只读查询       │◄──┤  HTML → 布块 → 排版 → PDF │
│  parties/contracts/...        │   │  中文 / 分页 / 图片 / 表格 │
└───────────────▲──────────────┘   └──────────────┬───────────┘
                │                                  │
┌───────────────┴──────────────┐   ┌───────────────▼───────────┐
│ internal/doctopdf             │   │ internal/overlay          │
│  Word/WPS/LibreOffice → PDF   │   │  套印层 → pdfcpu 合成     │
└──────────────────────────────┘   └───────────────────────────┘

┌──────────────────────────────┐   ┌───────────────────────────┐
│ cmd/tengshou-cli             │   │ internal/demo             │
│  demo / serve / render /     │   │  示例数据 + 签名 PNG      │
│  backup / mcp                │   └───────────────────────────┘
└──────────────────────────────┘
```

`internal/app` 负责装配：配置 → 日志 → 数据库 → 只读连接 → PDF 生成器（懒加载）。

`tengshou-windows-amd64.exe mcp` 与 `tengshou-cli mcp`（共用
`internal/mcpconn`）是 B6 的 stdio MCP 连接器：不打开 SQLite，经回环 HTTP
读取 `/api/v1`、写入 `/app/api/v1`；写工具受 `mcp.write_enabled` 控制，变更
记录 actor 为 `tengshou-mcp`。连接器自身不监听端口、不接受非回环地址。

## 数据模型

| 表 | 作用 |
| --- | --- |
| `parties` | 档案（个人 / 组织），`data_json` 存动态字段；带类型证件在 `party_documents`，单位负责人在 `rep_party_id` |
| `contracts` | 合同台账（内核列 `contract_no` 唯一不可变、`year`、名称、金额、双方、状态、租期与签订日期；合同类型等普通字段存 `data_json`；`source_contract_id` 记录续签来源，仅创建时写入且不进入内容指纹；S2 新增 `pricing_mode`（manual 手工金额 / assets 按资产自动计价）、`deposit`（押金，不计入应收）与 `termination_receivable`（终止结算金额，NULL=未结算）；`asset_id` 保留为第一件资产的兼容镜像；读取时派生 `expiry_state` 与剩余天数 `days_remaining`（COUNT-1，不落库、不改状态） |
| `contract_assets` | 合同→资产 1:N 关联与签约租金快照（S2）：每行保存该资产的 `rent_scheme` 与三种租金快照、`position` 顺序和本次租期的全额应收 `amount`；合同删除时 `ON DELETE CASCADE` 级联清理，资产被任何合同引用时禁止删除 |
| `payments` | 收款 / 退款收据（S4，0023 迁移）：每笔绑定一份合同（`ON DELETE RESTRICT`，有收款或退款记录的合同不能删除）；`direction`（in/out）与 `category`（rent/deposit/other）带 CHECK，作废只置 `voided=1` 并保留号码；`receipt_no` 部分唯一索引（空串不生效），号码由服务端按本册连续分配（`SJ-01-000001`，跨年不重置、写满换本、作废不复用），本册高水位存 `app_meta`；合同详情读取时派生 `payment_summary`（receivable = 合同全额或已存终止结算额；due_receivable = 自动计价合同按自然月期初截至今日的到期应收，手工/历史合同等于 receivable；outstanding 只算到期未收，prepaid 单独展示）与收据列表 `payments` |
| `assets` | 资产档案（v0.2 仅房产 `asset_type=house`）：只有名称是内核列；地址 / 房号 / 面积 / 备注是普通字段，值与自定义字段一起存 `data_json`；在租 / 空置由合同派生，不落库；S3 起读取时还派生当前租户 / 合同 / 到期日、剩余天数（`days_remaining`）、在租合同数、资产应收快照与空置天数 |
| `field_definitions` | 可配置字段定义（实体 contract / party / asset、键、类型、必填、默认值、台账/模板开关、内置、归档、排序、适用资产类型） |
| `change_log` | 追加式变更记录（谁、何时、改了什么、字段级 diff） |
| `templates` | 模板版本，按 `(name, version)` 唯一；`kind=html` 存 HTML，`kind=pdf` 存原始 Word/PDF 路径、转换 PDF、页数与位置映射（`mapping_json`） |
| `signature_assets` | 签名图片元数据（路径、SHA-256、尺寸、采集时间、合同与内容版本关联） |
| `output_documents` | 已生成 PDF（合同、模板版本、路径、摘要、页数） |
| `schema_migrations` | 迁移记录 |
| `app_meta` | 应用元数据键值 |

设计取舍：

- **内核字段 + JSON 扩展**：合同编号、年度、名称、相对方、金额、签订日期、
  租期与状态映射为一等列；其余字段（含合同类型、相对方电话 / 地址 / 备注）
  是普通动态字段，存 `data_json`。两者都由 `field_definitions` 驱动表单、
  Excel 与模板，运行时新增字段无需迁移表结构。资产档案同一口径：只有名称是
  内核列，地址 / 房号 / 面积是房产专属默认字段（`applies_to=house`）、备注为
  通用默认字段，四者与自定义字段一样存 `assets.data_json`；
  资产字段可限定适用资产类型（空 = 全部类型，`house` = 房产专属）。名称是系统
  必填锁定字段，其余普通字段的必填由用户在「字段」页配置，服务端 422
  逐字段复核。
- **签名与模板解耦**：签名是独立资产，合同只引用；同内容换模板重出 PDF
  不需要重新签名（对应需求「同内容换壳」）。签名记录同时保存采集时的
  `content_sha256`，可判断它对应哪一版合同内容。
- **多资产与租金快照（S2）**：合同与资产是 1:N（`contract_assets`），金额由
  服务端按每件资产的签约租金快照逐件计价后合计：新建/草稿按资产档案当前租金
  重新快照，已签约沿用快照。签约后合同内容锁定（只能更换模板或按生命周期
  前进），占用校验逐资产进行。口径见 [rental-billing.md](rental-billing.md)。
- **履约看板（S5）**：三维状态（租期 / 收款 / 待办）全部在读取时派生、
  不落库：租期状态按可调阈值（默认 30 天，只影响看板边界与颜色）从状态与
  到期日判断，收款状态复用 S4 的租金净额摘要，待办由前两者组合。收款摘要
  增加读时派生的「到期应收」（自动计价合同按自然月期初到期，手工合同等于
  合同应收）与「预收」；欠款只按到期未收计算，未来租金不再计为欠款。看板
  候选只含生效与已终止（未归档）合同；汇总卡在轴过滤之前按 year/q 范围
  计数，勾选某一维度不改变其它维度的卡片。在租资产月租金合计沿用 S3 资产
  视图的折算口径（A 月租 / B 日租×当月天数 / C 年租÷12）。
- **签名采集与流程解耦**：签名是数据而非流程步骤；手机扫码页只负责采集，
  合同是否生效、什么时候出 PDF 由业务决定。
- **迁移文件嵌入二进制**：`internal/store/migrations/*.sql` 按版本顺序执行，
  空库 / 旧库都能升级；迁移在事务内完成并记录。

## PDF 流水线

1. `html/template` 以 `TemplateData` 渲染模板（严格模式：缺失键报错）。
2. `ParseHTML` 把 HTML 解析为受支持的块模型（标题、段落、列表、表格、图片、
   分页、水平线），解析有限的行内样式。
3. `Render` 在 A4 画布上排版：中文按字断行、行首行尾标点避让、西文按词断行；
   段落跨页、表格行跨页（重复表头）、图片按可用空间缩放换页。
4. `WritePDFFile` 用 `tdewolff/canvas` 的 PDF 渲染器输出，字体自动子集化，
   写入临时文件后原子重命名，同时计算 SHA-256 与页数。
5. 生成记录写入 `output_documents`。

**文字可提取性**：CJK 字体在 GSUB 替换后可能产生「无反向 cmap」的字形，
导致 PDF 的 ToUnicode 缺字。流水线显式关闭 `ccmp/locl/vert/...` 替换，
保证每个汉字都能被复制 / 搜索 / 提取。

## 应用写入面与 Excel

- `/app/` 是内嵌的单页台账界面：年度切换、合同/档案表单、字段管理、变更记录、
  Excel 模板/导入/导出、PDF 模板导入与拖框标定。纯原生 JS，无构建步骤；PDF.js
  随包本地提供，CSP 只允许自身脚本、样式与同源 worker。
- `/app/api/v1/*` 是唯一写入面：仅本机回环、写请求需 `X-Tengshou-App: 1`、
  校验同源/回环/桌面 WebView 的 Origin；所有写入经 `internal/service`。
- Excel 模板与台账列由当前字段定义生成；导入支持列名映射、预览、错误行报告、
  同编号合并更新（空白单元格保持原值）。导出→改→导回与 B14 共用合并语义。
- 续签（B7）走 `GET /app/api/v1/contracts/{id}/renewal-draft`：服务端返回预填的
  新建合同输入与来源摘要，保存时在 `POST /app/api/v1/contracts` 带
  `source_contract_id`。续签只复制合同字段与动态数据，不复制签名 / 公章 / PDF；
  新合同仍按 B4 预检与签名流程出件。详见 [b7-renewal.md](b7-renewal.md)。

## PDF 模板与套印（B3）

1. 导入 `.docx`：Windows 跟随系统默认 .docx 程序（HKCU 的 UserChoice →
   ProgId → CLSID → LocalServer32），映射到 Microsoft Word / WPS Office /
   LibreOffice 中已安装的可用项；无法识别或不可用时，仅一个可用项则直接使用
   （唯一可用），多个可用项要求用户先选择（选择持久化在 config 的
   `converter.mode`，可随时切回自动）；其他平台固定 LibreOffice headless；
   也可直接导入用户已导出的 PDF。
2. `internal/overlay` 用 tdewolff/canvas 生成与模板页等尺寸的透明套印层：按标定
   位置绘制中文文字（自动换行/缩字号）、签名与公章 PNG。
3. pdfcpu v0.11.0 以多页 PDF 水印方式把套印层逐页贴到模板 PDF（Scale=1、
   左下角对齐、无旋转），保持原 PDF 的矢量内容与分页。
4. 预览与生成都走同一套渲染；生成前必须持有针对该合同内容与模板版本的预览摘要。
5. 模板每个版本一行，合同 `template_id` 固定具体版本，旧合同按旧版本重出。

细节（坐标、绑定键、版本、接口与警告）见 [b3-templates.md](b3-templates.md)。

## 本地服务与安全

- 默认绑定 `0.0.0.0:8765`，供同一局域网手机打开测试页 / 签名页；`--loopback` 或
  `allow_lan=false` 时只绑定 `127.0.0.1`。
- `GET /app/api/v1/bootstrap` 下传 `allow_lan`（唯一真值源 `Config.HTTP.AllowLAN`），
  前端以 `modeReady` / `allowLan: boolean | null` 区分模式未知与确定仅本机；仅
  `allow_lan=false` 时禁用自助建档二维码 / 海报入口并展示切换指引与设置页只读
  运行模式卡。切换方式：把 `config.json` 的 `http.allow_lan` 改为 `true`（或启动
  时去掉 `--loopback`），保存后重启腾手；手机与电脑连接同一 Wi-Fi 后即可扫码。
- 测试页与 `/api/v1/health` 公开；数据端点要求
  `Authorization: Bearer <token>`（或 `X-Api-Token`）。
- 令牌首次运行自动生成并写入 `config.json`（0600）。
- 服务只注册 GET 路由；路由层天然拒绝其它方法，事务层另有 `PRAGMA query_only`
  的只读连接，双重保证无写入面。
- **B5 签名页**是唯一对局域网开放的写入口：`/sign/<token>` 使用一次性短时令牌，
  路由守卫拒绝公网来源（只接受回环 / 私网 / 链路本地地址），提交要求 JSON +
  `X-Tengshou-Sign` 头（强制预检），CSP 禁止外部资源。应用写接口 `/app/api/*`
  仍只允许回环。
- **B6 MCP 写工具**复用 `/app/api/v1`：带 `X-Tengshou-MCP: 1` 的写请求在
  `mcp.write_enabled=false` 时返回 403，并以 actor=tengshou-mcp 记入变更记录；
  连接器只接受回环地址，自身不监听端口。详见 [mcp.md](mcp.md)。
- **B18 实时同步**：`GET /app/api/v1/events`（SSE）以 change_log 为游标推送
  外部写入，界面按实体增量刷新；SSE 报错或迟迟不 open（Windows 桌面壳的资产
  通道无法流式传输，连接会静默挂起）时，前端降级为 3 秒轮询。MCP 写开关
  由 `config.Settings` 运行时持有并持久化到 `config.json`，切换即时生效；
  合同 / 档案详情与变更记录页展示谁改了什么，并区分人工与 Agent 来源。详见
  [b18-realtime-audit.md](b18-realtime-audit.md)。
- 响应带 `nosniff`、`no-referrer`、`X-Frame-Options: DENY`、页面 CSP。
- HTTP 服务设置读写 / 空闲超时与最大请求头，避免慢连接占用。

## 配置与日志

- `config.json`：HTTP 端口 / 绑定 / 令牌、PDF 字体与页边距、日志级别与大小、
  签名有效期、MCP 写开关（`mcp.write_enabled`，默认开）。
- 环境变量：`TENGHSHOU_DATA_DIR`、`TENGHSHOU_FONT`。
- 日志：`log/slog` JSON 输出到 `<data>/logs/tengshou.log` 并镜像 stderr；
  启动时超过大小阈值轮转为 `.1`。

## 备份

`VACUUM INTO` 生成一致性快照到 `<data>/backups/tengshou-YYYYMMDD-HHMMSS.db`。
备份文件是完整独立数据库，可直接打开或替换恢复。自动定时备份属于 B9。

## 平台与构建

- Windows / macOS / Linux 均可编译；SQLite 使用纯 Go 驱动，Windows 桌面壳
  在 `CGO_ENABLED=0` 下交叉编译通过。
- macOS 桌面壳需要 cgo + 系统 WebKit（本机构建已通过）。
- Wails v3 面向 Windows 使用纯 Go WebView2 绑定，无需 mingw。
- 安装包、签名、代码签名与 Microsoft Store 上架属于 B10；B1 交付可执行文件
  构建链与 CI 产物。

## 扩展点

| 后续 bead | 在本层的落点 |
| --- | --- |
| B2 数据底座 / 动态字段 | 已交付：`field_definitions` + `/app/` + service + xlsx |
| B3 模板管理 | 已交付：Word → PDF 转换、PDF.js 标定、pdfcpu 套印、版本与影响统计；见 [b3-templates.md](b3-templates.md) |
| B5 局域网签名页 | 已交付：`internal/sign` + `/sign/<token>` + 一次性令牌；签名关联合同与内容版本，`signaturePath` 模板占位 |
| B7 续签与档案复用 | v0.2 修订 D3=B：续签草稿 + `contracts.source_contract_id` 溯源 + 档案历史合同；档案签名可直接套印（档案复用，来源入生成/变更记录，不绑定内容版本）；见 [b7-renewal.md](b7-renewal.md) |
| B6 MCP 连接器 | 已交付：桌面客户端内置 `mcp` 子命令（与 `tengshou-cli mcp` 共用 `internal/mcpconn`）+ `internal/mcp`；读 `/api/v1`，写经 `/app/api/v1`，不直接开库；见 [mcp.md](mcp.md) |
| B9 备份恢复 | `store.Backup` 已有；恢复 = 校验 + 原子替换 + 重启 |
| B10 Windows 打包 | `tools/tengshoubuild`（三端同一命令，Windows 桌面/CLI + zip）+ CI 产物；补安装器 / 签名 |

## 已知限制

- HTML 子集有限：不支持 CSS 文件 / 选择器、浮动布局、页眉页脚自定义、
  行内图片（图片需独立成段或块级）。
- 字体依赖系统或用户提供；不内置字体文件（许可与体积原因）。
- 测试页只做连通性验证，不展示数据；签名页见 [b5-signature.md](b5-signature.md)。
- Windows 产物尚未在干净 Windows 环境实机验证（B1 验收允许后置到 B10 前）。
