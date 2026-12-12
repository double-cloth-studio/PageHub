# PageHub

PageHub 把单台 Linux 主机上的静态站点、容器和已有服务放到同一个域名下。访客可以搜索项目、查看状态和收发弹幕。管理员通过 SSH 转发进入本机控制台，或在服务器上用 `pagehub` 管理版本、备份和恢复。

## 系统架构

```mermaid
flowchart TB
    visitor["访客浏览器"] -->|HTTPS| tunnel["外部 TLS 入口 · SakuraFrp"]
    tunnel -->|127.0.0.1:8080| gateway["Caddy 共享网关"]
    gateway -->|首页| portal["Portal · Vue 静态资源"]
    gateway -->|子路径| apps["静态目录 / Web 容器 / 外部上游"]
    gateway -->|公开只读 Socket| manager["Manager · 身份验证、展示与任务"]
    gateway -->|历史、发送与 SSE| social["Social · 弹幕"]
    gateway -->|清单兜底| catalog[("catalog.json")]
    admin["管理员浏览器"] -->|SSH 转发至 127.0.0.1:8091| manager
    manager -->|管理 Socket| social
    social <--> db[("SQLite · WAL")]
    manager -->|展示设置与审计| state[("门户与任务文件")]
    manager -->|受限 Unix Socket| runner["Runner · 校验与执行"]
    cli["服务器 CLI"] -->|本机命令| runner
    config["pagehub.yaml / 应用包"] --> runner
    registry[("应用登记 apps.yaml")] -->|只读| manager
    runner -->|原子提交| registry
    runner -->|生成| catalog
    runner -->|校验并重载路由| gateway
    runner -->|冻结提交| git["Git 仓库"]
    runner -->|Docker CLI / Compose| docker["Docker Engine"]
    docker --> apps
    runner -->|独立升级请求| updater["systemd · Updater"]

    classDef public fill:#e1f2ff,stroke:#327ba3,color:#143854
    classDef local fill:#e1f6ed,stroke:#388968,color:#164432
    classDef data fill:#fff2d6,stroke:#af8035,color:#553608
    class visitor,tunnel,gateway,portal,apps public
    class admin,manager,social,cli,runner,updater local
    class db,registry,catalog,state data
```

默认端口可配置。公开网关拒绝 `/admin`，只有 Runner 负责执行已授权的应用操作。各应用的数据服务留在自己的网络。详见[架构与目录](docs/ARCHITECTURE.md)和[信任边界](docs/SECURITY.md)。

## 选择入口

| 目的 | 开始方式 |
| --- | --- |
| 只体验界面 | 在仓库根目录执行 `npm --prefix frontend ci` 和 `npm --prefix frontend run dev:ui`，打开终端显示的地址 |
| 用 Git 托管 Travel Diary 或 Whalgebra | 按下面的步骤安装，先了解[计划、审批与更新](docs/UNIFIED_DEPLOYMENT.md) |
| 只安装平台，后续接入应用 | 见[部署与平台升级](docs/DEPLOYMENT.md)、[应用包导入](docs/APP_ADAPTER.md)和[外部服务](docs/EXTERNAL_APPS.md) |
| 使用离线发布包 | 按[离线部署](docs/OFFLINE_DEPLOYMENT.md)核验包与镜像，目标机需预装运行依赖 |

## 声明式安装

在具备 systemd、Docker Compose v2 和 Git 的 Linux 服务器上操作。先核对[环境要求](docs/DEPLOYMENT.md)。示例默认启用两个应用，请修改公开 HTTPS Origin、端口和路径。只安装平台时可将整个应用列表替换为 `apps: []`。

```bash
cp config/pagehub.yaml.example pagehub.yaml
# 编辑并审核 pagehub.yaml 后执行
sudo bash install.sh --config ./pagehub.yaml
sudo pagehub status
sudo pagehub doctor
sudo pagehub admin set-password
```

在工作站执行 `ssh -N -L 8091:127.0.0.1:8091 user@server`，再访问 [本机管理页](http://127.0.0.1:8091/admin/)。后续维护 `/etc/pagehub/pagehub.yaml`，用 `sudo pagehub plan` 查看影响，确认后执行 `sudo pagehub apply`。

## 开发和维护

- [开发环境与本地联调](docs/DEVELOPMENT.md) · [测试、性能与验收范围](docs/TESTING.md) · [协作规范](AGENTS.md)
- [接口与错误处理](docs/API.md) · [门户展示与交互](docs/UI_IMPLEMENTATION.md) · [应用清单](docs/APP_SPEC.md)
- [运维命令](docs/OPERATIONS.md) · [备份与维护收据](docs/BACKUP_AND_RECOVERY.md) · [恢复演练](docs/RESTORE.md)
- [启动与重启](docs/STARTUP_AND_REBOOT.md) · [故障排查](docs/TROUBLESHOOTING.md)
