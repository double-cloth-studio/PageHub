# 安全边界

## 入口隔离

- 共享路径属于同一 Origin。浏览器会将这些应用视为同源内容。审核所有脚本、镜像和依赖，敏感应用需要独立信任边界时应单独部署。隐藏卡片、Cookie Path 和离线审核仅控制展示或请求范围。
- 共享网关开放 `/admin/` 密码登录。登录后，同源应用脚本也能代表浏览器发起管理请求。不要在同一 Origin 托管不可信内容。需要隔离时，在外层代理限制 `/admin` 和全部子路径，使用独立本机管理端。私有应用路由仍返回 403。本机管理端口仅绑定 `127.0.0.1`，请勿将该端口通过公网隧道公开。
- Portal、网关和 Manager 不直接访问 Docker Socket。root Runner 通过 Docker CLI 执行有限操作。`/run/pagehub/runner.sock` 由系统用户组及文件权限保护。浏览器通过 Manager 或 Social 的 HTTP 接口访问服务。网关将目录请求转发到 `/run/pagehub-public/manager.sock`，将管理路径转发到独立的 `/run/pagehub-public/admin.sock`。后者与 Social 管理 Socket 权限均为 `0660`，需信任网关容器和宿主机管理员。网关只直接代理 Social 的公开 Socket。
- 公开应用接口只返回目录字段及粗粒度状态。管理代理向 Social 转发时移除 Authorization、CSRF 和管理员 Cookie，公共请求只传递访客 Cookie。公开网关覆盖 `X-PageHub-Client`，不可直接信任浏览器提交的地址。

直连模式只将 HTTPS 请求转发到本机公开网关。Linux 和 WSL 2 的穿透模式由 SakuraFrp 控制台决定实际转发目标，需在控制台核对网关地址与端口。隧道 ID 和访问密钥保存在安装目录的 `secrets/natfrp.env`，文件由 root 持有，权限为 `0600`。预切换期间两个入口都可能接受公网请求。更换密钥前执行 `pagehub mode server` 或 `pagehub mode local` 停止隧道。不要在项目配置、公开目录或浏览器中传递隧道密钥。

## HTTPS 私钥与验证权限

TCP 原样透传时，只能指向回环 Caddy 的 TLS 端口，并关闭 frpc 自动 HTTPS。frpc 终止 TLS 时只转发到公开回环 HTTP 网关。按[证书指南](HTTPS.md)核对节点、DNS 区域和最小权限，优先为单个区域创建专用子账号或令牌。凭据只在主机隐藏输入，不写入命令参数、YAML、浏览器或容器环境变量。

`secrets/https` 和 `state/https` 顶层目录权限均为 0700。前者只读挂载，保存版本化的 DNS 凭据或导入材料，文件权限 0600。后者供 Caddy 保存 ACME 账户和托管证书，管理套接字仅本机 root 可访问。入口停用 TCP 管理端口及原始容器日志，只将固定事件写入受限文件。不要为排障开启 shell 跟踪、导出 Caddy 配置或复制未经筛选的第三方错误。

网页申领或切换需要再次输入管理密码并确认 `self`。浏览器提交所选策略和对应的审批摘要，不能指定主机路径、证书文件、密钥或探测网址。主机以 `secrets/https/<方式>.json` 登记备用材料的版本，网页切出策略时也可能保留该方式的材料。停用后可用 `pagehub cert unstage <方式>` 撤销备用登记并清理未使用的对应材料。备份和失败现场需单独保护，撤销服务商授权需在服务商侧完成。

托管入口通过主机系统根校验证书，额外拒绝自签叶证书。导入需要完整服务端链，应用前复核，并核对入口实际返回的叶证书。主机自定义根会影响判断。外部代理及 frpc 模式只对已配置的地址执行 TLS 握手。工作台配置导出不含证书材料。整机迁移包和升级快照可能包含密钥，须加密保管。

## 凭据与输入

首次设置或忘记管理密码时只能在部署主机通过 `sudo pagehub admin set-password` 交互设置，密码至少 6 个字符，按 Unicode 码点计数，UTF-8 编码后不超过 256 字节。以 Argon2id、随机盐和版本号保存。每个来源十分钟内最多五次失败尝试。上游代理或隧道可能使多个用户共用同一来源。公网管理要求配置的 HTTPS 地址与实际 Host、Origin 匹配，代理须保留主机名和外部端口。只有回环地址允许 HTTP。会话的管理读写请求均校验来源和 `X-CSRF-Token`，登录及恢复接口见[管理凭据](API.md#管理凭据)。

登录会话最多 100 个，从登录时起七天有效，绑定登录网址，恢复不续期。Cookie 限定在 `/admin/api`，使用 HttpOnly 和 SameSite=Strict，HTTPS 入口设置 Secure。Manager 将会话 ID 摘要、CSRF 值、来源、到期时间与密码盐原子写入权限为 `0600` 的 `state/manager/sessions.json`。正常重启保留有效会话，每次恢复或使用会话都核对当前密码盐。网页改密和命令行重设均撤销所有旧会话。退出登录撤销当前会话。整机迁移包不含登录会话。

登录后在「修改密码」中验证当前密码，新密码不能和当前密码相同，也不能包含换行或首尾空白。Manager 沿用密码尝试限制，只把原盐和新密码的盐及散列传给 Runner。Runner 持有平台锁时再次核对原盐，原子更新 `secrets/admin-password.json`。Manager 无需凭据目录写权限。

前端只在内存中使用会话的 CSRF 值，会话 ID 由浏览器以 HttpOnly Cookie 发送。托管维护操作另需管理员密码和目标 ID。请勿在 URL、日志、命令历史、截图或版本库中保留凭据。配置、快照、Compose 审批内容与备份可能含敏感值，按需授权并单独保管。

部署终端只在管理端提供，须按管理会话和 CSRF 规则访问。Manager 核对运行中的新增任务，Runner 只连接该任务新建的 Web 容器。单服务使用 [Docker start 的交互模式](https://docs.docker.com/reference/cli/docker/container/start/)，多服务保留 Compose 依赖启动并通过 [Docker attach](https://docs.docker.com/reference/cli/docker/container/attach/) 附加。服务运行配置只增加 `stdin_open`。终端只能回答目标进程，不接受主机命令、容器 ID 或路径。

终端只在内存中保留有限输出，任务结束后销毁。页面以纯文本渲染，输入默认遮挡，服务端过滤常见控制序列并屏蔽完整的输入回显。第三方程序仍可能自行记录或变换输入，输出也可能含敏感值。请核对应用来源及提示，切勿在终端填写平台管理密码。输入不进入登记配置、命令参数、任务快照和审计。

应用包导入时核对来源、完整归档 SHA-256、Dockerfile 和挂载权限。计划摘要只授权已核对的目标版本。对会覆盖数据的操作先做[备份](BACKUP_AND_RECOVERY.md)及[恢复演练](RESTORE.md)。生产环境保持 `PAGEHUB_DEV_IMAGES=false`。`state/offline` 由 root 管理，目录组继承使 Manager 可读取 CLI 写入的审核记录。`state/social` 只供 Social 用户和授权的本机管理员访问。

通过 `pagehub export` 生成的[迁移包](BACKUP_AND_RECOVERY.md#整机迁移包)同时含明文秘密、应用代码及 root 可执行程序。只通过受保护的通道传输，独立核对源机输出的摘要并限制归档访问。恢复后保管好源机或撤销其访问权限，避免两台主机使用同一套凭据同时提供写入。

## 依赖与发布

按[测试指南](TESTING.md#环境与日常检查)运行模块完整性校验、`govulncheck` 和 `npm audit`。依赖扫描范围取决于构建目标、锁定版本及可用公告库。自定义镜像、外部应用、代理、宿主机和离线介质需在发布环境单独审查。使用可信渠道取得发布包及摘要。

### 公开 GitHub 来源

托管 Git 仓库须由主机管理员列入 `approved_repositories` 并配置应用 ID 与驱动。项目与门户同源，启用前须审核脚本、容器构建和入口行为。

GitHub 读取只在已鉴权的 Manager 和 Runner 间开放。Git 使用一次性浅克隆，禁用交互凭据、重定向、其他协议和递归子模块，归档不带仓库历史。Release 从 GitHub API 按附件编号读取，重定向仅允许 GitHub 附件域名，检查声明长度和上游提供的 SHA-256。GHCR 使用匿名只读令牌，令牌不离开 Runner。不要将私有仓库凭据放入来源字段。来源请求限时，文件暂存和人工上传共用 8 个名额、64 MiB 归档上限和 20 分钟有效期。

来源与当前固定版本一同保存在应用登记中，切换版本时保留上一份来源。公开目录、主页和审计不携带这些字段。来源匹配只能确定所选产物，不能证明应用可信。确认前仍应审核提交、附件、镜像和共享站点权限。请参阅 [Release 附件接口](https://docs.github.com/en/rest/releases/assets#get-a-release-asset) 和 [GHCR 镜像摘要](https://docs.github.com/en/packages/working-with-a-github-packages-registry/working-with-the-container-registry)。
