# 日常运维速查

以下命令在已安装 PageHub 的服务器执行。`my-app` 替换为实际登记 ID。状态查询不会启动应用。

| 目的 | 命令 |
| --- | --- |
| 检查环境与实际服务状态 | `sudo pagehub doctor`、`sudo pagehub status` |
| 只读健康检查 | `sudo bash /srv/pagehub/current/restart.sh --check` |
| 按启动策略恢复服务 | `sudo bash /srv/pagehub/current/restart.sh` |
| 查看日志 | `sudo pagehub logs gateway`，目标也可用 `portal`、`manager`、`runner`、`social`、`updater` 或容器应用 ID |
| 启停已授权应用 | `sudo pagehub start my-app`、`sudo pagehub stop my-app`、`sudo pagehub restart my-app` |
| 重新生成网关路由和静态清单 | `sudo pagehub gateway reload` |
| 预检应用包 | `sudo pagehub add-app /srv/uploads/my-app.zip --dry-run` |
| 查看托管更新 | `sudo pagehub update --check`，单应用加 ID，如 `sudo pagehub update travel-diary --check` |
| 备份门户 | `sudo pagehub backup portal` |
| 预览平台卸载 | `sudo pagehub uninstall self --dry-run` |

## 变更前核对

- **应用包**。审核代码、镜像和权限后按[导入流程](APP_ADAPTER.md)操作。内置应用包放在 `apps/bundled/`，在[策略文件](../config/policies/bundled-apps.json)登记 ID、文件名、精确摘要和启用状态。上传新包与 Git 托管更新使用不同的审批依据。
- **数据和版本**。先核对[备份及维护收据](BACKUP_AND_RECOVERY.md)，再进行[恢复演练](RESTORE.md)。平台升级和回滚见[部署说明](DEPLOYMENT.md)，托管应用的局部更新和接管见[统一部署](UNIFIED_DEPLOYMENT.md)。
- **移除应用**。`sudo pagehub remove-app my-app` 会撤下登记与路由，平台拥有的容器会被移除。外部接入保留原部署，托管应用走托管卸载流程。需要删除数据时先阅读对应卸载说明。
- **故障处理**。先查[排障步骤](TROUBLESHOOTING.md)和任务收据。控制面重启后，先核实实际版本与容器状态再决定是否重试。
