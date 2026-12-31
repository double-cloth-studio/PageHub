# 应用适配器与导入事务

[应用清单](APP_SPEC.md) 约束输入。`internal/adapters` 统一校验、生成生命周期计划、检查状态和执行启停。`internal/importer` 编排应用包审批和版本切换，`internal/lifecycle` 负责已登记版本的操作、备份和恢复。Git 托管应用使用 `internal/managed`，详见[统一部署](UNIFIED_DEPLOYMENT.md)。

## 导入应用包

在已安装 PageHub 的主机上运行。交互导入会再次展示计划，确认来源、代码和权限后输入 `TRUST`。非交互场景使用 `--approved-sha256` 传入已审核计划中的完整归档摘要。

```bash
sudo pagehub add-app /srv/uploads/my-app.zip --dry-run
sudo pagehub add-app /srv/uploads/my-app.zip
```

1. Runner 将输入复制到独立临时目录，校验归档 SHA-256 并用 `os.Root` 限制解包。压缩包最大 64 MiB，展开后最多 256 MiB，最多 10,000 项，每条路径最多 20 个分隔符。压缩比上限为 200 倍，ZIP 按单个文件计算，TAR.GZ 按整个归档计算。逐级检查显式和隐式目录，拒绝绝对路径、路径逃逸、保留名称、大小写冲突、重复项、链接和特殊文件。
2. 预检验证清单、ID、路由和工程归属。Compose 会执行 `docker compose config`，外部接入还会查询容器及网关。预检不会发布版本、启动容器或切换路由。
3. 正式执行在核对审批摘要后取得应用锁，更新容器前检查[维护收据](BACKUP_AND_RECOVERY.md)。以相同限制重新解包到版本目录，冻结 Compose 配置并固定实际镜像 ID。准备候选版本时保留现有发行目录和具名卷。
4. 取得路由锁后重新加载登记，导入时核对 ID 可用，更新时核对原记录存在且指纹未变。检查其他应用是否占用了同一路径或工程名。验证完整 Caddy 配置，按启动策略切换平台管理的容器，然后提交网关。公开常驻应用健康检查通过后保存登记。外部部署的描述更新不会停止原容器。
5. 切换失败时尝试恢复原运行状态、网关和登记。全新应用的清理不删除持久卷。候选版本的失败记录位于 `state/failures/`，候选目录保留供本机检查。重试前先确认 `pagehub status`、原服务与路由状态。

## 直接导入 Node.js（npm）项目

在源码根目录提供 `package.json`。`add-node` 和 `pack-node` 都支持 `--script <脚本名>`，例如 `--script serve`、`--script dev` 或 `--script start:prod`。默认使用 `scripts.start` 或 npm 默认的根目录 `server.js`。示例见 [npm-start](../apps/examples/npm-start)。导入时由 Runner 将本地目录打包为普通 Compose 应用。打包和预检不会在宿主机运行项目脚本。

```bash
sudo pagehub add-node node-demo apps/examples/npm-start --name 示例 --script serve --port 3000 --health /health --dry-run
sudo pagehub add-node node-demo apps/examples/npm-start --name 示例 --script serve --port 3000 --health /health
# 也可只生成归档，审核后用 add-app 或 update
sudo pagehub pack-node node-demo apps/examples/npm-start /root/node-demo.zip --health /health
```

- 默认使用 Node.js 22 和非 root 用户。容器构建时如有 npm 锁文件就执行 `npm ci`，否则执行 `npm install`。运行时执行 `npm start` 或 `npm run <脚本名>`，仅在构建阶段安装依赖。首次构建需要访问基础镜像和 npm 源。
- 应用应监听 `HOST=0.0.0.0` 和 `PORT`（默认 3000）。`--path` 默认为 `/<id>/`，经 `BASE_PATH` 传给应用。网关去除前缀后转发，`--health` 填容器内部路径，默认 `/`。网页资源和重定向需支持子路径。默认公开、常驻、无数据卷，有持久化需求或自定义构建步骤时请使用自己的 Compose 包。
- 输出须位于源码目录外，不能覆盖已有文件。打包跳过隐藏文件、`node_modules`、`secrets`、`backups`、常见私钥与日志，拒绝链接。请先检查源码中是否仍有令牌、数据库和私有数据。打包采用无压缩 ZIP，含元数据最多 64 MiB。相同源码、文件权限和参数会得到同一摘要。自动化审批可使用 `--approved-sha256`，请固定依赖并另行审核构建时的外部下载。

## Compose 权限

逐份校验原始 YAML 文档的字段白名单，再检查 Compose 解析后的 JSON。拒绝宿主端口、host network/PID/IPC、Docker Socket、特权模式、额外能力、设备、自定义入口、生命周期钩子、外部卷及网络、越界或可写 bind mount。构建上下文和 Dockerfile 必须位于包内。受限配置无法代替对容器代码和镜像来源的[安全审核](SECURITY.md)。

## 接管已运行的 Compose 工程

先完成业务备份，准备与现有服务、镜像、卷名及挂载位置一致的应用包。只需要登记入口的场景见[外部接入](EXTERNAL_APPS.md)。

```bash
sudo pagehub adopt-app /srv/uploads/existing.zip --project-name existing-project --dry-run
sudo pagehub adopt-app /srv/uploads/existing.zip --project-name existing-project
```

每个服务须恰有一个运行实例，实际镜像 ID 必须匹配。接管包可引用已审核的本地镜像 ID。宿主 bind mount、匿名卷、多副本、已停止服务、包内构建和提升权限需要单独迁移。接管沿用原工程名和具名卷，环境变量只写入受限冻结配置，只有 Web 服务加入入口网络。切换失败时尝试恢复接管前配置。
