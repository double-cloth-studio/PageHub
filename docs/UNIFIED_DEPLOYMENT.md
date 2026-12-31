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

安装时检查输出的计划，输入 JSON 最外层的 `sha256` 确认。默认仅安装门户。已有管理员凭据和登记数据保留在安装根目录。后续编辑 `/etc/pagehub/pagehub.yaml`，目录权限为 `0700`，配置文件归 root 所有，权限为 `0600`。

### 配置约束

[配置示例](../config/pagehub.yaml.example)与 [JSON Schema](../config/schema/pagehub.schema.json)供编辑器校验。Runner 还检查字段之间的关系、跨应用冲突、当前登记和发行文件。

| 配置项 | 约束与默认行为 |
| --- | --- |
| `platform.root`、`source_dir` | 使用绝对路径，源码缓存固定为 `<root>/sources/pagehub`。 |
| `platform.public_origin` | 只写协议、主机和可选端口。配置包含托管 Compose 时必须使用 HTTPS。 |
| `gateway`、`admin`、`tunnel.local_target` | 网关和管理端绑定 `127.0.0.1`，端口范围为 1024–65535，不能相同。可选的外部隧道指向网关端口。 |
| `update` | 缺省分支为 `main`。手动更新，强制备份和健康检查。`retain_releases` 默认为 3，范围为 2–100。 |
| `approved_repositories` | 主机管理员逐项审核的公开 GitHub 仓库，格式为 `https://github.com/组织/仓库.git`。不允许凭据、跳转或重复地址。 |
| `apps` | 无应用时写 `apps: []`。每项显式声明布尔值 `enabled`。ID、入口路径、项目名和网络别名须唯一，入口路径不得互为前缀。 |
| `managed-static` | 指定仓库中的 `publish.source_file` 和相对发布目录的 `target_file`。仅发布这一个文件，通常为自包含的 HTML。启动策略为 `always`，路由使用 `strip_prefix`。可选的 `sparse_paths` 只能包含该来源文件。 |
| `managed-compose` | 声明工程名、按顺序合并的 Compose 文件、单个服务名、内部端口、网络别名和路由模式。`health_path` 默认为 `/`。启动策略可选 `manual`。 |
| `persistence` | 静态站点用 `kind: none`。托管 Compose 用 `compose-volume`，声明一个可读写的本机具名卷和容器内绝对挂载点。`backup_driver` 为 `volume`，`retain_on_uninstall` 为 `true`。 |

将[托管配置片段](../config/managed-apps.yaml.example)替换到 `apps: []` 所在位置，删除不使用的条目并将示例值替换为已审核的实际值。先检查源码、Dockerfile、Compose 和持久化约定，再设置 `enabled: true` 或在管理页按相同 ID 启用。网页不能指定新仓库、挂载或构建文件。需要多服务或独立备份流程时，使用[应用包](APP_SPEC.md)或[外部接入](EXTERNAL_APPS.md)。

Compose 仅构建仓库内的一个服务。可在 Compose 中引用 `PAGEHUB_PUBLIC_ORIGIN`、`PAGEHUB_BASE_PATH`（无末尾斜杠）、`PAGEHUB_INGRESS_NETWORK`、`PAGEHUB_INGRESS_ALIAS`、`SITE_DOMAIN`、`SITE_SCHEME` 和 `COMPOSE_PROJECT_NAME`。可选的 `settings` 只接受与这些派生值一致的字符串。Runner 还传入构建标签 `PAGEHUB_IMAGE` 和提交号 `VCS_REF`。在 Compose 的 `build.args` 中传递 `VCS_REF`，在 Dockerfile 最终阶段声明 `ARG VCS_REF` 和 `LABEL org.opencontainers.image.revision=$VCS_REF`。应用自行管理业务初始化和密码。请勿将凭据写入配置、仓库或镜像。

### 已有部署的配置核对

升级前备份正式配置、应用登记、发行目录和数据卷。为每个来源填写 `approved_repositories`，保留原 ID、项目名、服务名、卷名、挂载目标和访问路径。将业务设置移至应用端，为现有服务配置实际健康路径和卷备份策略。冻结版本可从摘要匹配的运行配置读取挂载点。缺少一致的发布配置时停止切换，先用原部署工具核实数据。专用格式的备份须用对应业务工具恢复，不能直接作为卷归档导入。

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
| `pagehub update my-app --check` | 只查询指定应用的更新计划 |
| `pagehub update my-app` | 只执行指定应用的变更 |
| `pagehub update self` | 只更新 PageHub 平台 |
| `pagehub update --all` | 先预构建和校验平台，再逐项更新应用，最后切换平台 |

单目标更新仍校验全局配置和登记冲突，其他应用标为 `noop`，不解析它们的远程分支或检查未登记容器。单目标不能与 `--all` 混用。命令行审批摘要涵盖平台版本和应用计划，Web API 使用接口返回的计划摘要。计划内容变化时应重新审核。

执行前再次核对配置、登记指纹和接管容器摘要。按静态应用、Compose 应用的顺序逐项提交，失败时停止后续操作，保留已完成组件。修改已登记应用的 ID、驱动、仓库、Compose 项目名或已安装平台的 root、Origin、监听端口需要单独迁移。停用已托管应用时保留条目并设置 `enabled: false`。停用的 Compose 应用切换版本时，Runner 创建或更新停止状态的容器，核对固定镜像与原数据卷，保持应用停用。

安装根目录中，`config/pagehub.env` 保存派生环境，`config/pagehub.yaml` 保存配置快照，`state/desired-config.sha256` 保存快照摘要。实际版本和状态以登记、`pagehub status` 及运维记录为准。

## 启停与排障

```bash
sudo pagehub start my-app
sudo pagehub stop my-app
sudo pagehub restart my-app
sudo pagehub logs my-app
sudo pagehub logs gateway
sudo pagehub logs updater
```

托管 Compose 使用 `<project>_<volume>` 卷，通过 `pagehub-ingress` 接入网关。构建后核对镜像的 `org.opencontainers.image.revision`。标签不符时在停写前终止更新。发行配置固定到实际镜像 ID。静态应用的 stop/start 禁用和恢复公开路由，停用时入口返回 503。

`status` 输出应用的 commit、镜像或资产摘要、容器、HTTP 健康和路由状态。平台运行状态要求 Manager、Runner 和 Social 三个 systemd 单元均处于 `active`，平台健康还需网关和门户 HTTP 检查成功。

`update --all` 和 `update self` 通过独立的 `pagehub-updater.service` 切换平台，控制面重启期间事务继续。审批绑定当前平台的 commit、工作区修改标记、目标 commit 和配置摘要。提交请求及最终切换前会持平台锁再次核对。若版本或配置变化，保留已完成的应用更新，重新生成计划后再更新平台。请求缺少当前版本摘要时需要重新审批。

CLI 和管理台按更新请求的 `request_id` 读取 `state/self-results/<request_id>.json`。兼容收据 `state/self-result.json` 仅在请求 ID 匹配时使用。可在 `state/operations/` 或管理台“任务与审计”核对提交进度、版本和备份路径。中断后先查看 `status` 和 `plan`。

## 备份、恢复与回滚

```bash
backup="$(sudo pagehub backup my-app)"
sudo pagehub backup verify my-app "$backup"
sudo pagehub restore my-app "$backup" --dry-run
# 以下为独立的实际维护操作，按需选择
sudo pagehub restore my-app "$backup"
sudo pagehub rollback my-app
sudo pagehub rollback self
```

托管 Compose 在停写后导出数据卷并在临时卷解包。收据记录卷名、镜像、版本、归档摘要和文件清单摘要。容器状态或卷归属不明时中止。独立备份结束后恢复原运行状态。升级前的备份验证通过后保持停写，直到切换完成。切换失败时尝试恢复原版本和卷内容。数据恢复失败时保持维护状态，核对备份和任务记录。

`restore --dry-run` 验证备份。实际恢复需要输入应用 ID 和 `RESTORE`，替换前会再次备份，恢复后比对文件清单。回滚会备份当前卷并切换前一发行版本，数据格式须与目标版本兼容。当前版本和回滚引用不参与清理。静态应用详见[备份与恢复](BACKUP_AND_RECOVERY.md)。

## 接管与卸载

```bash
sudo pagehub plan --adopt
sudo pagehub apply --adopt
```

接管前核对项目名和实际卷。原工程只能包含一个与配置相符的服务容器，使用该工程的本机具名卷，不能发布宿主端口或声明额外权限。暂停或重启中的容器需先恢复稳定。审批后若原容器消失或状态变化，重新生成计划。接管失败时尝试恢复原镜像、数据和启停状态，原版本源码未知时记录 `source_unknown`。

| 目的 | 命令 |
| --- | --- |
| 卸载应用并保留数据卷 | `sudo pagehub uninstall my-app` |
| 卸载并永久删除数据卷 | `sudo pagehub uninstall my-app --purge-data --backup "$backup"` |
| 预览平台卸载范围 | `sudo pagehub uninstall self --dry-run` |
| 卸载平台 | `sudo pagehub uninstall self` 或从源码目录执行 `sudo bash uninstall.sh` |

卸载应用会移除容器、路由与登记，并将对应配置的 `enabled` 设为 `false`。卸载开始后先核对登记指纹与托管类型，直至配置提交和文件或卷清理结束前禁止同一 ID 再次导入。默认保留数据卷、源码和备份，静态应用会清理发行文件。永久删除需要事先准备有效备份，并输入应用 ID 和实际卷名。**两种应用卸载方式只能选其一**，保留数据卸载后不会再有可供清理的托管登记。

平台卸载移除 systemd 单元、命令入口、网关和门户容器。应用容器、Docker 网络、持久卷、配置、备份和发行目录保留。共享入口会停止服务，重新运行 `install.sh` 可恢复平台。

## Web 管理与验证

```bash
# 服务端
sudo pagehub admin set-password
# 可选，在工作站转发独立的本机管理端，端口按实际配置替换
ssh -N -L 8091:127.0.0.1:8091 user@server
```

从 HTTPS 首页点击「项目管理」，或访问本机 `http://127.0.0.1:8091/admin/`。应用的“打开”按钮前往公开 Origin 和应用路径。维护操作要求管理员密码与目标 ID，更新平台使用 `self`。应用条目支持 `description` 和 `icon_path`，图标使用门户 `/assets/` 下的同源图片。已保存展示布局时，可在“编辑展示”中添加新应用或覆盖展示字段。操作接口和任务查询见 [API](API.md)。

按[容器集成步骤](TESTING.md#容器集成)准备独立 Docker Engine 和测试容器。在容器内运行 `/workspace/tests/integration/run.sh --managed-only` 可单独验证托管流程。实机验证项目见[发布验收](TESTING.md#发布验收)。
