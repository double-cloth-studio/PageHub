# 应用包与清单

`add-app`、`adopt-app` 和带包路径的 `update` 使用本文格式。Git 托管应用使用[统一部署配置](UNIFIED_DEPLOYMENT.md)。从[应用模板](../apps/_template/README.md)开始，按 [JSON Schema](../config/schema/app.schema.json) 检查字段。Runner 的 [Go 清单校验](../backend/internal/manifests/manifest.go) 还会检查路径、种类和权限之间的约束。

## 归档与公共字段

- 使用 `.zip` 或 `.tar.gz`，根目录必须有且仅有一份名为 `app.yaml` 的普通文件，大小写须完全一致，内容为单个 YAML 文档。包内其他位置不得使用该名称。所有路径分量都要避开 `.git`、`.env`、`.env.*`、`*.pem`、`*.key`、`id_rsa` 和 `pagehub.*`，允许提供 `.env.example`。文件数、大小和路径限制见[导入事务](APP_ADAPTER.md)。
- 模板应提供 `schema_version: 1`、`id`、`name`、`version`、`kind`、`path`、`startup`、`visibility`、`route_mode`、`source`、`lifecycle.allow` 和 `backup.mode`。没有容器操作时写 `allow: []`。可选的 `icon_path` 指向门户 `/assets/` 下的同源图片。
- ID 为 2 到 48 位，以小写字母开头，后续允许小写字母、数字和连字符。默认容器项目名是 `pagehub-<id>`，平台保留 `pagehub-portal`、`pagehub-gateway`。
- 应用路径形如 `/demo/`，不能重复或互相嵌套。避开 `/_pagehub/`、`/admin/` 及 `/healthz/`。公开入口共享同一 Origin，私有应用在网关返回 403。容器应用按需配置 `strip_prefix` 或 `preserve_prefix`，并自行适配资源、Cookie 和跳转路径。
- `health` 缺省为路径 `/`、间隔 15 秒、超时 5 秒。状态查询与恢复流程主动触发探测，间隔字段不会创建后台轮询任务。

## 类型差异

| kind | source 关键字段 | 行为 |
| --- | --- | --- |
| [static](../apps/examples/static-site/app.yaml) | `static_dir`，可选相对文件 `fallback` | `always`、`strip_prefix`，网关直接提供文件，可配置 SPA 回退 |
| [image](../apps/examples/image-web/app.yaml) | `image`、`container_port` | 平台生成仅含 Web 服务的 Compose 配置 |
| [compose](../apps/examples/compose-web/app.yaml) | `compose_file`、`web_service`、`container_port` | 冻结解析后的工程，只有 Web 服务接入共享入口 |
| [external / external-compose](EXTERNAL_APPS.md) | `upstream`，已有 Compose 另需工程信息和审批 | `manual`、`backup.mode=external`，保留原部署 |

生产镜像使用 `registry/name@sha256:…` 或本地 `sha256:…`，摘要为 64 位小写十六进制。平台管理的容器使用 `manual` 时强制 `restart: "no"`，使用 `always` 时设为 `unless-stopped`。镜像声明而服务未显式挂载的 VOLUME 目录按服务名和容器路径分配稳定具名卷。可授权操作为 `start`、`stop` 和 `restart`。[备份模式与维护收据](BACKUP_AND_RECOVERY.md) 决定数据保护方式。
