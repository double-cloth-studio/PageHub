# 安全边界

## 入口隔离

- 共享路径属于同一 Origin。浏览器会将这些应用视为同源内容。审核所有脚本、镜像和依赖，敏感应用需要独立信任边界时应单独部署。隐藏卡片、Cookie Path 和离线审核仅控制展示或请求范围。
- 共享网关拒绝 `/admin`，已启用的私有应用路由返回 403。管理入口仅绑定 `127.0.0.1`，经 SSH 转发使用。请勿将管理端口通过隧道公开。
- Portal、网关和 Manager 不直接访问 Docker Socket。root Runner 通过 Docker CLI 执行有限操作。`/run/pagehub/runner.sock` 由系统用户组及文件权限保护。浏览器通过 Manager 或 Social 的 HTTP 接口访问服务。网关挂载公开 Manager 目录 `/run/pagehub-public` 和 Social 运行目录 `/run/pagehub-social`，配置仅向公开 Socket 转发。Social 管理 Socket 权限为 `0660`，需信任网关容器和宿主机管理员。
- 公开应用接口只返回目录字段及粗粒度状态。管理代理向 Social 转发时移除 Authorization、CSRF 和管理员 Cookie，公共请求只传递访客 Cookie。公开网关覆盖 `X-PageHub-Client`，不可直接信任浏览器提交的地址。

服务器模式只将 HTTPS 请求转发到本机公开网关。WSL 模式由 SakuraFrp 控制台决定实际转发目标，需在控制台核对网关地址与端口。隧道 ID 和访问密钥保存在安装目录的 `secrets/natfrp.env`，文件由 root 持有，权限为 `0600`。更换密钥时先退出 WSL 入口模式。不要在项目配置、公开目录或浏览器中传递隧道密钥。

## 凭据与输入

管理密码通过 `sudo pagehub admin set-password` 交互设置，要求 12–256 字节。以 Argon2id、随机盐和版本号保存。每个来源十分钟内最多五次失败尝试。会话最多 100 个，有效期 30 分钟，Cookie 使用 HttpOnly 和 SameSite=Strict，在 TLS 下设置 Secure。会话的读写请求均校验 `X-CSRF-Token` 和来源。Host 限于回环地址或 localhost，存在 Origin 时必须同源。重启 Manager 撤销内存会话。

兼容 Token 位于安装目录的 `secrets/admin.token`，替换后新请求立即使用新值。前端在内存中使用 Token 或 CSRF 值，会话 ID 由浏览器以 HttpOnly Cookie 发送。托管维护操作另需管理员密码和目标 ID。请勿在 URL、日志、命令历史、截图或版本库中保留凭据。配置、快照、Compose 审批内容与备份可能含敏感值，按需授权并单独保管。

新增托管日记时，只有最终提交接受独立的日记访问口令。Manager 重新校验管理密码后，仅将日记初始化口令通过 Runner Socket 传给受审容器的标准输入，使用日记原生排他创建接口。口令不写入部署配置、任务快照、命令参数或审计。已有数据卷的口令不会被替换。

首次部署常驻容器时，可在确认页填写按顺序发送给程序的标准输入。回答仅在最终审批后经受限 Socket 交给 Runner，不写入任务、运行配置或审计。运行配置仅启用目标服务的 `stdin_open`。Runner 按工程和服务定位唯一容器，使用 [Docker attach](https://docs.docker.com/reference/cli/docker/container/attach/) 的标准输入，禁用信号转发并丢弃回显。回答会进入目标程序，必须确认程序不会记录敏感输入。需要 TTY、动态问答或构建阶段交互的程序应先适配非交互式初始化。

应用包导入时核对来源、完整归档 SHA-256、Dockerfile 和挂载权限。计划摘要只授权已核对的目标版本。对会覆盖数据的操作先做[备份](BACKUP_AND_RECOVERY.md)及[恢复演练](RESTORE.md)。生产环境保持 `PAGEHUB_DEV_IMAGES=false`。`state/offline` 由 root 管理，目录组继承使 Manager 可读取 CLI 写入的审核记录。`state/social` 只供 Social 用户和授权的本机管理员访问。

通过 `pagehub export` 生成的[迁移包](BACKUP_AND_RECOVERY.md#整机迁移包)同时含明文秘密、应用代码及 root 可执行程序。只通过受保护的通道传输，独立核对源机输出的摘要并限制归档访问。恢复后保管好源机或撤销其访问权限，避免两台主机使用同一套凭据同时提供写入。

## 依赖与发布

按[测试指南](TESTING.md#环境与日常检查)运行模块完整性校验、`govulncheck` 和 `npm audit`。依赖扫描范围取决于构建目标、锁定版本及可用公告库。自定义镜像、外部应用、代理、宿主机和离线介质需在发布环境单独审查。使用可信渠道取得发布包及摘要。
