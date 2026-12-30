# 部署与平台升级

## 环境与入口

使用独立 Linux amd64 或 arm64 主机，安装 systemd、Docker Engine、Docker Compose v2 或更高版本、Bash、Python 3.11+、支持 `--retry-all-errors` 和 Unix Socket 的 curl、flock、GNU tar、sha256sum 和 ss。安装目录至少需要 2 GiB 可用空间。镜像、历史版本和备份还要另留容量。使用声明式配置时还需要 Git。

| 场景 | 入口 |
| --- | --- |
| 在同一份配置中维护平台和托管应用 | 按[统一部署](UNIFIED_DEPLOYMENT.md)编辑示例，再运行 `sudo bash install.sh --config ./pagehub.yaml` |
| 只安装平台，后续手动导入应用包 | 从已审核的源码根目录执行 `sudo PAGEHUB_PUBLIC_ORIGIN=https://portal.example.org bash install.sh` |
| 目标主机无法下载依赖 | 按[离线部署](OFFLINE_DEPLOYMENT.md)校验和安装对应架构的离线包 |

联网安装通过容器构建二进制与前端。Go 工具链版本由 [backend/go.mod](../backend/go.mod) 的 `toolchain` 声明，运行 `bash scripts/go-version.sh` 可查看。Ubuntu 和 Debian 可在缺少 Docker 时显式设置 `PAGEHUB_INSTALL_DOCKER=true` 授权安装。

## 首装与复用

默认安装根目录为 `/srv/pagehub`。无声明式配置时，首次运行可传入 `PAGEHUB_ROOT`、`PAGEHUB_PUBLIC_ORIGIN`、`PAGEHUB_GATEWAY_PORT` 和 `PAGEHUB_ADMIN_PORT`。两个监听端口必须不同，均使用 1024–65535 的十进制整数。公开 Origin 仅包含 HTTP(S) 协议、主机及可选端口，默认值为 `http://localhost:8080`，端口随网关设置变化。显式端口为 1–65535，IPv6 地址用方括号包围。安装目录使用专属绝对路径，仅含字母、数字、下划线、横线和斜杠，禁止使用文件系统根目录。派生环境保存在 `config/pagehub.env`，权限为 `0600`。

安装器初始化 `secrets/admin.token` 和应用登记，准备 `pagehub-ingress` 网络和固定镜像 ID，启用[开机恢复服务](STARTUP_AND_REBOOT.md)并安装 `pagehub` 命令。包模式按 `config/policies/bundled-apps.json` 导入启用且摘要匹配的应用。声明式安装在平台就绪后执行应用计划。应用计划中断时，先检查 `sudo pagehub status`，再用 `sudo pagehub plan` 和 `sudo pagehub apply` 核对并继续。

安装状态已存在时，再执行安装器会恢复现有平台，复用已有环境、凭据和应用数据。自定义安装目录的独立脚本仍需传入相同的 `PAGEHUB_ROOT`。已安装的 `pagehub` 命令会自动选择该目录。

## 访问与验收

公开入口默认监听 `127.0.0.1:8080`，由外部 HTTPS 代理或已有 SakuraFrp 隧道转发。管理端默认监听 `127.0.0.1:8091`，仅通过 SSH 本地转发访问。请将示例中的主机名和端口换成实际值。

```bash
# 在服务器执行
sudo pagehub doctor
sudo pagehub status
curl -fsS http://127.0.0.1:8080/healthz
sudo pagehub admin set-password

# 在客户端执行，连接后打开 http://127.0.0.1:8091/admin/
ssh -L 8091:127.0.0.1:8091 user@server
```

## 升级与回滚

声明式部署使用 `sudo pagehub update self`。如已取得审核通过的完整发布目录，可直接运行以下命令。先保留平台与应用的独立备份，在维护窗口执行。

```bash
sudo pagehub platform-update /srv/uploads/pagehub-new
sudo pagehub doctor
# 需要回退到前一版本时执行
sudo pagehub rollback self
```

升级前会将配置、凭据和已有回滚引用保存到 `backups/platform-*`。候选版本切换后重新安装服务单元，重启并检查入口。升级出错时尝试恢复切换前的版本、配置、凭据和路由。显式回滚也会验证目标，验收失败时尝试重新启用切换前的版本。恢复失败请保留现场并按[排障指南](TROUBLESHOOTING.md)核对。平台切换不还原应用数据，数据恢复见[备份与恢复](BACKUP_AND_RECOVERY.md)。

平台卸载使用 `sudo pagehub uninstall self --dry-run` 预览，确认后执行 `sudo pagehub uninstall self`。共享入口会停服，应用容器、卷、配置、备份和版本目录保留。

## 服务器与 WSL 2 入口

`pagehub mode` 查询宿主机入口。默认 `local` 只保留本机网关，适用于已有反向代理。共享的 `pagehub.yaml` 可省略 `platform.tunnel`。保留该字段的旧文件仍按外部隧道校验，不会自动接管其他客户端。

- 服务器配置 HTTPS 域名及 DNS，放通 80、443 和实际 HTTPS 端口，执行 `sudo pagehub mode server`。入口以已固定的 Caddy 镜像在 Linux 主机网络终止 TLS、关闭管理 API，只代理到本机网关。证书缓存位于 `state/https`。
- WSL 2 使用启用 [systemd](https://learn.microsoft.com/zh-cn/windows/wsl/systemd) 的 Linux 发行版、发行版内独立 Docker Engine 和 Linux 文件系统。按[官方说明](https://doc.natfrp.com/frpc/usage.html)安装 SakuraFrp 的 `/usr/local/bin/frpc`。在 [SakuraFrp](https://www.natfrp.com/) 创建一条指向公开网关的 TCP 隧道，启用[自动 HTTPS](https://doc.natfrp.com/frpc/auto-https.html)，域名及外部端口须与 `public_origin` 一致。交互安装时使用 `--mode wsl`，按提示输入隧道 ID 和访问密钥。也可以先安装为 `local`，执行 `sudo pagehub tunnel set 12345`，在隐藏提示中输入访问密钥，再执行 `sudo pagehub mode wsl`。用实际隧道 ID 替换 12345。客户端使用[官方环境变量](https://doc.natfrp.com/frpc/manual)，凭据只保存在 `secrets/natfrp.env`。隧道的实际目标受远端控制台配置控制，禁止指向管理端、Docker 或其他内网服务。
- 两种模式都要求相同 HTTPS Origin。入口切换不重启网关或应用，先检查本地网关、候选服务的进程及服务器 HTTPS 端口监听，再停止旧入口。进程正常不能保证公网 DNS、TLS 或隧道可用。换机须先验证目标再切 DNS，避免两端同时接收写入或使用同一隧道。原机可执行 `sudo pagehub mode local` 撤下托管入口。外部启动的客户端和代理由原管理者关闭。
