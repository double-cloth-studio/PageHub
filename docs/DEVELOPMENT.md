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

## 静态示例与 GitHub Pages

| 仓库根目录命令 | 用途 |
| --- | --- |
| `npm start` 或 `npm run example` | 首次按前端锁文件安装依赖，构建后在本机预览，默认端口 15175 |
| `npm run example -- --port 9002` | 使用指定端口，端口已占用时直接报错 |
| `npm run example:build` | 仅生成 `dist/example/`，可以用静态 HTTP 服务挂在根目录或子目录 |

示例和正式门户共用 Vue 组件。Vite 的 `example` 模式使用相对资源路径和独立输出目录，禁用后端代理。管理、公开目录和弹幕请求由 [模拟接口](../frontend/dev/demo-api.ts) 在当前标签页中处理。关闭标签页或刷新就会清空修改。无需输入真实凭据，也不会执行服务器操作。项目链接在新标签页中使用 `?project=应用ID` 展示路径的用途，Travel Diary 和 Whalgebra 另有各自的在线入口。

本仓库的[示例工作流](../.github/workflows/pages.yml)在推送到 `main` 或从 `main` 手动触发时运行。工作流只检出根目录的 `package.json`、`frontend/` 和配置迁移测试所需的 `config/settings.example.json`。前端测试依赖的仓库文件须同时列入工作流的 `sparse-checkout` 和[源码包清单](../scripts/lib/release.sh)。通过测试与构建后仅上传 `dist/example/`。在自己的仓库中启用时，将 **Settings → Pages → Build and deployment → Source** 设为 **GitHub Actions**，发布地址见工作流的部署结果。无需提交构建产物。

## 前端

```bash
npm --prefix frontend run dev:ui -- --port 15174 --strictPort
```

打开[首页](http://127.0.0.1:15174/)和[管理页](http://127.0.0.1:15174/admin/)。`dev:ui` 用于本机联调，请输入非空模拟凭据，切勿使用真实密码。它通过 Vite 中间件提供独立的公开与管理目录、任务轮询和弹幕事件。数据在标签页间共享，随 Vite 进程重启清空。正式构建不加载模拟接口。真实鉴权和 SQLite 持久化可通过[三进程联调](TESTING.md#linux-三进程联调)验证。

`npm --prefix frontend run dev` 将目录、管理和弹幕接口代理至 `127.0.0.1:8091`。可通过 SSH 将已安装测试服务器的管理端转发至此端口。Vite 预览不提供真实网关应用路径和静态兜底文件。涉及应用路由、TLS、Cookie 或 Socket 权限的验证请使用完整测试部署。

## 后端

- `backend/cmd/manager` 需要现有前端产物、登记、凭据和运行时 Socket 目录，单独启动不会创建部署环境。`backend/cmd/runner` 同时提供 CLI 和本机执行服务。`backend/cmd/social` 提供持久化弹幕和一致性快照。
- 修改接口请同步 [API 文档](API.md)、`frontend/src/models`、`frontend/src/api` 与 `frontend/dev/demo-api.ts`，涉及 HTTP 或 SSE 时核对 `frontend/dev/ui-fixtures.ts`。应用准入以 [APP_SPEC.md](APP_SPEC.md) 和 [UNIFIED_DEPLOYMENT.md](UNIFIED_DEPLOYMENT.md) 为准。
- 测试入口、基准命令和验收标准见[测试指南](TESTING.md)。[容器集成测试](TESTING.md#容器集成)使用空白、独立的 Linux Docker Engine。
