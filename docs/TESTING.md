# 测试、性能与发布验收

## 环境与日常检查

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
npm run example:build
npm --prefix frontend audit
git ls-files -z '*.sh' | xargs -0 -n 1 bash -n
git ls-files -z '*.py' | PYTHONPYCACHEPREFIX="$PWD/tmp/pycache" xargs -0 python3 -m py_compile
bash tests/integration/platform.sh
git diff --check
```

- [平台脚本测试](../tests/integration/platform.sh)在临时目录内执行真实打包、升级、回滚、健康检查和门户备份恢复。用命令桩替换 systemd、容器及权限操作，使用真实 SQLite 校验不完整快照与恢复前的安全备份。[入口测试](../tests/integration/entrypoint.sh)覆盖 `server`、`tunnel`、别名 `wsl` 和 `local`，检查双向预切换、取消、凭据保护、启动恢复、保存失败回退及安装与迁移参数。迁移测试核对归档摘要、路径、SQLite、展示配置与图片引用、镜像及卷归属，Docker 和 systemd 仍需在隔离 Linux 环境实测。测试包含预期失败日志，请核对退出码。
- [任务并发回归](../backend/internal/control/control_test.go)覆盖提交快照、重复操作、查询与终态。[平台更新测试](../backend/internal/control/platform_job_test.go)检查重启后保留占用、收据版本不符和延迟查询。可单独运行 `go -C backend test -race ./internal/control -run '^Test(JobSnapshotAndConcurrentSubmission|PendingPlatformJobBlocksDuplicate|PlatformJobSurvivesManagerRestart)$' -count=100`。
- 允许访问 GitHub 时，在 Bash 单独执行 `PAGEHUB_TEST_GIT_NETWORK=true go -C backend test -count=1 -v ./internal/managed -run '^TestGitSourceFreeze$'`。该用例向临时目录导出 PageHub 仓库中冻结版本的静态示例文件。
- 配置变更时用支持 JSON Schema 2020-12 的工具核对[部署示例](../config/pagehub.yaml.example)、合并[托管片段](../config/managed-apps.yaml.example)的配置、[工作台配置](../config/settings.example.json)、[模板](../apps/_template/app.yaml)和三个应用示例，并运行 Go 校验。运行时还检查权限、文件和已登记的资源。

使用 `go -C backend test ./internal/importer -run Node` 检查 npm 启动包的源码过滤、可重复生成、Compose 限制和锁文件分支。安装后的隔离主机可以运行 `sudo pagehub add-node node-demo apps/examples/npm-start --health /health --dry-run` 验证真实 Compose 解析。正式导入后，检查公开路径 `/node-demo/health` 返回 `ok`。

## HTTPS 入口

使用后端指定的 Go 版本。用 [Schema](../config/schema/certificate.schema.json) 验证[策略示例](../config/certificate.json.example)。下列插件测试拦截 DNS 服务商 HTTP 请求，使用回环 DNS 服务检查区域发现、延迟传播、挑战记录写入、清理与同名 TXT 保留。联调容器只允许回环网络，使用临时目录、模拟凭据和本机测试 CA。

```bash
go -C infrastructure/https mod verify
go -C infrastructure/https mod tidy -diff
go -C infrastructure/https test -race -count=1 ./...
go -C infrastructure/https vet ./...
go -C infrastructure/https run golang.org/x/vuln/cmd/govulncheck@v1.11.0 ./...
mkdir -p bin
CGO_ENABLED=0 go -C backend build -trimpath -o ../bin/pagehub-runner ./cmd/runner
CGO_ENABLED=0 go -C infrastructure/https build -mod=readonly -trimpath -o ../../bin/pagehub-caddy .
docker run --rm --network none --tmpfs /etc/pagehub -v "$PWD/bin:/test:ro" \
  -v "$PWD/tests/integration/https.sh:/verify.sh:ro" "golang:$(bash scripts/go-version.sh)" bash /verify.sh
```

覆盖三家 DNS 插件配置校验、导入、双向监听热加载、高端口、重启复用、HTTP-01 和 TLS-ALPN-01 签发、按窗口手动与自动续期、测试 CA 不可用时保留旧证书。通过 Runner 私有接口验收首次申领、切换材料、拒绝过期摘要、识别未加载的新证书和本机回环 HTTPS。平台脚本另测预切换回退和证书迁移冲突。`dev:ui` 从未签发状态开始，检查移动端申领、切换、缺失材料、任务结束刷新与 503 重试。静态示例保留窗口内续期。真实 DNS 传播、节点策略、公网信任与跨机恢复需要独立授权验收。

## 前端与浏览器

`npm run example` 可验证独立静态示例。另用 `npm run example:build` 生成 `dist/example/`，通过静态 HTTP 服务将其挂在 `/PageHub/` 下。检查首页、项目预览、字体、头像、背景图集、图标与管理工作区均在子路径下加载。点击「项目管理」，输入 `0000` 应提示密码错误。点右上角的「×」返回首页，确认仍是闭锁。再次进入时密码和报错应已清空。再输入 `0000`，出错后改用其他非空密码登录，启动「随手记」、修改展示并暂停弹幕，返回门户核对结果。刷新应重置项目数据并保留开锁，退出登录后闭锁。全程不应向 `/admin/api`、`/_pagehub` 或本机服务发起业务请求。正式门户必须验证真实密码。

`npm --prefix frontend test` 覆盖请求取消、会话隔离、并发限制、弹幕顺序、演示路由、项目布局和游戏逻辑。生产构建先运行 `vue-tsc --noEmit`。按[本地联调](DEVELOPMENT.md#前端)启动演示服务，使用模拟凭据。至少检查桌面、窄屏触控、键盘和减少动态效果四种使用条件。

| 场景 | 验收标准 |
| --- | --- |
| 动效偏好 | 开启系统「减少动态效果」后刷新，门户仍自动播放棋盘、飘屏、波纹、背景和贪吃蛇动画，项目出入场、拖动惯性和页面过渡正常。手动暂停和隐藏飘屏后切换系统偏好，原选择不变。登录页与管理工作台仍遵循系统偏好 |
| 首页与项目 | 页面有内容且无横向溢出。搜索、无结果、清空、缩放、拖动和返回均可操作，返回后焦点可见。卡片经过页眉、页脚空白处时仍可见且可点击，点比例数字和回中按钮都恢复到居中的 100% 视图 |
| 卡片来源 | 用 20 个普通格和足够的蛇身格抽取 30 张卡片。核对 10 张从蛇身对应颜色起步，取走处留空，无重复、蛇头或食物。多次筛选、切换列表并返回后，检查蛇身恢复、位置和得分不变 |
| 项目边缘 | 在 375 × 672 视口打开 10 个演示项目，缩小至 60%。外围和中心的卡片横竖对齐，间距一致。轻触右侧露出的卡片能打开项目，单指拖动可查看完整卡片 |
| 项目拖动 | 鼠标和单指拖动急停时卡片依次滑动收稳，停稳松手不再滑行。快速松手时沿原方向减速，滑到边界时回弹。筛选到单个项目，放大后甩向四角仍有卡片露出，持续向外拖再松手也会回弹。 |
| 项目缩放 | 双指捏合和张开时，两指中点附近的卡片轻微收放，外围延迟跟随，松手或取消后收稳。单指拖动、双指缩放和单指继续拖动之间可平滑切换，不误开项目。连续点缩小从 100% 到 60%，检查比例数字实时变化，工具栏不移位，卡片图文无闪烁，字号与简介行数仅按最终比例调整一次，回正时文字不溢出 |
| 项目回正 | 拖动中急停并保持按住，检查单卡也能越过停点再回弹。点击放大和缩小按钮，卡片随缩放收放回弹，连续点击按每次 20 个百分点累计，在 60% 和 220% 停止。滑行中点回中按钮、滚轮缩放后立即点比例数字，卡片均应依次形变并恢复居中的 100% 视图。回正途中可重新拖动 |
| 管理演示与棋盘 | 暂停首页棋盘，接管小蛇调速后返回首页。进入管理演示再返回，蛇身、食物及暂停状态应与进入前一致，重新接管时得分和速度不变。播放时通过头像进入工作台，停留后点站点标志返回，应从原位置续走 |
| 工作台首次加载 | 清空缓存后延迟工作台脚本，分别在示例与正式登录页提交密码。等待时原页面和加载提示应可见，连点只进入一次。分别拦截工作台脚本和样式使其加载失败，应保留原页面并提示刷新，不能出现空白页或缺少样式的工作台 |
| 自动棋盘 | 多次刷新观察蛇身长度与位置变化，经过中央时仍能看清。鼠标移动或按住拖动时出现短暂的黑白波纹，停下后约 0.4 秒内消退。点击或轻触空白格能投喂，摸蛇仅有光波。进食后碎屑散开、蛇身依次亮起，爱心飞到左上角，集满 5 颗后依次散开。连续投喂检查下一轮爱心不会被误清。点击按钮不投喂，暂停时忽略点击 |
| 窗口遮挡 | 用另一个窗口遮住部分首页并取得焦点，确认页面仍可见时自动蛇按每秒 8 格移动，弹幕匀速飘过。切换标签页时棋盘停止，返回后不连跳。自动和手动模式下，长度为偶数的蛇在中点处混入四分之一的蛇头颜色 |
| 自动通关 | 检查每次进食后长度和得分各加一，其他移动保持长度。填满棋盘后食物消失，最后一颗爱心计入轮播，满盘画面停留约一秒后自动重开。手动通关保留结算画面，返回首页后自动重开 |
| 爱心飞行 | 两种模式分别检查近、中、远距离进食。飞行段沿弧线匀速移动，基准速度每秒 1280 个 CSS 像素，最短 0.24 秒，最长 0.9 秒。连续进食时每颗只计一次，自动模式等 5 颗全部落位再清空 |
| 手动爱心 | 键盘与触控分别接管小蛇，核对爱心从缩放后的食物中心飞出，在顶部固定爱心下方碎开后数字加一，两颗爱心不重叠。飞行中暂停或撞死后总数正确，重开后旧动画不能再加分。退出再接管保留本局总数 |
| 手动游戏 | 连续按方向键和 Esc 交接控制权，核对棋盘格数、食物和分数不变，蛇无需等待界面过渡即可移动。点击和按键都能转向且不能掉头。暂停、继续、死亡与随机重开正常。切到后台或暂停时停止持续绘制，调整视口后保留游戏状态 |
| 触屏游戏 | 接管后在蛇头左侧向右滑动，确认转向取决于滑动方向。跨步连续滑动可不抬手拐弯，轻触、抖动、双指和掉头均不转向。暂停时滑动再继续应保持原方向。退出游戏后首页爱心正常显示，播放棋盘后轻触仍可投喂 |
| 碰撞反馈 | 撞墙和撞到蛇身均只播放一次压缩、碎片和沿蛇身传递的波纹。分别朝上、下、左、右撞击，核对两只叉眼保持原来的朝向，蛇身褪灰，顶部爱心裂开。手动模式先看清撞击，再出现带破碎爱心的结算面板。退出或重开恢复完整爱心。自动蛇被困后保持最后的朝向，按原时间重开，保留轮播进度。 |
| 开局和退场 | 刷新时先看见蛇头，亮边沿蛇身传向尾部，展开后才移动。接管、暂停后继续和调整视口不重播。手动死亡后停留数秒，旧蛇、叉眼和食物应留在原位。分别立即和延迟点击「重新开始」，确认先从尾到头退场，再展开新蛇。自动重开时检查相同顺序。 |
| 登录与任务 | 首页只检查免密剩余时间，未登录时不请求管理目录。核对错误密码、免密进入、跨标签页开闭锁、刷新、重启 Manager、七天到期及改密撤销。在一个标签页退出或切换登录，另一已登录工作台应回到登录页。延迟会话复核、任务轮询和审计响应，退出后旧响应不能写回新会话。前端不得持久化密码或令牌 |
| 任务回执与审计 | 模拟空回执、其他应用的成功回执、同时含错误的成功回执和未知任务状态。单项和批量操作都应提示待确认，不能误报成功或自动重提。登记提交回执丢失时，关闭弹窗不释放已提交的暂存文件。明确返回 409 后关闭则应释放。窄屏在通知显示期间切换到任务与审计，模拟刷新返回空对象，确认原有记录保留，再次刷新可恢复 |
| 证书策略弹窗 | 在桌面和窄屏用鼠标、触摸或方向键切换选项，检查提示、材料命令和底部操作。模拟检查返回 503，旧选项应消失，在弹窗内重试可恢复。进入核对只留一个确认框，按 Esc 后焦点回到入口按钮，重新打开时无预选项 |
| 部署终端 | 打开运行中任务的终端，输入草稿后隐藏页面。后台不轮询终端，回到前台同步最新输出并保留草稿。提交回答时切换标签页，确认只发送一次。模拟可输入的回执序号倒退或提交一行后序号未增加，应暂停输入、重新读取提示，不自动重发。收起后停止读取 |
| 应用表单 | 填入草稿并选好站点文件，分别取消导入应用配置、替换文件和导出保存，弹窗应保持打开，原草稿和文件不变。再次导入可正常确认，在表单内按 Esc 仍能关闭弹窗 |
| 目录故障 | 让公开目录返回 503，快照可用时只展示未知状态，不发起逐项探测。管理目录失败时提示重试，不使用快照 |
| 修改密码 | 检查错误高亮、重新输入、显隐切换、原密码错误、长度与确认校验。成功后核对所有会话失效、旧密码被拒绝。确认「忘记密码？」只展示命令说明，并用 CLI 重设后重新登录 |
| 展示配置 | 保存成功后刷新核对。让保存返回 409，确认草稿保留且可重新加载。让管理读取返回 401，确认回到登录入口 |
| 图片与排序 | 点击上传头像，拖入项目图标，检查预览、恢复默认和错误提示。保存前公开端不可读取，保存并重新登录后应能预览隐藏图标。拖动后按 Esc 恢复原顺序，松手确认，检查窄屏触摸和上下按钮 |
| 背景图集 | 在桌面与窄屏确认 8 张内置图片标为「默认图集」。多选或拖入彩色照片后应显示「自定义」和张数，检查黑白预览、移除、排序、撤销、重复与超限提示。保存后核对公开缩略图、配置导出再导入、单张固定、图片损坏回退与恢复默认。导入不含图集的配置应保留原图集 |
| 棋盘轮播 | 核对 8 张内置风景按顺序循环。第 89 秒首次进食，第 90 秒不切图。每次进食重新计时，第 5 次进食时波纹从被吃掉的食物中心扩散，原点不随蛇头移动。累计 2 颗后连续 90 秒未进食时波纹从画面中心扩散，保留 2 颗，再吃 3 次切图清空。检查暂停、切到后台、进出项目和手动游戏 |
| 弹幕飘屏 | 在桌面和窄屏连续推送 7 条不同 ID 的消息，检查同屏不超过 6 条、轨道无重叠、长消息完整移出后可复用轨道。缩短视口，核对先用资料上下方空白，再用屏幕边缘，必要时经过头像、姓名和签名。弹幕经过按钮时仍可点击或触摸，打开面板后停播，关闭飘屏仍可读历史 |
| 弹幕悬停 | 移入一条弹幕或把鼠标停在它的前进路径上，确认仅该条暂停。移到另一条时原弹幕从暂停处继续。移出页面或切到其他窗口后释放悬停。弹幕暂停时仍可点击下方按钮，手机轻触不暂停 |
| 弹幕 | 验证发送、冷却、暂停、恢复和删除。发送后切到后台，返回时按实际经过的时间显示剩余冷却。切断 SSE 后恢复连接，延迟历史响应并穿插删除、设置事件，确认消息不重复、状态不回退。管理端将历史请求延迟 900 毫秒，每 150 毫秒推送一条删除事件，共 13 条，确认期间能看到首屏、结束后列表同步。让历史接口返回损坏的消息行，应保留列表并可重试 |

可用浏览器网络拦截模拟失败与延迟。正常流程检查控制台、未处理异常、网络请求和页面遮挡。故障用例只应出现预期的失败。真实 Cookie、来源校验和跨进程行为使用下列服务测试验证。

## Linux 三进程联调

需要支持无特权用户命名空间、网络及挂载隔离的 Linux，安装 util-linux、iproute2、curl、Python 3 和 Go。无须 Docker。脚本接收包含 `manager`、`runner` 和 `social` 的可执行目录。运行时使用私有回环网络、临时内存文件系统和测试凭据，隔离不可用时会报错退出。

```bash
mkdir -p tmp/services
CGO_ENABLED=0 go -C backend build -trimpath -o ../tmp/services/ ./cmd/...
bash tests/integration/services.sh tmp/services
```

[服务测试](../tests/integration/services.sh)验证公开 Socket 隔离、Runner 运维接口，再通过 Manager 本机入口及其同源代理执行[接口用例](../tests/integration/ui_verify.py)，覆盖登录、CSRF、密码修改、命令行重设、展示修订冲突、限流、暂停与恢复、审计和注销。最后重启 Social，重新读取持久化消息。此场景未启动 Caddy，不能验证网关路由及生产服务用户权限。

## 可复现的性能基准

```bash
go -C backend test ./internal/presentation -run '^$' -bench BenchmarkPresentation -benchmem -benchtime=500ms -count=6 -cpu=1
go -C backend test ./internal/desired -run '^$' -bench '^BenchmarkConfigValidate$' -benchmem -benchtime=300ms -count=5 -cpu=1
go -C backend test ./internal/manifests -run '^$' -bench BenchmarkValidateStatic -benchmem -benchtime=500ms -count=5
go -C backend test ./internal/importer -run '^$' -bench BenchmarkExtractSiblings -benchmem -benchtime=5x -count=5
go -C backend test ./internal/social -run '^$' -bench '^BenchmarkMessagePages$' -benchmem -benchtime=400ms -count=5 -cpu=1
```

[公开目录基准](../backend/internal/presentation/benchmark_test.go)使用 100 个具有离线审核记录的应用，分别启用 10 个和 100 个展示项。用 `-bench '^BenchmarkPresentationPublicConfigured$'` 单独测量这两组。

[弹幕分页基准](../backend/internal/social/benchmark_test.go)在 SQLite 中写入 10 万条记录，隐藏最近 1 万条。管理端读取前 20 条并统计可见总数，公开端读取最近 50 条。计时包含读事务和结果解码，不含建库、HTTP 与 SSE。

在相同工具链、架构、CPU 配额、磁盘和输入规模下重复采样。保留各次输出，按基准名称分别比较 `ns/op`、`B/op` 与 `allocs/op` 的中位数和波动范围。归档测试包含磁盘读写，累计分配量无法反映峰值内存或部署延迟。

浏览器测试固定浏览器版本、视口、项目数量和缓存状态。分别测量首屏与登录后加载的 JS、首轮目录和状态请求数。SSE 连接单独计数，排除下一轮定时刷新。

在 `dev:ui` 的 8 项目录中，拦截 `GET /_pagehub/api/portal`，保留前 2 个展示项并延迟 180 毫秒返回，保持非零修订号。刷新后应只有 2 个项目和 2 次状态请求。静态快照不发起状态请求，管理端仍检查全部登记项。拦截卡片底图模块使其加载失败，普通卡片应可点击、搜索和切换到列表。

使用性能面板观察暂停前后和页面隐藏时的绘制、反复进出项目空间后的事件监听及内存占用。

比较项目拖动和缩放开销时，等待开场动画和卡片底图加载完成，按同一轨迹来回斜拖并急停，再以固定中心和相同步长反复缩放。分别用示例的 10 个项目和扩展到 100 项的模拟目录，预热后记录相同帧数的样式计算、绘制和主线程任务耗时。核对外围卡片进入窗口时没有闪现，展开后卡面和两层投影可见，悬停时仅正面上移、接触阴影减淡。停稳、缩放、切换列表或返回首页后没有残留的拖动样式。

## 容器集成

完整的容器用例还使用实际 Caddy 镜像检查 HTTPS 配置，验证 npm 项目两次打包、按摘要批准和网关健康请求，并从运行环境导出镜像与弹幕快照后在临时目录核验。该用例不会签发证书、访问隧道或覆盖目标主机。

只在空白、独立的 Linux Docker Engine 上运行。[集成入口](../tests/integration/run.sh)需要宿主网络、Docker Socket 和共享运行目录，会创建和清理容器、网络及测试数据。禁止在业务主机或共享 Docker 环境运行。

1. 按 [CI 工作流](../.github/workflows/ci.yml)构建三个 Linux 程序和门户，准备网关镜像。托管测试使用本地 Git 命令夹具生成静态文件和单服务 Compose 工程，利用网关基础镜像构建多个提交版本。
2. 生成源码包并解压到空目录，放入 `bin/` 与 `frontend/dist/`。依照工作流构建测试镜像、创建专用卷并传入挂载和环境变量。测试根目录必须包含 `pagehub-test`。
3. 在测试容器中执行 `/workspace/tests/integration/run.sh`，核对[导入与网关](../tests/integration/verify.py)、[门户与弹幕](../tests/integration/ui_verify.py)和[托管应用](../tests/integration/managed_verify.py)。`--managed-only` 只验证托管流程。检查退出状态，测试结束后核对隔离环境中的残留资源。

## 发布验收

| 范围 | 验收标准 |
| --- | --- |
| 附件 | [标签发布工作流](../.github/workflows/release.yml)按 `VERSION` 核对标签。下载草稿中的源码包和两种架构的离线包，分别验证外部摘要和适用的内部清单，检查分发范围及敏感文件 |
| 安装 | 在对应架构的独立主机安装实际附件，核对 `restart.sh --check`、`/healthz`、门户首页内容与 `pagehub doctor`。重复安装保留凭据、工程名和数据卷 |
| 升级与恢复 | 在专用测试机演练平台更新、回滚、应用停写备份与[恢复](RESTORE.md)，核对失败后的原服务、登记、路由、消息和数据摘要 |
| 断网与重启 | 按[离线部署](OFFLINE_DEPLOYMENT.md)验证断网安装和服务恢复。分别验证 Docker 与[整机重启](STARTUP_AND_REBOOT.md#整机验收)，比较启动标识、应用状态、卷名和数据摘要 |
| 对外访问 | 在实际 TLS 代理或隧道后核对公开路径、应用跳转、浏览器写入及弹幕。门户密码登录应使用配置的 HTTPS 地址，网关和独立本机管理端均应拒绝旧管理令牌 |

发布工作流在各架构运行后端和前端检查，并从草稿下载附件进行安装和健康验收。目标环境的重启、故障恢复和断网试验须在授权的隔离主机上独立完成。
