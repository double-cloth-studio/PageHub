# 备份与维护收据

## 选择备份方式

| 对象 | 命令或工具 | 备份内容 |
| --- | --- | --- |
| `static` 且 `backup.mode=external` | `sudo pagehub backup my-app` | 将生效目录中的清单、静态文件和空目录打包为 `bundle.zip`，包括 `static_restore` 指向的内容 |
| `image` 或 `compose` 且 `backup.mode=volume` | `sudo pagehub backup my-app` | 按 Compose 工程标签导出全部具名卷，每卷一份 `.tar.gz` |
| 其他容器的 `external` 模式和[外部接入](EXTERNAL_APPS.md) | 原应用的业务备份工具 | 由原部署流程管理 |
| 托管日记 | `sudo pagehub backup travel-diary` | 通过固定镜像的原生工具备份业务数据、回收站与密码，见[统一部署](UNIFIED_DEPLOYMENT.md) |
| 门户 | `sudo pagehub backup portal` | 弹幕数据库、现有展示配置与离线审核记录，使用 `SHA256SUMS` 校验 |

`backup.mode=none` 不生成应用备份。应用备份保存在 `$PAGEHUB_ROOT/backups/<id>/` 下，根目录默认是 `/srv/pagehub`。记录命令输出的完整路径，连同收据和演练结果复制到受控异机。备份可能含凭据，请限制读写权限。散列能检测文件变化，不能证明备份来源。

卷导出前记录正在运行和重启中的服务。遇到暂停、移除中、无法解析或状态未知的容器时中止，先人工核实。导出后先尝试恢复原先启用的服务，再计算归档摘要。停机或导出失败也会尝试恢复原运行状态。文件系统快照不能替代数据库一致性检查。成功后按[恢复演练](RESTORE.md)进行验证。

## 门户快照

`sudo pagehub backup portal` 使用 SQLite 备份接口生成一致性快照，复制已有的展示配置和离线审核目录。源数据库必须存在且非空。校验涵盖文件集合与摘要、数据库完整性、消息字段、发布设置和展示配置的基本结构。快照不包含管理员凭据、任务日志、应用数据或平台发行目录。恢复范围见[门户状态](RESTORE.md#门户状态)。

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

回滚前先确认旧镜像兼容当前数据，重新备份并演练当前版本，生成新的维护收据。只回退容器版本不会撤销数据库迁移。

```bash
sudo pagehub rollback my-app --maintenance-receipt /srv/approved/rollback.json
```

静态应用回退使用 `sudo pagehub rollback static-demo`，无需容器维护收据。平台和 Git 托管应用的更新、回退流程见[统一部署](UNIFIED_DEPLOYMENT.md)。
