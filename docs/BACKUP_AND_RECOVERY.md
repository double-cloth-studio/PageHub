# 备份与维护收据

## 选择备份方式

| 对象 | 命令或工具 | 备份内容 |
| --- | --- | --- |
| `static` 且 `backup.mode=external` | `sudo pagehub backup my-app` | 将生效目录中的清单、静态文件和空目录打包为 `bundle.zip`，包括 `static_restore` 指向的内容 |
| `image` 或 `compose` 且 `backup.mode=volume` | `sudo pagehub backup my-app` | 按 Compose 工程标签导出全部具名卷，每卷一份 `.tar.gz` |
| 其他容器的 `external` 模式和[外部接入](EXTERNAL_APPS.md) | 原应用的业务备份工具 | 由原部署流程管理 |
| Git 托管 Compose | `sudo pagehub backup my-app` | 停写并导出已审核的数据卷，在临时卷演练恢复，见[统一部署](UNIFIED_DEPLOYMENT.md#备份恢复与回滚) |
| 门户 | `sudo pagehub backup portal` | 弹幕数据库、现有展示配置与离线审核记录，使用 `SHA256SUMS` 校验 |

`backup.mode=none` 不生成应用备份。应用备份保存在 `$PAGEHUB_ROOT/backups/<id>/` 下，根目录默认是 `/srv/pagehub`。记录命令输出的完整路径，连同收据和演练结果复制到受控异机。备份可能含凭据，请限制读写权限。散列能检测文件变化，不能证明备份来源。

静态备份遵守[应用包限制](APP_ADAPTER.md)。遇到压缩比过高的文件时，Runner 会降低这些文件的压缩率并重新打包一次。超出大小、条目数或压缩比限制时，备份失败，目录内没有成功收据。恢复前仍需验证归档与应用身份。

卷导出前记录正在运行和重启中的服务。遇到暂停、移除中、无法解析或状态未知的容器时中止，先人工核实。导出后先尝试恢复原先启用的服务，再计算归档摘要。停机或导出失败也会尝试恢复原运行状态。文件系统快照不能替代数据库一致性检查。成功后按[恢复演练](RESTORE.md)进行验证。

## 门户快照

`sudo pagehub backup portal` 使用 SQLite 备份接口生成一致性快照，复制展示目录和离线审核目录。展示目录包含已上传的头像、背景图集和图标，包括尚未发布的图片，请妥善保管快照。源数据库必须存在且非空。校验涵盖文件集合与摘要、数据库完整性、消息字段、发布设置、展示配置的基本结构及其引用的托管图片。快照不包含管理员凭据、任务日志、应用数据或平台发行目录。恢复范围见[门户状态](RESTORE.md#门户状态)。

## 应用包的维护收据

更新和回滚 `image` 或 `compose` 应用前，准备独立的受控 JSON 文件。示例中的摘要、路径和有效期需要替换为实际维护窗口的值。当前版本 `digest` 取自 `$PAGEHUB_ROOT/config/apps.yaml` 的对应登记项。

```json
{
  "id": "my-app",
  "digest": "当前登记版本的64位归档摘要",
  "backup": "/srv/pagehub/backups/my-app/已验证备份/receipt.json",
  "restore_verified": true,
  "expires_at": "2030-01-01T00:00:00Z"
}
```

卷应用的 `backup` 必须指向实际 `receipt.json`。Runner 会核对同目录的 `verification.json`，要求 ID、版本和完整文件清单一致，并重算每个归档的 SHA-256。仅填写备份目录无法通过校验。其他容器需由运维人员确认业务备份可恢复，并在维护声明中记录备份位置。

```bash
sudo pagehub update my-app /srv/uploads/my-app-v2.zip --maintenance-receipt /srv/approved/maintenance.json
```

从 GitHub 更新非卷容器时，已有有效维护收据会直接沿用。缺少有效收据时，管理员可以在审批页填写已验证的外部备份位置或可追溯编号，明确确认已演练恢复并同意在接下来 15 分钟内开始维护。Runner 把该声明写入 `state/maintenance/approved/` 下的独立文件，绑定当前登记摘要，无需手工编写 JSON。请勿在备份编号中填写密码或令牌。该操作不会自动执行备份，卷应用仍需真实的归档文件和校验记录。

回滚前先确认旧镜像兼容当前数据，重新备份并演练当前版本，生成新的维护收据。只回退容器版本不会撤销数据库迁移。

```bash
sudo pagehub rollback my-app --maintenance-receipt /srv/approved/rollback.json
```

静态应用回退使用 `sudo pagehub rollback static-demo`，无需容器维护收据。平台和 Git 托管应用的更新、回退流程见[统一部署](UNIFIED_DEPLOYMENT.md)。

## 整机迁移包

导出在停止容器前检查证书签发锁、生成并验证弹幕快照。导出具名卷后先恢复原运行集合，再校验卷归档的路径、文件类型、长度和结束标记。打包时再次核对证书材料。遇到签发锁或材料变化时导出中止，等待签发完成再重试，不要手动删除 Caddy 的锁。普通应用及展示备份不包含证书私钥。

在已安装当前版本的源机上执行 `sudo pagehub export /root/pagehub.tar`。输出路径必须是新文件，使用支持权限和硬链接的 Linux 本机文件系统。通过独立可信渠道记录输出的 SHA256。包为 **明文**，包含管理员密码散列、已配置的隧道密钥和可能含业务秘密的卷。只能在受保护的设备上处理，通过受信任的加密通道传送，勿上传至公开附件。

- 包含正式 YAML（如有）、派生配置、应用登记、凭据、门户设置、审核记录、弹幕 SQLite 快照、当前平台发行版、登记引用的应用及回滚文件、固定的运行镜像和受管应用具名卷。包括已设置的入口模式，恢复时需为目的主机显式选择新入口，默认仅本机。
- 包含 `secrets/https` 以及 `state/https/caddy` 下的 `acme` 和 `certificates`。其中有 DNS 凭据、ACME 账户和私钥。导出前用 `pagehub cert logs` 确认不在签发或续期过程中。
- 不包含主机 Docker、systemd、外部代理、frpc 程序及远端隧道配置、Caddy 管理套接字、锁和 OCSP 缓存、Git 缓存、旧平台版本、日志、历史备份和未登记资源。外部应用仅导出登记，需自行在目标环境提供相同上游。应用容器可写层中的临时文件不迁移。
- 导出和解包均检查展示配置及其引用的托管图片。缺失图片、用途不符或内容摘要错误时中止。修复源机配置后重新导出。
- 平台、应用、路由和门户锁保护配置快照。请安排维护窗口并停止外部写入，禁止在迁移期间手工操作 Docker 或修改配置。镜像按 ID 导出。导出具名卷前只停止正在使用这些卷的容器，失败时也会尝试恢复原运行集合。卷必须为已创建且归属明确的本地 Compose 卷，链接和特殊文件会导致导出失败。跨应用和弹幕的快照时间可能有差异。
- 目标必须是同 CPU 架构的空白 Linux 或 WSL 2，保留原安装根路径、端口、应用 ID、工程名、数据卷名和公开 Origin。请在迁移前独立完成应用备份，确认源和目标有足够的归档、临时解包、镜像和卷空间。详见[整机恢复](RESTORE.md#空白主机整机恢复)。
