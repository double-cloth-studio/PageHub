#!/usr/bin/env bash
# 用临时文件模拟两个独立的入口服务，所有调用均在解包副本中进行。
set -Eeuo pipefail
work="$(mktemp -d /tmp/pagehub-mode-XXXXXXXX)"
trap 'rm -rf -- "$work"' EXIT
export PAGEHUB_ROOT="$work/root" PAGEHUB_PUBLIC_ORIGIN=https://portal.example.org
mkdir -p "$work/lib" "$PAGEHUB_ROOT"/{config,secrets,state}
cp scripts/lib/common.sh "$work/lib/"
sed "s|/usr/local/bin/frpc|$work/frpc|g" scripts/entrypoint.sh > "$work/entrypoint.sh"
printf '#!/usr/bin/env bash\necho sakura-test\n' > "$work/frpc"
chmod +x "$work/frpc"
cat >> "$work/lib/common.sh" <<'SH'
require_root() { :; }
curl() { [[ "$*" == *'127.0.0.1:8080/healthz'* ]]; }
sleep() { :; }
ss() {
  if [[ "$*" == *'sport = :443' && ( "${PORT_TAKEN:-}" == yes || ( -f "$PAGEHUB_ROOT/state/pagehub-server.service" && "${NO_LISTEN:-}" != yes ) ) ]]; then
    echo 'LISTEN'
  fi
}
stat() { echo 0:600; }
install() { mkdir -p "${!#}"; }
systemctl() {
  local name="${!#}" state
  state="$PAGEHUB_ROOT/state/$name"
  case "$1" in
    start) [[ "${FAIL_START:-}" == "$name" ]] || touch "$state" ;;
    stop) rm -f "$state"; [[ "${FAIL_STOP:-}" != "$name" ]] ;;
    is-active) [[ -f "$state" ]] ;;
    *) exit 1 ;;
  esac
}
SH
change() { bash "$work/entrypoint.sh" "$@"; }
mode_file="$PAGEHUB_ROOT/config/entrypoint"
change server
[[ "$(cat "$mode_file")" == server ]]
if change wsl </dev/null 2>/dev/null; then exit 1; fi
if change configure set 1,2 <<< 'fake-token' 2>/dev/null; then exit 1; fi
change configure set 12345 <<< 'fake-token' > "$work/out"
! grep -q 'fake-token' "$work/out"
grep -qx 'NATFRP_TARGET=12345' "$PAGEHUB_ROOT/secrets/natfrp.env"
if FAIL_START=pagehub-wsl.service change wsl 2>/dev/null; then exit 1; fi
[[ "$(cat "$mode_file")" == server && -f "$PAGEHUB_ROOT/state/pagehub-server.service" ]]
change wsl
[[ "$(cat "$mode_file")" == wsl && ! -f "$PAGEHUB_ROOT/state/pagehub-server.service" ]]
if change configure set 12345 <<< 'fake-token' 2>/dev/null; then exit 1; fi
rm "$PAGEHUB_ROOT/state/pagehub-wsl.service"
change recover
[[ -f "$PAGEHUB_ROOT/state/pagehub-wsl.service" ]]
if PORT_TAKEN=yes change server 2>/dev/null; then exit 1; fi
if NO_LISTEN=yes change server 2>/dev/null; then exit 1; fi
[[ "$(cat "$mode_file")" == wsl && -f "$PAGEHUB_ROOT/state/pagehub-wsl.service" && ! -e "$PAGEHUB_ROOT/state/pagehub-server.service" ]]
change server
rm "$PAGEHUB_ROOT/state/pagehub-server.service"
if NO_LISTEN=yes change recover 2>/dev/null; then exit 1; fi
[[ ! -e "$PAGEHUB_ROOT/state/pagehub-server.service" ]] || { echo '恢复失败后不应重新启动未通过检查的入口'; exit 1; }
change recover
if FAIL_STOP=pagehub-server.service change wsl 2>/dev/null; then exit 1; fi
[[ "$(cat "$mode_file")" == server && -f "$PAGEHUB_ROOT/state/pagehub-server.service" && ! -e "$PAGEHUB_ROOT/state/pagehub-wsl.service" ]]
change local
[[ ! -e "$PAGEHUB_ROOT/state/pagehub-server.service" && ! -e "$PAGEHUB_ROOT/state/pagehub-wsl.service" ]]
if PAGEHUB_PUBLIC_ORIGIN=https://portal.example.org:8091 change server 2>/dev/null; then exit 1; fi
echo '入口双向切换、启动恢复和失败回退测试通过'
