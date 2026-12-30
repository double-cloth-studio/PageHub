#!/usr/bin/env bash
set -Eeuo pipefail
[[ "${PAGEHUB_ROOT:-}" == *pagehub-test* ]] || { echo '测试根目录必须包含 pagehub-test'; exit 1; }
source /workspace/scripts/lib/common.sh
[[ ! -e "$PAGEHUB_ROOT/config/apps.yaml" ]] || die '测试根目录必须为空'
docker network inspect pagehub-ingress >/dev/null 2>&1 && die '发现现有 PageHub 网络，请使用独立 Docker Engine 测试'
for project in pagehub-gateway pagehub-portal pagehub-node-demo pagehub-static-demo pagehub-image-demo pagehub-compose-demo pagehub-private-demo pagehub-preserve-demo pagehub-adopt-demo pagehub-volume-demo pagehub-bundled-demo pagehub-unhealthy-demo pagehub-test-legacy; do
  [[ -z "$(docker ps -aq --filter "label=com.docker.compose.project=$project")" ]] || die "发现已有工程 $project，请使用空的隔离 Docker Engine"
done
mkdir -p "$PAGEHUB_ROOT/"{config,state,gateway/public,apps,secrets,releases/test}
tar -C /workspace --exclude=./.git --exclude=./frontend/node_modules --exclude=./dist --exclude=./tmp -cf - . | tar -C "$PAGEHUB_ROOT/releases/test" -xf -
ln -s "$PAGEHUB_ROOT/releases/test" "$PAGEHUB_ROOT/current"
chmod +x "$PAGEHUB_ROOT/current/bin/"*
printf '{"schema_version":1,"apps":[]}\n' > "$PAGEHUB_ROOT/config/apps.yaml"
printf 'test-only-admin-token\n' > "$PAGEHUB_ROOT/secrets/admin.token"
printf 'PAGEHUB_ROOT=%s\nPAGEHUB_GATEWAY_PORT=%s\nPAGEHUB_CADDY_IMAGE=%s\nPAGEHUB_PORTAL_IMAGE=%s\nPAGEHUB_OFFLINE=false\n' "$PAGEHUB_ROOT" "$PAGEHUB_GATEWAY_PORT" "$PAGEHUB_CADDY_IMAGE" "$PAGEHUB_PORTAL_IMAGE" > "$PAGEHUB_ROOT/config/pagehub.env"
printf '{"version":"test","root":"%s"}\n' "$PAGEHUB_ROOT" > "$PAGEHUB_ROOT/state/install-state.json"
mkdir -p /run/pagehub /run/pagehub-public /run/pagehub-social
docker network create pagehub-ingress
runner gateway reload
docker build -t "$PAGEHUB_PORTAL_IMAGE" -f /workspace/infrastructure/portal/Dockerfile /workspace
platform_compose portal up -d --pull never --no-build
platform_compose gateway up -d --pull never --no-build
"$PAGEHUB_ROOT/current/bin/pagehub-runner" serve &
runner_pid=$!
"$PAGEHUB_ROOT/current/bin/pagehub-manager" &
manager_pid=$!
PAGEHUB_PUBLIC_ORIGIN="http://127.0.0.1:$PAGEHUB_GATEWAY_PORT" "$PAGEHUB_ROOT/current/bin/pagehub-social" &
social_pid=$!
cleanup() {
  kill "$runner_pid" "$manager_pid" "$social_pid" 2>/dev/null || true
  for id in node-demo static-demo image-demo compose-demo private-demo preserve-demo adopt-demo volume-demo bundled-demo managed-calc managed-diary; do runner remove-app "$id" 2>/dev/null || true; done
  if [[ -f /tmp/legacy-compose.json ]]; then docker compose -p pagehub-test-legacy -f /tmp/legacy-compose.json down || true; fi
  platform_compose gateway down || true
  platform_compose portal down || true
  docker network rm pagehub-ingress || true
}
trap cleanup EXIT
for attempt in {1..30}; do curl -fsS "http://127.0.0.1:$PAGEHUB_GATEWAY_PORT/healthz" >/dev/null && break; sleep 1; done
if [[ "${1:-}" == --managed-only ]]; then
  python3 /workspace/tests/integration/managed_verify.py
  exit
fi
# 使用真实容器校验服务器 Caddy 配置，不监听宿主机端口也不请求证书。
docker run --rm --pull never --network none -e PAGEHUB_PUBLIC_ORIGIN=https://portal.example.org \
  -e PAGEHUB_GATEWAY_PORT -v "$PAGEHUB_ROOT/current/infrastructure/gateway/HTTPS.Caddyfile:/etc/caddy/Caddyfile:ro" \
  "$PAGEHUB_CADDY_IMAGE" caddy validate --config /etc/caddy/Caddyfile --adapter caddyfile
mkdir -p /tmp/pagehub-packages
# 在同一份源上分开执行预检与批准，确保 ZIP 时间戳等信息不会改变审批摘要。
cli=(bash "$PAGEHUB_ROOT/current/pagehub.sh")
node_args=(add-node node-demo /workspace/apps/examples/npm-start --health /health)
approval="$("${cli[@]}" "${node_args[@]}" --dry-run | python3 -c 'import json,sys; print(json.load(sys.stdin)["sha256"])')"
"${cli[@]}" "${node_args[@]}" --approved-sha256 "$approval"
curl -fsS "http://127.0.0.1:$PAGEHUB_GATEWAY_PORT/node-demo/health" | grep -qx ok

# 从真实运行镜像和 Social 导出，恢复校验只解包到临时目录，避免覆盖测试主机。
(
  work="$(mktemp -d)"
  trap 'rm -rf -- "$work"' EXIT
  mkdir -p "$work/unpacked" "$PAGEHUB_ROOT/state/portal" "$PAGEHUB_ROOT/state/offline"
  printf 'PAGEHUB_CADDY_IMAGE=%s\nPAGEHUB_PORTAL_IMAGE=%s\n' \
    "$(docker image inspect "$PAGEHUB_CADDY_IMAGE" --format '{{.Id}}')" \
    "$(docker image inspect "$PAGEHUB_PORTAL_IMAGE" --format '{{.Id}}')" > "$PAGEHUB_ROOT/current/runtime.env"
  "${cli[@]}" export "$work/move.tar" > "$work/report"
  checksum="$(awk '$1 == "SHA256" { print $2 }' "$work/report")"
  [[ "$(python3 /workspace/scripts/transfer.py unpack "$work/move.tar" "$checksum" "$work/unpacked")" == "$PAGEHUB_ROOT" ]]
  cmp "$PAGEHUB_ROOT/config/apps.yaml" "$work/unpacked/config/apps.yaml"
  [[ -s "$work/unpacked/images.tar" && -s "$work/unpacked/messages.db" ]]
)
runner remove-app node-demo
log 'HTTPS 配置、npm 项目导入与迁移快照验收通过'
python3 - /workspace /tmp/pagehub-packages <<'PY'
import pathlib, sys, zipfile
source, dest = map(pathlib.Path, sys.argv[1:])
for name in ['static-site', 'image-web', 'compose-web']:
    with zipfile.ZipFile(dest / (name + '.zip'), 'w', zipfile.ZIP_DEFLATED) as archive:
        for file in (source / 'apps/examples' / name).rglob('*'):
            if file.is_file():
                archive.write(file, file.relative_to(source / 'apps/examples' / name))
PY
for name in static-site image-web compose-web; do
  archive="/tmp/pagehub-packages/$name.zip"
  before="$(sha256sum "$PAGEHUB_ROOT/config/apps.yaml")"
  runner add-app "$archive" --dry-run
  [[ "$before" == "$(sha256sum "$PAGEHUB_ROOT/config/apps.yaml")" ]]
  runner add-app "$archive" --approved-sha256 "$(sha256sum "$archive" | cut -d ' ' -f1)"
done
python3 /workspace/tests/integration/verify.py
python3 /workspace/tests/integration/ui_verify.py
python3 /workspace/tests/integration/managed_verify.py
kill "$social_pid"
wait "$social_pid" 2>/dev/null || true
PAGEHUB_PUBLIC_ORIGIN="http://127.0.0.1:$PAGEHUB_GATEWAY_PORT" "$PAGEHUB_ROOT/current/bin/pagehub-social" &
social_pid=$!
for attempt in {1..20}; do
  if curl -fsS "http://127.0.0.1:$PAGEHUB_GATEWAY_PORT/_pagehub/social/messages" | grep -q '真实服务持久化弹幕验收'; then break; fi
  sleep 1
done
curl -fsS "http://127.0.0.1:$PAGEHUB_GATEWAY_PORT/_pagehub/social/messages" | grep -q '真实服务持久化弹幕验收'
kill "$runner_pid" "$manager_pid"
sleep 1
curl -fsS "http://127.0.0.1:$PAGEHUB_GATEWAY_PORT/" >/dev/null
curl -fsS "http://127.0.0.1:$PAGEHUB_GATEWAY_PORT/static-demo/" >/dev/null
curl -fsS "http://127.0.0.1:$PAGEHUB_GATEWAY_PORT/compose-demo/api/value" | grep -q persistent-test-value
curl -fsS "http://127.0.0.1:$PAGEHUB_GATEWAY_PORT/_pagehub/catalog.json" | grep -q static-demo
"$PAGEHUB_ROOT/current/bin/pagehub-runner" serve &
runner_pid=$!
"$PAGEHUB_ROOT/current/bin/pagehub-manager" &
manager_pid=$!
log '控制平面退出后主页与已运行应用仍可访问'
log '真实容器集成验收通过'
if [[ "${PAGEHUB_TEST_KEEP_RUNNING:-false}" == true ]]; then
  touch "$PAGEHUB_ROOT/state/acceptance-passed"
  trap 'exit 0' TERM INT
  while true; do sleep 30 & wait $!; done
fi
