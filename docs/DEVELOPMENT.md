# 开发与联调

从仓库根目录运行示例。前端使用 Vue 3、TypeScript、Vite、GSAP 和 d3-zoom，建议 Node.js 22.16+。后端模块最低 Go 1.26，构建工具链为 1.27.5，见 [go.mod](../backend/go.mod)。开发机如设置 `GOTOOLCHAIN=local`，请预装对应版本。首次安装依赖需要网络或可用的本地缓存。

## 本地验证

```bash
npm --prefix frontend ci
npm --prefix frontend test
npm --prefix frontend run build
go -C backend test ./...
go -C backend vet ./...
go -C backend build ./cmd/...
```

Windows 可运行前端和跨平台 Go 用例。文件锁、进程组、运维和部分命令桩需在 Linux 测试。`-race` 还需要 CGO 和可用的 C 编译器。

## 前端

```bash
npm --prefix frontend run dev:ui -- --port 15174
```

打开 [首页](http://127.0.0.1:15174/) 和 [管理页](http://127.0.0.1:15174/admin/)。演示模式仅供本机使用，任意非空演示凭据均可，数据随 Vite 进程重启清空。勿输入真实密码。生产构建不加载演示中间件。

`npm --prefix frontend run dev` 将目录、管理和弹幕接口代理至 `127.0.0.1:8091`。可通过 SSH 将已安装测试服务器的管理端转发至此端口。Vite 预览不提供真实网关应用路径和静态兜底文件。涉及应用路由、TLS、Cookie 或 Socket 权限的验证请使用完整测试部署。

## 后端

- `cmd/manager` 需要现有前端产物、登记、凭据和运行时 Socket 目录，单独启动不会创建部署环境。`cmd/runner` 同时提供 CLI 和本机执行服务。`cmd/social` 提供持久化弹幕和一致性快照。
- 修改接口请同步 [API 文档](API.md)、`frontend/src/models`、`frontend/src/api` 与 `frontend/dev/ui-fixtures.ts`。应用准入以 [APP_SPEC.md](APP_SPEC.md) 和 [UNIFIED_DEPLOYMENT.md](UNIFIED_DEPLOYMENT.md) 为准。
- 测试入口、基准命令和实际验收范围见[测试说明](TESTING.md)。真实容器测试使用[CI 工作流](../.github/workflows/ci.yml)中完整的镜像构建、源码包解压和挂载参数。运行前准备空白、独立的 Linux Docker Engine，避免在有业务数据的主机上运行。
