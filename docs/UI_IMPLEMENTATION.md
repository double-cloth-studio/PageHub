# 门户界面与交互

## 设计语言

PageHub 用同一组方格连接身份、游戏与项目。品牌标志的红格、姓名末尾的方点和食物采用同一品牌色。项目图标优先读取已配置的本地资源，缺图时按名称和 ID 选择像素 SVG，无法识别类型时显示首字符。图形、文字和颜色一起说明运行状态。

- [Linear 的界面重构](https://linear.app/now/how-we-redesigned-the-linear-ui)、[Geist 色阶](https://vercel.com/geist/colors)和 [Geist Pixel](https://vercel.com/blog/introducing-geist-pixel)用于校准界面层级、交互状态与像素节奏。基础变量和控件在 `src/ui/styles.css`，门户、项目画布和管理端各自维护布局。
- 参考 [Bruno Simon 的交互作品集](https://bruno-simon.com/)、[tldraw 的镜头控制](https://tldraw.dev/sdk-features/camera)和 [Raycast 的键盘交互](https://www.raycast.com/)，保留自由探索，提供等效的列表与搜索入口。
- 后台参考 [Carbon 表格](https://carbondesignsystem.com/components/data-table/usage/)与[动效规范](https://carbondesignsystem.com/elements/motion/overview/)，把低频操作收进行内展开区。中文和数字排版参考 [Ant Design 字体规范](https://ant.design/docs/spec/font-cn/)。按 [WCAG 2.2](https://www.w3.org/TR/WCAG22/) 和 [WAI-ARIA 对话框模式](https://www.w3.org/WAI/ARIA/apg/patterns/dialog-modal/)检查焦点、对比度和持续运动。

间距以 4px 为基准。普通控件圆角 8px，卡片 10px，浮层 14px。正文 14–16px，辅助信息至少 12px。按压、悬停、面板和重排分别约为 100、160、240、300 毫秒。项目从原格展开，错峰时间限制在 120 毫秒内。

## 入口与功能

首页使用原生 Canvas 2D 绘制棋盘、蛇身和红色食物。单元格按设备像素对齐，鼠标划过时附近格子依次亮起。浏览器无法创建绘图上下文时显示静态网格。首页在顶部工具与底部 Dock 之间居中，手动游戏将计分与操作移出棋盘。右上角可暂停自动棋盘，弹幕面板可隐藏飘屏并继续阅读历史。系统开启“减少动态效果”时默认关闭自动播放、飘屏和过渡动画。弹幕只使用首页个人资料上方和下方的空闲轨道，按长度计算时长，面板、项目、游戏和管理页面不会飘过消息。

项目空间使用 d3-zoom 平移和缩放。首屏按工具栏和 Dock 之间的实际空间计算，在可读尺寸内优先完整行，最后几行均摊项目并居中。首屏项目随机选取未被蛇和食物占用的格子，通过 GSAP 从同色、同位置和同尺寸开始放大。抽出的格子在项目展开期间留空，归位完成后恢复，窗口变化时同步重新定位。其余项目按确定的环形坐标分布在外围。拖动边界保证至少一张卡片仍有部分可见。缩小后逐步隐藏描述，列表保留完整描述与路径。卡片、列表和服务面板的链接均在新标签页打开。

| 操作 | 结果 |
| --- | --- |
| `/` 或 `Ctrl/Cmd + K` | 聚焦搜索，按名称、描述、路径和关键词即时筛选，列表与画布共享结果 |
| 上下方向键、回车 | 在结果之间移动焦点，镜头跟随。搜索框内回车打开首项 |
| `Esc` | 先关闭对话框或清空搜索，再返回主页并恢复入口焦点。也支持浏览器后退 |
| 比例数字、回到中心 | 前者恢复 100% 缩放，后者保留当前比例并移回中心 |
| 游戏中按空格 | 暂停或继续。按钮获得焦点时保留原生按键行为 |

Dock 在刷新、静态清单或读取失败时单独说明数据状态。已确认的异常优先于部分正常，仅全部正常使用绿色汇总。面板内提供逐项状态、更新时间和手动刷新。

手动游戏仅在精细指针、可悬停且宽度至少 768px 的环境开放。方向键进入和转向，Shift 加上下方向键调速，普通字符或 Esc 退出。支持暂停、死亡、通关和重开。调整视口尺寸会保留蛇身、食物、分数和暂停状态。项目返回和退出游戏均续接当前蛇，切入后台时暂停。暂停、页面隐藏和手动游戏结束时会移除持续绘制回调。自动蛇沿哈密顿回路或捷径移动，偶尔尝试随机邻格，碰撞后约一秒自动重开。手动模式死亡后等待玩家操作。达到成长上限时，棋盘反色并逐步回收蛇身。

## 本地预览

使用 `npm run example` 或[访问在线示例](https://double-cloth-studio.github.io/PageHub/)可体验十个项目。首页右上角的「管理演示」直接进入模拟管理端，点击「返回门户」或管理端标志即可在当前标签页查看修改。维护操作仍需核对应用 ID，无需输入密码。示例自带的图片路径为 `/assets/avatar.webp`、`/assets/projects/travel-diary.svg` 和 `/assets/projects/whalgebra.ico`。刷新恢复初始数据。

按[开发指南](DEVELOPMENT.md)运行 `dev:ui` 使用八个演示项目，或用 `dev` 连接测试服务器。默认资料采用 Double Cloth、Build. Explore. Create. 与原始本地头像。英文姓名使用 [Fraunces](https://github.com/google/fonts/tree/main/ofl/fraunces) 的拉丁字形，其他英文保留 Barlow。中文界面使用 [Noto Sans SC](https://github.com/google/fonts/tree/main/ofl/notosanssc) 的界面文案子集，新增文案或自定义内容缺字时由系统中文字体补足。字体和对应 OFL 许可证都位于 `frontend/public/assets/fonts/`，页面运行时无需访问外部字体或图片服务。

## 管理与展示配置

头像两秒内点击五次可发现管理入口，入口通过关闭按钮收起，连续点击头像及背景时保持打开。公网展示 SSH 转发说明。本机管理页面为 `http://127.0.0.1:8091/admin/`，公网网关拒绝 `/admin` 路由。

登录前按[部署指南](DEPLOYMENT.md)设置密码并建立 SSH 转发。选择密码登录或兼容 Token，页面不向本地存储写入凭据。会话与来源校验详见[安全边界](SECURITY.md)。

管理组件在登录后按需加载，退出或会话失效后返回登录页，取消状态探测、审计读取和任务轮询，已提交的后台任务继续执行。桌面使用左侧导航，窄屏从顶部选择应用管理、展示配置、任务与审计、弹幕管理和平台维护。

应用启停与重启按管理目录的 `actions` 显示。托管应用在“更多”中提供维护操作，仅托管 Compose 应用可从管理端恢复日记。确认框显示目标、影响和接口提供的版本，更新时绑定核对过的计划摘要。任务完成后单独读取健康状态。任务行可展开查看错误、版本变化与收据。

展示配置按个人资料与项目分区。点击项目名可展开标题、描述、图标和关键词。支持预览本地图片、切换显示、拖动或上下移动排序、撤销、添加和移除。切换管理模块会保留本页草稿。底部操作栏显示未保存状态。保存时检查 `revision` 并原子写入。收到 409 时保留草稿，确认重新加载后再替换。配置保存于 `state/portal/ui-settings.json`，上一版本另存。

## 离线项目准入

项目空间与 Dock 服务计数展示已启用且允许展示的公开应用。通过 `pagehub.yaml` 托管的项目可在配置中填写 `description` 和 `icon_path`，运行 `pagehub apply` 后更新门户。其他接入方式需要当前登记版本的离线审核记录。应用更新导致登记指纹变化后，原审核记录自动失效。

完成目标系统冷安装、出口阻断、依赖打包和核心功能验证后，本机管理员导入验收记录。

```bash
sudo pagehub offline fingerprint my-app
sudo pagehub offline approve my-app /srv/reviews/my-app.json
```

下列 JSON 展示记录格式。用上述命令输出替换 `fingerprint`，填写实际目标、报告路径和 RFC 3339 验收时间。

```json
{
  "appId": "my-app",
  "fingerprint": "当前登记指纹",
  "target": "Ubuntu 24.04 amd64",
  "evidence": "/srv/reviews/my-app-report.json",
  "passed": true,
  "verifiedAt": "2025-01-01T00:00:00Z"
}
```

审核命令只登记管理员提交的结果。目标机基础依赖和冷安装要求见[离线部署](OFFLINE_DEPLOYMENT.md)。

## 弹幕服务与运维

独立 `pagehub-social` 进程通过 Unix Socket 提供历史、发布和 SSE。SQLite WAL 数据库位于 `state/social/messages.db`，提交成功后广播。历史最多返回五十条，保留上限五千条或三十天。发布采用纯文本、Unicode 字符限制、会话十五秒冷却、客户端与全局配额、重复内容抑制和来源校验。重启后的冷却仍从数据库查询。

管理删除与暂停发布经过 Manager 认证后转发至独立管理 Socket。Social 使用独立用户，systemd 限制其网络及秘密、Runner 和应用目录访问。客户端在 SSE 建连后读取历史，连接较慢时先尝试独立加载。断线后退避重连。历史加载期间保留实时新增、删除和暂停事件，按 ID 去重并按服务端时间倒序展示。延迟的发送响应不会恢复已删除的弹幕。

使用 `sudo pagehub logs social` 检查服务。门户快照的范围见[备份说明](BACKUP_AND_RECOVERY.md)，恢复顺序及服务状态见[恢复演练](RESTORE.md)。浏览器验收方法见[测试指南](TESTING.md#前端与浏览器)。
