#!/usr/bin/env bash
# 由 pagehub.sh 或持平台锁的启动流程调用。两个入口共用回环网关。
source "$(dirname -- "${BASH_SOURCE[0]}")/lib/common.sh"
require_root
check_install_endpoints
mode_file="$PAGEHUB_ROOT/config/entrypoint"
secret="$PAGEHUB_ROOT/secrets/natfrp.env"
current=local
if [[ -f "$mode_file" ]]; then
  current="$(entrypoint_key "$(cat "$mode_file")")" || die '入口状态无效，请核对 config/entrypoint'
fi
usage='用法: pagehub mode [status|server|tunnel|wsl|local] 或 pagehub mode prepare <server|tunnel|wsl>'
prepare=false

replace_file() (
  local temp
  temp="$(mktemp "$1.pending-XXXXXXXX")"
  trap 'rm -f -- "$temp"' EXIT
  cat > "$temp"
  [[ -s "$temp" ]] || die '拒绝空入口配置'
  mv -fT -- "$temp" "$1"
)

case "${1:-status}" in
  configure)
    [[ $# == 3 && "$2" == set && "$3" =~ ^[1-9][0-9]{0,18}$ ]] || die '用法: pagehub tunnel set <单条隧道 ID>'
    # 预切换期间旧入口仍为持久模式，不能只根据模式文件判定隧道已停。
    [[ "$current" != wsl ]] || die '请先切换到 local 或 server，再更换隧道'
    case "$(systemctl show --property=ActiveState --value pagehub-wsl.service)" in
      inactive|failed) ;;
      *) die '隧道尚未停止，请先执行 pagehub mode server 或 pagehub mode local' ;;
    esac
    log "请确认在 SakuraFrp 控制台已启用 HTTPS，隧道只连接 127.0.0.1:$PAGEHUB_GATEWAY_PORT"
    read -r -s -p 'SakuraFrp 访问密钥: ' token
    printf '\n'
    [[ "$token" =~ ^[a-zA-Z0-9_-]+$ && ${#token} -ge 8 && ${#token} -le 256 ]] || die '访问密钥格式无效'
    printf 'NATFRP_TARGET=%s\nNATFRP_TOKEN=%s\n' "$3" "$token" | replace_file "$secret"
    unset token
    log '已保存凭据，执行 pagehub mode tunnel 启动'
    exit 0
    ;;
  status)
    [[ $# -le 1 ]] || die "$usage"
    log "入口 $(entrypoint_label "$current") · 公开网关 127.0.0.1:$PAGEHUB_GATEWAY_PORT · $PAGEHUB_PUBLIC_ORIGIN"
    for mode in server wsl; do
      if [[ "$mode" != "$current" ]] && systemctl is-active --quiet "pagehub-$mode.service"; then
        log "另有 $(entrypoint_label "$mode") 正在运行，尚未设为开机入口"
      fi
    done
    if [[ "$current" != local ]]; then systemctl is-active "pagehub-$current.service"; fi
    exit 0
    ;;
  recover) [[ $# == 1 ]] || die "$usage"; target="$current" ;;
  prepare)
    [[ $# == 2 ]] && target="$(entrypoint_key "$2")" || die "$usage"
    [[ "$current" != local && "$target" != local && "$target" != "$current" ]] ||
      die '预切换仅适用于 server 与 tunnel 之间，请指定另一公网入口'
    systemctl is-active --quiet "pagehub-$current.service" || die '当前入口未运行，请直接选择目标模式'
    prepare=true
    ;;
  *) [[ $# == 1 ]] && target="$(entrypoint_key "$1")" || die "$usage" ;;
esac
label="$(entrypoint_label "$target")"
if [[ "$target" != local ]]; then
  [[ "$PAGEHUB_PUBLIC_ORIGIN" == https://* ]] || die '托管入口要求 HTTPS public_origin'
  curl -fsS --max-time 5 "http://127.0.0.1:$PAGEHUB_GATEWAY_PORT/healthz" >/dev/null || die '本机网关未就绪'
fi
case "$target" in
  server)
    authority="${PAGEHUB_PUBLIC_ORIGIN#https://}"
    [[ "$authority" =~ ^[A-Za-z0-9.-]+(:[0-9]+)?$ ]] || die '自动 HTTPS 需要域名'
    port=443
    if [[ "$authority" == *:* ]]; then port="${authority##*:}"; fi
    port=$((10#$port))
    [[ "$port" != "$PAGEHUB_ADMIN_PORT" && "$port" != "$PAGEHUB_GATEWAY_PORT" && "$port" != 80 ]] || die 'HTTPS 端口冲突'
    install -d -m 0700 "$PAGEHUB_ROOT/state/https"
    ;;
  wsl)
    check_tunnel_client
    # 只允许在显式切换时录入，开机恢复不得等待终端输入。
    if [[ "$1" != recover && ! -e "$secret" && -t 0 ]]; then
      read -r -p 'SakuraFrp 隧道 ID: ' tunnel
      bash "$0" configure set "$tunnel"
    fi
    [[ -s "$secret" && ! -L "$secret" && "$(stat -c '%u:%a' "$secret")" == 0:600 ]] ||
      die '请执行 pagehub tunnel set <隧道 ID>，凭据须为 root:0600'
    ;;
esac

# 先启动候选入口。验证失败时保留旧入口及其持久设置。
new_started=false
restore_current=false
rollback_entry() {
  local result=$?
  trap - EXIT
  if [[ "$restore_current" == true ]]; then systemctl start "pagehub-$current.service" || log '原入口恢复失败，请检查日志'; fi
  if [[ "$new_started" == true ]]; then systemctl stop "pagehub-$target.service" || log '请检查候选入口'; fi
  exit "$result"
}
trap rollback_entry EXIT
if [[ "$target" != local ]]; then
  unit="pagehub-$target.service"
  if ! systemctl is-active --quiet "$unit"; then
    if [[ "$target" == server && -n "$(ss -H -ltn "sport = :$port")" ]]; then
      die "HTTPS 端口 $port 已被占用"
    fi
    new_started=true
    systemctl start "$unit"
    sleep 2
    systemctl is-active --quiet "$unit" || die "候选入口未就绪，请检查 pagehub logs $label"
  fi
  if [[ "$target" == server ]]; then
    # 证书签发可能要等 DNS 切换，先确认本机已监听，再撤下旧入口。
    for attempt in {1..8}; do
      if [[ -n "$(ss -H -ltn "sport = :$port")" ]]; then break; fi
      sleep 1
    done
    [[ -n "$(ss -H -ltn "sport = :$port")" ]] && systemctl is-active --quiet "$unit" ||
      die "HTTPS 入口未监听 $port，请检查 pagehub logs server"
  fi
fi
# 先让两个入口并行，给外部 DNS、证书与隧道验收留出时间。重选任一模式才撤下另一个入口。
if [[ "$prepare" == true ]]; then
  trap - EXIT
  log "已启动 $label，保留原入口 $(entrypoint_label "$current")。请从公网核验新入口 $PAGEHUB_PUBLIC_ORIGIN/healthz"
  log "确认后执行 pagehub mode $label，取消则执行 pagehub mode $(entrypoint_label "$current")"
  exit 0
fi
for mode in wsl server; do
  if [[ "$target" == "$mode" ]]; then continue; fi
  # 只恢复切换时实际停用的原入口，避免在开机检查失败后重启同一候选。
  if [[ "$mode" == "$current" ]] && systemctl is-active --quiet "pagehub-$mode.service"; then
    restore_current=true
  fi
  systemctl stop "pagehub-$mode.service"
done
# 停用旧服务可能耗时，避免把期间退出的候选入口保存为开机选择。
if [[ "$target" != local ]]; then
  systemctl is-active --quiet "$unit" || die "切换期间 $label 已退出，请检查 pagehub logs $label"
fi
if [[ "$current" != "$target" ]]; then printf '%s\n' "$target" | replace_file "$mode_file"; fi
trap - EXIT
if [[ "$target" == local ]]; then
  log '已停用托管公网入口，应用和本机网关未重启'
else
  log "已选择 $label，应用和网关未重启。请从公网核验 $PAGEHUB_PUBLIC_ORIGIN/healthz"
fi
