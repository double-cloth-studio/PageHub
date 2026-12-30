# 外部服务与既有 Compose 工程登记

只需共享网关和目录时，使用仅包含 `app.yaml` 的[应用包](APP_SPEC.md)。应用继续由原部署工具维护。需要迁移容器和具名卷控制权时，使用[工程接管](APP_ADAPTER.md)。

## 外部 HTTP 服务

```yaml
schema_version: 1
id: existing-app
name: 既有应用
version: 1.0.0
kind: external
path: /existing-app/
startup: manual
visibility: public
route_mode: strip_prefix
source:
  upstream: http://existing-web:8080
lifecycle:
  allow: []
backup:
  mode: external
```

`upstream` 填写网关容器可达的 HTTP(S) Origin，允许带下划线的容器别名。IPv6 地址用方括号包围，显式端口范围为 1–65535。不得包含凭据、路径、查询或片段。容器内的 `127.0.0.1` 指向网关自身。建议让上游加入 `pagehub-ingress`，分配唯一 DNS 别名并使用容器内部端口。纯 HTTP 接入仅提供反向代理与状态探测，不能执行容器启停。

## 已有 Compose 工程

改用 `kind: external-compose`。在 `source` 中同时声明 `compose_directory`（Linux 绝对目录）、`compose_file`（目录内相对路径）、`project`（原工程名）、`config_sha256` 和所需 `approvals`。可按需在 `lifecycle.allow` 中授予 `start`、`stop`、`restart`。

```bash
sudo pagehub compose-review /srv/existing compose.yaml existing
```

也可在应用管理中选择「既有 Compose」，输入已部署的主机目录、工程名、文件和上游。预览会列出需确认的字段与配置摘要，逐项对照自己管理的工程，确认后再提交。页面不展示实际挂载路径、环境变量或授权字段值。若无法独立核对，请勿批准。修改工程会使原计划失效。

该命令将 `docker compose config --format json` 的结果经 Go `encoding/json.Marshal` 规范化，输出 SHA-256 和按 `服务名.字段名` 索引的审批候选值。结果可能含敏感环境信息，妥善保管并只复制所需授权。所有挂载、标准白名单外的字段及非标准 `security_opt` 都需要逐项匹配解析后的实际值。以服务 `web` 为例，按需核对 `web.volumes`、`web.ports` 和 `web.security_opt`。配置或环境变动后需要重新审批。

先用原部署工具创建容器。PageHub 在受控启停前重新检查配置摘要和授权，`restart` 先停再启已有容器，不新建容器。查询状态时先检查全部原工程容器，停止、健康失败或启动中分别显示 `stopped`、`unhealthy`、`starting`。全部容器运行且健康检查未报错后才执行网关 HTTP 探测。Docker 查询失败时显示 `unknown`。

## 预检与登记

```bash
sudo pagehub add-app /srv/uploads/existing.zip --dry-run
sudo pagehub add-app /srv/uploads/existing.zip
```

检查计划的 `preflight`。预检覆盖已有容器、共享网络、网关网络连接、DNS、端口、入口路径和跳转。`warning` 会提示需要核对的项目。`strip_prefix` 请求上游 `/`，`preserve_prefix` 请求应用前缀。登记后在浏览器验证登录、动态资源及 WebSocket。

更改接入描述时，另打一个同 ID、同类型的新包，用 `sudo pagehub update existing-app /srv/uploads/existing-v2.zip` 重新审批。该操作只更新登记与路由，不停止已有容器。`sudo pagehub remove-app existing-app` 移除登记与路由，保留原服务和卷。业务版本更新及数据备份仍使用原部署工具。
