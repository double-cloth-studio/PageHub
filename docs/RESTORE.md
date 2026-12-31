# 恢复演练与正式恢复

本页介绍静态应用、应用包的具名卷和门户恢复。托管 Compose 使用[停写备份与卷恢复](UNIFIED_DEPLOYMENT.md#备份恢复与回滚)，外部接入由原部署工具处理。各类备份及更新授权见[备份与维护收据](BACKUP_AND_RECOVERY.md)。

## 应用恢复演练

使用受信任、可写的备份目录，用备份命令输出的目录替换示例路径。以下两条命令执行相同的隔离演练，任选一条。

```bash
backup_dir=/srv/pagehub/backups/my-app/待验证的备份目录
sudo pagehub backup verify my-app "$backup_dir"
sudo pagehub restore my-app "$backup_dir" --dry-run
```

演练核对 `receipt.json` 中的 ID、当前登记摘要、文件清单和 SHA-256。静态包解到临时目录，核验包内清单与登记一致，并检查静态目录和回退文件。卷归档拒绝越界路径、链接、特殊文件及损坏的压缩尾部，再在独立临时卷中还原并记录 `*.verified-files`。临时卷完成后删除。全部检查成功才写入 `verification.json`。

## 正式恢复应用

**具名卷恢复会覆盖卷中现有数据。** 在维护窗口停止所有写入方，检查剩余空间足以存放安全备份，再执行恢复。运行中、重启中、暂停或状态不明的容器都会阻止正式恢复。备份必须完整匹配该工程当前的具名卷集合。

```bash
sudo pagehub stop my-app
sudo pagehub restore my-app "$backup_dir"
```

程序重新演练并自动备份当前数据。覆盖前再次核对归档、卷集合和服务状态。恢复时逐卷对照演练得到的文件摘要，清理、解包或计算摘要失败均中止恢复。完成后服务保持停止。检查数据库及业务一致性，确认后再启动。

```bash
sudo pagehub start my-app
sudo pagehub status
```

**静态应用**直接执行 `sudo pagehub restore my-app "$backup_dir"`。切换前先演练当前内容的安全备份。目标文件解包到 `apps/<id>/restores/restore-<编号>/`，校验通过后切换网关并保存 `static_restore`。原发行目录和版本摘要保持不变。重新应用相同摘要的托管静态版本时保留已恢复的内容。网关提交或登记保存失败时尝试恢复原登记和路由，失败目录保留供诊断。

## 应用恢复失败

安全备份成功后，正式恢复结果写入 `$PAGEHUB_ROOT/state/restores/`。若部分卷已覆盖，保持服务停止，从报告中的 `safety_backup` 找到原数据，核对并演练后再恢复。不要执行 `docker compose down -v`。跨版本数据迁移需遵照应用自身的恢复方案。

## 门户状态

门户备份独立于应用卷。将以下目录替换为 `sudo pagehub backup portal` 输出的实际快照目录。

```bash
snapshot=/srv/pagehub/backups/portal-待恢复的快照目录
sudo pagehub restore portal "$snapshot"
```

1. 恢复前重新枚举文件并核对 `SHA256SUMS`，检查数据库和展示配置。缺失文件、清单外文件、链接及特殊文件都会导致校验失败。快照中的 `messages.db` 必须能独立使用。发现 `messages.db-wal`、`messages.db-shm` 或 `messages.db-journal` 时，即使摘要匹配也会拒绝恢复。请从源库重新备份，切勿删除日志后重算摘要。
2. 查询 Social 与 Manager 的 `ActiveState`。状态读取失败或处于启停过渡时，恢复在停服前中止。核实服务状态稳定后重试。通过检查后，脚本停止两项服务，备份并验证当前状态。安全备份位于 `$PAGEHUB_ROOT/backups/portal-before-restore-*`，可通过同一入口恢复。
3. 复核快照和待替换文件，先恢复快照中展示配置引用的头像、背景图集与图标，再切换数据库及展示配置。快照没有展示配置时保留现有配置。离线审核记录不自动覆盖，须与当前登记版本重新核对。
4. 正常完成后只启动原先运行的服务。检查弹幕历史、发布开关和展示内容。同机恢复门户不替换管理会话，过期时请重新登录。

若切换失败，脚本尝试放回原数据库及其 WAL、SHM 和回滚日志。**数据库回退失败时保持停服。** 保留报错中的暂存目录和安全备份，按[排障指南](TROUBLESHOOTING.md#失败恢复)检查后再操作。

## 空白主机整机恢复

迁移包可包含 DNS 凭据、导入材料、ACME 账户及已签发证书。若材料不全，先用 `local` 恢复，在目标机补齐材料并核对域名、端口和策略，再按[证书指南](HTTPS.md)选择入口。迁机后执行 `sudo pagehub cert check`，核对到期时间并从外网验收。禁止原机和新机同时为同一站点执行续期。

准备相同架构的服务器或 WSL 2，按[部署要求](DEPLOYMENT.md)安装系统依赖和 Docker Engine，准备同版本 PageHub 源码。将[迁移包](BACKUP_AND_RECOVERY.md#整机迁移包)安全复制到本机。此归档包含会以 root 执行的程序，只允许恢复自己审核过的内容。必须从源机单独取得可信摘要。不要使用收到的未知文件自行计算的摘要代替审批。

```bash
sudo bash install.sh --restore /root/pagehub.tar --sha256 "$TRUSTED_SHA256" --mode server
```

目标为公网直连时使用 `--mode server`。内网 Linux 和 Windows WSL 2 均可用 `--mode tunnel`（兼容 `--mode wsl`），需预装官方 frpc，且同一隧道已在原机停用。没有归档凭据时可在交互终端按提示录入隧道 ID 和密钥。省略模式或选择 `--mode local` 时只恢复本机网关，验收后可运行 `sudo pagehub tunnel set 12345` 和 `sudo pagehub mode tunnel`，用实际隧道 ID 替换 12345。原机若为直连，可提前录入新隧道凭据，保持原入口不变。

安装器检查归档、机型、登记、配置、数据库、路径和 Docker 冲突。载入镜像并验证固定 ID，只向为恢复新建的具名卷写入，重建系统用户、权限、入口网络、路由和服务。应用按启动策略恢复，手动应用需单独启动。主机间无法直接转移内存连接。切换 DNS 或隧道前，在维护窗口核对状态、数据、登录、弹幕、域名、证书和写入路径。失败时保留源机与原包，目标侧可能留下部分已创建的目录、卷或镜像；核实后使用新的空白环境重试，禁止强制覆盖。两端出现不同写入时应先对账再切回。
