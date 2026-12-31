# HTTP 与进程接口

业务接口使用 JSON，实时弹幕使用 SSE。业务错误对象含字符串 `error`。提交 JSON 时使用 `Content-Type: application/json`，只发送一个 UTF-8 对象。接口拒绝未知字段和尾随内容。管理操作通过门户的 HTTPS 入口或独立的本机管理端执行。

## 公开目录与展示

| 方法和路径 | 返回内容 |
| --- | --- |
| `GET /_pagehub/api/health` | Manager 进程健康状态 |
| `GET /_pagehub/api/apps` | 已启用且公开的应用目录数组，默认 `state=unknown` |
| `GET /_pagehub/api/apps/{id}/status` | `id`、`state`、`running`。不可见的目标返回 404，Runner 不可用时返回未知状态 |
| `GET /_pagehub/api/portal` | `schemaVersion`、`revision`、`profile` 和已允许展示的 `projects` |
| `GET /_pagehub/api/portal/images/{name}` | 当前公开配置所引用的 PNG 图片。未发布、已撤下或不再符合准入条件的图片返回 404 |
| `GET /_pagehub/catalog.json` | 由网关提供的静态目录，无法确认实时状态 |

公开条目包含 `id`、`name`、`path`、`kind`、`startup`、`state`、`actions`、`offlineReady`、`displayReady`，可选 `description`、`iconPath`。`offlineReady` 表示审核记录匹配当前登记，`displayReady` 表示允许进入展示配置。隐藏展示项目不会关闭已公开的应用路由。在管理端口请求目录时，若已配置公开 Origin，额外返回 `publicUrl`。

## HTTPS 证书

登录和 CSRF 校验后，`GET /admin/api/certificate` 经 Manager 调用 Runner 的 `GET /certificate`。返回 `domain`、`port`、`mode`、`method`、`verified`、`automatic`、`can_renew` 和脱敏 `events`。可选字段包括 `issuer`、`not_before`、`not_after`、`days`、`warning`、`last_renewal` 和 `fingerprint`。证书事件只含 `at` 和 `message`。本地 HTTP 无证书，外部提供方的续期历史不可查询。TLS 验收失败仍返回可用信息及告警，配置不可读取时返回 503。

可选的 `options` 数组按当前入口列出申领与切换方案。每项包含 `method` 和 `action`，可执行项另含 `fingerprint`。不可执行项给出 `reason`，缺少主机材料时另有 `needs_material: true`。纯 HTTP 不提供操作。直连的默认方式为 `auto`，穿透为 `sakura`，本机为 `external`。HTTPS 域名还可选 `cloudflare`、`alidns`、`tencentcloud` 或 `import`。

向 `POST /admin/api/apps/self/{action}` 提交 `confirm_id`（固定 `self`）、`password` 和 `approved_plan_sha256`。返回 202 和任务，按现有任务接口查询终态。

| action | 附加字段与审批摘要 |
| --- | --- |
| `cert-issue` | 当前握手未取得证书时可用。提交目标选项的 `method` 和该项 `fingerprint` 作为审批摘要 |
| `cert-switch` | 同样提交目标选项的 `method` 并使用该项摘要，可切换至已准备的材料或恢复平台默认方式 |
| `cert-renew` | 仅在 `can_renew` 为真时使用顶层 `fingerprint`，不传 `method` |

Manager 复核管理密码，申领与切换通过 Runner 的 `POST /certificate` 传递操作、方式和摘要。Runner 在平台锁内核对地址、模式、当前策略、证书及目标材料版本。申领和切换仅在实际 TLS 验收通过后成功，成功任务的 `result.method` 记录目标方式。续期还须确认叶证书已变化。无公开证书接口，无凭据读取和上传接口。

## 管理凭据

- `GET /admin/api/session` 只返回 `{"expiresInMs":0}` 形式的剩余毫秒数，零表示需要登录。首页用它显示锁状态。
- `POST /admin/api/session` 接收 `{"password":"…"}`，上限 1 KiB。成功后返回 `csrf` 和有效期固定为七天的 HttpOnly 会话 Cookie，作用域为 `/admin/api`。
- `POST /admin/api/session/restore` 无请求体，凭 Cookie 返回 `{csrf}`，不续期。无有效会话时 `csrf` 为空字符串。上述会话响应均禁止缓存。
- 访问管理数据、改密和注销都需要有效会话，包括 GET 在内的请求必须带 `X-CSRF-Token`。网关仅接受配置的 HTTPS 地址或本机回环地址，写请求含登录与恢复必须提供同源 `Origin`。本机管理端也只接受密码会话，提供 Origin 时须同源，拒绝跨站请求。
- `POST /admin/api/session/logout` 撤销当前会话并清除 Cookie。
- `POST /admin/api/password` 接收 `{"currentPassword":"…","newPassword":"…"}`，上限 4 KiB。新密码至少 6 个字符，UTF-8 编码后不超过 256 字节，不能与当前密码相同或包含换行、首尾空白。验证当前密码并原子替换密码散列，成功返回 `{"ok":true}`、清除 Cookie 并撤销全部会话。未通过会话或 CSRF 验证返回 401，密码或输入不符合要求返回 400，无法确认写入返回 503。无网页重设接口。

## 应用与任务

| 方法和路径 | 行为 |
| --- | --- |
| `GET /admin/api/apps` | 全部登记应用的管理目录，含私有和停用项。托管项附带 `managed`、`driver` 及可用的 `commit`、`image`。识别为 Node.js（npm）的 Compose 包标记 `driver=node` 并提供脚本名 `npmScript`，展示字段不改变包类型、权限或登记指纹。管理目录附带 `visibility` 和可选 `template` 表单参数（版本、Git 分支、端口、路径转发、健康路径、服务名、固定镜像与首页回退），不返回脚本内容、上游地址、主机工程身份、挂载路径和完整运行配置 |
| `GET /admin/api/apps/{id}/status` | 探测超时为 20 秒，结果可含管理诊断 `message` |
| `GET /admin/api/apps/{id}/plan` | 返回含 `config`、`changes`、`adopt` 和 `sha256` 的更新计划。核对目标、路径和提交后使用最外层摘要。平台目标为 `self` |
| `POST /admin/api/apps/{id}/{action}` | 按权限提交动作，返回 202 和 `queued` 任务快照 |
| `POST /admin/api/github/resolve` | 管理员读取公开仓库、Release 或 GHCR，返回只在当前 Runner 内有效的暂存凭据、来源及固定版本。不会执行应用 |
| `POST /admin/api/archives/{format}` | 管理员以 `application/octet-stream` 暂存可信归档。格式为 `zip`、`tar.gz`、`html` 或 `yaml`，上限 64 MiB，返回 `{token,sha256}`。安装包加 `?manifest=1` 核对根清单并返回 `id` 和 `kind` |
| `POST /admin/api/archives/discard` | 以 `{token}` 释放尚未提交的暂存文件，重复释放无副作用 |
| `POST /admin/api/registrations/preview` | 接收 `{change}`，预检变更，返回目标、版本、路由、权限、警告、来源摘要与计划摘要 `sha256` |
| `POST /admin/api/registrations/apply` | 提交同一 `change` 并提供 `confirm_id`、`password`、`approved_plan_sha256`。返回 202，任务分别记作 `register`、`replace`、`remove` |
| `GET /admin/api/jobs/{jobId}` | 查询 32 位十六进制 ID 对应的任务 |
| `GET /admin/api/audit` | 合并任务、门户审计与可用的 Runner 运维记录。无参数时保留最近 200 条数组。带分页参数返回 `{jobs,total,partial}`，按游标分批合并全部可用运维记录。`partial=true` 表示部分任务、门户审计或运维记录无法读取，`total` 仅统计成功读取的匹配项。支持 `q` 匹配应用、操作、任务、操作人、错误、提交和收据，`action`、`state` 精确匹配 |
| `GET /admin/api/portal` | 完整展示配置 |
| `POST /admin/api/portal/images` | 上传一张头像、背景图或项目图标，JSON 最大 2 MiB。成功返回 201 和 `{"path":"/_pagehub/api/portal/images/…png"}`，保留当前修订号 |
| `GET /admin/api/portal/images/{name}` | 已保存配置中包含的图片，含隐藏项目。返回 `{"png":"…"}`，内容为 Base64 |
| `PUT /admin/api/portal` | 提交完整展示配置，最大 256 KiB。`projects` 必须是数组，最多 500 项。清空时提交 `[]`，省略或传 `null` 返回 400。校验准入和连续排序，内容有变化时 `revision` 加一并记录审计，原样提交不写盘。修订冲突返回 409，客户端保留草稿，重新加载前提示确认 |

上传头像传 `{"png":"…"}`，背景图传 `{"background":true,"png":"…"}`，项目图标传 `{"appId":"my-app","png":"…"}`。背景图不能指定项目。`png` 是不带 Data URL 前缀的 Base64。服务端限制头像最长边 512 像素，背景图和图标最长边 256 像素。图片解码后重新编码为 PNG，背景图统一转为不透明灰度图。文件名包含用途、图标对应的应用 ID 和内容摘要。将返回路径填入 `profile.avatarPath`、`profile.backgroundPaths` 数组或对应项目的 `iconPath`，随配置一起保存。不能跨项目或跨用途引用托管图片。原有 `/assets/` 路径继续有效。

`profile.backgroundPaths` 按播放顺序列出最多 8 条不重复的路径，每条最长 300 字节。允许站内 `/assets/` 图片和已上传的 `/_pagehub/api/portal/images/background-<摘要>.png`。空数组恢复内置图集，单张固定显示。读取配置时缺少该字段则使用内置图集，提交修改时省略该字段则保留当前图集。保存前上传的文件不可公开读取，撤下后也不再公开。

`start`、`stop`、`restart` 无需请求体。以下维护动作仅适用于托管应用或平台自更新，请求体最大 4 KiB，均需 `confirm_id` 与 `password` 重新核实操作范围和管理员身份。

| 动作 | 附加参数或限制 |
| --- | --- |
| `backup`、`rollback`、`uninstall` | 卸载默认保留数据卷，永久清卷仅支持本机 CLI |
| `restore` | 仅托管 Compose 应用，提供已验证目录 `backup`。静态恢复见[恢复演练](RESTORE.md) |
| `update` | 提供目标计划的 `approved_plan_sha256` |
| `update-self` | 仅 `/admin/api/apps/self/update-self`，确认值为 `self`，提供平台计划摘要 |

任务含 `id`、`app_id`、`action`、`state`、`created_at`、`updated_at` 和可选的 `error`、`result`、`terminal`。Manager 持久化排队记录后返回 202 和 `queued` 快照。同一应用已有未完成任务时，重复提交返回 409。按任务 `id` 轮询，`running` 表示执行中，收到 `succeeded` 或 `error` 后单独核对运行状态。提交或查询中断时先查原任务，未取得任务号时按应用和操作查审计，避免重复执行。

独立平台更新的 `result.request_id` 对应更新收据。Manager 重启后保留这类任务，查询详情、读取审计和提交下一项 `self` 操作时都会核对收据。任务与收据都带 `commit` 时，版本必须一致才能确认成功。终态写入前，新的 `self` 任务返回 409。排障见[平台自更新](TROUBLESHOOTING.md#先检查本机状态)。

## 弹幕

| 方法和路径 | 行为 |
| --- | --- |
| `GET /_pagehub/social/health` | SQLite 连通性 |
| `GET /_pagehub/social/messages` | 返回最近 50 条可见 `messages` 与 `enabled`，`before` 为可选 RFC 3339 时间，排除游标本身 |
| `POST /_pagehub/social/messages` | 必须同源。`{"content":"你好"}` 最多 2 KiB，清理控制字符及首尾空白后允许 1–100 个 Unicode 码点。成功返回 201 |
| `GET /_pagehub/social/events` | `text/event-stream`，事件 `message` 为消息对象，`delete` 为纯文本 ID，`settings` 含 `enabled`。每 20 秒心跳，重连需重新读取历史 |
| `GET /admin/api/social/messages` | 仅管理员可查全部可见消息，返回 `{messages,total,enabled}`。按 `q` 搜索内容或 ID，`order=new/old` 选择新旧顺序，默认最新优先 |
| `POST /admin/api/social/messages/{id}/delete` | 隐藏消息。重复删除已隐藏的记录仍返回 200，不存在的 ID 返回 404 |
| `PUT /admin/api/social/settings` | `{"enabled":false}` 暂停发布，布尔字段必填，上限 1 KiB |

弹幕不按时间过期。数据库最多保留 100000 条记录，含管理员已隐藏的消息。超过上限时，按创建时间从旧到新移除多出的记录，同一时间先移除 ID 较小的记录。

管理弹幕与审计查询共用 `page`（默认 1，范围 1–1000000）、`limit`（默认 20，范围 1–100）、`days`（最近 0–3650 天，默认 0 表示全部可用记录）、`q`（最多 200 字符）。按时间和 ID 稳定排序，先筛选再分页。读取不会生成新的管理审计。

消息字段为 `id`、`content` 和 UTC 时间 `created_at`，公开历史按创建时间倒序返回，同一时刻按 ID 倒序排列。消息提交后广播。仅在消息首次隐藏或发布开关改变时广播对应事件，删除事件只携带 ID。暂停发布时提交返回 403。

同一访客会话冷却 15 秒，不同访客可以连续发送相同内容。历史读取每个客户端每分钟 60 次，发送每分钟每客户端 5 次、全局 120 次。SSE 每客户端最多 6 条，全局最多 256 条。代理转发时，实际配额按网关看到的来源地址计算。

## 错误与内部调用

400 表示输入无效，401 表示缺少凭据或需重新验证，403 表示来源或权限被拒，404 表示目标不存在或不可见，409 表示冲突或计划不可用，415 表示弹幕媒体类型不符，429 表示限流并附 `Retry-After`，503 表示服务暂不可用。任务已被接受后的失败记录在任务对象中。

Runner 仅通过受限 Unix Socket 提供以下接口。执行请求使用结构化计划，运维层复核登记与审批。

| 用途 | 内部接口 |
| --- | --- |
| 应用状态与操作 | `GET /status/{id}`、`POST /execute` |
| 更新计划、平台收据与运维记录 | `GET /managed/plan/{id}`、`GET /managed/self/{id}`、`GET /managed/operations` |
| 密码与证书 | `POST /admin/password`、`GET /certificate`、`POST /certificate` |
| 来源、暂存与登记 | `POST /github/resolve`、`POST /archives/{format}`、`POST /archives/discard`、`POST /registrations/preview`、`POST /registrations/apply` |
| 运行中的部署终端 | `GET /terminals/{id}`、`POST /terminals/{id}` |

运维记录查询带 `after` 时返回 `{jobs,next,partial}`，空 `next` 表示末页。Manager 限制 Runner 响应为 1 MiB，校验 UTF-8、完整 JSON 和任务状态。登记收据的计划摘要、申领与切换证书的方式须与审批一致。平台更新请求号为 1–32 位数字。任务详情与审计并发查询时保留已确认的终态。详见[安全边界](SECURITY.md)。

## 管理页登记应用

`change` 必填 `id`、`mode`（create、replace 或 remove）和 `type`。替换时必须保留已登记的 ID、驱动和工程身份。管理端密码仅由 Manager 二次验证，不随任务或归档传给 Runner。Runner 在执行前重新生成计划并核对源内容、旧指纹、托管配置和预检结果，按需依次获取平台锁、应用锁和路由锁。

- `static`、`image`、`compose`、`external`、`external-compose` 可提供 `archive` 暂存凭据。归档根目录包含 [app.yaml](APP_SPEC.md)，目标 ID 和类型必须与清单一致。暂存仅在当前 Runner 有效，最多 8 个，20 分钟后过期，成功后立即清理。申请登记后若无法确认是否已排队，请保留暂存文件，先核对任务与审计。
- `static`、`compose` 也可以传 `files: true`、`archive`、`name`、`path`、`startup`、`visibility`、`routeMode` 和可选的 `version`、`description`，由 Runner 生成清单。静态站点上传 HTML 或站点归档，`staticDir` 留空取根目录，须含 index.html，`fallback` 是发布目录内的相对文件。Compose 可上传单份 YAML 或工程归档，填写包内相对路径 `composeFile`、`webService`、`port` 和 `health`。生成的安装包继续走完整导入审批。
- `node` 使用源码归档，加上 `name`、`path`、`port`、`health` 和 `script`（默认 `start`）。上传时加 `?node=1` 可获取归档中可选的 `scripts` 名称列表。按 pack-node 生成公开的 Compose 包。更新自有容器时，先在服务器的 `state/maintenance/<id>.json` 准备符合 CLI 要求的有效维护收据，备份目录不得由网页指定。
- `external` 和 `image` 还可直接提供 `name`、`description`、`path`、`health`、`startup`、`visibility`、`routeMode`，分别填写 `upstream` 或固定摘要的 `image` 和 `port`。编辑表单中省略上游、镜像、端口、健康路径和转发方式将保留原设置。需要自定义生命周期、备份等清单字段时请使用完整应用包。
- `external-compose` 可直接提供主机上的 `directory`、`composeFile`、`project` 和 `upstream`。可选 `actions` 指定允许的启停操作，默认不授予。编辑沿用原有工程身份。Runner 按既有白名单提取须审批的准确值，预览仅返回字段名 `reviewFields` 和完整配置摘要 `configSha256`。逐项核对后将相同顺序的字段名放入提交顶层 `reviewed`。配置改变需重新审批。
- `managed-static` 和 `managed-compose` 使用[主机配置](UNIFIED_DEPLOYMENT.md#配置约束)中已审核的相同 ID 和驱动。填写 `name`、`description`、`path`、`startup` 和可选 `branch`。仓库、构建参数和卷挂载由主机配置决定。已有工程的接管仍需由 CLI 审核。托管移除走原有的 uninstall 确认流程。
- 首次新增常驻单镜像、Compose、Node.js 或托管 Compose 应用，若任务带 `terminal: true`，从 `GET /admin/api/jobs/{id}/terminal` 读取 `{state, ready, seq, output?, private?}`。仅在 ready 时，通过同路径 POST `{seq, line}` 发送一行。空字符串表示回车，拒绝行内回车、换行、NUL、过期序号、单行超过 4095 字节和超过 128 次输入。私有容器完成初始化时发送 `{seq, finish: true}`。输出缓冲区限制 16 KiB。成功提交一行后，下一次可输入时的序号应递增。未确认送达时先重新读取终端并核对提示，避免重发。任务结束后 `ready=false`，`seq` 可以归零。预览及确认请求均不接受问答内容。
- 非托管 remove 只需三个必填字段。移除应用路由和登记，保留数据卷和外部部署。门户展示仍须通过准入审核。

### GitHub 来源和一键更新

向 `POST /admin/api/github/resolve` 提交下列一种请求。仓库名仅接受公开的所有者与项目名，地址在 Runner 构造。可选的 `directory` 为仓库或归档内的相对目录，静态站点选含 `index.html` 的目录，Node.js 选择含 `package.json` 的目录。除 Node.js 外可指定 `package: true` 从该目录的 `app.yaml` 读取完整静态、Compose 或镜像应用包。

```json
{"type":"node","source":{"kind":"git","repository":"example/notes","ref":"main","directory":"web"}}
```

```json
{"type":"static","source":{"kind":"release","repository":"example/site","asset":"site-*.zip","directory":"dist"}}
```

```json
{"type":"image","source":{"kind":"ghcr","repository":"example/api","ref":"stable"}}
```

Git 未填 `ref` 时跟随默认分支。Release 未填 `ref` 时请求[最新正式版](https://docs.github.com/en/rest/releases/releases#get-the-latest-release)，指定时固定版本标签，`asset` 是文件名或含一个星号且只匹配一个已发布附件的模式。支持 ZIP、TAR.GZ、TGZ、静态 HTML 和 Compose YAML。GHCR 按镜像标签读取公开清单，核对响应的内容摘要后固定到 `ghcr.io/所有者/镜像@sha256:…`。只在批准部署后由 Docker 拉取镜像。

成功返回 `token`、`sha256`、`github` 和可用的 `bytes`、`scripts`、`id`、`kind`、`image`。其中 `github` 含来源参数、`revision`（提交、版本标签或镜像摘要）、`sha256` 和可选的实际附件名 `filename`。客户端将 token 写入登记的 `change.archive`，沿用预览、审批、任务和暂存释放协议。GitHub 静态站点使用 `directory`，不重复传 `staticDir`。仅管理目录返回来源。

当 GitHub 非卷容器更新缺少可用收据时，预览返回 `needsMaintenance: true`。只有在确实已验证外部备份、同意维护时，才在 apply 的顶层携带 `"maintenance":{"backup":"外部备份编号","restore_verified":true}`。该字段不能放进 change 或配置模板。Runner 使用当前登记摘要和 15 分钟有效期保存独立收据，导入器在应用锁内重新核对。卷应用必须另有通过校验的备份和演练收据。

一键更新重新读取原来源，再发送 `{"change":{"id":"notes","type":"node","mode":"replace","refresh":true,"archive":"暂存凭据"}}` 预览。Runner 复核来源，取现有登记中的路径、启动方式、服务和脚本，审批摘要绑定当前登记、来源和产物。内容相同不产生任务。容器包更新需要维护收据，Git 托管应用按托管计划审批。应用包改变访问路径、权限、端口或备份策略时需转到编辑流程。手动上传的应用不接受来源刷新。
