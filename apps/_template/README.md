# Compose 应用模板

填写 [app.yaml](app.yaml) 的 ID、名称、公开路径和端口，核对 [compose.yaml](compose.yaml) 中的镜像摘要。检查应用的子路径、Cookie 和重定向。密码和生产数据通过独立受控流程准备。

在仓库根目录使用 `zip` 创建独立归档，避免把已有压缩包中的文件带入新包。`app.yaml`、`compose.yaml` 和 `.env.example` 放在归档根目录。

```bash
archive="$(mktemp -d)/my-app.zip"
(cd apps/_template && zip "$archive" app.yaml compose.yaml .env.example)
printf '%s\n' "$archive"
```

将输出的压缩包传至已安装 PageHub 的主机，在该主机上执行预检。

```bash
sudo pagehub add-app /srv/uploads/my-app.zip --dry-run
```

扩展前请阅读[清单格式](../../docs/APP_SPEC.md)和[导入审批](../../docs/APP_ADAPTER.md)。
