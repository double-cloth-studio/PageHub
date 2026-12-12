# PageHub 项目协作规范

- 使用中文交流和编写注释。代码标识符、第三方 API、命令和文件名使用原文。先阅读 [README](README.md)、[架构](docs/ARCHITECTURE.md)及对应模块文档。界面遵循 [UI 说明](docs/UI_IMPLEMENTATION.md)和现有组件、样式。如果新增根级 `DESIGN.md`，涉及 UI 时一并阅读。
- 先检查 `git status --short --branch`，保留他人的改动。明确目标、风险、数据范围与验证方式。对已有行为先补基线或复现，避免引入无必要的依赖、框架和兼容层。
- 浏览器仅通过 Manager 和 Social 的既有接口操作。公开目录与管理目录在 `presentation` 中定义，禁止公开凭据、挂载路径与运行配置。鉴权、HTTP 输入和跨进程响应分别复用 `auth`、`httpapi`、`control`。不得在页面持久化管理凭据。
- 区分 Git 托管、应用包和外部登记。保留现有路由、稳定工程名和数据卷。涉及多个锁时遵循平台、应用、路由的顺序，在锁内复核指纹和冲突。写入受控文件用 `registry.AtomicWrite` 或 `WriteJSON`，失败时保留原版本与恢复证据。
- 修改配置、清单或协议时同步更新 Schema、示例、Go 校验、前端模型、演示接口、测试和文档中的相关项。`backend/go.mod` 的 `toolchain` 决定 CI 和源码构建的 Go 版本。仅在确有依赖变更时更新锁文件。
- 后端改动对涉及文件执行 `gofmt`，按[测试说明](docs/TESTING.md)运行单测、竞态和静态检查。前端运行 `npm --prefix frontend test` 与 `npm --prefix frontend run build`，交互变更核对桌面、移动和异常状态。脚本改动验证 Bash 语法和 `bash tests/integration/platform.sh`。
- 使用临时目录、模拟凭据和隔离的 Linux 测试环境。禁止将实际配置、密钥、备份、构建输出或临时测试数据提交到仓库。真实安装、卸载、清卷、发布和重启操作仅在明确授权的目标环境执行。
- 每次修改完成并进行必要验证后，主动执行 `git commit`，仅提交本次任务相关改动。提交标题统一采用 `类型(范围): 中文简述` 格式，类型使用小写英文，范围填写受影响的模块或目录，例如 `fix(manager): 修复任务状态查询异常`。
- 提交说明列出修改范围、关键行为、测试结果、未覆盖场景与迁移注意事项。性能结论须注明环境、负载和前后数据。
