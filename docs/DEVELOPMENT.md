# 开发与联调

从仓库根目录运行示例。前端使用 Vue 3、TypeScript、Vite、GSAP 和 d3-zoom，建议使用与源码构建一致的 Node.js 22.16.0 或同一主版本的更新版本。后端模块最低 Go 1.26，构建工具链以 [go.mod](../backend/go.mod) 的 `toolchain` 为准，可用 `bash scripts/go-version.sh` 查看。开发机如设置 `GOTOOLCHAIN=local`，请预装对应版本。首次安装依赖需要网络或可用的本地缓存。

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
npm --prefix frontend run dev:ui -- --port 15174 --strictPort
```

打开[首页](http://127.0.0.1:15174/)和[管理页](http://127.0.0.1:15174/admin/)。演示模式仅供本机使用，请输入非空模拟凭据，切勿使用真实密码。演示接口提供独立的公开与管理目录、任务轮询和弹幕事件。数据随 Vite 进程重启清空，生产构建不加载演示中间件。真实鉴权和 SQLite 持久化可通过[三进程联调](TESTING.md#linux-三进程联调)验证。

`npm --prefix frontend run dev` 将目录、管理和弹幕接口代理至 `127.0.0.1:8091`。可通过 SSH 将已安装测试服务器的管理端转发至此端口。Vite 预览不提供真实网关应用路径和静态兜底文件。涉及应用路由、TLS、Cookie 或 Socket 权限的验证请使用完整测试部署。

## 后端

- `backend/cmd/manager` 需要现有前端产物、登记、凭据和运行时 Socket 目录，单独启动不会创建部署环境。`backend/cmd/runner` 同时提供 CLI 和本机执行服务。`backend/cmd/social` 提供持久化弹幕和一致性快照。
- 修改接口请同步 [API 文档](API.md)、`frontend/src/models`、`frontend/src/api` 与 `frontend/dev/ui-fixtures.ts`。应用准入以 [APP_SPEC.md](APP_SPEC.md) 和 [UNIFIED_DEPLOYMENT.md](UNIFIED_DEPLOYMENT.md) 为准。
- 测试入口、基准命令和验收标准见[测试指南](TESTING.md)。[容器集成测试](TESTING.md#容器集成)使用空白、独立的 Linux Docker Engine。
