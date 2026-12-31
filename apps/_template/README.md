# Compose 应用模板

填写 [app.yaml](app.yaml) 的 ID、名称、公开路径和端口，核对 [compose.yaml](compose.yaml) 中的镜像摘要。模板对应 `web` 服务的 80 端口，健康检查路径为 `/`。网关移除 `/my-app/` 前缀，应用须正确处理资源、Cookie 和重定向。默认按需启动，`backup.mode: none` 不备份数据。需要持久化时先配置具名卷和备份策略。密码和生产数据通过独立受控流程准备。

在仓库根目录使用 Python 3 创建独立归档，避免把已有压缩包中的文件带入新包。`app.yaml`、`compose.yaml` 和 `.env.example` 放在归档根目录。

```bash
work="$(mktemp -d)" &&
  (cd apps/_template && python3 -m zipfile -c "$work/my-app.zip" app.yaml compose.yaml .env.example) &&
  printf '%s\n' "$work/my-app.zip"
```

将输出的压缩包传至已安装 PageHub 的主机，在该主机上执行预检。

```bash
sudo pagehub add-app /srv/uploads/my-app.zip --dry-run
```

核对来源、镜像摘要、路径及权限后，执行 `sudo pagehub add-app /srv/uploads/my-app.zip` 并按提示确认。使用模板默认值时，再执行 `sudo pagehub start my-app`，通过网关访问 `/my-app/`。公开路由和门户展示分别管理，进入项目空间还需通过[离线审核](../../docs/UI_IMPLEMENTATION.md#离线项目准入)。

详见[清单格式](../../docs/APP_SPEC.md)和[导入审批](../../docs/APP_ADAPTER.md)。
