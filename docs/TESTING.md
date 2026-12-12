# 测试、性能与发布验收

## 日常检查

在仓库根目录执行。环境要求见[开发指南](DEVELOPMENT.md)。首次拉取工具链、依赖和漏洞库需要网络。竞态检测需要 CGO 及 C 编译器。

```bash
go -C backend test -count=1 ./...
go -C backend test -race -count=1 ./...
go -C backend vet ./...
go -C backend build ./cmd/...
go -C backend mod verify
go -C backend mod tidy -diff
go -C backend run golang.org/x/vuln/cmd/govulncheck@v1.11.0 ./...
npm --prefix frontend ci
npm --prefix frontend test
npm --prefix frontend run build
npm --prefix frontend audit
git ls-files -z '*.sh' | xargs -0 -n 1 bash -n
bash tests/integration/platform.sh
```

- [平台脚本测试](../tests/integration/platform.sh)在临时目录内执行真实打包、升级、回滚、健康检查和门户备份恢复。用命令桩替换 systemd、容器及权限操作，使用真实 SQLite 校验不完整快照与恢复前的安全备份。测试包含预期失败日志，请核对退出码。
- [任务并发回归](../backend/internal/control/control_test.go)覆盖提交快照、重复操作、查询与终态。定位时可单独运行 `go -C backend test -race ./internal/control -run '^TestJobSnapshotAndConcurrentSubmission$' -count=100`。
- 允许访问 GitHub 时，在 Bash 单独执行 `PAGEHUB_TEST_GIT_NETWORK=true go -C backend test -count=1 -v ./internal/managed -run '^TestGitSourceFreeze$'`。该用例只向临时目录导出冻结版本的 Whalgebra 静态文件。
- 前端测试包括传输错误、会话隔离、并发上限、取消轮询、搜索、布局和游戏逻辑。生产构建先执行 `vue-tsc --noEmit`。浏览器检查按[本地联调](DEVELOPMENT.md)启动演示环境，使用模拟凭据。
- 配置变更时用支持 JSON Schema 2020-12 的工具核对[部署示例](../config/pagehub.yaml.example)、[模板](../apps/_template/app.yaml)和三个应用示例，并运行 Go 校验。运行时还检查权限、文件和已登记的资源。

## Linux 三进程联调

需要支持无特权用户命名空间、网络及挂载隔离的 Linux，安装 util-linux、iproute2、curl、Python 3 和 Go。无须 Docker。脚本接收包含 `manager`、`runner` 和 `social` 的可执行目录。运行时使用私有回环网络、临时内存文件系统和测试凭据，隔离不可用时会报错退出。

```bash
mkdir -p tmp/services
CGO_ENABLED=0 go -C backend build -trimpath -o ../tmp/services/ ./cmd/...
bash tests/integration/services.sh tmp/services
```

[服务测试](../tests/integration/services.sh)验证公开 Socket 隔离、Runner 运维接口，再通过 Manager 本机入口及其同源代理执行[接口用例](../tests/integration/ui_verify.py)，覆盖登录、CSRF、展示修订冲突、限流、暂停与恢复、审计和注销。最后重启 Social，重新读取持久化消息。此场景未启动 Caddy，不能验证网关路由及生产服务用户权限。

## 可复现的性能基准

```bash
go -C backend test ./internal/presentation -run '^$' -bench BenchmarkPresentation -benchmem -benchtime=300ms -count=5
go -C backend test ./internal/desired -run '^$' -bench '^BenchmarkConfigValidate$' -benchmem -benchtime=300ms -count=5 -cpu=1
go -C backend test ./internal/manifests -run '^$' -bench BenchmarkValidateStatic -benchmem -benchtime=500ms -count=5
go -C backend test ./internal/importer -run '^$' -bench BenchmarkExtractSiblings -benchmem -benchtime=5x -count=5
```

2026-12-12，Windows amd64，Intel Core Ultra 9 275HX。以 `ee54216` 为改造前代码，前后使用相同测试负载，表中为五次中位数。展示与配置使用 Go 1.27.1，清单与归档使用 Go 1.27.5。旧代码没有这些基准，比较时需带入相同的基准函数，配置中保留相同的显式设置。字节为每次操作的累计分配量。

| 负载 | 改造前 | 改造后 | 主要变化 |
| --- | ---: | ---: | --- |
| 100 个托管项目，展示校验 | 54.464 ms / 33,890,625 B | 0.561 ms / 360,468 B | 一次读取并按 ID 索引 |
| 100 个项目，默认公开展示 | 1.151 ms / 467 次分配 | 0.624 ms / 232 次分配 | 复用准入计算和清单 |
| 512 个应用，单核配置校验 | 7.630 ms / 5,225,416 B | 1.302 ms / 118,919 B | 排序判重、复用正则 |
| 单份静态清单校验 | 8.204 µs / 69 次分配 | 0.903 µs / 1 次分配 | 复用已编译正则 |
| 解压同目录 128 个图标 | 580,168 B / 12,375 次分配 | 298,216 B / 5,132 次分配 | 复用已创建目录，磁盘耗时波动大 |

浏览器演示使用 Node.js 26.13.0、Vite 7.3.8 和 8 个项目。统计从打开页面到首轮状态结束的 `/_pagehub/` 与 `/admin/api/` 请求，含 SSE，不计静态资源与下一轮定时刷新。

| 指标 | 改造前 | 改造后 |
| --- | ---: | ---: |
| 公开首页请求 | 13 | 12 |
| 管理页打开并登录 | 24，其中状态探测 16 | 13，其中状态探测 8 |
| 首载 JS，Vite 报告原始 / gzip | 251.87 / 94.14 kB | 245.01 / 92.64 kB |
| 登录后按需加载的管理 JS | 已并入首载 | 16.01 / 6.52 kB |

全部 JS 的 gzip 大小合计由 94.14 增至 99.16 kB，公开页面免载管理模块。健康检查另用 Git Bash、四个各等待 300 ms 的 curl 命令桩及空 Runner，五次中位数从 1,635 ms 降到 623 ms。以上数据反映特定负载，不能用于推断生产网络延迟或发布耗时。

## 本轮验证范围

- Windows 普通测试和竞态测试各通过 148 项，默认跳过 9 项。Linux amd64 在 WSL 执行 14 个包的测试二进制，通过 174 项，默认仅跳过联网用例，覆盖 Windows 未执行的文件锁、进程和脚本场景。计数含子测试。单独在 Windows 启用 GitHub 用例，成功冻结并导出 Whalgebra `693ca422c6d3fc6fcd4ea20559c77fded15bd1f6`。
- 任务并发用例另跑 150 次普通测试和 100 次竞态测试。Go 静态检查、模块校验、三个程序的本机构建、Linux amd64 与 arm64 交叉编译通过。三进程联调和平台脚本测试在 WSL 通过。
- 前端测试 18 项通过，TypeScript 与生产构建通过。`govulncheck` 和 `npm audit` 本次均无发现。扫描结果只针对当次使用的版本和公告库。
- Playwright 驱动 Edge 检查 1440×900 和 390×844 的首页、项目搜索、无结果与清空、返回、弹幕发送、管理登录、保存、暂停与恢复、启动、审计和退出。正常流程无浏览器警告、脚本错误或页面横向溢出。故障注入覆盖首次 SSE 断开重连、清单 503 后展示静态快照且不探测、保存 409 保留草稿和注销中断轮询。

## 真实部署验收

[CI](../.github/workflows/ci.yml) 构建镜像、解压源码发布包并执行[容器集成](../tests/integration/run.sh)，覆盖[应用导入与网关](../tests/integration/verify.py)、[门户与弹幕](../tests/integration/ui_verify.py)和[托管应用](../tests/integration/managed_verify.py)。只在独立的空白 Docker Engine 执行，测试会使用宿主网络、共享 Socket 并创建和清理资源。

本轮 Docker Desktop 的 Linux Engine 未运行，WSL 用户没有访问 Docker Socket 的权限。真实容器链路及远程 CI 未执行。发布前还需在专用 Linux VM 验证安装、重复安装、平台切换与回滚、断网安装、Docker 重启及整机重启，按[重启脚本](../tests/reboot/verify.sh)核对 boot_id、卷名和数据摘要。真实 TLS 隧道及 arm64 实机另行验收。

历史记录中，2026-11-16 曾覆盖真实容器导入、离线包和静态恢复，2026-12-01 使用 Travel Diary `ddd2fed` 验证接管、备份恢复与模拟 HTTPS 写入。历史结果仅供定位差异，当前版本需重新验收。
