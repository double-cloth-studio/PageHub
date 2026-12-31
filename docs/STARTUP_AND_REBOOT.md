# 开机恢复

## 服务顺序

安装器在临时目录校验七个 systemd 单元，通过后逐文件原子替换单元和命令入口，再通知 systemd 重载。校验失败时保留原文件。若目标是符号链接或特殊文件，安装器会停止，请核对现有安装方式和单元屏蔽状态。以下四个单元随系统启动，`pagehub-updater.service` 仅在请求平台自更新时运行。

| 单元 | 启动依赖与职责 |
| --- | --- |
| `pagehub-runner.service` | 依赖 Docker，提供本机受限运维接口 |
| `pagehub-manager.service` | 在 Runner 之后启动，提供管理端与公开只读接口 |
| `pagehub-social.service` | 本地文件系统就绪后启动，独立维护弹幕数据库和套接字 |
| `pagehub.service` | 等待网络、Docker 和上述服务的启动任务，执行一次 `restart.sh --boot` |

Social 停止时保留 `/run/pagehub-social` 目录，重启后在原目录中创建 Socket。网关只读挂载该目录，服务重启后可以重新连接。

`pagehub-server.service` 和 `pagehub-wsl.service` 不单独启用，平台通过本机健康检查后按 `config/entrypoint` 和[证书策略](HTTPS.md)恢复。直连启动 Caddy，托管穿透启动 frpc，TCP 透传先启动回环 Caddy 再启动 frpc。本地模式默认停用两者，已显式启用 `local_tls` 时只启动回环 Caddy。原生 Linux 和 WSL 2 的 `tunnel` 共用 `pagehub-wsl.service`，磁盘沿用 `wsl` 标记。开机无需交互，检查存储和凭据后复用原有证书。

`pagehub mode prepare` 只启动另一入口供验收，不改变开机选择。启动恢复会按已保存模式运行并撤下临时入口。交接 DNS 期间请先[完成或取消预切换](DEPLOYMENT.md#同机热切换)，再重启或更新平台。

恢复脚本检查 `pagehub-ingress` 和当前版本 `runtime.env` 固定的镜像，用 `compose up -d --no-build --pull never` 恢复门户和网关，再按登记逐项处理应用。单个应用失败会累计报告，其他应用继续处理。

- 已启用的 `always` 容器按策略恢复，静态应用由网关直接服务。
- 恢复流程跳过已禁用或 `manual` 的应用。手动恢复不会停止已运行的手动应用。由 PageHub 生成运行配置的手动容器使用 `restart: "no"`，外部接入应用还受原部署策略影响。
- 健康检查并行等待网关、首页、管理端和弹幕公开套接字。每次请求限时 5 秒，最多重试 10 次，重试时间窗口为 60 秒。随后 Runner 检查已启用的公开常驻应用。

## 手动操作

以下示例使用默认安装路径。自定义路径请替换路径并为独立脚本传入对应的 `PAGEHUB_ROOT`。

```bash
sudo systemctl status pagehub.service pagehub-runner.service pagehub-manager.service pagehub-social.service
sudo journalctl -u pagehub.service -b --no-pager
# 仅检查，不执行恢复
sudo bash /srv/pagehub/current/restart.sh --check
# 使用现有镜像和登记恢复
sudo bash /srv/pagehub/current/restart.sh
```

`--force` 可能中断常驻应用写入。仅在维护窗口完成停写准备后使用，脚本要求在交互终端输入 `FORCE`。若缺少网络、镜像或服务启动失败，参见[排障指南](TROUBLESHOOTING.md)。

## 整机验收

仅在已导入 Compose 示例 `compose-demo` 的隔离 VM 上运行。准备步骤会写入示例数据，重启会中断整机服务。请在同一源码目录分别执行准备与验证。

```bash
sudo bash tests/reboot/verify.sh prepare
sudo reboot
# 重连后执行
sudo bash tests/reboot/verify.sh verify
```

脚本比较 `boot_id`、示例数据摘要与卷名，核对公开常驻应用和手动应用状态。`boot_id` 未变化时拒绝通过。另请逐项检查四个常驻单元、弹幕、管理登录和真实入口，分别记录 Docker 守护进程重启及断网恢复结果。
