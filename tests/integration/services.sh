#!/usr/bin/env bash
# 仅在私有挂载、进程和网络命名空间中运行。缺少隔离能力时直接失败。
set -Eeuo pipefail
bin="$(realpath -- "$1")"
cd -- "$(dirname -- "$0")/../.."
unshare --user --map-root-user --mount --net --pid --fork --kill-child bash -s -- "$bin" <<'TEST'
set -Eeuo pipefail
mount -t tmpfs -o size=128m tmpfs /run
ip link set lo up
export PAGEHUB_ROOT=/run/pagehub-test PAGEHUB_ADMIN_PORT=18091 PAGEHUB_GATEWAY_PORT=18080
export PAGEHUB_PUBLIC_ORIGIN="http://127.0.0.1:$PAGEHUB_GATEWAY_PORT"
export NO_PROXY=127.0.0.1,localhost no_proxy=127.0.0.1,localhost
mkdir -p /run/{pagehub,pagehub-public,pagehub-social} "$PAGEHUB_ROOT"/{current/bin,secrets,state/social}
printf 'test-only\n' > "$PAGEHUB_ROOT/secrets/admin.token"
for name in runner manager social; do
  install -m 0700 "$1/$name" "$PAGEHUB_ROOT/current/bin/pagehub-$name"
done
"$PAGEHUB_ROOT/current/bin/pagehub-runner" serve &
"$PAGEHUB_ROOT/current/bin/pagehub-manager" &
"$PAGEHUB_ROOT/current/bin/pagehub-social" &
social=$!
base="http://127.0.0.1:$PAGEHUB_ADMIN_PORT"
wait_for_services() {
  for attempt in {1..80}; do
    if [[ -S /run/pagehub/runner.sock ]] && curl -fs "$base/_pagehub/social/health" >/dev/null; then return; fi
    sleep 0.1
  done
  echo '隔离服务未就绪' >&2
  exit 1
}
wait_for_services
curl -fsS --unix-socket /run/pagehub/runner.sock http://localhost/managed/operations >/dev/null
public_socket=/run/pagehub-public/manager.sock
curl -fsS --unix-socket "$public_socket" http://localhost/_pagehub/api/apps | grep -Fxq '[]'
[[ "$(curl -sS --unix-socket "$public_socket" -o /dev/null -w '%{http_code}' http://localhost/admin/api/apps)" == 404 ]]
gateway_socket=/run/pagehub-public/admin.sock
[[ "$(curl -sS --unix-socket "$gateway_socket" -H 'Authorization: Bearer test-only' -o /dev/null -w '%{http_code}' "$PAGEHUB_PUBLIC_ORIGIN/admin/api/apps")" == 401 ]]
curl -fsS --unix-socket "$gateway_socket" -H "Origin: $PAGEHUB_PUBLIC_ORIGIN" -X POST "$PAGEHUB_PUBLIC_ORIGIN/admin/api/session/restore" | grep -q '"allowToken":false'
# 无 Caddy 时，通过 Manager 的同源代理访问公开接口，Social 使用独立的公开 Origin。
PAGEHUB_GATEWAY_PORT="$PAGEHUB_ADMIN_PORT" python3 tests/integration/ui_verify.py
kill "$social"
wait "$social" || [[ $? == 143 ]]
"$PAGEHUB_ROOT/current/bin/pagehub-social" &
wait_for_services
curl -fsS "$base/_pagehub/social/messages" | grep -q '真实服务持久化弹幕验收'
echo '三个服务的接口、Socket 隔离和 Social 重启持久化验证通过'
TEST
