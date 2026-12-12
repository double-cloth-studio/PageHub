# 安全边界

## 入口隔离

- 共享路径属于同一 Origin。浏览器会将这些应用视为同源内容。审核所有脚本、镜像和依赖，敏感应用需要独立信任边界时应单独部署。隐藏卡片、Cookie Path 和离线审核仅控制展示或请求范围。
- 共享网关拒绝 `/admin`，已启用的私有应用路由返回 403。管理入口仅绑定 `127.0.0.1`，经 SSH 转发使用。请勿将管理端口通过隧道公开。
- Portal、网关和 Manager 不直接访问 Docker Socket。root Runner 通过 Docker CLI 执行有限操作。`/run/pagehub/runner.sock` 由系统用户组及文件权限保护。网关挂载公开 Manager 目录 `/run/pagehub-public` 和 Social 运行目录 `/run/pagehub-social`，配置仅向公开 Socket 转发。Social 管理 Socket 权限为 `0660`，需信任网关容器和宿主机管理员。
- 公开应用接口只返回目录字段及粗粒度状态。管理代理向 Social 转发时移除 Authorization、CSRF 和管理员 Cookie，公共请求只传递访客 Cookie。公开网关覆盖 `X-PageHub-Client`，不可直接信任浏览器提交的地址。

## 凭据与输入

管理密码通过 `sudo pagehub admin set-password` 交互设置，要求 12–256 字节。以 Argon2id、随机盐和版本号保存。每个来源十分钟内最多五次失败尝试。会话最多 100 个，有效期 30 分钟，Cookie 使用 HttpOnly 和 SameSite=Strict，在 TLS 下设置 Secure。读取和写入均要求同源与 CSRF 校验。重启 Manager 撤销内存会话。

兼容 Token 位于安装目录的 `secrets/admin.token`，替换后新请求立即使用新值。请勿在 URL、日志、命令历史、截图或版本库中保留凭据。配置、快照、Compose 审批内容与备份可能含敏感值，按需授权并单独保管。

应用包导入时核对来源、完整归档 SHA-256、Dockerfile 和挂载权限。计划摘要只授权已核对的目标版本。对会覆盖数据的操作先做[备份](BACKUP_AND_RECOVERY.md)及[恢复演练](RESTORE.md)。生产环境保持 `PAGEHUB_DEV_IMAGES=false`。

## 依赖与发布

`go mod verify` 检查模块缓存完整性。`govulncheck` 与 `npm audit` 按可用公告库检查源码依赖。结果和工具版本记录在[测试说明](TESTING.md)。自定义镜像、外部应用、代理、宿主机和离线介质仍需在发布环境单独审查。使用可信渠道取得发布包及摘要。
