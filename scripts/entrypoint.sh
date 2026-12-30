#!/usr/bin/env bash
# 由 pagehub.sh 或持平台锁的启动流程调用。两个入口共用回环网关。
source "$(dirname -- "${BASH_SOURCE[0]}")/lib/common.sh"
require_root
check_install_endpoints
mode_file="$PAGEHUB_ROOT/config/entrypoint"
secret="$PAGEHUB_ROOT/secrets/natfrp.env"
current=local
if [[ -f "$mode_file" ]]; then current="$(cat "$mode_file")"; fi
case "$current" in server|wsl|local) ;; *) die '入口状态无效，请核对 config/entrypoint' ;; esac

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
    [[ "$current" != wsl ]] || die '请先切换到 local 或 server，再更换隧道'
    log "请确认在 SakuraFrp 控制台已启用 HTTPS，隧道只连接 127.0.0.1:$PAGEHUB_GATEWAY_PORT"
    read -r -s -p 'SakuraFrp 访问密钥: ' token
    printf '\n'
    [[ "$token" =~ ^[a-zA-Z0-9_-]+$ && ${#token} -ge 8 && ${#token} -le 256 ]] || die '访问密钥格式无效'
    printf 'NATFRP_TARGET=%s\nNATFRP_TOKEN=%s\n' "$3" "$token" | replace_file "$secret"
    unset token
    log '已保存凭据，执行 pagehub mode wsl 启动'
    exit 0
    ;;
  status)
    [[ $# -le 1 ]] || die '用法: pagehub mode [status|server|wsl|local]'
    log "入口 $current · 公开网关 127.0.0.1:$PAGEHUB_GATEWAY_PORT · $PAGEHUB_PUBLIC_ORIGIN"
    if [[ "$current" != local ]]; then systemctl is-active "pagehub-$current.service"; fi
    exit 0
    ;;
  recover) target="$current" ;;
  server|wsl|local) target="$1" ;;
  *) die '用法: pagehub mode [status|server|wsl|local]' ;;
esac
[[ $# == 1 ]] || die '入口模式只接受一个参数'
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
    [[ -x /usr/local/bin/frpc ]] && /usr/local/bin/frpc -V 2>&1 | grep -qi sakura ||
      die '请安装 SakuraFrp 官方客户端 /usr/local/bin/frpc'
    # 只允许在显式切换时录入，开机恢复不得等待终端输入。
    if [[ "$1" == wsl && ! -e "$secret" && -t 0 ]]; then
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
  if [[ "$new_started" == true ]]; then systemctl stop "pagehub-$target.service" || log '请检查候选入口'; fi
  if [[ "$restore_current" == true ]]; then systemctl start "pagehub-$current.service" || log '原入口恢复失败，请检查日志'; fi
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
    systemctl is-active --quiet "$unit" || die "候选入口未就绪，请检查 pagehub logs $target"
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
for mode in wsl server; do
  if [[ "$target" == "$mode" ]]; then continue; fi
  # 只恢复切换时实际停用的原入口，避免在开机检查失败后重启同一候选。
  if [[ "$mode" == "$current" ]] && systemctl is-active --quiet "pagehub-$mode.service"; then
    restore_current=true
  fi
  systemctl stop "pagehub-$mode.service"
done
if [[ "$current" != "$target" ]]; then printf '%s\n' "$target" | replace_file "$mode_file"; fi
trap - EXIT
log "已选择 $target，应用和网关未重启。请从公网核验 $PAGEHUB_PUBLIC_ORIGIN/healthz"
