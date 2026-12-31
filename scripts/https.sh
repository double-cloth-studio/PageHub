#!/usr/bin/env bash
# 由 pagehub-server 单元启动。只挂载 HTTPS 专属目录，原始输出不进入 Docker 或系统日志。
set -Eeuo pipefail
cid=/run/pagehub-https/container
if [[ "${1:-}" == stop ]]; then
  if [[ -s "$cid" ]]; then docker stop --time 20 "$(cat "$cid")" >/dev/null; fi
  exit 0
fi
docker run --rm --pull=never --cidfile "$cid" --network=host --read-only --log-driver=none \
  --cap-drop=ALL --cap-add=NET_BIND_SERVICE --security-opt=no-new-privileges \
  --volume "$PAGEHUB_ROOT/state/https:/data" --volume "$PAGEHUB_ROOT/secrets/https:/etc/pagehub:ro" \
  --volume "$PAGEHUB_ROOT/current/bin/pagehub-caddy:/usr/bin/caddy:ro" --tmpfs /config --tmpfs /tmp \
  "$PAGEHUB_CADDY_IMAGE" caddy run --config /etc/pagehub/active.json 2>&1 |
  "$PAGEHUB_ROOT/current/bin/pagehub-runner" cert events
