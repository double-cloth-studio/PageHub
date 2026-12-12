# HTTP 与进程接口

除 SSE 外，业务响应使用 JSON。错误对象含字符串 `error`。写入 JSON 时使用 `Content-Type: application/json`，只发送一个 UTF-8 对象，拒绝未知字段和尾随内容。敏感操作通过本机管理入口执行。

## 公开目录与展示

| 方法和路径 | 返回内容 |
| --- | --- |
| `GET /_pagehub/api/health` | Manager 进程健康状态 |
| `GET /_pagehub/api/apps` | 已启用且公开的登记数组，默认 `state=unknown` |
| `GET /_pagehub/api/apps/{id}/status` | `id`、`state`、`running`。不可见的目标返回 404，Runner 不可用时返回未知状态 |
| `GET /_pagehub/api/portal` | `schemaVersion`、`revision`、`profile` 和已允许展示的 `projects` |
| `GET /_pagehub/catalog.json` | 由网关提供的静态目录，无法确认实时状态 |

公开条目包含 `id`、`name`、`path`、`kind`、`startup`、`state`、`actions`、`offlineReady`、`displayReady`，可选 `description`、`iconPath`。`offlineReady` 表示审核记录匹配当前登记，`displayReady` 表示允许进入展示配置。隐藏展示项目不会关闭已公开的应用路由。在管理端口请求目录时，若已配置公开 Origin，额外返回 `publicUrl`。

## 管理凭据

- `POST /admin/api/session` 接收 `{"password":"…"}`，上限 1 KiB。成功后返回 `csrf` 和 HttpOnly 会话 Cookie。后续管理请求包括 GET 都必须带 `X-CSRF-Token`。
- 也可在每个请求发送 `Authorization: Bearer <token>`。管理 Host 限于回环地址或 localhost，提供 Origin 时须同源，拒绝跨站请求。
- `POST /admin/api/session/logout` 撤销当前会话并清除 Cookie。兼容 Token 通过更换服务器凭据撤销。

## 应用与任务

| 方法和路径 | 行为 |
| --- | --- |
| `GET /admin/api/apps` | 完整登记，托管应用附带 `managed`、`driver` 和可用版本信息 |
| `GET /admin/api/apps/{id}/status` | 真实探测，允许返回管理诊断信息 |
| `GET /admin/api/apps/{id}/plan` | 读取更新计划，核对 `changes` 并取得 `sha256`。平台目标为 `self` |
| `POST /admin/api/apps/{id}/{action}` | 按权限提交动作，返回 202 和 `queued` 任务快照 |
| `GET /admin/api/jobs/{jobId}` | 查询 32 位十六进制 ID 对应的任务 |
| `GET /admin/api/audit` | 按创建时间倒序，最多 200 条，合并任务、门户审计与可用的 Runner 运维记录 |
| `GET /admin/api/portal` | 完整展示配置 |
| `PUT /admin/api/portal` | 提交完整展示配置，最大 256 KiB。校验准入和连续排序，成功后 `revision` 加一。冲突时先保留草稿，再读取最新版本 |

`start`、`stop`、`restart` 无需请求体。以下维护动作仅适用于托管应用或平台自更新，请求体最大 4 KiB，均需 `confirm_id` 与 `password` 重新核实操作范围和管理员身份，包括使用 Token 登录的场景。

| 动作 | 附加参数或限制 |
| --- | --- |
| `backup`、`rollback`、`uninstall` | 卸载默认保留日记数据，永久清卷仅支持本机 CLI |
| `restore` | 仅托管日记，提供已验证目录 `backup`。静态恢复见[恢复演练](RESTORE.md) |
| `update` | 提供目标计划的 `approved_plan_sha256` |
| `update-self` | 仅 `/admin/api/apps/self/update-self`，确认值为 `self`，提供平台计划摘要 |

任务含 `id`、`app_id`、`action`、`state`、`created_at`、`updated_at` 和可选 `error`、`result`。轮询至 `succeeded` 或 `error`，再独立核对运行状态。网络中断时先查询原任务。平台切换可能需要重新登录，通过任务和审计核对收据。

## 弹幕

| 方法和路径 | 行为 |
| --- | --- |
| `GET /_pagehub/social/health` | SQLite 连通性 |
| `GET /_pagehub/social/messages` | 返回最近 50 条可见 `messages` 与 `enabled`，`before` 为可选 RFC 3339 时间，排除游标本身 |
| `POST /_pagehub/social/messages` | 必须同源。`{"content":"你好"}` 最多 2 KiB，清理控制字符及首尾空白后允许 1–100 个 Unicode 码点。成功返回 201 |
| `GET /_pagehub/social/events` | `text/event-stream`，事件 `message` 为消息对象，`delete` 为纯文本 ID，`settings` 含 `enabled`。每 20 秒心跳，重连需重新读取历史 |
| `POST /admin/api/social/messages/{id}/delete` | 经认证隐藏消息并广播删除 |
| `PUT /admin/api/social/settings` | `{"enabled":false}` 暂停发布，布尔字段必填，上限 1 KiB |

同一访客冷却 15 秒，一分钟内抑制相同内容。历史读取每个客户端每分钟 60 次，发送每分钟每客户端 5 次、全局 120 次。SSE 每客户端最多 6 条，全局最多 256 条。代理转发时，实际配额按网关看到的来源地址计算。

## 错误与内部调用

400 表示输入无效，401 表示缺少凭据或需重新验证，403 表示来源或权限被拒，404 表示目标不存在或不可见，409 表示冲突或计划不可用，415 表示弹幕媒体类型不符，429 表示限流并附 `Retry-After`，503 表示服务暂不可用。任务已被接受后的失败记录在任务对象中。

Runner 只在受限 Unix Socket 上提供 `GET /status/{id}`、`GET /managed/plan/{id}`、`GET /managed/self/{id}`、`GET /managed/operations` 和 `POST /execute`。执行请求仅限结构化计划，运维层复核登记与审批。详见[安全边界](SECURITY.md)。
