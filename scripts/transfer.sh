#!/usr/bin/env bash
# 只在空白目标恢复，同机更新仍使用已有应用与平台事务。
set -Eeuo pipefail
source "$(dirname -- "${BASH_SOURCE[0]}")/lib/common.sh"
source "$PAGEHUB_SOURCE/scripts/lib/release.sh"
require_root
if [[ "${1:-}" == export ]]; then
  [[ $# == 2 ]] || die '用法: pagehub export <新文件.tar>'
  require_install
  platform_lock
  if [[ -n "${PAGEHUB_CONFIG_FILE:-}" ]]; then runner desired validate; fi
  [[ -d "$PAGEHUB_ROOT/state/portal" && -d "$PAGEHUB_ROOT/state/offline" ]] || die '缺少门户或审核目录'
  [[ -s "$PAGEHUB_ROOT/state/social/messages.db" ]] || die '缺少弹幕数据库'
  python3 -B "$PAGEHUB_ROOT/current/scripts/transfer.py" export "$2"
  exit 0
fi
[[ "${1:-}" == --restore && ( $# == 4 || $# == 6 ) && "$3" == --sha256 ]] ||
  die '用法: install.sh --restore <迁移包.tar> --sha256 <可信摘要> [--mode local|server|tunnel|wsl]'
mode=local
if [[ $# == 6 ]]; then
  [[ "$5" == --mode ]] && mode="$(entrypoint_key "$6")" || die '入口模式无效'
fi
exec 8>/run/lock/pagehub-transfer.lock
flock -n 8 || die '另一恢复任务正在执行'
for file in /etc/pagehub/pagehub.yaml /usr/local/bin/pagehub /etc/systemd/system/pagehub*.service; do
  [[ ! -e "$file" && ! -L "$file" ]] || die "目标机已有安装文件 $file，请使用空白环境"
done
[[ ! -L /etc/pagehub ]] || die '拒绝使用链接形式的配置目录'
stage="$(mktemp -d)"
trap 'rm -rf -- "$stage"' EXIT
destination="$(python3 -B "$PAGEHUB_SOURCE/scripts/transfer.py" unpack "$2" "$4" "$stage")"
[[ "$(realpath -m -- "$destination")" == "$destination" && ! -e "$destination" ]] ||
  die '目标安装目录已存在或路径不安全，请使用空白目标机'
# 受信任的迁移包与完整安装介质有同等权限，必须先核验独立取得的摘要。
unset PAGEHUB_CONFIG_FILE
set -a
source "$stage/config/pagehub.env"
set +a
check_install_root
[[ "$destination" == "$PAGEHUB_ROOT" ]] || die '迁移环境与安装目录不匹配'
if [[ -n "${PAGEHUB_CONFIG_FILE:-}" ]]; then
  [[ "$PAGEHUB_CONFIG_FILE" == /etc/pagehub/pagehub.yaml && -s "$stage/desired.yaml" ]] || die '正式配置缺失'
  "$stage/current/bin/pagehub-runner" desired bootstrap-env -c "$stage/desired.yaml" >/dev/null
fi
if [[ "$mode" == wsl ]]; then
  check_tunnel_client
  [[ -s "$stage/secrets/natfrp.env" || -t 0 ]] ||
    die '请先准备 SakuraFrp 凭据，或用 local 恢复后再配置入口'
fi
if [[ "$mode" != local && "$PAGEHUB_PUBLIC_ORIGIN" != https://* ]]; then die '托管入口需要 HTTPS'; fi
python3 -B "$PAGEHUB_SOURCE/scripts/transfer.py" check "$stage"
bash "$PAGEHUB_SOURCE/scripts/preflight.sh"
platform_lock
[[ -z "$(find "$destination" -mindepth 1 ! -path "$destination/state" ! -path "$destination/state/platform.lock" -print -quit)" ]] ||
  die '目标安装目录已被占用'
log '载入已核验的镜像与数据卷。中断时请保留目标现场和原迁移包'
python3 -B "$PAGEHUB_SOURCE/scripts/transfer.py" load "$stage"
release="$destination/releases/restored-$(date -u +%Y%m%dT%H%M%S)-$$"
mkdir -p "$release"
cp -a "$stage/current/." "$release/"
cp -a "$stage/config" "$stage/secrets" "$destination/"
cp -a "$stage/state/." "$destination/state/"
for private in "$destination/state/https" "$destination/secrets/https"; do
  if [[ -d "$private" ]]; then
    find "$private" -type d -exec chmod 0700 {} +
    find "$private" -type f -exec chmod 0600 {} +
  fi
done
if [[ -d "$stage/apps" ]]; then cp -a "$stage/apps" "$destination/"; fi
# 不继承原机对外监听状态，先从回环入口完成验收。
rm -f -- "$destination/config/entrypoint"
if [[ -f "$stage/desired.yaml" ]]; then
  install -d -m 0700 /etc/pagehub
  install -m 0600 "$stage/desired.yaml" /etc/pagehub/pagehub.yaml
fi
bash "$PAGEHUB_SOURCE/scripts/configure.sh"
chown -R root:pagehub "$release" "$destination/config" "$destination/secrets" "$destination/state/offline"
chown -R pagehub:pagehub "$destination/state/portal"
install -o pagehub-social -g pagehub -m 0600 "$stage/messages.db" "$destination/state/social/messages.db"
install -d -m 0755 "$destination/gateway/public" /run/pagehub-public
install -d -m 0755 -o pagehub-social -g pagehub /run/pagehub-social
set_current_release "$release"
export PAGEHUB_SOURCE="$destination/current"
if [[ -n "${PAGEHUB_CONFIG_FILE:-}" ]]; then runner desired validate; fi
docker network create pagehub-ingress >/dev/null
runner gateway reload
bash "$PAGEHUB_SOURCE/scripts/enable-autostart.sh"
bash "$PAGEHUB_SOURCE/scripts/start-services.sh"
flock -u 9
systemctl start pagehub.service
if [[ "$mode" != local ]]; then bash "$PAGEHUB_SOURCE/pagehub.sh" mode "$mode"; fi
log "迁移完成，当前入口 $(entrypoint_label "$mode")，请核对 pagehub status 和公网域名"
