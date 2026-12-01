# 离线部署

普通源码发布包通过联网工具链构建，依赖 npm、Go 和镜像仓库。

完整离线产物需要在目标架构的联网 Linux 构建机执行 `scripts/build.sh`，准备平台镜像与全部启用应用的镜像，再执行 `scripts/package-release.sh offline`。打包程序收集已登记应用冻结运行配置中的镜像、平台镜像、目标架构二进制与前端产物，生成 SHA256SUMS。

```bash
sudo bash scripts/build.sh
sudo bash scripts/package-release.sh offline
```

离线目标需预装 Docker、Compose、systemd 和基础命令。解压后加载包附带参数再执行原始安装入口。

```bash
set -a
source offline.env
set +a
sudo -E bash install.sh
```

打包时会核对门户镜像中的静态文件与本次构建的前端产物。离线安装和平台更新先核对包内 SHA256SUMS，加载镜像，再通过包内固定的镜像 ID 部署网关和门户。部署时安装应用的原始镜像引用到实际镜像 ID 的映射。构建型 Compose 必须预先在构建机导入，启用的每个内置包须与构建机登记摘要一致。

当前自动 Release 生成源码包及目标架构二进制包。完整离线包由受控构建机按实际应用清单生成，仍须在对应架构无外网环境验收。

## Release 自动验收

标签流水线分别在原生 amd64 和 arm64 Runner 打包二进制、前端产物、平台镜像、镜像清单及内部 SHA256SUMS，同时生成源码附件。安装器自动读取 offline.env。目标机需要已有 Docker、Compose、systemd、Python 3.11 及基础 Linux 工具。

附件先上传草稿 Release，独立验收任务下载实际附件、验证摘要并执行安装、重启检查与 HTTP 探测。源码附件也执行安装测试。全部成功后公开 Release，失败保留草稿。
