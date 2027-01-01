# 架构与运行边界

原生 Linux 和 Windows WSL 2 共用两种托管入口。Caddy 提供公网直连，SakuraFrp 提供内网穿透，两者都应只转发到公开回环网关。模式文件独立于应用声明，管理端始终使用另一回环端口。宿主机先验证候选进程再停止原入口，也可以[并行运行两个入口](DEPLOYMENT.md#同机热切换)供外网验收。

三个 Go 进程分别由 [Manager](../backend/cmd/manager)、[Runner](../backend/cmd/runner) 和 [Social](../backend/cmd/social) 组装。共享网关和静态门户各使用一个 Caddy 容器。`server` 和自有域名透传使用同一个 Caddy HTTPS 代理。`tunnel` 使用独立的 frpc 进程，托管证书模式直接转发 HTTP。平台更新服务只在收到请求时运行。

## 进程与模块

门户源码位于 [frontend/src](../frontend/src)，以下 Go 包位于 [backend/internal](../backend/internal)。

| 模块 | 职责与调用边界 |
| --- | --- |
| `frontend/src` | `App.vue` 负责首页、项目空间、登录及公开清单。`AdminDashboard.vue` 在登录后加载并管理任务和审计。HTTP 统一经 `api/client.ts`，实时事件由弹幕组件消费。 |
| `httpapi` | 有大小限制的单对象 JSON 解码、统一响应头、Unix Socket 监听与 HTTP 连接池。无运维依赖。 |
| `control`、`auth` | Manager 分离公开只读、登录、管理和社交代理路由。任务状态由 `jobs.go` 维护，`runner.go` 定义命令边界。密码验证与会话读写分别加锁。 |
| `presentation`、`registry` | `presentation` 分别生成公开目录和管理目录，按公开权限与准入记录筛选展示配置。`registry` 读取登记、检查指纹和冲突，提供原子文件写入与跨进程锁。 |
| `desired`、`managed` | 核对主机审核的 Git 仓库和部署声明，冻结远端提交，生成审批计划，执行托管应用变更并协调平台更新。 |
| `manifests`、`importer`、`adapters` | 验证清单、解包和审批，按应用类型生成运行配置、检查状态并执行有限操作。 |
| `lifecycle`、`gateway`、`docker` | 生命周期、恢复和备份通过适配器或 Docker CLI 执行。网关校验候选配置，提交路由和公开快照。 |
| `social` | 公开和管理接口使用不同的 Socket。历史列表、发布开关和分页总数来自同一 SQLite 读事务。写入提交后按顺序广播，响应前释放事务和广播锁。 |

门户的 [SnakeWorld.vue](../frontend/src/features/snake/SnakeWorld.vue) 处理输入和视口，用同一个动画帧调度移步和特效。[clock.ts](../frontend/src/features/snake/clock.ts) 按帧时间判断下一步是否到期，暂停和调速时保留当前一步的剩余比例。[engine.ts](../frontend/src/features/snake/engine.ts) 负责游戏规则和自动寻路，棋盘尺寸变化时重建搜索缓冲区。[background.ts](../frontend/src/features/snake/background.ts) 负责背景灰度取样、明暗映射和轮播计数，复用游戏步进时钟。[renderer.ts](../frontend/src/features/snake/renderer.ts) 分层绘制棋盘与前景，进食动效和移步只清理上一帧画过的区域。切图期间临时保留旧棋盘快照，不复制前景。

## 三条主路径

1. **公开访问。** 共享网关通过 `pagehub-ingress` 连接 Portal 和应用 Web 服务，静态站点直接读取只读挂载。门户并行读取公开目录和展示配置，按展示顺序合并可见项目，只向 Manager 查询这些项目的状态。Manager 向 Runner 查询实际运行状态。公开目录加载失败时，门户读取网关的静态快照，将状态显示为未知并暂停逐项探测。管理目录只从已鉴权的 Manager 获取。弹幕使用独立连接。
2. **管理操作。** 门户经网关的独立管理 Socket 访问 Manager，使用密码会话鉴权。本机回环管理端使用相同的密码会话机制。网页改密由 Manager 复核当前密码并计算新散列，Runner 在平台锁内对比原盐并原子写入。鉴权后，Manager 持久化排队记录，向 Runner 提交含应用指纹的执行计划。Runner 复核登记与授权。CLI 直接调用同一 Runner 二进制。Manager 原子保存任务快照。重启时把中断的普通任务标为错误。有独立请求 ID 的平台更新保留占用，Manager 在文件锁外查询收据，锁内复核请求号和任务状态，写入终态后释放占用。
3. **版本切换。** 按需依次获取平台锁、应用锁、路由锁。路由锁内重新加载登记，复核版本、项目名和路径。候选路由通过验证后发布，失败时尝试恢复原配置与快照。多个应用逐项提交，已完成项保留。操作中断后的实际状态由 `pagehub status`、`doctor` 和收据确认。

## 默认文件布局

| 路径 | 归属和用途 |
| --- | --- |
| `/etc/pagehub/pagehub.yaml` | 管理员维护的正式配置，独立于安装目录 |
| `/srv/pagehub/current` | 指向 `releases/<版本>-<时间>-<进程号>`，其中 `runtime.env` 记录固定的门户和网关镜像 ID |
| `config/pagehub.env`、`config/pagehub.yaml` | 安装根目录下的派生环境与已应用配置快照 |
| `config/apps.yaml` | JSON 编码的应用登记。所有入口以此识别版本、工程名和恢复目录 |
| `apps/<id>/releases/<摘要>`、`apps/<id>/restores/` | 发行内容和独立静态恢复目录 |
| `gateway/Caddyfile`、`gateway/public/catalog.json` | 路由与公开静态快照 |
| `state/manager/{jobs,audit}`、`state/operations`、`state/self-results` | Manager 任务、审计及独立运维收据 |
| `state/manager/sessions.json` | 七天有效的管理会话记录，仅 Manager 读写 |
| `state/portal`、`state/offline`、`state/social/messages.db` | 展示配置、版本审核与弹幕 |
| `secrets/`、`backups/` | 受限凭据和备份，独立于代码发行目录 |

Manager 通过 Unix Socket 调用 Runner。Social 分别监听公开和管理 Socket。具体地址、权限和公开范围见[安全说明](SECURITY.md)。应用备份、门户备份和平台切版保护的对象不同，恢复前先核对[备份范围](BACKUP_AND_RECOVERY.md)。

## HTTPS 入口

[Runner 证书模块](../backend/internal/certificate)在平台锁内管理 `config/certificate.json` 和版本化材料。缺省时沿用直连自动 HTTPS、穿透 frpc 托管、本机外部代理。配置与 `config/entrypoint` 分开，避免应用变更覆盖证书策略。Caddy 的 JSON 由站点域名、入口监听范围和策略生成。管理端读取状态和脱敏事件，通过平台任务申领、切换及续期。首次申领复用原生签发流程，入口尚未运行时先恢复入口。切换与命令行共用入口应用和回退，网页任务另有实际 TLS 验收。

[独立构建](../infrastructure/https)固定 Caddy 和三家 DNS 模块版本，沿用平台的 Caddy 镜像环境、`state/https` 数据目录和部署流程。Caddy 原生 ACMEIssuer 负责账户、挑战、证书及续期。扩展只向私有 Unix Socket 提供续期窗口判断与手动触发，调用当前策略的 CertMagic，依靠存储锁复核并在成功后刷新单站缓存。无 cron、第二套账户或下载插件的运行任务。入口重载通过 [Caddy /load](https://caddyserver.com/docs/api) 执行。

## 迁移边界

宿主入口与平台发行版分开管理。迁移工具按登记和固定镜像 ID 选择工件，在平台、应用、路由锁内复核登记。宿主机间传输的是可重新启动的一套文件和具名卷快照。目标机重新生成服务单元与路由，先恢复本机网关和各服务，再启动明确指定的入口。切换入口不会更新应用版本，也不会重新解析 Git 分支。迁移包范围、停写要求和可恢复边界见[整机迁移包](BACKUP_AND_RECOVERY.md#整机迁移包)。
