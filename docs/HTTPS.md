# HTTPS 证书与入口

部署模式决定流量从哪里来。证书策略决定由谁终止 TLS。PageHub 为 `platform.public_origin` 的单个主机名或公网 IP 提供服务，端口取公开地址中的值，HTTPS 省略时取 443。普通配置、应用包和浏览器都不接收 DNS 密钥。

| 公开方式 | 安装选项 | 本机目标 | 谁申请和续期 |
| --- | --- | --- | --- |
| 公网直连 | `--mode server` | Caddy 监听公开 HTTPS 端口 | Caddy 使用 HTTP-01 或 TLS-ALPN-01 |
| 自有域名穿透 | `--mode tunnel --cert cloudflare`，也可用 `alidns`、`tencentcloud` | 原始 TLS 到 `127.0.0.1:公开端口` | Caddy 使用 DNS-01 |
| 仅开放高端口的直连 | `--mode server --cert alidns` 等 | Caddy 监听公开 HTTPS 端口 | 同一 DNS-01 策略 |
| 免费子域、已有 frpc 终止 TLS | `--mode tunnel --cert sakura` | 解密后的 HTTP 到公开回环网关 | frpc 加载提供方证书，PageHub 检查实际对外链 |
| 已有证书 | 先装 `local`，再导入并选择直连或穿透 | 与 Caddy 自动模式相同 | 原签发方更新，管理员重新导入 |
| 外部代理或本地 HTTP | `--mode local` | 默认 `127.0.0.1:8080` | 外部代理负责，HTTP 无证书 |
| 本机 HTTPS | `--mode local` 后在网页启用 DNS-01 或导入 | 仅 `127.0.0.1:公开端口` | Caddy 用 DNS-01 签发，或使用已导入证书 |

所有 Caddy 入口经 HTTP 反代到同一公开回环网关，再按已有路由分发。独立管理端默认 8091，永远不能作为隧道上游。以下示例先按[部署准备](../README.md#部署准备)创建 `pagehub.yaml`。如只安装平台，设置 `apps: []`。涉及实际公网、DNS、隧道和证书费用的步骤请由域名管理员在获授权的环境执行。

## 公网 Linux 直连

1. 在 DNS 控制台将 `hub.example.org` 的 A 记录指向主机。仅在 IPv6 也能访问该主机时保留 AAAA。配置 `platform.public_origin: https://hub.example.org`。例如要用 63445，填写 `https://hub.example.org:63445`。
2. 放通实际服务端口和验证端口。HTTP-01 固定使用公网 TCP 80，TLS-ALPN-01 固定使用公网 TCP 443。建议都放通，确保没有服务占用 Caddy 需要的端口。非标准端口不能改变 CA 的验证端口。仅有高端口可达时按下节使用 DNS-01。
3. 执行以下命令，核对安装计划并按提示确认。首次签发异步进行，监听成功后仍需验证证书。

```bash
sudo bash install.sh -c ./pagehub.yaml --mode server
sudo pagehub cert status
sudo pagehub cert check
curl -fsS https://hub.example.org/healthz
```

最后一条命令在外网执行，按实际端口调整。参考 [Caddy 自动 HTTPS](https://caddyserver.com/docs/automatic-https) 和 [Let's Encrypt 验证类型](https://letsencrypt.org/docs/challenge-types/)。

没有域名时，直连可把公开地址设为实际公网 IP，如 `https://192.0.2.17`（文档保留地址，请替换），IPv6 加方括号。自动模式显式选择 Let's Encrypt 的 [shortlived 配置](https://letsencrypt.org/2026/01/15/6day-and-ip-general-availability)，有效期约 160 小时，验证端口必须长期可达。DNS-01 不能验证 IP。请在外网验收，尤其要确保 NAT 和防火墙把验证流量送到本机。

## SakuraFrp 自有域名与 DNS-01

适用于 Linux 和[同一 WSL 2 发行版](../README.md#wsl-部署)中的 Docker、PageHub 和官方 Linux frpc。先按[官方说明](https://doc.natfrp.com/frpc/usage.html)安装 `/usr/local/bin/frpc` 并用 `-V` 验证版本。

1. 按[节点与协议限制](https://doc.natfrp.com/faq/site-inaccessible.html)选择允许 HTTPS 流量的节点，核对节点备注、账户权限和当地要求。普通 TCP 可映射 HTTPS，不能假定能分配 443。内地节点不能用 TCP 映射明文 HTTP。以控制台实际可选端口为准。
2. 在控制台创建一条 TCP 隧道。假设分得远程端口 63445，将本地 IP 设为 `127.0.0.1`、本地端口设为 `63445`。关闭自动 HTTPS、访问认证及 Proxy Protocol 等会终止或改变 TLS 流的功能。[自动 HTTPS](https://doc.natfrp.com/frpc/auto-https.html) 会解密，`auto_https_mode=passthrough` 也会拆掉外层 TLS。TCP 原样转发时只由本机 Caddy 终止 TLS。
3. 由管理员设置 `hub.example.org CNAME 节点域名`。CNAME 不携带端口，使用 Cloudflare 时选择仅 DNS。核对是否有冲突记录，不要直接覆盖已有业务解析。设置 `platform.public_origin: https://hub.example.org:63445`。此时仍须能在自己的权威区域写入 `_acme-challenge.hub.example.org`。业务主机名的 CNAME 与这个 TXT 是不同名称。检查 CAA 是否允许 Let's Encrypt。
4. 按下表准备专用 API 身份，仅授权目标区域。安装时选择一家，在隐藏提示中输入凭据、单条隧道 ID 和访问密钥。无需本机公网 IP 或入站 80、443，仍需出站访问 ACME、DNS API 和权威 DNS。

| 参数 | 提示输入 | 权限起点 |
| --- | --- | --- |
| `alidns` | RAM AccessKey ID 与 Secret | 查询区域 `DescribeDomains`、[添加](https://help.aliyun.com/zh/dns/api-alidns-2015-01-09-adddomainrecord)和[按 ID 删除](https://help.aliyun.com/zh/dns/api-alidns-2015-01-09-deletedomainrecord)记录 |
| `tencentcloud` | 腾讯云 CAM SecretId 与 SecretKey，非旧 DNSPod 登录令牌 | DNSPod `DescribeRecordList`、[CreateRecord](https://cloud.tencent.com/document/api/1427/56180)、[DeleteRecord](https://cloud.tencent.com/document/api/1427/56176) |
| `cloudflare` | 一枚 API Token | 指定区域的 Zone Read 和 DNS Edit，参见[插件说明](https://github.com/caddy-dns/cloudflare)及[记录 API](https://developers.cloudflare.com/api/dns/records/methods/create/) |

```bash
sudo bash install.sh -c ./pagehub.yaml --mode tunnel --cert cloudflare
sudo pagehub mode status
sudo pagehub cert logs
sudo pagehub cert check
curl -fsS https://hub.example.org:63445/healthz
```

在外网执行最后一条，确认 Host、证书和应用路径。DNS-01 只追加挑战 TXT，完成后按记录标识或名称与值清理。传播检查延迟 5 秒，超时 5 分钟。超时、进程中断或删除权限失效可能留下残余 TXT，先查服务商审计，确认没有正在签发的实例，仅清理已确认失效的挑战值。不要整组删除同名 TXT。

### 需要 443 或节点无法透传

查看 [Web 应用穿透指南](https://doc.natfrp.com/app/http.html) 与[端口限制](https://doc.natfrp.com/faq/misc.html)。标准 HTTPS 隧道需选支持建站的节点、绑定完整域名并解析至对应节点。官方 FAQ 对海外 HTTP(S) 隧道要求实名认证，其他节点还列有备案要求，以控制台最新审核和节点备注为准。仅在节点按 SNI 转发原始 TLS 并允许本地 HTTPS 时，将目标指向回环 443、关闭 frpc 自动 HTTPS，使用上述 DNS-01 方案。用外部客户端对照实际签发机构和序列号确认终止位置。不要假定所有节点均支持此方式。

如果只能在外层终止 TLS，由提供方配置匹配该域名的可信证书并转发 HTTP，frpc 终止选 `sakura`，其他反向代理选 `local`。需要原始 TCP 时也可更换节点或使用获分配的高端口。自有域名 CNAME 指向免费子域不会获得覆盖自有域名的证书。PageHub 不替用户创建、编辑隧道或更改业务 DNS。

## SakuraFrp 免费子域与托管证书

1. 准备官方 frpc 和一条可用于 HTTPS 的 TCP 隧道。本机目标为公开 HTTP 网关 `127.0.0.1:8080`，自定义端口时相应调整。
2. 按[子域绑定指南](https://doc.natfrp.com/bestpractice/domain-bind.html)创建 Web 用的 CNAME 绑定，选择该隧道并启用 frpc 自动 HTTPS，反代到 HTTP。使用控制台实际分配的完整 `*.nyat.app` 名称与远程端口，例如 `platform.public_origin: https://www.example.nyat.app:63445`。不要照抄示例。
3. 安装并录入隧道 ID 与密钥，无需 DNS API 凭据。先确认 frpc 已加载服务端证书，再从外网打开实际网址。自动生成的临时自签证书不会通过信任校验。

```bash
sudo bash install.sh -c ./pagehub.yaml --mode tunnel --cert sakura
sudo pagehub logs tunnel
sudo pagehub cert check
```

该模式查验对外地址，可能受本机 DNS、回流或网络策略影响。证书续期由提供方负责，平台不能读取提供方的续期记录。已有 frpc 自定义证书同样沿用该模式，证书维护责任取决于原配置。

## 在网页申领和切换证书

1. 将公开地址设为实际的 HTTPS 域名和端口。在「平台维护 → HTTPS 证书」检查地址、部署方式和当前策略。证书缺失、过期或需要调整隧道时，使用[本机管理页](http://127.0.0.1:8091/admin/)，远程可用 [SSH 转发](../README.md#登录管理端)。纯 HTTP 地址没有证书，网页不会替你修改公开地址或开放端口。
2. 当前自动策略尚未取得证书时点「首次申领证书」。要改用其他方式，点「切换证书策略」或「选择申领方式」，在弹窗中核对当前入口并选择目标策略。直连可用自动验证，包括公网 IP。穿透的默认策略为 SakuraFrp 托管，本机默认为外部反向代理。后两种由提供方完成签发，PageHub 验收公开地址。自有域名在三种部署方式下都能选择已准备的 DNS-01 或导入证书。
3. 标有「需准备材料」时，在部署主机任选下列一条命令。按提示输入凭据或使用实际 PEM 文件名。命令只准备材料，保留当前入口。点「已准备，重新检查」即可继续。同一方式重新准备后，可以在页面选择「新材料」更新。

```bash
sudo pagehub cert stage cloudflare
sudo pagehub cert stage alidns
sudo pagehub cert stage tencentcloud
sudo pagehub cert stage import /root/fullchain.pem /root/private.key
```

4. 按所选策略核对流量去向。穿透用 DNS-01 或导入时，关闭 frpc 自动 HTTPS 与 Proxy Protocol，原样转发 TCP 至回环 HTTPS 端口。切回 SakuraFrp 托管时，先让 frpc 解密并转发到公开 HTTP 网关。本机模式只额外监听回环 HTTPS 端口，请确保端口未被占用，需要向外提供服务时自行配置 TLS 透传。切回外部代理前先在代理上配置证书并转发至 HTTP 网关。隧道、外部代理、业务 DNS 均需自行调整。
5. 点「核对切换」或「用此策略申领」进入确认页。核对地址与目标方式，输入 `self` 和管理密码确认。任务在「任务与审计」中可查。Caddy 复用既有有效证书，首次签发最多等待 8 分钟，期间占用平台锁。切换失败会尝试恢复原策略和入口，外部调整需自行还原。验收通过后仍要从外网检查公开地址。若近期事件显示已经开始申请，请等待签发，避免重复提交。

网页切出策略时，每种方式最多保留一份已登记的备用材料。再次准备同一方式会替换旧的备用版本，正在使用的版本保留到切换成功。可用 `sudo pagehub cert unstage cloudflare` 撤销备用材料，参数也可选 `alidns`、`tencentcloud`、`import`。该命令不会删除当前使用的材料。回滚到不支持 `local_tls` 的旧发行版前，先在网页切回外部代理或执行 `sudo pagehub cert setup auto`，并核对入口。

## 安装后变更与恢复

- `sudo pagehub cert setup` 可选策略或更换凭据。也可直接运行 `sudo pagehub cert setup tencentcloud`。设置 `auto` 或 `sakura` 都恢复兼容默认值，直连自动签发、穿透由 frpc 终止。切换终止位置前先规划控制台本地目标的变更。建议先在 `local` 下完成更换再启动隧道，避免协议不匹配。单纯更换 DNS 密钥可在现有入口热加载。
- `sudo pagehub cert import /root/fullchain.pem /root/private.key` 要求叶证书在前、随后按顺序提供中间证书，私钥为单个未加密 PEM。使用主机系统信任库校验证书链、域名、服务器用途与有效期。请在安全目录中提供普通文件，每个文件不超过 1 MiB，不接受符号链接。该模式不自动续期，更新时再次导入即可热加载。
- `sudo pagehub mode local` 保留回环 HTTP。外部反代到公开回环网关时保留 Host、Origin 和端口，设置最终的 HTTPS 公开地址。本地 HTTP 请用回环地址。非回环 HTTP 不适合管理登录。
- `sudo pagehub cert status` 和后台「平台维护 → HTTPS 证书」读取实际握手。直连和透传检查本机 Caddy 的 SNI，外部模式检查公开地址。`sudo pagehub cert check` 在 TLS 校验失败时非零退出。系统信任库可能包含组织自有 CA，仍须在目标客户端验收公开信任。
- `sudo pagehub cert renew` 仅在 Caddy 判断已进入续期窗口时可用。管理页使用同一条件，需输入 `self` 和管理密码。续期由原实例执行，复核实际证书已更新。正常运行无需定时调用。CA 限流时请遵守 [Retry-After 与官方限额](https://letsencrypt.org/docs/rate-limits/)，不要清空存储或不断重启。
- `sudo pagehub cert logs` 显示最近 20 条脱敏事件。若签发失败，核对系统时间、网络、解析、CAA、DNS 权限与 TXT 传播。Caddy 按策略重试，续期失败时保留原证书，失效后不能继续保证信任。修复后再次执行检查。策略损坏时先备份现场，切换 `local`，重新执行 `cert setup` 或 `cert import`，再切回原模式。
- 同域名切换先在直连端选择 DNS-01 或导入证书，再按[预切换](DEPLOYMENT.md#同机热切换)操作。保持相同域名和外部端口。直连与透传复用同一进程和存储，独占穿透时只绑定回环，预切直连将开启公共监听。frpc 托管证书不会被取出或复制到 Caddy。
- 升级保留旧策略。旧版直连仍运行时，旧进程的管理接口关闭，状态可查，新的热加载和手动续期等到下一次正常开机或维护窗口内执行 `sudo systemctl restart pagehub-server` 后生效。该操作会中断入口连接。回滚到不支持新策略的版本前先恢复兼容入口并核对隧道目标。跨机恢复见[迁移说明](RESTORE.md#空白主机整机恢复)。
