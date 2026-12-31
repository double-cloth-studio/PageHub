# 离线部署

## 选择发布包

[标签发布流程](../.github/workflows/release.yml)为 amd64 和 arm64 分别生成 `pagehub-版本-offline-架构.tar.gz`，并附上同名 `.sha256` 文件。离线包内有对应架构的三个 Go 程序、前端产物、网关与门户镜像、镜像映射和 `SHA256SUMS`。源码附件名为 `pagehub-版本-source-amd64.tar.gz`，安装时在目标主机联网构建。

默认发布流程使用空应用登记表。私有应用、运行数据、持久卷、凭据和 Git 仓库缓存需要单独准备。声明式应用的首次源码获取、分支检查和更新仍依赖相应网络服务。

HTTPS 入口另含按 [go.mod](../infrastructure/https/go.mod) 和 go.sum 固定依赖的 `bin/pagehub-caddy`。在现有固定的 Caddy 镜像里只读挂载该二进制，离线启动不编译或下载插件。网关和门户不加载 DNS 模块。自动签发和续期仍需连接 CA 与 DNS 服务，完全断网请预先导入受信任证书或使用本地 HTTP。回滚前核对目标版本是否支持当前证书策略。

## 在目标主机安装

预先准备[主机运行依赖](DEPLOYMENT.md)，包括 Docker 与 Compose。使用可信发布渠道，并将目标架构的一个离线包和对应的摘要文件放在同一个空目录内。在该目录执行以下命令。

```bash
sha256sum -c pagehub-*-offline-*.tar.gz.sha256
mkdir pagehub-install
tar -xzf pagehub-*-offline-*.tar.gz -C pagehub-install
cd pagehub-install
sha256sum -c SHA256SUMS
sudo PAGEHUB_PUBLIC_ORIGIN=https://portal.example.org bash install.sh
sudo pagehub doctor
sudo bash /srv/pagehub/current/restart.sh --check
```

如校验失败，应停止安装并重新获取发布包。请将示例 Origin 换成真实公开地址。安装器自动读取包内的 `offline.env`，构建步骤复核文件摘要并执行 `docker load`。部署使用固定镜像 ID，将原始引用映射写入安装目录的 `config/offline-images.json`。离线平台升级时同样先校验新包，再按[平台升级](DEPLOYMENT.md)指向其解压目录。

## 制作带应用的离线包

在与目标架构一致的联网 Linux 构建机上，准备已登记并验证过的应用及其本地镜像。使用独立构建环境，打包脚本会收集登记表中所有非静态、非外部应用的运行镜像。核对待分发内容及其授权，确保 `apps/bundled/` 中只有应交付的包。启用的内置应用必须与 `config/policies/bundled-apps.json` 中的 ID 和摘要匹配。

```bash
# 在已审核的源码根目录运行，默认读取 /srv/pagehub/config/apps.yaml
sudo bash scripts/build.sh
sudo bash scripts/package-release.sh offline
```

打包时核对门户镜像内的静态文件与待分发的前端产物，拒绝将同一镜像引用映射到不同版本。压缩包与摘要在临时目录生成后移入 `dist/`。源码包和实际部署目录共用[文件清单](../scripts/lib/release.sh)，不复制根目录的镜像归档和运行配置，按文件名排除本机 `.env`、根目录 `pagehub.yaml`、`.npmrc`、`.netrc`、`.git-credentials`、`.ssh` 和常见私钥、证书容器文件。请从干净的源码目录打包，分发前检查其他文件名下的凭据、内置应用包和构建产物中的敏感内容。

## 验收范围

发布流程先上传草稿，随后从实际附件校验摘要、安装、执行 `restart.sh --check`、核对 HTTP 入口和门户首页内容，再执行 `pagehub doctor`。全部通过后公开发布。在目标环境另行验证断网安装、应用数据迁移和[整机重启](STARTUP_AND_REBOOT.md#整机验收)。
