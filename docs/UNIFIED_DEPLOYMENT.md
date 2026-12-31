# 单配置部署与统一运维

本指南适用于由 PageHub 管理 Git 源码和发行版本的应用。应用包、外部服务和既有 Compose 工程按[应用规范](APP_SPEC.md)和[外部接入说明](EXTERNAL_APPS.md)运维。

## 首次安装

在支持 systemd、Docker Compose v2 的 Ubuntu 或 Debian 主机上准备 Git、Python 3.11+、curl 和 flock。缺少 Docker 时可显式设置 `PAGEHUB_INSTALL_DOCKER=true`。从仓库根目录执行以下命令。

```bash
cp config/pagehub.yaml.example pagehub.yaml
# 编辑 pagehub.yaml，核对公开 Origin、应用路径、Compose 项目名和数据卷
sudo bash install.sh --config ./pagehub.yaml
sudo pagehub status
sudo pagehub doctor
```

安装时检查输出的计划，输入 JSON 最外层的 `sha256` 确认。空日记卷通过原生终端工具设置密码，已有认证文件、PageHub Token 和日记数据卷会被复用。后续编辑 `/etc/pagehub/pagehub.yaml`，目录权限为 `0700`，配置文件归 root 所有，权限为 `0600`。

### 配置约束

[配置示例](../config/pagehub.yaml.example)与 [JSON Schema](../config/schema/pagehub.schema.json)供编辑器校验。Runner 还检查字段之间的关系、跨应用冲突、当前登记和发行文件。

| 配置项 | 约束与默认行为 |
| --- | --- |
| `platform.root`、`source_dir` | 使用绝对路径，源码缓存固定为 `<root>/sources/pagehub`。 |
| `platform.public_origin` | 只写协议、主机和可选端口。配置含日记条目时须使用 HTTPS。Runner 据此生成 `SITE_DOMAIN`、`SITE_SCHEME` 和 `TRAVEL_PUBLIC_ORIGIN`。 |
| `gateway`、`admin`、`tunnel.local_target` | 网关和管理端绑定 `127.0.0.1`，端口范围为 1024–65535，不能相同。宿主入口独立选择，旧配置的可选外部 SakuraFrp 隧道指向网关端口。 |
| `update` | 缺省分支为 `main`。手动更新，强制备份和健康检查。`retain_releases` 默认为 3，范围为 2–100。 |
| `apps` | 无应用时写 `apps: []`。每项显式声明布尔值 `enabled`。ID、入口路径、项目名和网络别名须唯一，入口路径不得互为前缀。 |
| `managed-static` | 仅支持 Whalgebra，启动策略为 `always`。指定 `sparse_paths` 时仅列出 `publish.source_file`。 |
| `managed-compose` | 仅支持 Travel Diary。按示例顺序分别列出三份 Compose 文件。保留固定项目名、`runtime` 卷和原生备份驱动。启动策略可选 `manual`。 |
| `settings` | 仅填写授权的字符串，布尔类值加引号。密码、Token 和隧道凭据单独管理。远程写入需通过公开 HTTPS 证书和网关健康检查。 |

`TRAVEL_DEPLOYMENT_MODE`、`TRAVEL_BASE_PATH`、`TRAVEL_PORTAL_NETWORK` 和 `TRAVEL_PORTAL_ALIAS` 由 Runner 派生。显式填写时必须与派生值一致。网关剥离一次应用前缀，日记基路径去掉末尾斜杠。读取快照时兼容 `apps: null` 和 `settings: null`，写入时使用空应用数组并省略空设置。

## 审批与执行

```bash
sudo pagehub plan
sudo pagehub apply
# 非交互调用使用刚审核的最外层摘要
sudo pagehub apply --approved-plan "$APPROVED_SHA256"
```

`plan` 不写入源码缓存、容器、数据卷或路由。首次安装冻结目标 Git commit，普通 `apply` 复用已安装的 commit。配置变化单独计算摘要。更新计划每次只查询一次同一仓库的同一分支。

| 命令 | 涉及的目标 |
| --- | --- |
| `pagehub update --check` | 查看平台与全部应用的变更，不执行 |
| `pagehub update travel-diary --check` | 只查询日记的更新计划 |
| `pagehub update travel-diary` | 只执行日记的变更 |
| `pagehub update self` | 只更新 PageHub 平台 |
| `pagehub update --all` | 先预构建和校验平台，再逐项更新应用，最后切换平台 |

单目标更新仍校验全局配置和登记冲突，其他应用标为 `noop`，不解析它们的远程分支或检查未登记容器。单目标不能与 `--all` 混用。命令行审批摘要涵盖平台版本和应用计划，Web API 使用接口返回的计划摘要。计划内容变化时应重新审核。

执行前再次核对配置、登记指纹和接管容器摘要。按静态应用、Compose 应用的顺序逐项提交，失败时停止后续操作，保留已完成组件。修改已登记应用的 ID、驱动、仓库、Compose 项目名或已安装平台的 root、Origin、监听端口需要单独迁移。停用已托管应用时保留条目并设置 `enabled: false`。停用的日记切换版本时，Runner 创建或更新停止状态的容器，核对固定镜像与原数据卷，保持应用停用。

安装根目录中，`config/pagehub.env` 保存派生环境，`config/pagehub.yaml` 保存配置快照，`state/desired-config.sha256` 保存快照摘要。实际版本和状态以登记、`pagehub status` 及运维记录为准。

## 启停与排障

```bash
sudo pagehub start travel-diary
sudo pagehub stop travel-diary
sudo pagehub restart travel-diary
sudo pagehub logs travel-diary
sudo pagehub logs gateway
sudo pagehub logs updater
```

日记使用 `<project>_runtime` 卷，只运行 `app` 服务，内部端口 9000 通过 `pagehub-ingress` 接入网关。构建时传入 `VCS_REF` 并核对镜像的 `org.opencontainers.image.revision`。标签不符时在停写前终止更新。发行配置固定到实际镜像 ID。静态应用的 stop/start 禁用和恢复公开路由，停用时入口返回 503。

`status` 输出应用的 commit、镜像或资产摘要、容器、HTTP 健康和路由状态。平台运行状态要求 Manager、Runner 和 Social 三个 systemd 单元均处于 `active`，平台健康还需网关和门户 HTTP 检查成功。

`update --all` 和 `update self` 通过独立的 `pagehub-updater.service` 切换平台，控制面重启期间事务继续。审批绑定当前平台的 commit、工作区修改标记、目标 commit 和配置摘要。提交请求及最终切换前会持平台锁再次核对。若版本或配置变化，保留已完成的应用更新，重新生成计划后再更新平台。请求缺少当前版本摘要时需要重新审批。

CLI 和管理台按更新请求的 `request_id` 读取 `state/self-results/<request_id>.json`。兼容收据 `state/self-result.json` 仅在请求 ID 匹配时使用。可在 `state/operations/` 或管理台“任务与审计”核对提交进度、版本和备份路径。中断后先查看 `status` 和 `plan`。

## 备份、恢复与回滚

```bash
backup="$(sudo pagehub backup travel-diary)"
sudo pagehub backup verify travel-diary "$backup"
sudo pagehub restore travel-diary "$backup" --dry-run
# 以下为独立的实际维护操作，按需选择
sudo pagehub restore travel-diary "$backup"
sudo pagehub rollback travel-diary
sudo pagehub rollback self
```

日记原生备份包含业务数据、密码和回收站。收据保存卷名、镜像、SHA 和校验结果。容器状态无法确认时不会开始停写。独立备份完成后恢复原运行状态。升级时使用旧镜像备份和校验，成功后保持停写直至切换。停写、备份或切换前路由检查失败时，按原运行状态尝试恢复服务。切换后若健康检查失败，尝试恢复原镜像和数据。自动数据恢复失败时应保持维护状态并核对备份。

日记的 `restore --dry-run` 执行完整性验证。实际恢复需输入应用 ID 和 `RESTORE`，替换前会再次备份。日记回滚先备份当前数据，再切换前一发行版本。涉及数据格式变化时须核对备份和恢复记录。当前版本与回滚引用不参与历史版本清理。静态应用备份和恢复详见[备份与恢复](BACKUP_AND_RECOVERY.md)。

## 接管与卸载

```bash
sudo pagehub plan --adopt
sudo pagehub apply --adopt
```

接管前核对项目名和真实卷。日记原工程只能包含一个使用固定 `runtime` 卷的 `app` 容器，无宿主端口和额外权限。独立部署须先迁出原有 Caddy 并保留数据卷。暂停或重启中的容器需先恢复稳定。审批后若原容器消失或状态变化，重新生成计划。接管失败时尝试恢复原镜像、数据和启停状态，原版本源码未知时记录 `source_unknown`。

| 目的 | 命令 |
| --- | --- |
| 卸载日记并保留数据卷 | `sudo pagehub uninstall travel-diary` |
| 卸载并永久删除数据卷 | `sudo pagehub uninstall travel-diary --purge-data --backup "$backup"` |
| 预览平台卸载范围 | `sudo pagehub uninstall self --dry-run` |
| 卸载平台 | `sudo pagehub uninstall self` 或从源码目录执行 `sudo bash uninstall.sh` |

卸载应用会移除容器、路由与登记，并将对应配置的 `enabled` 设为 `false`。卸载开始后先核对登记指纹与托管类型，直至配置提交和文件或卷清理结束前禁止同一 ID 再次导入。默认保留日记卷、源码和备份，静态应用会清理发行文件。永久删除需要事先准备有效备份，并输入应用 ID 和实际卷名。**两种应用卸载方式只能选其一**，保留数据卸载后不会再有可供清理的托管登记。

平台卸载移除 systemd 单元、命令入口、网关和门户容器。应用容器、Docker 网络、持久卷、配置、备份和发行目录保留。共享入口会停止服务，重新运行 `install.sh` 可恢复平台。

## Web 管理与验证

```bash
# 服务端
sudo pagehub admin set-password
# 可选，在工作站转发独立的本机管理端，端口按实际配置替换
ssh -N -L 8091:127.0.0.1:8091 user@server
```

从 HTTPS 首页点击「项目管理」，或访问本机 `http://127.0.0.1:8091/admin/`。应用的“打开”按钮前往公开 Origin 和应用路径。维护操作要求管理员密码与目标 ID，更新平台使用 `self`。应用条目支持 `description` 和 `icon_path`，图标使用门户 `/assets/` 下的同源图片。已保存展示布局时，可在“编辑展示”中添加新应用或覆盖展示字段。操作接口和任务查询见 [API](API.md)。

按[容器集成步骤](TESTING.md#容器集成)准备独立 Docker Engine 和测试容器。在容器内运行 `/workspace/tests/integration/run.sh --managed-only` 可单独验证托管流程。`PAGEHUB_TEST_DIARY_IMAGE` 指定日记镜像，`PAGEHUB_TEST_DIARY_SOURCE` 指向容器内同版本的只读源码目录。实机验证项目见[发布验收](TESTING.md#发布验收)。
