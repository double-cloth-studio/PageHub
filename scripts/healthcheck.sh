#!/usr/bin/env bash
source "$(dirname -- "${BASH_SOURCE[0]}")/lib/common.sh"
probe() {
  curl --fail --silent --show-error --retry 10 --retry-delay 1 --retry-all-errors \
    --max-time 5 --retry-max-time 60 "$@" >/dev/null
}

# 四个独立入口可同时等待就绪，完成后再检查依赖网关的应用。
probe "http://127.0.0.1:$PAGEHUB_GATEWAY_PORT/healthz" &
checks=("$!")
probe "http://127.0.0.1:$PAGEHUB_GATEWAY_PORT/" &
checks+=("$!")
probe "http://127.0.0.1:$PAGEHUB_ADMIN_PORT/_pagehub/api/health" &
checks+=("$!")
probe --unix-socket /run/pagehub-social/public.sock http://localhost/_pagehub/social/health &
checks+=("$!")
failed=0
for pid in "${checks[@]}"; do wait "$pid" || failed=1; done
runner recover --check || failed=1
exit "$failed"
