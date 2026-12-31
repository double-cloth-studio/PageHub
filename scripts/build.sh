#!/usr/bin/env bash
source "$(dirname -- "${BASH_SOURCE[0]}")/lib/common.sh"
if [[ -f "$PAGEHUB_SOURCE/offline.env" || "$PAGEHUB_OFFLINE" == true ]]; then
  [[ -x "$PAGEHUB_SOURCE/bin/pagehub-caddy" ]] || die '离线包缺少统一 HTTPS 入口'
  [[ -x "$PAGEHUB_SOURCE/bin/pagehub-runner" && -x "$PAGEHUB_SOURCE/bin/pagehub-manager" && -x "$PAGEHUB_SOURCE/bin/pagehub-social" && -f "$PAGEHUB_SOURCE/frontend/dist/index.html" ]] || die '离线包缺少目标架构二进制或前端产物'
  [[ -f "$PAGEHUB_SOURCE/images/runtime.tar" ]] || die '离线包缺少 images/runtime.tar'
  (cd "$PAGEHUB_SOURCE" && sha256sum --check SHA256SUMS)
  if [[ -f "$PAGEHUB_SOURCE/offline.env" ]]; then source "$PAGEHUB_SOURCE/offline.env"; fi
  docker load -i "$PAGEHUB_SOURCE/images/runtime.tar"
else
  mkdir -p "$PAGEHUB_SOURCE/bin"
  docker run --rm -v "$PAGEHUB_SOURCE/infrastructure/https:/src:ro" -v "$PAGEHUB_SOURCE/bin:/out" -w /src \
    -e CGO_ENABLED=0 -e GOTOOLCHAIN=local "golang:$(bash "$PAGEHUB_SOURCE/scripts/go-version.sh")-alpine" \
    go build -mod=readonly -trimpath -o /out/pagehub-caddy .
  go_builder "$PAGEHUB_SOURCE/bin" sh -ec '
    go mod download
    for service in runner manager social; do
      go build -trimpath -o "/out/pagehub-$service" "./cmd/$service"
    done'
  docker run --rm -v "$PAGEHUB_SOURCE/frontend:/src" -w /src node:22.16.0-alpine sh -c 'npm ci && npm run build'
  docker pull "$PAGEHUB_CADDY_IMAGE"
  docker build -t "$PAGEHUB_PORTAL_IMAGE" -f "$PAGEHUB_SOURCE/infrastructure/portal/Dockerfile" "$PAGEHUB_SOURCE"
fi
docker image inspect "$PAGEHUB_CADDY_IMAGE" "$PAGEHUB_PORTAL_IMAGE" >/dev/null
