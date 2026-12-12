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
| 主页可见，应用返回 503 | 检查应用是否主动停止、是否采用手动启动策略，再核对 `sudo pagehub logs my-app`、容器端口、入口路径与共享网络 |
| 应用或管理入口返回 403 | 私有应用及管理路径在公开网关受限。管理端请通过 SSH 隧道访问，外部应用检查原部署访问策略 |
| 目录状态未知，管理台不可用 | 主页可读取静态快照。分别检查 `sudo pagehub logs manager`、`sudo pagehub logs runner` 以及 `/run/pagehub-public` 和 `/run/pagehub` 套接字权限 |
| 仅弹幕异常 | 检查 `sudo pagehub logs social`、`/run/pagehub-social/public.sock` 和 `state/social` 所属用户及可用空间 |
| 平台自更新未完成 | 检查 `sudo pagehub logs updater`、`state/self-result.json` 和对应的 `state/self-results/<任务ID>.json`。核对请求 ID 与结果状态后再决定是否重试 |

## 失败恢复

**固定镜像缺失。** 对照 `current/runtime.env` 和应用发行目录的 `pagehub.runtime.json` 检查实际镜像 ID。从已校验的同架构归档加载缺失镜像，再按[开机恢复](STARTUP_AND_REBOOT.md)复查。恢复脚本不会自行拉取替代镜像。

**导入失败。** 查看安装目录下的 `state/failures/` 与原命令错误，核对 `config/apps.yaml` 中当前和回滚版本的引用及卷状态。失败候选可能保留在 `apps/<id>/releases/<摘要>/`。保留证据，在确认候选确未使用并有备份后再处理。若报告旧路由恢复失败，请先确认登记正确，再执行 `sudo pagehub gateway reload`。

**平台切换失败。** 比较 `current` 实际指向、`state/previous-release` 和 `backups/platform-*`。自动恢复已成功时无需再次回滚。仍不可用时保留失败现场，核对旧版本镜像、服务单元和配置，按[平台升级与回滚](DEPLOYMENT.md)恢复。涉及应用数据时先核对[备份与恢复流程](BACKUP_AND_RECOVERY.md)。
