# PageHub

PageHub 是一个自托管的项目门户。用一个域名就能访问静态网站、Node.js 服务、Docker 应用和已有项目。访客可以搜索项目、切换网格与列表、查看服务状态、发送弹幕，也可以接管首页的小蛇，在手机上滑动手指或在电脑上按方向键转向。

管理员可以在独立控制台调整头像、介绍、首页背景图集、项目图标和顺序，管理弹幕，启停应用，查看任务、审计和平台更新。命令行支持预览变更、接管已有服务、备份、回滚和整机迁移。

[在线体验](https://double-cloth-studio.github.io/PageHub/) · [HTTPS 证书指南](docs/HTTPS.md) · [公网直连](#服务器部署) · [Linux 内网穿透](#linux-内网穿透) · [WSL 部署](#wsl-部署) · [热切换与换机](#热切换与换机) · [接入项目](#接入项目) · [运维命令](#运维命令)

![PageHub 首页实机截图，山峰与湖面倒影映在方格棋盘上，展示个人资料、自动贪吃蛇、项目入口和模拟服务状态](docs/images/portal.png)

## 本地体验

建议使用 Node.js 22.16 或同一主版本的更新版本。在仓库根目录执行以下命令。

```bash
npm start
```

首次运行会按 `frontend/package-lock.json` 安装前端依赖。打开终端显示的地址，默认是 [127.0.0.1:15175](http://127.0.0.1:15175/)。可用 `npm start -- --port 9002` 指定端口。`npm run example` 也能启动同一示例。

点击「查看项目」，尝试搜索“日记”。回到首页点击「项目管理」，输入 `0000` 体验密码错误，换成其他非空密码即可登录。启动「随手记」，再到「任务与审计」查看结果。示例有 10 个模拟项目，刷新会还原项目数据。浏览器只记住演示登录的到期时间，点「退出登录」可提前清除。请勿输入真实密码。体验无需 Go 或 Docker。部署自己的 Node.js 服务请看[接入项目](#接入项目)。

## 部署准备

原生 Linux 和 Windows 的 WSL 2 使用同一套 Linux 服务、应用包、镜像和配置。按当前网络选择入口，同机可随时切换，换机用[导出和恢复](#跨主机导出和一键恢复)。

| 环境 | 入口模式 | 需要准备 |
| --- | --- | --- |
| Linux 有公网 IP | `server` | 域名解析到公网 IP，开放 HTTP 和 HTTPS 端口，由 Caddy 管理 TLS |
| Linux 内网穿透 | `tunnel` | [SakuraFrp](https://www.natfrp.com/) 隧道、官方 Linux 客户端和与域名对应的 HTTPS 配置 |
| Windows 通过 WSL 2 内网穿透 | `tunnel`（兼容 `wsl`） | 在同一 WSL 2 发行版内运行 PageHub、Docker Engine 和 Linux 版 frpc |
| 已有反向代理或暂不开放 | `local` | 默认模式，只启动本机网关，由现有代理转发或本机验收 |

**主机要求**包括 Linux amd64 或 arm64、systemd、Docker Engine、Docker Compose v2 或更高版本、Git、Bash、Python 3.11+、curl、flock、GNU tar、sha256sum 和 ss。安装目录至少留 2 GiB，另外为构建、镜像、应用数据和快照留空间。联网安装在容器内编译。完整要求见[部署指南](docs/DEPLOYMENT.md)。

在目标 Linux 环境中准备当前版本的源码，建议使用独立目录。以下命令以仓库根目录为起点。

```bash
git clone https://github.com/double-cloth-studio/PageHub.git
cd PageHub
cp config/pagehub.yaml.example pagehub.yaml
```

编辑 [pagehub.yaml 示例](config/pagehub.yaml.example)，安装前核对以下三项。

1. `platform.public_origin` 填浏览器最终使用的公开地址，例如 `https://hub.example.org` 或 `https://hub.example.org:63445`。填写协议、主机名或公网 IP 和实际外部端口，末尾不加斜杠。要热切换或换机时，提前规划两端都能使用的同一 HTTPS 地址，包括端口。
2. 默认安装目录为 `/srv/pagehub`。网关和管理端分别绑定 `127.0.0.1:8080` 与 `127.0.0.1:8091`。两个端口要不同且未占用。平台管理的入口可以省略 `platform.tunnel`，密钥不要写入 YAML。
3. 示例默认启用 Travel Diary 和 Whalgebra。只装门户时将整个 `apps` 列表替换成 `apps: []`。保留示例应用时，先审核仓库、分支、访问路径、Compose 工程名和数据卷。初次创建日记卷需要在终端设置日记密码。

## 服务器部署

将域名解析到服务器，开放 TCP 80、443 及实际使用的 HTTPS 端口。确认没有其他代理占用这些端口。只有高端口可达时可指定 DNS-01。仅使用公网 IP 时可按[直连指南](docs/HTTPS.md#公网-linux-直连)设置短期 IP 证书。如果服务器已有反向代理，可以把下方 `--mode server` 换为 `--mode local`，将现有代理的上游指向 `http://127.0.0.1:8080`。

```bash
sudo bash install.sh --config ./pagehub.yaml --mode server
sudo pagehub mode status
sudo pagehub cert check
sudo pagehub doctor
sudo pagehub status
```

安装器会列出变更计划。核对后按提示输入 JSON 最外层的 `sha256`。安装完成后从外部网络检查公开域名的 `/healthz`、首页和项目路径。首次签发证书需要 DNS 生效。若应用计划中断，先检查状态，再运行 `sudo pagehub plan` 和 `sudo pagehub apply`，核对入口模式。

## Linux 内网穿透

先按 [SakuraFrp 安装说明](https://doc.natfrp.com/frpc/usage.html)准备官方 Linux 客户端 `/usr/local/bin/frpc`。选择一种 TLS 终止方式，核对域名、远程端口和隧道本地目标。详见[完整教程、节点限制与 DNS 权限](docs/HTTPS.md)。

**自有域名**推荐 TCP 透传和 Caddy DNS-01。例如远程端口为 63445 时，设置 `public_origin: https://hub.example.org:63445`，自行将域名 CNAME 到节点，把 TCP 隧道指向 `127.0.0.1:63445`，关闭 frpc 自动 HTTPS 和 Proxy Protocol。根据权威 DNS 服务商选择 `cloudflare`、`alidns` 或 `tencentcloud`。

```bash
sudo bash install.sh --config ./pagehub.yaml --mode tunnel --cert cloudflare
```

**免费子域名**按[官方子域绑定](https://doc.natfrp.com/bestpractice/domain-bind.html)选择 Web CNAME 和托管证书，开启 frpc 自动 HTTPS，将解密后的 HTTP 转发到 `127.0.0.1:8080` 或自定义公开网关端口。公开地址填写实际子域及远程端口。

```bash
sudo bash install.sh --config ./pagehub.yaml --mode tunnel --cert sakura
```

首次切入穿透时按提示录入单条隧道的 ID 和访问密钥。不要向隧道暴露管理端、Docker 或其他内网服务。执行 `sudo pagehub mode status` 和 `sudo pagehub cert check`，再从外网访问实际 HTTPS 地址。

## WSL 部署

1. 使用 WSL 2 的 Linux 发行版，在发行版内运行 systemd 和独立的 Docker Engine。将代码和数据放在 Linux 文件系统中，例如 `~/PageHub` 和 `/srv/pagehub`。使用 `ps -p 1 -o comm=`、`docker info` 和 `docker compose version` 确认环境。若需要启用 [WSL systemd](https://learn.microsoft.com/zh-cn/windows/wsl/systemd)，将下面的配置合并到 `/etc/wsl.conf`，保存工作，在 Windows 终端用 `wsl.exe --terminate 发行版名称` 停止对应发行版后重新进入。

   ```ini
   [boot]
   systemd=true
   ```

2. 在该发行版内完成[部署准备](#部署准备)和 [Linux 内网穿透](#linux-内网穿透)的全部步骤。旧命令 `sudo bash install.sh --config ./pagehub.yaml --mode wsl` 仍可用，和 `--mode tunnel` 共用同一个客户端。Windows 端无需再开一条隧道。
3. Windows 睡眠、关机或发行版停止都会使隧道中断，恢复服务需要先启动该发行版。如需切到直连，先按 [WSL 网络说明](https://learn.microsoft.com/zh-cn/windows/wsl/networking)确认公网请求能到达发行版的 HTTP 和 HTTPS 端口。

## 登录管理端

首页右上角的「项目管理」对所有访客可见。首次使用前，在部署主机设置管理员密码，至少 6 个字符，最多 256 字节。已有密码可继续使用。

```bash
sudo pagehub admin set-password
```

通过配置的 HTTPS 网址点击「项目管理」或直接访问 `/admin/`。闭锁时需要密码，开锁时可以直接进入。同一浏览器在同一网址登录后 **7 天内免登录**，刷新不会延长有效期。浏览器用 HttpOnly Cookie 保存会话，页面不保存密码。共用设备用完请点「退出登录」。更新、卸载等敏感操作仍需二次确认。

在工作台点「修改密码」（手机上为钥匙图标），输入当前密码并确认新密码。修改后所有设备都需要重新登录。**忘记密码时只能在部署主机运行 `sudo pagehub admin set-password` 重设**，命令会重启 Manager。登录页的「忘记密码？」可查看操作说明。

**仅接入可信的同源应用。** 这些应用的脚本与管理页共享浏览器权限。需要隔离时，请在外层代理限制公开的 `/admin` 和 `/admin/*`，通过独立的[本机管理页](http://127.0.0.1:8091/admin/)操作。本机管理端同样使用管理员密码。远程访问该端口时可在工作站运行 `ssh -N -L 8091:127.0.0.1:8091 user@server`，同机 Windows 可使用 [WSL 的 localhost 转发](https://learn.microsoft.com/zh-cn/windows/wsl/networking)。端口自定义后相应调整。

## 热切换与换机

### 同机切换公网入口

在原生 Linux 或 WSL 2 内运行 `pagehub mode` 即可切换。切换不重建应用、不改卷、不重启共享网关。开机先恢复本机服务，再启动已选入口。外部启动的代理或隧道要自行管理。

| 操作 | 命令 |
| --- | --- |
| 查询当前模式、地址和服务状态 | `sudo pagehub mode` 或 `sudo pagehub mode status` |
| 录入或更换单条隧道的密钥 | `sudo pagehub tunnel set 12345`，换成实际隧道 ID，更换前先切到 `server` 或 `local` |
| 保留直连，同时启动穿透供验收 | `sudo pagehub mode prepare tunnel` |
| 保留穿透，同时启动直连供验收 | `sudo pagehub mode prepare server` |
| 只保留 SakuraFrp 穿透 | `sudo pagehub mode tunnel`，旧命令 `sudo pagehub mode wsl` 也可用 |
| 只保留 Caddy 直连 | `sudo pagehub mode server` |
| 停用托管公网入口 | `sudo pagehub mode local` |

**需要更改 DNS 时，建议先预切换。** 例如从直连改为穿透，执行 `sudo pagehub mode prepare tunnel`，用 `sudo pagehub mode status` 确认两者同时运行。从外网[指定新入口验收](docs/DEPLOYMENT.md#同机热切换)，交接 DNS 并等旧流量退去后，执行 `sudo pagehub mode tunnel`。要取消，先让流量回到原入口，再执行 `sudo pagehub mode server`。反向操作只需互换 `server` 和 `tunnel`。

直接选择模式会在本机检查通过后立即撤下另一个入口。预切换不会改变开机选择，完成或取消前两个入口都可能对外服务。PageHub 不自动修改 DNS，关闭旧入口时仍在使用它的连接可能断开。

### 跨主机导出和一键恢复

公网 Linux、内网 Linux 与 Windows WSL 2 可以互相迁移，要求两端 CPU 架构相同，沿用原安装路径、公开地址和端口。请先完成独立备份并安排停写窗口。源机导出时会短暂停止使用受管数据卷的容器，完成或失败后尝试恢复原运行集合。

```bash
# 在源机执行，输出必须是新文件
sudo pagehub export /root/pagehub.tar
```

迁移包包含正式配置、应用登记、账号凭据、隧道和 DNS 凭据、导入密钥、ACME 账户及证书、门户展示、离线审核、弹幕数据库、当前平台、应用及其回滚版本、固定镜像和受管具名卷。外部应用只保留登记，需要另行迁移上游。主机软件、frpc、远端隧道配置、临时锁、Git 缓存、历史平台版本、日志和旧备份不随包迁移。

**迁移包是明文，包含密钥和可执行程序。** 使用受保护的 Linux 文件系统保存，通过加密通道传送。将源机输出的 SHA256 从独立可信渠道带到目标机。仅恢复经过审核的自有归档。

在同架构的空白目标机上安装运行依赖和 Docker，准备同版本源码及迁移包。不要先普通安装。在终端中输入从源机记录的摘要，按目标环境选择模式后恢复。

```bash
read -r -p '源机 SHA256: ' TRUSTED_SHA256

# 公网直连用 server，Linux 和 WSL 2 穿透用 tunnel，只在本机验收用 local
read -r -p '目标模式 (server/tunnel/local): ' TARGET_MODE
sudo bash install.sh --restore /root/pagehub.tar --sha256 "$TRUSTED_SHA256" --mode "$TARGET_MODE"
```

穿透目标机先安装官方 frpc，同一隧道不能同时在两台机器使用。省略 `--mode` 时仅恢复到 `local`，便于先在本机核对数据。安装器校验归档、登记、数据库、镜像和同名资源，只向本次新建的卷写入。用 `sudo pagehub status`、`sudo pagehub doctor` 和 `sudo bash /srv/pagehub/current/restart.sh --check` 验收。核对登录、弹幕和应用数据后再交接 DNS 或隧道，保持单端写入。跨机恢复有停机窗口，旧连接不会转移。故障处理见[整机恢复](docs/RESTORE.md#空白主机整机恢复)。

## 接入项目

所有公开应用与门户共享 Origin。只接入可信代码，并确保页面资源、重定向和 Cookie 能在所选子路径下工作。应用 ID 用 2–48 位小写字母、数字和连字符，首字符必须为字母。公开路径不能重复或相互嵌套。

### 在工作台新增应用

连接已部署的[管理端](docs/UI_IMPLEMENTATION.md)后，打开「应用管理」→「新增应用」。选好类型，填入名称和 ID。访问路径默认取 `/<id>/`，也可以自行填写。文件支持点击选择或拖入，单个文件最大 64 MiB。请先移除密钥、本地依赖和无关文件。

| 应用类型 | 在界面中准备的内容 |
| --- | --- |
| 静态站点 | 单个 HTML，或包含 `index.html` 的 ZIP、TAR.GZ。可指定发布目录和单页应用回退 |
| 单镜像 | 带 SHA-256 摘要的镜像地址或本地镜像 ID、容器端口和健康检查路径 |
| Compose | 上传 YAML、工程归档或在线编写配置。指定 Web 服务名、容器端口和启动方式 |
| Node.js · npm | 上传根目录有 `package.json` 的源码归档，从读取到的脚本中选启动命令，确认端口 |
| 外部服务 | 填写网关容器可达的 HTTP(S) 上游地址，选择路径转发方式 |
| 既有 Compose | 填写主机工程目录、原工程名、Compose 文件和上游地址，选择允许的操作并逐项核对权限 |
| Git 托管静态站点 | 使用已审核的 Whalgebra 仓库，可指定分支 |
| Git 托管 Compose | 使用已审核的 Travel Diary 仓库。需要 HTTPS，首次使用空卷时按终端提示设置六位日记访问口令 |

任务开始后，部署终端显示启动程序的实际输出。按提示逐次输入，空行直接回车。收起后可在「任务与审计」展开对应任务，点击「打开终端」重新连接。常驻单镜像、Compose Web 服务和 Node.js 的公开应用在通过健康检查后自动结束，私有容器初始化完毕后请点「完成交互」。启动交互最多等候五分钟。请确认程序可信且不会记录回答。仅支持标准输入输出，要求独占 TTY 的程序需要适配。

前 3 类和两类外部服务也可以直接上传根目录含 `app.yaml` 的完整安装包，应用 ID 和配置从包内读取。预览后核对变更，输入目标 ID 和管理员密码提交，进度可在「任务与审计」查看。Git 托管需要已初始化的平台，外部服务须已存在。容器更新的备份和维护收据要求仍然适用。详见[管理页登记应用](docs/API.md#管理页登记应用)。

### 从 GitHub 获取和更新应用

打开「新增应用」，选择静态站点、Node.js、Compose 或单镜像，然后选择「GitHub」。仅支持公开来源。仓库可填写 `owner/repo` 或完整 HTTPS 地址。

- **克隆仓库**可跟随默认分支或指定分支。静态站点选择已构建的发布目录，例如 `dist`。Node.js 选择包含 `package.json` 的目录，点击「读取来源」后选择 npm 脚本。Compose 选择工程目录，再核对文件和服务名。
- **Release 附件**可跟随最新正式版或指定标签。用 `web-*.zip` 等模式匹配唯一附件。支持 ZIP、TAR.GZ、TGZ 及相应的单文件 HTML、YAML。含 `app.yaml` 的完整安装包可以直接读取。
- **单镜像**可跟踪 `ghcr.io/owner/image:stable` 等公开标签。也可从仓库或 Release 读取声明了固定镜像的 PageHub 安装包。不会直接加载未经审核的 Docker 镜像转储。

已登记 GitHub 来源的应用在部署方式下显示「一键更新」。点击后从原来源获取候选版本，核对提交或摘要并确认审批，内容相同会直接提示。来源和版本与应用一起登记，上传的应用须在编辑页改用 GitHub 来源才能跟踪上游。非卷应用可在审批页确认已验证的外部备份和维护窗口。卷应用仍需核对备份归档与恢复演练，详见[维护收据要求](docs/BACKUP_AND_RECOVERY.md#应用包的维护收据)。两种 Git 托管预设使用 [Git 托管更新流程](#git-托管与平台更新)。

### 设置首页资料

首次使用时，首页显示 PageHub 和像素风白马头像，GitHub 按钮指向 GitHub 首页。在「展示配置 → 个人资料」修改名称、签名和头像，点击「保存修改」即可生效。要更换 GitHub 链接，可在「配置迁移」导出个人资料，修改 `profile.githubUrl` 后再导入。

正式部署将资料保存在 `state/portal/`。本地导出的配置可放在 `config/profile.local.json`，Git 会忽略该文件。需要使用时通过「配置迁移」导入。静态示例刷新后恢复默认资料。

### 设置首页背景

首页用棋盘方格的明暗呈现山水，默认轮播 8 张风景照。小蛇每吃一个果实，左上角就多一颗爱心。集满 5 颗后切换背景，爱心清空重新积累。连续 90 秒未进食也会换图，已收集的爱心保留。暂停棋盘时不计时。

在「展示配置 → 个人资料 → 首页背景」点击「上传图集」或拖入图片。可添加、调序和移除，点击「保存修改」后生效。只选一张会固定显示，移除最后一张或点「恢复默认」会恢复内置图集。

最多选择 8 张 PNG、JPG 或 WebP，每张不超过 5 MB。浏览器先等比缩小并转为黑白，再上传最长边不超过 256 像素的 PNG。**保存后的缩略图可公开访问**，请选用适合公开展示的图片。

### 导入和导出工作台配置

打开「配置迁移」可下载全部已保存设置，也可以按个人资料、项目展示与排序、弹幕发布开关、应用模板分开选择。项目与应用支持按名称或 ID 查找和多选。新增及编辑应用时，标题栏也可单独导入或导出当前表单模板。

导入支持拖入 JSON 或直接粘贴。预览差异后确认，默认按应用 ID 合并展示项目。只有明确选择替换整份展示列表，才会移除文件中未列出的展示项。未登记、未通过展示准入的项目会跳过。应用模板需逐项核对，补充归档或主机信息并重新审批，不会因导入文件而执行代码。

GitHub 模板保留公开来源和分支、标签或附件规则，导入时重新获取和核对版本。文件可包含自定义头像、背景图集、图标和私有应用的基本资料，请妥善保管。导入未包含背景字段的旧版文件时，保留当前图集。文件不含管理凭据、部署问答、主机目录、安装包、Compose 正文、环境变量、数据卷、弹幕内容或任务历史。完整迁机请看[整机迁移包](docs/BACKUP_AND_RECOVERY.md#整机迁移包)。另见[配置示例](config/settings.example.json)和[文件格式](config/schema/settings.schema.json)。

### 直接部署 Node.js（npm）项目

源码根目录提供 `package.json`。默认使用 `start` 脚本或根目录 `server.js`。可以在管理页选择脚本，也可以给 `add-node` 或 `pack-node` 添加 `--script serve` 等参数。在已安装 PageHub 的主机上，用仓库内的[最小示例](apps/examples/npm-start)试运行。

```bash
sudo pagehub add-node node-demo apps/examples/npm-start --port 3000 --health /health --dry-run
sudo pagehub add-node node-demo apps/examples/npm-start --port 3000 --health /health
curl -fsS http://127.0.0.1:8080/node-demo/health
```

换成自己的项目时，将 `node-demo` 和源码目录替换为实际值。`--name` 指定显示名称，`--path` 默认 `/<id>/`，`--health` 默认 `/`，填写去掉公开前缀后的路径。应用需要读取 `PORT`（默认 3000），监听 `0.0.0.0`，容器还会收到 `HOST` 和 `BASE_PATH`。

PageHub 会打包源码并生成受限 Compose 配置。审核后在 Node.js 22 容器中安装依赖，有 npm 锁文件时用 `npm ci`，否则用 `npm install`，运行时执行 `npm start` 或 `npm run <脚本名>`。默认公开、常驻、无持久卷。打包排除隐藏文件、`node_modules` 和常见密钥，仍需检查源码里的敏感信息。需要数据卷、特殊构建步骤或其他 Node 版本时使用自定义 Compose 包。

只打包时运行 `sudo pagehub pack-node node-demo /srv/src/node-demo /root/node-demo.zip --health /health`。输出必须在源码目录外且不能覆盖已有文件。后续版本用同样参数生成新包，按下面的应用包更新流程部署。

### 应用包与现有服务

从[应用模板](apps/_template/README.md)准备 `.zip` 或 `.tar.gz`，根目录放一份 `app.yaml`。支持静态目录、单镜像、Compose、已有 HTTP 服务和已有 Compose 工程。入口和生命周期权限由[应用清单](docs/APP_SPEC.md)声明。

| 操作 | 命令 |
| --- | --- |
| 仅检查包、路由和工程归属 | `sudo pagehub add-app /srv/uploads/my-app.zip --dry-run` |
| 审核后导入 | `sudo pagehub add-app /srv/uploads/my-app.zip` |
| 指定预期 ID 并按已审核包摘要导入 | `sudo pagehub add-app /srv/uploads/my-app.zip --expected-id my-app --approved-sha256 "$PACKAGE_SHA256"` |
| 查看既有 Compose 的配置摘要及权限清单 | `sudo pagehub compose-review /srv/existing compose.yaml existing-project`，输出可能含敏感环境值 |
| 预检接管运行中的工程 | `sudo pagehub adopt-app /srv/uploads/existing.zip --project-name existing-project --dry-run` |
| 保留工程名和符合要求的具名卷，正式接管 | `sudo pagehub adopt-app /srv/uploads/existing.zip --project-name existing-project` |

导入、接管和带包路径的更新会显示计划。核对来源、代码、权限及数据影响后输入 `TRUST`。自动化仅传入独立审核过的精确 `--approved-sha256`，`add-node` 也支持该参数。源码、权限或打包参数变化后应重新审核。只想登记路由时使用 [external 或 external-compose](docs/EXTERNAL_APPS.md) 清单，原部署和备份仍由原工具维护。

## 运维命令

以下命令用于已安装的主机。`my-app` 代表实际登记 ID，`self` 指平台。默认根目录为 `/srv/pagehub`，自定义安装时请调整路径，并为独立脚本传入相同的 `PAGEHUB_ROOT`。`pagehub` 启动器会自动选择安装目录。

### HTTPS 证书

在「平台维护 → HTTPS 证书」可首次申领、切换策略、检查信任链和查看脱敏事件。公网证书尚未生效时，用[本机管理页](http://127.0.0.1:8091/admin/)登录。直连支持自动验证，Linux 和 WSL 穿透支持 SakuraFrp 托管，`local` 默认由外部代理管理。三种入口配置 HTTPS 域名后都可选 DNS-01 或导入证书，穿透和本机模式下 Caddy 只监听回环。DNS 密钥和私钥在主机准备，网页不接收这些材料。详见[网页申领与切换](docs/HTTPS.md#在网页申领和切换证书)。

| 目的 | 命令 |
| --- | --- |
| 查看状态与校验信任链 | `sudo pagehub cert status`、`sudo pagehub cert check` |
| 为网页准备材料，暂不切换 | `sudo pagehub cert stage cloudflare`、`sudo pagehub cert stage import /root/fullchain.pem /root/private.key` |
| 设置策略或更换 DNS 凭据 | `sudo pagehub cert setup` |
| 导入 PEM 完整链及私钥 | `sudo pagehub cert import /root/fullchain.pem /root/private.key` |
| 触发到期续期或排查失败 | `sudo pagehub cert renew`、`sudo pagehub cert logs` |

### 诊断、启停和日志

| 目的 | 命令 |
| --- | --- |
| 查看登记和运行状态 | `sudo pagehub status`，也可直接运行 `sudo pagehub` |
| 检查配置、环境和运行异常 | `sudo pagehub doctor` |
| 检查网关及公网入口 | `curl -fsS http://127.0.0.1:8080/healthz`、`sudo pagehub mode status` |
| 启动、停止、重启应用 | `sudo pagehub start my-app`、`sudo pagehub stop my-app`、`sudo pagehub restart my-app` |
| 使用完整子命令 | `sudo pagehub app start my-app`，同样支持 `stop` 和 `restart` |
| 查看容器应用日志 | `sudo pagehub logs my-app`，静态站点查看网关日志 |
| 查看网关、门户和入口日志 | `sudo pagehub logs gateway`、`sudo pagehub logs portal`、`sudo pagehub logs server`、`sudo pagehub logs tunnel`。同名应用用 `sudo pagehub logs --app tunnel` |
| 查看后台服务日志 | `sudo pagehub logs manager`、`sudo pagehub logs runner`、`sudo pagehub logs social`、`sudo pagehub logs updater` |
| 查看开机恢复任务 | `sudo systemctl status pagehub.service`、`sudo journalctl -u pagehub.service -b --no-pager` |
| 重新生成路由及静态目录快照 | `sudo pagehub gateway reload` |
| 设置或重置管理员密码 | `sudo pagehub admin set-password` |
| 只做健康检查 | `sudo bash /srv/pagehub/current/restart.sh --check` |
| 使用已有镜像按启动策略恢复 | `sudo bash /srv/pagehub/current/restart.sh`，启动单元使用 `--boot` |
| 强制恢复常驻应用 | `sudo bash /srv/pagehub/current/restart.sh --force`，先停写并备份，输入 `FORCE` 确认 |

恢复将跳过已禁用或手动启动的应用。发现异常先检查日志和任务结果，再决定是否重试。更多说明见[启动与重启](docs/STARTUP_AND_REBOOT.md)及[故障排查](docs/TROUBLESHOOTING.md)。

### Git 托管与平台更新

声明式安装的正式配置在 `/etc/pagehub/pagehub.yaml`。可编辑候选副本后用 `-c` 或 `--config` 指定路径。优先查看计划，确认目标提交、工程名、数据卷和备份后再执行。审批使用计划最外层的 `sha256`。Git 计划摘要与应用包摘要不能混用。

| 目的 | 命令 |
| --- | --- |
| 预览正式配置或候选文件 | `sudo pagehub plan`、`sudo pagehub plan -c ./pagehub.yaml` |
| 应用配置 | `sudo pagehub apply` 或 `sudo pagehub apply -c ./pagehub.yaml`，加 `--check` 只预览 |
| 接管符合条件的已有托管工程 | `sudo pagehub plan --adopt`，复核后 `sudo pagehub apply --adopt` |
| 使用已审核计划 | `sudo pagehub apply --approved-plan "$PLAN_SHA256"`。`update` 和带 `--config` 的 `install.sh` 也支持 `--approved-plan` 与 `--adopt` |
| 检查平台及全部托管项目 | `sudo pagehub update --check` |
| 检查并更新单个 Git 项目 | `sudo pagehub update travel-diary --check`，核对后 `sudo pagehub update travel-diary` |
| 检查并仅更新平台 | `sudo pagehub update self --check`，核对后 `sudo pagehub update self` |
| 更新全部托管项目和平台 | `sudo pagehub update --all`，先预构建平台，逐项更新应用，最后切换平台 |
| 使用本地已审核的解压版本升级平台 | `sudo pagehub platform-update /srv/uploads/pagehub-new` |
| 回退托管项目 | `sudo pagehub rollback travel-diary` |
| 回退平台 | `sudo pagehub rollback self` 或 `sudo pagehub platform-rollback` |

平台升级前自动保存配置、凭据和回滚引用。平台回滚会立即切换到上一版本，不支持 `--dry-run`。请核对 `state/previous-release` 和备份。应用数据需要独立恢复。审批及接管条件见[统一部署](docs/UNIFIED_DEPLOYMENT.md)。

### 备份、恢复和应用包更新

| 目的 | 命令 |
| --- | --- |
| 导出整机 | `sudo pagehub export /root/pagehub.tar`，在空白主机按[换机流程](#跨主机导出和一键恢复)恢复 |
| 备份门户、弹幕和审核记录 | `sudo pagehub backup portal`，记下输出的快照目录 |
| 恢复弹幕及快照中已有的展示配置 | `sudo pagehub restore portal "$SNAPSHOT"`，短暂停服并先做安全备份，离线审核需重新核对 |
| 备份受支持的应用 | `sudo pagehub backup my-app`，记下输出目录作为 `BACKUP_DIR` |
| 校验应用备份 | `sudo pagehub backup verify my-app "$BACKUP_DIR"` |
| 演练恢复 | `sudo pagehub restore my-app "$BACKUP_DIR" --dry-run` |
| 执行恢复 | `sudo pagehub restore my-app "$BACKUP_DIR"` |
| 预检应用包更新 | `sudo pagehub update my-app /srv/uploads/my-app-v2.zip --dry-run` |
| 更新单镜像或 Compose 包 | `sudo pagehub update my-app /srv/uploads/my-app-v2.zip --maintenance-receipt /srv/approved/update.json` |
| 回退单镜像或 Compose 包 | `sudo pagehub rollback my-app --maintenance-receipt /srv/approved/rollback.json` |
| 更新或回退静态包 | `sudo pagehub update static-demo /srv/uploads/static-v2.zip`、`sudo pagehub rollback static-demo` |

恢复会改写数据。普通容器卷恢复前先停写并 `sudo pagehub stop my-app`，完成后按需 `sudo pagehub start my-app`。托管日记使用原生备份与恢复，按提示输入 `RESTORE`。外部应用由原服务备份，`backup.mode=none` 不生成独立应用备份。

更新或回退容器应用包前准备[维护收据](docs/BACKUP_AND_RECOVERY.md#应用包的维护收据)，绑定当前应用 ID、登记摘要、已验证备份和有效期。卷应用需要实际的 `receipt.json` 及验证记录。新一次回退要为当前版本重新准备收据。仅回退代码不会撤销数据结构变更。

### 离线部署与审核

从可信发布渠道取得相同架构的离线包和对应摘要，在只含本次附件的目录内核对。目标机需预装运行依赖。离线包可安装平台，Git 仓库更新、首次拉取 npm 依赖以及外网隧道仍需相应网络。

```bash
sha256sum -c pagehub-*-offline-*.tar.gz.sha256
mkdir pagehub-install
tar -xzf pagehub-*-offline-*.tar.gz -C pagehub-install
cd pagehub-install
sha256sum -c SHA256SUMS
sudo PAGEHUB_PUBLIC_ORIGIN=https://hub.example.org bash install.sh --mode local
sudo pagehub doctor
```

| 目的 | 命令 |
| --- | --- |
| 联网构建平台 | `sudo bash scripts/build.sh` |
| 制作源码包 | `bash scripts/package-release.sh source` |
| 在已验证发行版和应用镜像的构建机制作离线包 | `sudo bash scripts/package-release.sh offline` |
| 取得当前离线审核指纹 | `sudo pagehub offline fingerprint my-app` |
| 提交已核实的审核记录并刷新路由 | `sudo pagehub offline approve my-app /srv/reviews/my-app.json` |

离线标记只登记审核结果。参见[离线部署](docs/OFFLINE_DEPLOYMENT.md)和[审核记录格式](docs/UI_IMPLEMENTATION.md#离线项目准入)。

### 移除应用与卸载平台

| 目的 | 命令 |
| --- | --- |
| 移除应用包或外部登记 | `sudo pagehub remove-app my-app`，撤销路由与登记，外部服务保留原部署 |
| 卸载 Git 托管项目并保留数据卷 | `sudo pagehub uninstall travel-diary` |
| 卸载时永久删除托管数据卷 | `sudo pagehub uninstall travel-diary --purge-data --backup "$BACKUP_DIR"` |
| 预览平台卸载范围 | `sudo pagehub uninstall self --dry-run` |
| 卸载平台 | `sudo pagehub uninstall self` 或源码目录的 `sudo bash uninstall.sh` |

**保留卷和清卷只能二选一。** 清卷需要有效备份并再次确认应用 ID 和卷名。托管项目卸载会停用配置条目，静态项目会删除发行文件。平台卸载会停止共享入口，移除平台服务、命令和门户网关容器，保留应用、数据卷、配置、网络、备份和发行目录。`sudo pagehub uninstall` 不带 ID 同样针对平台。仅在已审核运维脚本中使用 `--yes` 跳过平台卸载确认。

## 开发与参考

- `npm run example:build` 生成可放在子目录下的静态演示。`npm --prefix frontend ci`、`npm --prefix frontend test`、`npm --prefix frontend run build` 分别安装依赖、运行测试和构建正式前端。
- `bash scripts/go-version.sh` 显示构建工具链。使用 `go -C backend test ./...`、`go -C backend test -race ./...`、`go -C backend vet ./...` 和 `bash tests/integration/platform.sh` 检查后端与运维脚本。
- [开发与联调](docs/DEVELOPMENT.md) · [测试与验收](docs/TESTING.md) · [项目规范](AGENTS.md) · [系统架构](docs/ARCHITECTURE.md) · [安全边界](docs/SECURITY.md)
- [界面说明](docs/UI_IMPLEMENTATION.md) · [API](docs/API.md) · [应用适配器](docs/APP_ADAPTER.md) · [日常运维](docs/OPERATIONS.md) · [备份](docs/BACKUP_AND_RECOVERY.md) · [恢复](docs/RESTORE.md)

## 许可证

PageHub 采用 [MIT 许可证](LICENSE)。随项目分发的[字体](frontend/public/assets/fonts/)、[首页背景照片](frontend/public/assets/landscape-LICENSE.txt)和[项目图标](frontend/public/assets/projects/LICENSE.txt)保留各自的许可与版权声明。
