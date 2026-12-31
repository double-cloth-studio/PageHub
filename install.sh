#!/usr/bin/env bash
set -Eeuo pipefail
if [[ "${1:-}" == --restore ]]; then
  exec bash "$(dirname -- "${BASH_SOURCE[0]}")/scripts/transfer.sh" "$@"
fi
source "$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)/scripts/lib/common.sh"
require_root
entry_mode=''
select_entry() {
  if [[ -n "$entry_mode" ]]; then bash "$PAGEHUB_ROOT/current/pagehub.sh" mode "$entry_mode"; fi
}
config_file=''
apply_options=()
while [[ $# -gt 0 ]]; do
  case "$1" in
    --mode)
      entry_mode="$(entrypoint_key "${2:-}")" || die '需要入口模式 local、server、tunnel 或 wsl'
      shift 2 ;;
    -c|--config) [[ $# -ge 2 ]] || die '需要配置文件路径'; config_file="$(realpath -- "$2")"; shift 2 ;;
    --approved-plan) [[ $# -ge 2 ]] || die '需要计划摘要'; apply_options+=(--approved-plan "$2"); shift 2 ;;
    --adopt) apply_options+=(--adopt); shift ;;
    *) die '用法: install.sh [--mode local|server|tunnel|wsl] [-c pagehub.yaml] [--approved-plan <摘要>] [--adopt]' ;;
  esac
done
if [[ -z "$config_file" && ${#apply_options[@]} -gt 0 ]]; then die '--approved-plan 和 --adopt 需要 --config'; fi
if [[ "$entry_mode" == wsl ]]; then check_tunnel_client; fi
if [[ -f "$PAGEHUB_SOURCE/offline.env" ]]; then
  set -a
  source "$PAGEHUB_SOURCE/offline.env"
  set +a
fi
if [[ -n "$config_file" ]]; then
  source "$PAGEHUB_SOURCE/scripts/bootstrap-config.sh"
fi
check_install_root
platform_lock
if [[ -n "$config_file" ]]; then
  [[ ! -L /etc/pagehub && ! -L /etc/pagehub/pagehub.yaml ]] || die '声明式配置目录和文件须为普通路径'
  install -d -m 0700 -o root -g root /etc/pagehub
  if [[ -f /etc/pagehub/pagehub.yaml ]]; then
    # 已有配置由 Runner 在审批并成功应用候选配置后原子替换。
    chown root:root /etc/pagehub/pagehub.yaml
    chmod 0600 /etc/pagehub/pagehub.yaml
  elif [[ ! -f "$PAGEHUB_ROOT/state/install-state.json" ]]; then
    # 首装保留配置，便于日记初始化中断后用 pagehub apply 继续。
    install -m 0600 -o root -g root "$config_file" /etc/pagehub/pagehub.yaml
  fi
fi
if [[ -f "$PAGEHUB_ROOT/state/install-state.json" ]]; then
  log '检测到已安装平台，保留配置与凭据并执行恢复'
  if [[ -n "$config_file" ]]; then
    export PAGEHUB_ADMIN_PORT=8091
    set -a
    source "$PAGEHUB_ROOT/config/pagehub.env"
    set +a
    runner desired validate -c "$config_file"
    export PAGEHUB_CONFIG_FILE=/etc/pagehub/pagehub.yaml
  fi
  bash "$PAGEHUB_ROOT/current/scripts/start-services.sh"
  flock -u 9
  if [[ -n "$config_file" ]]; then
    runner desired apply -c "$config_file" "${apply_options[@]}"
    flock 9
    if ! grep -q '^PAGEHUB_CONFIG_FILE=' "$PAGEHUB_ROOT/config/pagehub.env"; then
      (
        pending="$(mktemp "$PAGEHUB_ROOT/config/pagehub.env.pending-XXXXXXXX")"
        trap 'rm -f -- "$pending"' EXIT
        cat "$PAGEHUB_ROOT/config/pagehub.env" > "$pending"
        printf '\nPAGEHUB_CONFIG_FILE=/etc/pagehub/pagehub.yaml\n' >> "$pending"
        mv -fT -- "$pending" "$PAGEHUB_ROOT/config/pagehub.env"
      )
      systemctl restart pagehub-runner.service
    fi
  fi
  flock -u 9
  select_entry
  exit 0
fi
bash "$PAGEHUB_SOURCE/scripts/preflight.sh"
bash "$PAGEHUB_SOURCE/scripts/configure.sh"
source "$PAGEHUB_ROOT/config/pagehub.env"
bash "$PAGEHUB_SOURCE/scripts/build.sh"
bash "$PAGEHUB_SOURCE/scripts/deploy.sh"
bash "$PAGEHUB_ROOT/current/scripts/enable-autostart.sh"
bash "$PAGEHUB_ROOT/current/scripts/start-services.sh"
bash "$PAGEHUB_ROOT/current/scripts/import-bundled-apps.sh"
bash "$PAGEHUB_ROOT/current/scripts/healthcheck.sh"
date -u +%FT%TZ > "$PAGEHUB_ROOT/current/.pagehub-verified"
printf '{"version":"%s","installed_at":"%s","root":"%s"}\n' "$(tr -d '\r\n' < "$PAGEHUB_ROOT/current/VERSION")" "$(date -u +%FT%TZ)" "$PAGEHUB_ROOT" > "$PAGEHUB_ROOT/state/install-state.json.pending"
mv -f "$PAGEHUB_ROOT/state/install-state.json.pending" "$PAGEHUB_ROOT/state/install-state.json"
rm -f -- "$PAGEHUB_ROOT/state/uninstalled.json"
flock -u 9
systemctl start pagehub.service
if [[ -n "$config_file" ]]; then runner desired apply -c "$config_file" "${apply_options[@]}"; fi
select_entry
log "安装完成，管理员 Token 保存在 secrets/admin.token，请通过 SSH 转发 $PAGEHUB_ADMIN_PORT 端口访问 /admin/"
