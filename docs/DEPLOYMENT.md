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

安装器初始化应用登记，准备 `pagehub-ingress` 网络和固定镜像 ID，启用[开机恢复服务](STARTUP_AND_REBOOT.md)并安装 `pagehub` 命令。包模式按 `config/policies/bundled-apps.json` 导入启用且摘要匹配的应用。声明式安装在平台就绪后执行应用计划。应用计划中断时，先检查 `sudo pagehub status`，再用 `sudo pagehub plan` 和 `sudo pagehub apply` 核对并继续。

安装状态已存在时，再执行安装器会恢复现有平台，复用已有环境、凭据和应用数据。自定义安装目录的独立脚本仍需传入相同的 `PAGEHUB_ROOT`。已安装的 `pagehub` 命令会自动选择该目录。

## 访问与验收

公开入口默认监听 `127.0.0.1:8080`，由外部 HTTPS 代理或已有 SakuraFrp 隧道转发。设置密码后，从配置的 HTTPS 首页点击「项目管理」登录。代理须保留浏览器的 Host 和 Origin，含非默认端口。独立的本机管理端默认监听 `127.0.0.1:8091`。请将示例中的主机名和端口换成实际值。

```bash
# 在服务器执行
sudo pagehub doctor
sudo pagehub status
curl -fsS http://127.0.0.1:8080/healthz
sudo pagehub admin set-password

# 可选，在客户端转发独立管理端，连接后打开 http://127.0.0.1:8091/admin/
ssh -L 8091:127.0.0.1:8091 user@server
```

## 升级与回滚

升级后请核对网关、Manager、Runner 和门户均使用新版本，首页「项目管理」可见。已有管理员密码可继续使用。新版不再创建或接受旧管理 Token，原有 `secrets/admin.token` 文件不会被自动删除。此前只用 Token 的站点需要在主机上运行 `sudo pagehub admin set-password` 设置密码。旧环境文件中的 `PAGEHUB_ADMIN_ACCESS=local` 不参与路由控制，不能用来关闭网关登录。仅限本机管理时请在外层代理限制 `/admin` 和全部子路径。升级前请核对[同源应用的信任范围](SECURITY.md#入口隔离)。

声明式部署使用 `sudo pagehub update self`。如已取得审核通过的完整发布目录，可直接运行以下命令。先保留平台与应用的独立备份，在维护窗口执行。

```bash
sudo pagehub platform-update /srv/uploads/pagehub-new
sudo pagehub doctor
# 需要回退到前一版本时执行
sudo pagehub rollback self
```

升级前会将配置、凭据和已有回滚引用保存到 `backups/platform-*`。候选版本切换后重新安装服务单元，重启并检查入口。升级出错时尝试恢复切换前的版本、配置、凭据和路由。显式回滚也会验证目标，验收失败时尝试重新启用切换前的版本。恢复失败请保留现场并按[排障指南](TROUBLESHOOTING.md)核对。平台切换不还原应用数据，数据恢复见[备份与恢复](BACKUP_AND_RECOVERY.md)。

平台卸载使用 `sudo pagehub uninstall self --dry-run` 预览，确认后执行 `sudo pagehub uninstall self`。共享入口会停服，应用容器、卷、配置、备份和版本目录保留。

## Linux 和 Windows WSL 2 的公网入口

`pagehub mode` 查询宿主机入口。默认 `local` 只保留本机网关，适用于已有反向代理。共享的 `pagehub.yaml` 可省略 `platform.tunnel`。保留该字段的旧文件仍按外部隧道校验，不会自动接管其他客户端。

| 部署环境 | 安装参数 | 前置条件 |
| --- | --- | --- |
| Linux 公网直连 | `--mode server` | 域名解析到公网 IP，放通 80、443 和实际 HTTPS 端口。Caddy 在主机网络终止 TLS，只在受保护的 Unix Socket 提供管理 API，只代理到本机公开网关，证书缓存位于 `state/https` |
| Linux 内网穿透 | `--mode tunnel` | 在主机安装 [SakuraFrp Linux 客户端](https://doc.natfrp.com/frpc/usage.html) 到 `/usr/local/bin/frpc`，按[证书指南](HTTPS.md)选择 TCP 透传或 frpc 托管 |
| Windows WSL 2 内网穿透 | `--mode tunnel` 或 `--mode wsl` | 在启用 [systemd](https://learn.microsoft.com/zh-cn/windows/wsl/systemd) 的同一 Linux 发行版中运行独立 Docker Engine 和上述客户端。代码和数据保存在 Linux 文件系统 |

自有域名优先使用 `--cert alidns`、`--cert tencentcloud` 或 `--cert cloudflare`，原始 TLS 转发至本机回环 HTTPS 端口。免费子域使用 `--cert sakura`，由 frpc 终止 TLS 后转发至 `127.0.0.1:8080` 或自定义公开网关端口。请在 [SakuraFrp 控制台](https://www.natfrp.com/) 核对目标，禁止指向管理端、Docker 或其他内网服务。交互安装会提示录入隧道 ID 和密钥。也可先使用 `local`，执行 `sudo pagehub tunnel set 12345`，把 12345 换成实际 ID，在隐藏提示中输入密钥，再执行 `sudo pagehub mode tunnel`。凭据保存在 `secrets/natfrp.env`，通过[官方环境变量](https://doc.natfrp.com/frpc/manual)交给客户端。

## 同机热切换

两种公网入口共用同一 HTTPS 域名和外部端口。DNS-01 与导入模式共用本机 Caddy，预切换期间监听公开端口，最终选择穿透时收紧到回环。例如隧道分配的端口为 63445 时，直连也要使用 `https://hub.example.org:63445`，并开放对应端口。WSL 2 切直连之前还要确认 [Windows 网络](https://learn.microsoft.com/zh-cn/windows/wsl/networking)允许公网请求到达发行版。切换不会修改 DNS、Windows 防火墙或隧道控制台配置。

| 当前入口 | 并行启动新入口 | 验收后保留新入口 | 放弃切换，保留原入口 |
| --- | --- | --- | --- |
| 直连 | `sudo pagehub mode prepare tunnel` | `sudo pagehub mode tunnel` | `sudo pagehub mode server` |
| 穿透 | `sudo pagehub mode prepare server` | `sudo pagehub mode server` | `sudo pagehub mode tunnel` |

1. 运行表中预切换命令。PageHub 检查回环网关、候选服务和直连 HTTPS 监听端口，保留原入口和开机设置。用 `sudo pagehub mode status` 确认两者均在运行，查看 `sudo pagehub logs server` 或 `sudo pagehub logs tunnel`。
2. 从外网指定新节点的 IP 访问同一域名，避免 DNS 缓存让请求落到旧入口。以下示例请替换域名、端口和候选 IP。核对证书、HTTP 200、首页和实际业务路径。Caddy 首次签发证书可能需要先完成 DNS 验证，签发期间保留旧入口。

   ```bash
   curl --noproxy '*' --resolve hub.example.org:63445:203.0.113.10 \
     -fsS -o /dev/null -w '%{http_code}\n' https://hub.example.org:63445/healthz
   ```

3. 让 DNS 和流量指向决定保留的入口，确认外网访问正常并等旧流量退去，再执行对应的保留命令。该命令会复查目标、停止另一入口并保存选择。已关闭入口上的长连接可能需要重连。服务启动或模式保存失败时会尝试恢复原入口。

可以跳过预切换直接选择模式，本机检查通过后会立即停止另一入口。预切换期间两端同时对外服务，直到选择模式或平台执行启动恢复。期间不要更换隧道密钥、切换证书或重启平台。`sudo pagehub mode local` 会停止两个托管公网入口。曾在本机模式[显式启用回环 HTTPS](HTTPS.md#在网页申领和切换证书)且仍保留该策略时，Caddy 只监听回环。外部启动的客户端和代理由原管理者关闭。

同机切换保持应用、网关、工程名和数据卷不变。换机请走[导出](BACKUP_AND_RECOVERY.md#整机迁移包)和[恢复](RESTORE.md#空白主机整机恢复)，不要让两台主机同时接收写入或使用同一隧道。
