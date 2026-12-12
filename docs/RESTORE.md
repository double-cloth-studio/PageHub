# 恢复演练与正式恢复

本页介绍静态应用、传统应用包的具名卷和门户恢复。托管日记使用[原生备份与恢复](UNIFIED_DEPLOYMENT.md)，外部接入由原部署工具处理。各类备份及更新授权见[备份与维护收据](BACKUP_AND_RECOVERY.md)。

## 应用恢复演练

使用受信任、可写的备份目录，将示例路径改为备份命令输出的目录。以下两条命令执行相同的隔离演练，任选一条。

```bash
backup_dir=/srv/pagehub/backups/my-app/20261212T090000.000000000Z
sudo pagehub backup verify my-app "$backup_dir"
sudo pagehub restore my-app "$backup_dir" --dry-run
```

演练核对 `receipt.json` 中的 ID、当前登记摘要、文件清单和 SHA-256。静态包解到临时目录，核验包内清单与登记一致，并检查静态目录和回退文件。卷归档拒绝越界路径、链接、特殊文件及损坏的压缩尾部，再在独立临时卷中还原并记录 `*.verified-files`。临时卷完成后删除。全部检查成功才写入 `verification.json`。

## 正式恢复应用

**具名卷恢复会覆盖卷中现有数据。** 在维护窗口停止所有写入方，检查剩余空间足以存放安全备份，再执行恢复。运行中、重启中、暂停或状态不明的容器都会阻止正式恢复。备份必须完整匹配该工程当前的具名卷集合。

```bash
sudo pagehub app stop my-app
sudo pagehub restore my-app "$backup_dir"
```

程序重新演练并自动备份当前数据。覆盖前再次核对归档、卷集合和服务状态。恢复时逐卷对照本次演练得到的文件摘要，完成后保持停止。检查数据库及业务一致性，确认后再启动。

```bash
sudo pagehub app start my-app
sudo pagehub status
```

**静态应用**直接执行 `sudo pagehub restore my-app "$backup_dir"`。文件解包到 `apps/<id>/restores/restore-<编号>/`，校验通过后切换网关并保存 `static_restore`。原发行目录和版本摘要保持不变。网关提交或登记保存失败时尝试恢复原登记和路由，失败目录保留供诊断。

## 应用恢复失败

安全备份成功后，正式恢复结果写入 `$PAGEHUB_ROOT/state/restores/`。若部分卷已覆盖，保持服务停止，从报告中的 `safety_backup` 找到原数据，核对并演练后再恢复。不要执行 `docker compose down -v`。跨版本数据迁移需遵照应用自身的恢复方案。

## 门户状态

门户备份独立于应用卷。将以下目录替换为 `sudo pagehub backup portal` 输出的实际快照目录。

```bash
sudo pagehub restore portal /srv/pagehub/backups/portal-20261212T090000-1234
```

恢复前重新枚举文件并核对 `SHA256SUMS`，检查弹幕数据库和展示配置。校验通过后短暂停止 Social 与 Manager，备份并验证当前状态，再恢复数据库及快照中已有的展示配置。退出时尝试重新启动原先运行的服务。离线审核记录需与当前登记版本重新核对，不自动覆盖。安全备份位于 `$PAGEHUB_ROOT/backups/portal-before-restore-*`，可通过同一入口恢复。
