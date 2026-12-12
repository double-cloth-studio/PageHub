# Compose 应用模板

填写 [app.yaml](app.yaml) 的 ID、名称、公开路径和端口，核对 [compose.yaml](compose.yaml) 中的镜像摘要。检查应用的子路径、Cookie 和重定向。密码和生产数据通过独立受控流程准备。

从仓库根目录打包，示例仅包含模板所需文件。将压缩包传到已安装 PageHub 的主机并执行预检。

```bash
(cd apps/_template && zip -r ../../my-app.zip app.yaml compose.yaml .env.example)
sudo pagehub add-app /srv/uploads/my-app.zip --dry-run
```

扩展前请阅读[清单格式](../../docs/APP_SPEC.md)和[导入审批](../../docs/APP_ADAPTER.md)。
