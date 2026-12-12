# 离线部署

## 选择发布包

[标签发布流程](../.github/workflows/release.yml)为 amd64 和 arm64 分别生成 `pagehub-版本-offline-架构.tar.gz`，并附上同名 `.sha256` 文件。离线包内有对应架构的三个 Go 程序、前端产物、网关与门户镜像、镜像映射和 `SHA256SUMS`。另有源码附件，安装时需要联网构建。

默认发布流程使用空应用登记表。私有应用、运行数据、持久卷、凭据和 Git 仓库缓存需要单独准备。声明式应用的首次源码获取、分支检查和更新仍依赖相应网络服务。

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

打包时会对比门户镜像内静态文件和本次前端构建产物，拒绝同一引用映射到不同版本。压缩包与摘要输出到 `dist/`。源码包和实际部署目录共用文件清单，排除本机 `.env`、根目录 `pagehub.yaml`、旧镜像归档及运行配置。构建输出仅按需单独加入。

## 验收范围

发布流程先上传草稿，随后从实际附件校验摘要、安装、执行 `restart.sh --check`、核对 HTTP 入口和门户首页内容，再执行 `pagehub doctor`。全部通过后公开发布。首次完全断网安装、应用数据迁移和整机重启仍需在目标环境验收，参见[开机恢复](STARTUP_AND_REBOOT.md)。
