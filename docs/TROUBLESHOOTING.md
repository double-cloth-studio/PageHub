# 排障

## 先检查本机状态

以下命令使用默认安装路径和端口。自定义部署请按照安装目录下 `config/pagehub.env` 的实际值调整。诊断记录对外分享前应移除 Token、密码、应用数据和私有地址。

```bash
sudo pagehub status
sudo pagehub doctor
sudo bash /srv/pagehub/current/restart.sh --check
sudo systemctl --failed
sudo journalctl -u pagehub.service -b -n 100 --no-pager
curl -fsS --max-time 5 http://127.0.0.1:8080/healthz
curl -fsS --max-time 5 http://127.0.0.1:8091/_pagehub/api/health
```

| 现象 | 建议检查 |
| --- | --- |
| 网关或首页失败 | 运行 `sudo docker info` 和 `sudo docker network inspect pagehub-ingress`，检查本地镜像、端口占用和 `sudo pagehub logs gateway`、`sudo pagehub logs portal` |
| 本机健康，公网失败 | 核对外部 HTTPS 代理、SakuraFrp 隧道目标、Host、端口和公开 Origin |
| [证书或续期异常](HTTPS.md#安装后变更与恢复) | 运行 `sudo pagehub cert check` 和 `sudo pagehub cert logs`。核对时钟、入口端口、CAA、DNS 权限与 TXT 传播。遇到限流保留当前存储并等待退避 |
| 隧道出现自签证书或握手失败 | 检查 frpc 是否加载了对应子域的托管证书。TCP 透传须关闭自动 HTTPS，目标是 Caddy TLS 端口。解密转发须指向 HTTP 网关 |
| 主页可见，应用返回 503 | 检查应用是否主动停止、是否采用手动启动策略，再核对 `sudo pagehub logs my-app`、容器端口、入口路径与共享网络 |
| 应用或管理入口返回 403 | 私有应用在网关受限。管理页请核对 HTTPS 地址、外部端口、代理转发的 Host 和 Origin 是否与 `public_origin` 一致，并确认网关已升级。也可经 SSH 转发独立本机管理端 |
| 目录状态未知，管理台不可用 | 主页可读取静态快照。分别检查 `sudo pagehub logs manager`、`sudo pagehub logs runner` 以及 `/run/pagehub-public` 和 `/run/pagehub` 套接字权限 |
| 管理台提示会话过期 | 从「项目管理」重新登录。密码会话七天到期，换网址、清除 Cookie 或重新设置密码后需要重新登录。维护操作返回 401 时核对二次确认密码，提交后断线先查询任务记录 |
| 保存展示配置返回 409 | 保留草稿，核对其他管理员的修改。确认放弃草稿后重新加载，再合并需要的内容 |
| 仅弹幕异常 | 检查 `sudo pagehub logs social`、`/run/pagehub-social/public.sock` 和 `state/social` 所属用户及可用空间 |
| 任务与审计提示记录不完整 | 分页结果只统计可读记录。检查 Runner 连接和 `state/manager/jobs`、`state/manager/audit`、`state/operations` 中的文件权限与格式，保留异常记录供核对 |
| 平台自更新未完成 | 在「任务与审计」刷新原任务。使用独立更新请求号 `result.request_id` 查找 `state/self-results/<请求ID>.json`，不要填入 Manager 任务 ID。对照目标提交、`current/source-version.json` 和 `sudo pagehub logs updater` 的输出。若平台操作持续返回 409，检查 Runner 连接和任务目录写权限，保留原任务和收据，避免重复提交 |

## 失败恢复

**门户快照校验失败。** 从可信副本重新获取整个快照，核对 `messages.db`、`SHA256SUMS` 和展示配置。不要通过重写校验清单跳过错误。源数据库缺失或为空时先核实安装目录与服务权限。

**迁移包提示展示图片缺失、用途不符或内容不符。** 核对 `state/portal/ui-settings.json` 中引用的头像、背景和项目图标与 `state/portal/images/` 中的文件。用同一份可信备份恢复匹配的配置和图片，或在源机重新上传、保存后再导出。

**门户恢复中断。** 核对 `state/social/.restore-*`、主库及对应的 WAL、SHM 和回滚日志，以及 `backups/portal-before-restore-*`。若数据库回退失败，保持 Social 和 Manager 停止，先完整保留现场。确认原库及日志成套可用后，再按[门户恢复步骤](RESTORE.md#门户状态)处理。

**固定镜像缺失。** 对照 `current/runtime.env` 和应用发行目录的 `pagehub.runtime.json` 检查实际镜像 ID。从已校验的同架构归档加载缺失镜像，再按[开机恢复](STARTUP_AND_REBOOT.md)复查。恢复脚本不会自行拉取替代镜像。

**导入失败。** 查看安装目录下的 `state/failures/` 与原命令错误，核对 `config/apps.yaml` 中当前和回滚版本的引用及卷状态。失败候选可能保留在 `apps/<id>/releases/<摘要>/`。保留证据，在确认候选确未使用并有备份后再处理。若报告旧路由恢复失败，请先确认登记正确，再执行 `sudo pagehub gateway reload`。

**平台切换失败。** 比较 `current` 实际指向、`state/previous-release` 和 `backups/platform-*`。自动恢复已成功时无需再次回滚。仍不可用时保留失败现场，核对回滚目标的镜像、服务单元和配置，按[平台升级与回滚](DEPLOYMENT.md#升级与回滚)恢复。涉及应用数据时先核对[备份与恢复流程](BACKUP_AND_RECOVERY.md)。
