# 日常运维速查

以下命令在已安装 PageHub 的服务器执行。`my-app` 替换为实际登记 ID。状态查询不会启动应用。

| 目的 | 命令 |
| --- | --- |
| 检查环境与实际服务状态 | `sudo pagehub doctor`、`sudo pagehub status` |
| 只读健康检查 | `sudo bash /srv/pagehub/current/restart.sh --check` |
| 按启动策略恢复服务 | `sudo bash /srv/pagehub/current/restart.sh` |
| 查看日志 | `sudo pagehub logs gateway`，目标也可用 `portal`、`manager`、`runner`、`social`、`updater`、`server`、`tunnel`（兼容 `wsl`）或容器应用 ID。同名应用用 `sudo pagehub logs --app tunnel` |
| 启停已授权应用 | `sudo pagehub start my-app`、`sudo pagehub stop my-app`、`sudo pagehub restart my-app` |
| 重新生成网关路由和静态清单 | `sudo pagehub gateway reload` |
| 核对或切换公网入口 | `sudo pagehub mode status`、`sudo pagehub mode server`、`sudo pagehub mode tunnel`、`sudo pagehub mode local` |
| 查看和验收证书 | `sudo pagehub cert status`、`sudo pagehub cert check`、`sudo pagehub cert logs` |
| [为网页准备或撤销备用材料](HTTPS.md#在网页申领和切换证书) | `sudo pagehub cert stage alidns`、`sudo pagehub cert stage import /root/fullchain.pem /root/private.key`、`sudo pagehub cert unstage alidns` |
| [证书配置、导入与窗口内续期](HTTPS.md) | `sudo pagehub cert setup`、`sudo pagehub cert import /root/fullchain.pem /root/private.key`、`sudo pagehub cert renew` |
| 保留原入口做[外网验收](DEPLOYMENT.md#同机热切换) | `sudo pagehub mode prepare server` 或 `sudo pagehub mode prepare tunnel`，验收后直接选择要保留的模式 |
| 录入 SakuraFrp 凭据 | `sudo pagehub tunnel set 12345`，先切到 `server` 或 `local` 关闭隧道，按提示输入密钥 |
| 导出整机迁移包 | `sudo pagehub export /root/pagehub.tar`，会短暂停止使用受管卷的容器，见[迁移包范围](BACKUP_AND_RECOVERY.md#整机迁移包)与[恢复步骤](RESTORE.md#空白主机整机恢复) |
| 预检 Node.js（npm）项目 | `sudo pagehub add-node my-app /srv/uploads/my-app --port 3000 --dry-run` |
| 预检应用包 | `sudo pagehub add-app /srv/uploads/my-app.zip --dry-run` |
| 查看平台和全部托管应用更新 | `sudo pagehub update --check` |
| 备份门户 | `sudo pagehub backup portal` |
| 检查单个应用更新计划 | `sudo pagehub update my-app --check`，仅适用于已托管的 Git 应用 |
| 预览平台卸载 | `sudo pagehub uninstall self --dry-run` |

## 变更前核对

`sudo pagehub rollback self` 会直接切换平台版本，不支持 `--dry-run`。执行前核对 `state/previous-release`、当前版本和备份，预留维护窗口。`restart.sh --check` 仅执行健康检查。

- **应用包**。审核代码、镜像和权限后按[导入流程](APP_ADAPTER.md)操作。内置应用包放在 `apps/bundled/`，在[策略文件](../config/policies/bundled-apps.json)登记 ID、文件名、精确摘要和启用状态。上传新包与 Git 托管更新使用不同的审批依据。
- **数据和版本**。先核对[备份及维护收据](BACKUP_AND_RECOVERY.md)，再进行[恢复演练](RESTORE.md)。平台升级和回滚见[部署说明](DEPLOYMENT.md#升级与回滚)，托管应用的局部更新和接管见[统一部署](UNIFIED_DEPLOYMENT.md)。
- **移除应用**。`sudo pagehub remove-app my-app` 会撤下登记与路由，平台拥有的容器会被移除。外部接入保留原部署，托管应用走托管卸载流程。删除数据前先阅读[卸载说明](../README.md#移除应用与卸载平台)。
- **故障处理**。先查[排障步骤](TROUBLESHOOTING.md)和任务收据。控制面重启后，先核实实际版本与容器状态再决定是否重试。
