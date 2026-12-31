#!/usr/bin/env bash
# 用临时文件模拟两个独立的入口服务，所有调用均在解包副本中进行。
set -Eeuo pipefail
work="$(mktemp -d /tmp/pagehub-mode-XXXXXXXX)"
trap 'rm -rf -- "$work"' EXIT
export PAGEHUB_ROOT="$work/root" PAGEHUB_PUBLIC_ORIGIN=https://portal.example.org
mkdir -p "$PAGEHUB_ROOT"/{config,secrets,state,current/scripts/lib}
touch "$PAGEHUB_ROOT/state/install-state.json"
export PAGEHUB_SOURCE="$PAGEHUB_ROOT/current"
cp pagehub.sh install.sh "$PAGEHUB_SOURCE/"
cp scripts/cert.sh "$PAGEHUB_SOURCE/scripts/"
touch "$PAGEHUB_SOURCE/scripts/start-services.sh"
for script in scripts/lib/common.sh scripts/entrypoint.sh; do
  sed "s|/usr/local/bin/frpc|$work/frpc|g" "$script" > "$PAGEHUB_SOURCE/$script"
done
printf '#!/usr/bin/env bash\necho sakura-test\n' > "$work/frpc"
chmod +x "$work/frpc"
cat >> "$PAGEHUB_SOURCE/scripts/lib/common.sh" <<'SH'
require_root() { :; }
curl() { [[ "${FAIL_GATEWAY:-}" != yes && "$*" == *'127.0.0.1:8080/healthz'* ]]; }
sleep() { :; }
ss() {
  if [[ "$*" == *'sport = :443' && ( "${PORT_TAKEN:-}" == yes || ( -f "$PAGEHUB_ROOT/state/pagehub-server.service" && "${NO_LISTEN:-}" != yes ) ) ]]; then
    echo 'LISTEN'
  fi
}
stat() { echo 0:600; }
install() { mkdir -p "${!#}"; }
journalctl() { echo "$*"; }
runner() {
  case "$1 $2" in
    'cert target')
      if [[ "$3" == local ]]; then echo "${LOCAL_TLS:-external}"
      elif [[ "$3" == wsl && -z "${PASSTHROUGH:-}" ]]; then echo sakura
      else echo "${PASSTHROUGH:-auto}"; fi ;;
    'cert render')
      echo "$*" >> "$PAGEHUB_ROOT/state/actions"
      [[ "${FAIL_RENDER:-}" != "$3" ]] || return 1
      echo "$3" > "$PAGEHUB_ROOT/state/binding" ;;
    'cert binding')
      if grep -qx server "$PAGEHUB_ROOT/state/binding"; then echo true; else echo false; fi ;;
    *) echo "$*" ;;
  esac
}
mv() {
  if [[ "${FAIL_SAVE:-}" == yes && "${!#}" == "$PAGEHUB_ROOT/config/entrypoint" ]]; then return 1; fi
  command mv "$@"
}
systemctl() {
  local name="${!#}" state
  state="$PAGEHUB_ROOT/state/$name"
  [[ "$name" == pagehub-server.service || "$name" == pagehub-wsl.service ]] || exit 1
  echo "$*" >> "$PAGEHUB_ROOT/state/actions"
  case "$1" in
    start) [[ "${FAIL_START:-}" == "$name" ]] || touch "$state" ;;
    stop)
      rm -f "$state"
      if [[ "${DROP_TUNNEL:-}" == yes && "$name" == pagehub-server.service ]]; then
        rm -f "$PAGEHUB_ROOT/state/pagehub-wsl.service"
      fi
      [[ "${FAIL_STOP:-}" != "$name" ]]
      ;;
    is-active) [[ -f "$state" ]] ;;
    show) if [[ -f "$state" ]]; then echo active; else echo "${TUNNEL_STATE:-inactive}"; fi ;;
    *) exit 1 ;;
  esac
}
SH
cli() { bash "$PAGEHUB_SOURCE/pagehub.sh" "$@"; }
change() { cli mode "$@"; }
recover() { bash "$PAGEHUB_SOURCE/scripts/entrypoint.sh" recover; }
mode_file="$PAGEHUB_ROOT/config/entrypoint"
server="$PAGEHUB_ROOT/state/pagehub-server.service"
tunnel="$PAGEHUB_ROOT/state/pagehub-wsl.service"
secret="$PAGEHUB_ROOT/secrets/natfrp.env"
if change prepare tunnel 2>/dev/null; then exit 1; fi
change server
[[ "$(cat "$mode_file")" == server ]]
if change tunnel </dev/null 2>/dev/null; then exit 1; fi
if cli tunnel set 1,2 <<< 'fake-token' 2>/dev/null; then exit 1; fi
if TUNNEL_STATE=activating cli tunnel set 12345 <<< 'fake-token' 2>/dev/null; then exit 1; fi
cli tunnel set 12345 <<< 'fake-token' > "$work/out"
if grep -q 'fake-token' "$work/out"; then exit 1; fi
grep -qx 'NATFRP_TARGET=12345' "$secret"
if FAIL_START=pagehub-wsl.service change tunnel 2>/dev/null; then exit 1; fi
if FAIL_GATEWAY=yes change tunnel 2>/dev/null; then exit 1; fi
if DROP_TUNNEL=yes change tunnel 2>/dev/null; then exit 1; fi
[[ "$(cat "$mode_file")" == server && -f "$server" && ! -e "$tunnel" ]]
if FAIL_SAVE=yes change tunnel 2>/dev/null; then exit 1; fi
[[ "$(cat "$mode_file")" == server && -f "$server" && ! -e "$tunnel" ]]
change tunnel
[[ "$(cat "$mode_file")" == wsl && -f "$tunnel" && ! -f "$server" ]]
cli mode status | grep '入口 tunnel'
[[ "$(cli logs tunnel)" == '-u pagehub-wsl -n 100 --no-pager' && "$(cli logs tunnel)" == "$(cli logs wsl)" ]]
[[ "$(cli logs --app tunnel)" == 'logs tunnel' ]]
# 同一台主机上的两种写法不会重复启动 frpc，旧版回滚仍能读取持久状态。
: > "$PAGEHUB_ROOT/state/actions"
change wsl
change tunnel
if grep -Eq '^(start|stop) pagehub-wsl' "$PAGEHUB_ROOT/state/actions"; then exit 1; fi
[[ "$(cat "$mode_file")" == wsl && ! -f "$server" ]]
if cli tunnel set 12345 <<< 'fake-token' 2>/dev/null; then exit 1; fi
rm "$tunnel"
recover
[[ -f "$tunnel" ]]
if PORT_TAKEN=yes change server 2>/dev/null; then exit 1; fi
if NO_LISTEN=yes change server 2>/dev/null; then exit 1; fi
[[ "$(cat "$mode_file")" == wsl && -f "$tunnel" && ! -e "$server" ]]
change server
rm "$server"
if NO_LISTEN=yes recover 2>/dev/null; then exit 1; fi
[[ ! -e "$server" ]] || { echo '恢复失败后不应重新启动未通过检查的入口'; exit 1; }
recover
if FAIL_STOP=pagehub-server.service change wsl 2>/dev/null; then exit 1; fi
[[ "$(cat "$mode_file")" == server && -f "$server" && ! -e "$tunnel" ]]

# 验收期间两个入口并存，凭据和开机选择保持不变。重选原模式即可取消。
for invalid in server local recover configure unknown; do
  if change prepare "$invalid" 2>/dev/null; then exit 1; fi
done
if change prepare tunnel extra 2>/dev/null; then exit 1; fi
if change tunnel extra 2>/dev/null; then exit 1; fi
if FAIL_START=pagehub-wsl.service change prepare tunnel 2>/dev/null; then exit 1; fi
[[ "$(cat "$mode_file")" == server && -f "$server" && ! -e "$tunnel" ]]
change prepare tunnel
[[ "$(cat "$mode_file")" == server && -f "$server" && -f "$tunnel" ]]
cli mode | grep '另有 tunnel'
if cli tunnel set 54321 <<< 'other-token' 2>/dev/null; then exit 1; fi
grep -qx 'NATFRP_TARGET=12345' "$secret"
change server
[[ -f "$server" && ! -e "$tunnel" ]]
change prepare wsl
if FAIL_GATEWAY=yes change tunnel 2>/dev/null; then exit 1; fi
[[ "$(cat "$mode_file")" == server && -f "$server" && -f "$tunnel" ]]
: > "$PAGEHUB_ROOT/state/actions"
change tunnel
if grep -q '^start ' "$PAGEHUB_ROOT/state/actions"; then exit 1; fi
[[ "$(cat "$mode_file")" == wsl && ! -e "$server" && -f "$tunnel" ]]
if NO_LISTEN=yes change prepare server 2>/dev/null; then exit 1; fi
[[ -f "$tunnel" && ! -e "$server" ]]
change prepare server
[[ "$(cat "$mode_file")" == wsl && -f "$server" && -f "$tunnel" ]]
cli mode | grep '另有 server'
recover
[[ -f "$tunnel" && ! -e "$server" ]]
change prepare server
change server
[[ "$(cat "$mode_file")" == server && -f "$server" && ! -e "$tunnel" ]]
change local
[[ ! -e "$server" && ! -e "$tunnel" ]]
# 自有域名的双向切换复用同一个 Caddy，穿透独占时收紧监听到回环。
export PASSTHROUGH=cloudflare
change tunnel
[[ -e "$server" && -e "$tunnel" ]]
if FAIL_RENDER=server change prepare server 2>/dev/null; then exit 1; fi
[[ "$(cat "$mode_file")" == wsl && -e "$server" && -e "$tunnel" ]]
: > "$PAGEHUB_ROOT/state/actions"
change prepare server
cli mode status | grep '另有 server'
change server
change prepare tunnel
if FAIL_SAVE=yes change tunnel 2>/dev/null; then exit 1; fi
[[ "$(cat "$mode_file")" == server && -e "$server" ]]
change tunnel
grep -q '^cert render wsl running' "$PAGEHUB_ROOT/state/actions"
if grep -Eq '^(start|stop) pagehub-server' "$PAGEHUB_ROOT/state/actions"; then exit 1; fi
change local
if FAIL_START=pagehub-wsl.service change tunnel 2>/dev/null; then exit 1; fi
[[ ! -e "$server" && ! -e "$tunnel" ]]
unset PASSTHROUGH
export LOCAL_TLS=cloudflare PASSTHROUGH=cloudflare
recover
[[ -f "$server" && ! -e "$tunnel" && "$(cat "$PAGEHUB_ROOT/state/binding")" == local ]]
cli mode status | grep '回环 HTTPS 入口 127.0.0.1:443'
if FAIL_SAVE=yes change server 2>/dev/null; then exit 1; fi
[[ "$(cat "$PAGEHUB_ROOT/state/binding")" == local ]]
unset LOCAL_TLS PASSTHROUGH
recover
[[ ! -e "$server" && ! -e "$tunnel" ]]
cli cert stage cloudflare <<< 'test-token' > "$work/out"
grep -Fxq 'cert stage cloudflare' "$work/out"
if grep -q 'test-token' "$work/out" || cli cert stage auto 2>/dev/null; then exit 1; fi
cli cert unstage cloudflare | grep 'cert unstage cloudflare'
PAGEHUB_PUBLIC_ORIGIN=http://localhost change local
if PAGEHUB_PUBLIC_ORIGIN=https://portal.example.org:8091 change server 2>/dev/null; then exit 1; fi
if PAGEHUB_PUBLIC_ORIGIN=http://portal.example.org change tunnel 2>/dev/null; then exit 1; fi

# 复用临时安装，启动脚本为空，实际执行安装器的参数解析和入口选择。
bash "$PAGEHUB_SOURCE/install.sh" --mode tunnel --cert sakura
[[ -f "$tunnel" && ! -e "$server" ]]
bash "$PAGEHUB_SOURCE/install.sh" --mode server
[[ -f "$server" && ! -e "$tunnel" ]]
bash "$PAGEHUB_SOURCE/install.sh" --mode wsl
[[ -f "$tunnel" && ! -e "$server" ]]
change local
if bash "$PAGEHUB_SOURCE/install.sh" --mode invalid 2>/dev/null; then exit 1; fi
if bash "$PAGEHUB_SOURCE/install.sh" --cert invalid 2>/dev/null; then exit 1; fi

# 把恢复锁和宿主路径重定向到临时目录。模拟解包后在检查 Docker 前终止，不执行载入。
cp scripts/lib/release.sh "$PAGEHUB_SOURCE/scripts/lib/"
sed -e "s|/run/lock/|$work/|g" -e "s|/etc/|$work/etc/|g" -e "s|/usr/local/bin/|$work/bin/|g" \
  scripts/transfer.sh > "$PAGEHUB_SOURCE/scripts/transfer.sh"
cat >> "$PAGEHUB_SOURCE/scripts/lib/common.sh" <<'SH'
python3() {
  case "$3" in
    unpack)
      mkdir -p "$6/config" "$6/secrets"
      printf 'PAGEHUB_ROOT=%s/restore\n' "$PAGEHUB_ROOT" > "$6/config/pagehub.env"
      if [[ "${NO_SECRET:-}" != yes ]]; then cp "$PAGEHUB_ROOT/secrets/natfrp.env" "$6/secrets/"; fi
      echo "$PAGEHUB_ROOT/restore"
      ;;
    check) echo "已通过入口预检 $mode" >&2; return 1 ;;
    *) exit 1 ;;
  esac
}
SH
restore_check() {
  if bash "$PAGEHUB_SOURCE/install.sh" --restore fake.tar --sha256 fake "$@" </dev/null 2>"$work/error"; then exit 1; fi
}
for mode in tunnel wsl; do
  restore_check --mode "$mode"
  grep -Fxq '已通过入口预检 wsl' "$work/error"
  NO_SECRET=yes restore_check --mode "$mode"
  grep -q '准备 SakuraFrp 凭据' "$work/error"
done
chmod -x "$work/frpc"
restore_check --mode tunnel
grep -q '请安装 SakuraFrp 官方客户端' "$work/error"
restore_check --mode server
grep -Fxq '已通过入口预检 server' "$work/error"
restore_check
grep -Fxq '已通过入口预检 local' "$work/error"
echo '公网直连和穿透双向热切换、预切换、启动恢复和失败回退测试通过'
