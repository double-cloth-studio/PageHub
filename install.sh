#!/usr/bin/env bash
set -Eeuo pipefail
if [[ "${1:-}" == --restore ]]; then
  exec bash "$(dirname -- "${BASH_SOURCE[0]}")/scripts/transfer.sh" "$@"
fi
source "$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)/scripts/lib/common.sh"
require_root
entry_mode=''
cert_method=''
select_entry() {
  if [[ -n "$cert_method" ]]; then
    bash "$PAGEHUB_ROOT/current/pagehub.sh" cert setup "$cert_method"
  fi
  if [[ -n "$entry_mode" ]]; then bash "$PAGEHUB_ROOT/current/pagehub.sh" mode "$entry_mode"; fi
}
config_file=''
apply_options=()
while [[ $# -gt 0 ]]; do
  case "$1" in
    --cert)
      case "${2:-}" in
        auto|sakura|alidns|tencentcloud|cloudflare) cert_method="$2"; shift 2 ;;
        *) die '证书选项: --cert auto|sakura|alidns|tencentcloud|cloudflare' ;;
      esac ;;
    --mode)
      entry_mode="$(entrypoint_key "${2:-}")" || die '需要入口模式 local、server、tunnel 或 wsl'
      shift 2 ;;
    -c|--config) [[ $# -ge 2 ]] || die '需要配置文件路径'; config_file="$(realpath -- "$2")"; shift 2 ;;
    --approved-plan) [[ $# -ge 2 ]] || die '需要计划摘要'; apply_options+=(--approved-plan "$2"); shift 2 ;;
    --adopt) apply_options+=(--adopt); shift ;;
    *) die '用法: install.sh [--mode local|server|tunnel|wsl] [--cert auto|sakura|alidns|tencentcloud|cloudflare] [-c pagehub.yaml] [--approved-plan <摘要>] [--adopt]' ;;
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
if [[ -z "$cert_method" ]]; then
  case "$entry_mode" in
    server)
      log '推荐 Caddy 自动 HTTPS，需公网 80 或 443 可达。仅开放非标准端口且有域名时请使用 DNS-01。'
      if [[ -t 0 && "$PAGEHUB_PUBLIC_ORIGIN" =~ ^https://[a-zA-Z0-9.-]+\.[a-zA-Z][a-zA-Z0-9-]*:[0-9]+$ && "$PAGEHUB_PUBLIC_ORIGIN" != *:443 ]]; then
        read -r -p '仅高端口可达请选择 alidns / tencentcloud / cloudflare，验证端口可达时回车使用自动 HTTPS: ' cert_method
      fi ;;
    wsl)
      if [[ "${PAGEHUB_PUBLIC_ORIGIN#https://}" == *.nyat.app || "${PAGEHUB_PUBLIC_ORIGIN#https://}" == *.nyat.app:* ]]; then
        log '推荐 SakuraFrp 子域绑定与官方托管证书。'
      elif [[ -t 0 ]]; then
        log '自有域名推荐 DNS-01，需先确认 TCP 原样转发至本机 HTTPS 端口。'
        read -r -p '选择 alidns / tencentcloud / cloudflare，回车保留 frpc 托管: ' cert_method
      fi ;;
    *) log '本机模式保留 HTTP 网关，HTTPS 由外部代理管理。' ;;
  esac
fi
select_entry
log '安装完成。请在部署主机运行 sudo pagehub admin set-password 设置密码，然后从首页右上角的「项目管理」登录。'
