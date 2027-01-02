# 本地只读数据接口（v1）

腾手的结构化数据通过本机 HTTP 服务对外暴露，供 B6 MCP 连接器与用户侧 AI
agent 取数。接口**只读**：所有数据端点只接受 `GET`（`HEAD` 随 `GET` 自动支持），
写操作只能由桌面应用 / CLI 在进程内完成。

B6 MCP 连接器（桌面客户端内置 `mcp` 子命令，`tengshou-cli mcp` 同一实现）读取时直接使用本接口；它的写工具走仅限
回环的 `/app/api/v1` 应用写入面，不改变本接口的只读性质。注册方式、工具清单
与安全边界见 [mcp.md](mcp.md)。

## 启动

```bash
tengshou-cli serve --data-dir ./data
```

默认监听 `0.0.0.0:8765`（局域网可访问测试页）。若只需本机访问：

```bash
tengshou-cli serve --data-dir ./data --loopback
```

终端会打印本机与局域网地址，以及数据接口令牌。

## 应用首屏引导契约

桌面应用首屏调用 `GET /app/api/v1/bootstrap`（回环 + `X-Tengshou-App: 1`），
返回版本、schema 版本、操作者、年度、统计、`mcp_write_enabled`、`onboarding` 与
`now`，并下传 `allow_lan`（布尔，唯一真值源 `config.json` 的 `http.allow_lan`；
`--loopback` 启动时为 `false`）。前端据此区分仅本机与局域网模式：仅本机态下
自助建档二维码 / 海报入口禁用并提示把 `http.allow_lan` 改为 `true`（或去掉
`--loopback`）后重启腾手，手机与电脑连接同一 Wi-Fi 后即可扫码。

`GET /app/api/v1/bootstrap` 另返回 `pdf_templates`（`kind='pdf'` 的模板版本数，
顶栏「模板 N 版」取值，与模板页默认列表 `GET /app/api/v1/templates?kind=pdf`
的 `total` 同口径）；`stats.templates` 保持 `/api/v1/stats` 的全 kind 模板版本数
语义不变。

## 认证

`config.json` 中的 `http.token` 在首次运行时自动生成（48 位十六进制）。
除 `/`、`/api/v1/health` 外，所有数据端点都需要：

```http
Authorization: Bearer <token>
```

或：

```http
X-Api-Token: <token>
```

令牌比较使用常量时间比较。令牌泄露等同于数据泄露，请按密码对待。

## 通用约定

- 响应：`application/json; charset=utf-8`，`Cache-Control: no-store`。
- 错误：`{"error":{"code":"...","message":"..."}}`。
- 分页：`?limit=50&offset=0`，`limit` 上限 500；响应为
  `{"items":[...],"total":n,"limit":50,"offset":0}`。
- 时间：RFC3339 UTC 字符串；日期字段为 `YYYY-MM-DD`（日期为本地业务日，按本机本地时区日历日计算；时间戳仍为 UTC）。
- `data` 字段为对象，承载合同 / 相对方的扩展字段（B2 动态字段）。
- 接口契约版本：`tengshou.data.v1`（见 `/api/v1/schema`）。
- 应用版本：`/api/v1` 与 `/api/v1/schema` 均返回 `app_version`（构建时注入；
  与界面顶栏、`tengshou-cli version`、MCP `serverInfo.version` 同源）。

## 端点

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/` | 局域网连通性测试页（公开） |
| GET | `/api/v1` | 接口目录 |
| GET | `/api/v1/health` | 健康检查（公开） |
| GET | `/api/v1/schema` | 机器可读的数据契约与字段说明 |
| GET | `/api/v1/stats` | 各类记录数量 |
| GET | `/api/v1/fields?entity=contract\|party` | 字段定义（运行时新增字段立即可见） |
| GET | `/api/v1/parties?q=&limit=&offset=` | 相对方列表（按姓名 / 任一证件号码搜索） |
| GET | `/api/v1/parties/{id}` | 相对方详情（含证件照路径与档案级签名 id） |
| GET | `/api/v1/contracts?q=&status=&year=&signed_month=&party_id=&limit=&offset=` | 合同列表；`year` 省略即跨年查询；`signed_month=YYYY-MM` 按签订日期（`signed_on`）所在月份过滤；`party_id` 按相对方（甲方或乙方）过滤 |
| GET | `/api/v1/contracts/{id}` | 合同详情（相对方、签名、公章关联、模板版本、PDF 记录） |
| GET | `/api/v1/templates?q=&limit=&offset=` | 模板版本列表（不含 HTML 正文；PDF 模板含 kind / 页数 / 位置映射元数据） |
| GET | `/api/v1/templates/{id}` | 模板详情（HTML 模板含正文；PDF 模板含 placements 标定位置） |
| GET | `/api/v1/signature-assets?q=&contract_id=&limit=&offset=` | 签名图片元数据（含合同、内容版本关联；不含图片内容） |
| GET | `/api/v1/documents?contract_id=&template_id=&batch_id=&status=&limit=&offset=` | PDF 生成记录（成功与失败；含操作人、内容版本、签名快照、类型与批次） |

PDF 模板（`kind=pdf`）由用户 Word 文档转换而来。`placements` 中的坐标是 PDF 点、
页面左上角原点（已应用页面旋转），字段绑定键形如 `contract.contract_no`、
`contract.data.<键>`、`party_b.name`。每个版本一行，合同通过 `template_id` 引用
具体版本；生成接口在本机应用写入面，详见 [b3-templates.md](b3-templates.md) 与
[b4-generation.md](b4-generation.md)。

`documents` 同时包含成功与失败尝试：`status=success|failed`、`kind=initial|regenerate`、
`content_sha256`（生成时的合同内容版本）、`signatures`（套印签名快照）、`operator`、
`batch_id`、`source_document_id` 与 `error_message`。失败记录没有文件，下载返回 404。

### 示例

```bash
TOKEN="$(python3 - <<'PY'
import json, os
print(json.load(open(os.path.expanduser('~/Library/Application Support/Tengshou/config.json')))['http']['token'])
PY
)"

curl -s -H "Authorization: Bearer $TOKEN" \
  'http://127.0.0.1:8765/api/v1/contracts?status=active'

curl -s -H "Authorization: Bearer $TOKEN" \
  'http://127.0.0.1:8765/api/v1/contracts/demo-contract-1'
```

合同详情响应：

```json
{
  "contract": {
    "id": "demo-contract-1",
    "contract_no": "DEMO-2026-001",
    "year": 2026,
    "title": "幸福村 3 组 12 号房屋租赁合同",
    "amount": 1200,
    "status": "active",
    "party_a_id": "demo-party-a",
    "party_b_id": "demo-party-b",
    "template_id": "demo-template-basic",
    "signed_on": "2026-11-22",
    "data": {"type": "房屋租赁", "rent": 1200, "address": "幸福村 3 组 12 号", "...": "..."},
    "created_at": "2026-11-22T11:00:00Z",
    "updated_at": "2026-11-22T11:00:00Z"
  },
  "party_a": {"id": "demo-party-a", "kind": "organization", "name": "幸福村股份经济合作社"},
  "party_b": {"id": "demo-party-b", "kind": "person", "name": "张三"},
  "template": {"id": "demo-template-basic", "name": "房屋租赁合同（示例）", "version": 1},
  "signatures": [{"id": "demo-signature-1", "party_id": "demo-party-b", "sha256": "...", "..." : "..."}],
  "documents": [{"id": "demo-document-1", "page_count": 2, "sha256": "...", "..." : "..."}]
}
```

## 应用写入接口（仅本机）

台账界面使用 `/app/api/v1/*`：字段、档案、合同 CRUD，变更记录，Excel 模板 /
台账下载与导入预览/提交，以及签名会话（B5）。该接口**只接受回环地址**，写请求
必须带 `X-Tengshou-App: 1`；跨站 Origin 会被拒绝。它不面向外部 agent，契约也不
承诺稳定。字段、合并与验收细节见 [b2-data.md](b2-data.md)；Excel 往返、隐藏快照
与冲突/删除参数见 [b14-excel-roundtrip.md](b14-excel-roundtrip.md)；签名流程、
安全边界与端点见 [b5-signature.md](b5-signature.md)。

S3 起合同与资产的读取路径附带只读派生字段（不落库）：合同 `days_remaining`
（生效合同的租赁到期日 − 今天，今天=0、过期<0）；资产 `current_contract_no`、
`current_party_b_name`、`current_lease_end`、`days_remaining`、
`active_contract_count`、`current_asset_amount`、`vacant_days`。
`GET /app/api/v1/assets` 支持 `lease_status=rented|vacant`（与 `status` 叠加），
`q` 同时匹配当前租户名称；`GET /app/api/v1/contracts` 的 `q` 同时匹配关联资产名称。

- `GET /app/api/v1/contracts`（以及只读 `GET /api/v1/contracts`）与 `GET /app/api/v1/excel/ledger` 均支持查询参数 `signed_month=YYYY-MM`（如 `signed_month=2026-11`）：按合同 `signed_on` 落在该自然月（`YYYY-MM-01` 含至下月 1 日不含）过滤，与 `year`、`status`、`q`、`party_id` 以 AND 叠加。
- 口径：空值或非法格式（非 `YYYY-MM`、月份不在 `01`–`12` 内）按未设置处理（忽略该参数、返回 HTTP 200，不报错）；`q` 仍只匹配合同编号、标题、相对方名称与关联资产名称，**不匹配 `signed_on`**。
- 台账导出使用同一过滤口径，导出列、隐藏 `_合同ID` / `_腾手快照` 与文件名规则不变；不提供 `signed_from`/`signed_to` 日期区间参数。

签名会话响应中的 `urls` 是手机可访问的局域网签名页地址，`qr_url` 是二维码
PNG。二维码中的一次性 token 只出现在 URL 里，不出现在 JSON 响应中。

长操作另有 `/app/api/v1/jobs/*` 后台任务端点（模板导入、合同预览/生成、
批量预检/生成、Excel 预览/提交）：POST 与同步端点同构并返回 202
`{"job_id"}`；GET `/app/api/v1/jobs/{id}` 返回 `status`、`stage`、中文
`message`、真实 `current/total`、`elapsed_ms` 与同构 `result`（失败时
`error` 与同步错误信封一致）。任务只在内存保留 10 分钟、最多 100 条，服务
关闭时取消运行中任务；同步端点与 MCP 工具保持原样。

v0.2 租户档案升级新增（同样仅限回环的应用写入面）：

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| POST | `/app/api/v1/parties/{id}/id-photos/{front\|back}` | 上传/更换证件照（`{"image": "<data URL>"}`，服务端压缩为 JPEG） |
| GET | `/app/api/v1/parties/{id}/id-photos/{front\|back}` | 读取证件照（校验摘要后返回图片） |
| GET | `/app/api/v1/parties/{id}/signature` | 读取档案级签名 PNG |
| POST | `/app/api/v1/parties/{id}/signature-sessions` | 为档案采集长期复用的手写签名（局域网扫码） |
| POST | `/app/api/v1/contracts/{id}/signature-reuse` | 使用档案签名直接套印到合同（`{"party_id": "pty_xxx"}`，来源记为档案复用，不绑定内容版本） |
| POST | `/app/api/v1/enroll-sessions` | 生成租户自助建档二维码会话 |
| GET | `/app/api/v1/enroll-sessions/{id}` | 轮询自助建档状态 |
| DELETE | `/app/api/v1/enroll-sessions/{id}` | 取消自助建档会话 |

新建档案（`POST /app/api/v1/parties`）必须至少提供一条证件（`documents[]`，每项
`{type, number, primary}`，恰好一条主证件）；忽略 `documents` 时回落旧的
`id_number` 单值逻辑，按档案类型映射为一条主证件。证件类型是内置枚举：
`id_card`（居民身份证）、`credit_code`（统一社会信用代码）、`passport`、
`hk_mo_permit`、`tw_permit`、`residence_permit`、`military_id`、`other`。
存量档案允许无证件，在档案页补录后长期有效。单位档案可用 `rep_party_id`
关联个人档案作为负责人（法定代表人 / 经营者）。判重以（证件类型, 证件号）为准，
重复时返回 `duplicate_document`（409）。自助建档的手机页是 `/enroll/<token>`，
与 `/sign/<token>` 同样是 LAN only、一次性令牌；提交内容为类型 `kind`
（`person` / `organization`，缺省 `person`）、姓名、`doc_type`、证件号、
证件照正反面与手写签名，手机页的证件类型默认跟随档案类型，可手动切换。

自助建档会话与固定录入入口均要求局域网模式：仅本机态（`allow_lan=false` 或
`--loopback`）的 `POST /app/api/v1/enroll-sessions` 与
`POST /app/api/v1/enroll-entry/rotate` 返回 `409 lan_required` 且不落盘海报 token；
`allow_lan=true` 但未发现局域网 IPv4 地址时返回 `409 lan_unavailable`。
切换方式：把 `config.json` 的 `http.allow_lan` 改为 `true`（或启动时去掉
`--loopback`），保存后重启腾手；手机与电脑连接同一 Wi-Fi 后即可扫码。

多资产自动计价（S2）新增只读预览端点：
`POST /app/api/v1/contracts/price-preview`，请求
`{contract_id?, lease_start?, lease_end?, terminated_on?, assets: [{asset_id}]}`，
返回逐资产的租金快照、整月数 / 尾段天数、可读公式、小计与合计（`amount`），
不写库；保存时服务端会重新计价。草稿/新建按资产档案当前租金，已签约合同
沿用存库快照。规则见 [rental-billing.md](rental-billing.md)。

收款与收据（S4）新增 5 条端点：

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/app/api/v1/payments` | 收款页列表：`contract_id`、`category`（rent\|deposit\|other）、`direction`（in\|out）、`date_from` / `date_to`、`q`（收据号 / 合同编号 / 租户名）、`include_voided=1`、`limit` / `offset`；响应顶层 `amount_total` 为当前筛选全量结果的金额合计（收款 − 退款，元，不受分页影响） |
| POST | `/app/api/v1/payments` | 登记收款（in）或退款（out）；收据号由服务端分配，记录后不可修改，只能作废重开 |
| GET | `/app/api/v1/payments/{id}` | 单张收据（含合同编号与双方名称，供打印） |
| POST | `/app/api/v1/payments/{id}/void` | 作废收据（`{"note": "..."}` 可选）；号码保留不复用，存在未作废退款时须先作废退款 |
| GET | `/app/api/v1/contracts/{id}/settlement` | 终止结算预览（`terminated_on=YYYY-MM-DD`）：合同全额、应收到终止日、已收、应补缴 / 应退与押金，与终止动作存库口径一致 |

进入已终止只能经专用终止动作 `POST /app/api/v1/contracts/{id}/terminate`（仅生效中合同），或台账行「终止」/ 编辑弹窗「终止合同」打开的终止对话框；`PUT /app/api/v1/contracts/{id}` 与 `POST /app/api/v1/contracts` 把状态设为已终止返回 409 `invalid_status`（中文原因提示改用「终止合同」动作）；Excel 导入同一行报错；已终止合同的编辑保存（换模板、归档）不受影响；终止成功响应后可按同一 `terminated_on` 调 `GET /app/api/v1/contracts/{id}/settlement` 读取结算结论（与落库 `termination_receivable` 同口径）。

收据号规则：`SJ-<本册>-<序号>`，本册内连续、跨年不重置，写满（999999 张）
换下一本，作废号不再复用。支付方式固定为 现金 / 微信 / 支付宝 / 银行转账 /
其他（可为空）。退款必须关联同一合同同一科目的原收据，且不得超过可退余额；
有收款或退款记录（含已作废）的合同不能删除，只能终止或归档。合同详情响应
新增 `payment_summary`（receivable / due_receivable / rent_received /
deposit_received / outstanding / prepaid / overpaid / state）与 `payments`
（本合同全部收据，含已作废、按收款日期倒序）。`receivable` 是合同应收（合同
金额或终止结算额）；`due_receivable` 是截至今日按自然月期初到期的应收，
手工与历史合同等于 `receivable`；`outstanding = max(0, due_receivable −
租金净收)`；`prepaid` 是租金净收超过 `due_receivable` 但未超过
`receivable` 的部分（多收应退时预收为 0）；`overpaid = max(0, 租金净收 −
receivable)`。

履约看板（S5）新增 1 条只读端点：

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/app/api/v1/dashboard/contracts` | 履约看板：`year`、`q`（合同编号 / 租户 / 资产）、`lease_states`（performing\|expiring\|expired\|terminated，逗号分隔多选）、`payment_states`（unpaid\|partial\|paid\|overpaid）、`actions`（collect\|renew\|renew_and_collect\|none）、`threshold`（即将到期阈值，1～3650 天，默认 30）、`limit` / `offset` |

看板只返回生效与已终止（未归档）合同，草稿不进看板。响应为
`{items, total, limit, offset, summary}`：每行是 `contract`（含
`days_remaining` 倒计时）+ 派生的 `lease_state` / `payment_state` /
`action_state` 三个正交短状态 + `payment_summary`（与合同详情同口径）+
`asset_names` / `tenant_name`。`summary` 分 `lease_counts`、`payment_counts`、
`action_counts` 与 `amounts`（receivable / due_receivable / received /
month_received / outstanding / prepaid / deposit_received /
rented_monthly_rent），计数在轴过滤之前按 year/q 范围计算，勾选某一维度不会
改变其它维度的卡片。`month_received` 是本月实收：以本地业务日（服务端
`time.Local` 的今天）所在自然月 1 日至月末（含首尾）为界，统计候选合同内
`paid_on` 落在该区间、未作废的租金类（`category=rent`）收据的 direction
净额（收款 − 退款，退款按自身 `paid_on` 归月；押金与其他科目不计入），
同样按 year/q 候选集在轴过滤之前汇总。非法状态值
或越界阈值返回 400。
快捷预设「已到期仍欠款」由前端组合
`lease_states=expired,terminated&payment_states=unpaid,partial`，没有独立枚举。
三维状态互相正交：租期状态是履行中 / 即将到期（距到期 ≤ 阈值）/ 已到期未续签 /
已终止；收款状态沿用 S4 的未收 / 部分收 / 已收齐 / 多收应退（只统计租金净额，
应收=0 视为已收齐）；待办是待收款（欠款>0）/ 待续签（生效且已过到期日）/
待续签+待收款 / 无。欠款只按到期应收计算：自动计价合同按自然月期初到期，
未来租金不计入欠款；预收单独汇总，不并入应收。到期与欠款只影响看板展示，
不会改变合同状态或释放资产。

## 应用设置只读契约（/app/api/v1/settings/*）

`/app/api/v1/settings/*` 是设置页使用的本机只读接口：**仅回环 GET、不需要
Bearer token，也不需要 `X-Tengshou-App`**（只有写请求才要求
`X-Tengshou-App: 1`）。

### GET /app/api/v1/settings/font

返回当前进程内生效的中文 PDF 字体只读状态（复用 `Service.FontFamily()` 的
`sync.Once` 缓存，不触发热更新）：

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `available` | boolean | 当前是否有可用的中文字体 |
| `source` | string | 来源：`configured`（`config.json` 的 `pdf.font_path` / `TENGHSHOU_FONT`）、`data_dir`（数据目录 `fonts/`）、`system`（系统字体）、`unavailable` |
| `source_label` | string | 中文来源标签：显式配置 / 数据目录 fonts/ / 系统字体 / 不可用 |
| `path` | string | 生效字体文件路径；不可用为空串 |
| `index` | integer | `.ttc` / `.otc` 集合内的字体索引；不可用为 0 |
| `name` | string | 字体面名称；不可用为空串 |
| `data_fonts_dir` | string | 数据目录下的 `fonts/` 路径（放置 `.ttf/.ttc/.otf` 优先于系统字体） |
| `config_file` | string | 数据目录下的 `config.json` 路径 |
| `config_key` | string | 固定为 `pdf.font_path` |
| `env_var` | string | 固定为 `TENGHSHOU_FONT` |
| `restart_required` | boolean | 固定为 `true`（改配置或放置字体后需重启腾手生效） |
| `message` | string | 当前生效字体路径或不可用原因（中文） |

字体不可用时仍返回 HTTP 200，且 `available=false`、`source=unavailable`、
`source_label=不可用`，设置页其余区块与其它 `/settings/*` 接口不受影响。
字体解析结果在进程内缓存（`sync.Once`）：修改 `config.json` 的
`pdf.font_path`、设置 `TENGHSHOU_FONT` 或向数据目录 `fonts/` 放入
`.ttf/.ttc/.otf` 后需重启腾手生效。

其余既有 `/settings/*` 端点语义不变：`/settings/mcp`（MCP 开关写入）、
`/settings/archive-reuse`（档案复用告知开关）、`/settings/converter`（转换器
选择）、`/settings/billing-rules`（计费规则），各自说明见对应章节。

## 稳定性

- 字段只增不改名；删除或改名会提升 `schema` 版本。
- `data` 内的键属于使用者模板，接口原样透传，不做平台字段对齐。
- `/api/v1/schema` 是字段说明的权威来源，包含类型与中文描述。

## 安全

- 只读：本接口无写接口；MCP 连接器的写工具复用仅限回环的
  `/app/api/v1` 应用写入面，并受 `config.json` 的 `mcp.write_enabled` 约束。
- 默认仅监听局域网，不对公网暴露；无外部服务器依赖。
- 测试页不展示合同数据；数据接口需要令牌。
- 手机签名页（`/sign/<token>`）与租户自助建档页（`/enroll/<token>`）是唯一面向
  局域网的写入口：一次性短时令牌、仅接受私网来源；签名提交只接受 PNG，证件照
  只接受 JPG/PNG 并在服务端压缩；它们不携带任何合同数据接口权限。两页共用的
  签名板脚本与样式由 `/assets/sign-pad.js`、`/assets/sign-pad.css` 提供，同样
  仅限局域网来源，不承载任何业务数据。
- 签名图片目前只返回元数据（路径、摘要、尺寸），不提供图片下载；档案证件照与
  档案签名只能通过回环地址的 `/app/api/v1` 图片端点读取，读取前校验摘要。
