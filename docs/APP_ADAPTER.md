# 应用适配器与导入事务

[应用清单](APP_SPEC.md) 约束输入。`internal/adapters` 统一校验、生成生命周期计划、检查状态和执行启停。`internal/importer` 编排应用包审批和版本切换，`internal/lifecycle` 负责已登记版本的操作、备份和恢复。Git 托管应用使用 `internal/managed`，详见[统一部署](UNIFIED_DEPLOYMENT.md)。

## 导入应用包

在已安装 PageHub 的主机上运行。交互导入会再次展示计划，确认来源、代码和权限后输入 `TRUST`。非交互场景使用 `--approved-sha256` 传入已审核计划中的完整归档摘要。

```bash
sudo pagehub add-app /srv/uploads/my-app.zip --dry-run
sudo pagehub add-app /srv/uploads/my-app.zip
```

1. Runner 将输入复制到独立临时目录，校验归档 SHA-256 并用 `os.Root` 限制解包。限制为压缩后 64 MiB、展开 256 MiB、10,000 项、路径最多 20 个分隔符、压缩比 200 倍。逐级检查显式和隐式目录，拒绝绝对路径、路径逃逸、保留名称、大小写冲突、重复项、链接和特殊文件。
2. 预检验证清单、ID、路由和工程归属。Compose 会执行 `docker compose config`，外部接入还会查询容器及网关。预检不会发布版本、启动容器或切换路由。
3. 正式执行在核对审批摘要后取得应用锁，更新容器前检查[维护收据](BACKUP_AND_RECOVERY.md)。以相同限制重新解包到版本目录，冻结 Compose 配置并固定实际镜像 ID。准备候选版本时保留现有发行目录和具名卷。
4. 取得路由锁后重新加载登记，导入时核对 ID 可用，更新时核对原记录存在且指纹未变。检查其他应用是否占用了同一路径或工程名。验证完整 Caddy 配置，按启动策略切换平台管理的容器，然后提交网关。公开常驻应用健康检查通过后保存登记。外部部署的描述更新不会停止原容器。
5. 切换失败时尝试恢复原运行状态、网关和登记。全新应用的清理不删除持久卷。候选版本的失败记录位于 `state/failures/`，候选目录保留供本机检查。重试前先确认 `pagehub status`、原服务与路由状态。

## Compose 权限

逐份校验原始 YAML 文档的字段白名单，再检查 Compose 解析后的 JSON。拒绝宿主端口、host network/PID/IPC、Docker Socket、特权模式、额外能力、设备、自定义入口、生命周期钩子、外部卷及网络、越界或可写 bind mount。构建上下文和 Dockerfile 必须位于包内。受限配置无法代替对容器代码和镜像来源的[安全审核](SECURITY.md)。

## 接管已运行的 Compose 工程

先完成业务备份，准备与现有服务、镜像、卷名及挂载位置一致的应用包。只需要登记入口的场景见[外部接入](EXTERNAL_APPS.md)。

```bash
sudo pagehub adopt-app /srv/uploads/existing.zip --project-name existing-project --dry-run
sudo pagehub adopt-app /srv/uploads/existing.zip --project-name existing-project
```

每个服务须恰有一个运行实例，实际镜像 ID 必须匹配。接管包可引用已审核的本地镜像 ID。宿主 bind mount、匿名卷、多副本、已停止服务、包内构建和提升权限需要单独迁移。接管沿用原工程名和具名卷，环境变量只写入受限冻结配置，只有 Web 服务加入入口网络。切换失败时尝试恢复接管前配置。
