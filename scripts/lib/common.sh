#!/usr/bin/env bash
set -Eeuo pipefail
umask 027

PAGEHUB_SOURCE="${PAGEHUB_SOURCE:-$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/../.." && pwd)}"
PAGEHUB_ROOT="${PAGEHUB_ROOT:-/srv/pagehub}"
check_install_root() {
  [[ "$PAGEHUB_ROOT" =~ ^/[a-zA-Z0-9/_-]+$ && ! "$PAGEHUB_ROOT" =~ ^/+$ && ! "$PAGEHUB_ROOT" -ef / ]] ||
    { echo 'PAGEHUB_ROOT 必须是安全的 Linux 绝对目录' >&2; exit 1; }
}
check_install_root
if [[ -f "$PAGEHUB_ROOT/config/pagehub.env" ]]; then
  set -a
  source "$PAGEHUB_ROOT/config/pagehub.env"
  set +a
  check_install_root
fi
export PAGEHUB_ROOT PAGEHUB_SOURCE
export PAGEHUB_GATEWAY_PORT="${PAGEHUB_GATEWAY_PORT:-8080}"
export PAGEHUB_ADMIN_PORT="${PAGEHUB_ADMIN_PORT:-8091}"
export PAGEHUB_OFFLINE="${PAGEHUB_OFFLINE:-false}"
export PAGEHUB_DEV_IMAGES="${PAGEHUB_DEV_IMAGES:-false}"
export PAGEHUB_CADDY_IMAGE="${PAGEHUB_CADDY_IMAGE:-caddy:2.10.2-alpine}"
export PAGEHUB_PORTAL_IMAGE="${PAGEHUB_PORTAL_IMAGE:-pagehub-portal:0.1.0}"

log() { printf '[PageHub] %s\n' "$*"; }
die() { printf '[PageHub] %s\n' "$*" >&2; exit 1; }
# Linux 和 WSL 2 复用同一 frpc。磁盘、服务名及传给旧发行版的参数沿用 wsl，允许原地回滚。
entrypoint_key() {
  case "$1" in
    server|local) printf '%s\n' "$1" ;;
    tunnel|wsl) printf 'wsl\n' ;;
    *) return 1 ;;
  esac
}
entrypoint_label() {
  if [[ "$1" == wsl ]]; then printf 'tunnel\n'; else printf '%s\n' "$1"; fi
}
check_tunnel_client() {
  [[ -x /usr/local/bin/frpc ]] && /usr/local/bin/frpc -V 2>&1 | grep -qi sakura ||
    die '请安装 SakuraFrp 官方客户端 /usr/local/bin/frpc'
}
check_install_endpoints() {
  local port origin_pattern='^https?://([a-zA-Z0-9.-]+|\[([a-fA-F0-9:.]+)\])(:0*([1-9][0-9]{0,4}))?$'
  for port in "$PAGEHUB_GATEWAY_PORT" "$PAGEHUB_ADMIN_PORT"; do
    [[ "$port" =~ ^[1-9][0-9]{3,4}$ && "$port" -ge 1024 && "$port" -le 65535 ]] || die '网关和管理端口必须为 1024..65535 的十进制整数'
  done
  [[ "$PAGEHUB_GATEWAY_PORT" != "$PAGEHUB_ADMIN_PORT" ]] || die '网关和管理端口不能相同'
  [[ "${PAGEHUB_PUBLIC_ORIGIN:-http://localhost:$PAGEHUB_GATEWAY_PORT}" =~ $origin_pattern ]] || die 'PAGEHUB_PUBLIC_ORIGIN 应为完整 HTTP(S) Origin'
  port="${BASH_REMATCH[4]:-}"
  if [[ -n "${BASH_REMATCH[2]:-}" ]]; then
    python3 -c 'import ipaddress, sys; ipaddress.IPv6Address(sys.argv[1])' "${BASH_REMATCH[2]}" 2>/dev/null || die '公开入口 IPv6 地址无效'
  fi
  [[ -z "$port" ]] || ((10#$port <= 65535)) || die '公开入口端口无效'
}
require_root() { [[ $EUID == 0 ]] || die '请使用 sudo bash 执行此命令'; }
# 只在平台锁内初始化。临时文件在同一目录，避免中断后留下空配置或半份凭据。
write_initial_file() (
  local target="$1" mode="$2" pending
  pending="$(mktemp "$target.pending-XXXXXXXX")"
  trap 'rm -f -- "$pending"' EXIT
  cat > "$pending"
  [[ -s "$pending" ]] || die '拒绝提交空配置'
  chown root:pagehub "$pending"
  chmod "$mode" "$pending"
  ln -T -- "$pending" "$target"
)
require_install() { [[ -f "$PAGEHUB_ROOT/state/install-state.json" ]] || die '安装状态缺失，请先执行 install.sh'; }
platform_lock() { mkdir -p "$PAGEHUB_ROOT/state"; exec 9>"$PAGEHUB_ROOT/state/platform.lock"; flock -n 9 || die '已有安装或恢复任务运行中'; }
go_builder() {
  local destination="$1" version
  shift
  version="$(bash "$PAGEHUB_SOURCE/scripts/go-version.sh")"
  docker run --rm -v "$PAGEHUB_SOURCE/backend:/src:ro" -v "$destination:/out" -w /src \
    -e CGO_ENABLED=0 -e GOTOOLCHAIN=local "golang:$version-alpine" "$@"
}
runner() (
  if [[ -f "$PAGEHUB_ROOT/current/runtime.env" ]]; then set -a; source "$PAGEHUB_ROOT/current/runtime.env"; set +a; fi
  "$PAGEHUB_ROOT/current/bin/pagehub-runner" "$@"
)
platform_compose() (
  if [[ -f "$PAGEHUB_ROOT/current/runtime.env" ]]; then set -a; source "$PAGEHUB_ROOT/current/runtime.env"; set +a; fi
  docker compose --project-name "pagehub-$1" --env-file "$PAGEHUB_ROOT/config/pagehub.env" -f "$PAGEHUB_ROOT/current/infrastructure/$1/compose.yaml" "${@:2}"
)
trap 'printf "[PageHub] 执行失败，行号 %s。请运行 pagehub.sh doctor 查看状态。\n" "$LINENO" >&2' ERR
