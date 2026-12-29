#!/usr/bin/env bash
source "$(dirname -- "${BASH_SOURCE[0]}")/lib/common.sh"
source "$(dirname -- "${BASH_SOURCE[0]}")/lib/release.sh"
mode="${1:-source}"
[[ $# -le 1 && ( "$mode" == source || "$mode" == offline ) ]] || die '用法: package-release.sh [source|offline]'
version="$(tr -d '\r\n' < "$PAGEHUB_SOURCE/VERSION")"
[[ "$version" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]] || die 'VERSION 格式无效'
case "$(uname -m)" in
  x86_64) arch=amd64 ;;
  aarch64) arch=arm64 ;;
  *) die '发布包仅支持 amd64 和 arm64' ;;
esac
output="$PAGEHUB_SOURCE/dist"
mkdir -p "$output"
work="$(mktemp -d "$output/.package-XXXXXXXX")"
trap 'rm -rf -- "$work"' EXIT
stage="$work/source"
mkdir "$stage"
copy_release_source "$stage"
if [[ "$mode" == offline ]]; then
  if [[ -f "$PAGEHUB_SOURCE/runtime.env" ]]; then source "$PAGEHUB_SOURCE/runtime.env"; fi
  copy_release_build "$stage"
  mkdir -p "$stage/images"
  python3 "$PAGEHUB_SOURCE/scripts/offline-images.py" "$PAGEHUB_ROOT" "$PAGEHUB_SOURCE" "$stage/images/map.json" > "$stage/images/ids.txt"
  mapfile -t app_images < "$stage/images/ids.txt"
  caddy_id="$(docker image inspect "$PAGEHUB_CADDY_IMAGE" --format '{{.Id}}')"
  portal_id="$(docker image inspect "$PAGEHUB_PORTAL_IMAGE" --format '{{.Id}}')"
  mkdir "$stage/images/portal-check"
  docker run --rm --network none --entrypoint tar "$portal_id" -C /srv -cf - . | tar -C "$stage/images/portal-check" -xf -
  diff -qr -- "$stage/frontend/dist" "$stage/images/portal-check" || die '门户镜像与待发布前端产物不一致，请先执行 scripts/build.sh'
  rm -rf -- "$stage/images/portal-check"
  docker save -o "$stage/images/runtime.tar" "$caddy_id" "$portal_id" "${app_images[@]}"
  printf 'PAGEHUB_OFFLINE=true\nPAGEHUB_CADDY_IMAGE=%s\nPAGEHUB_PORTAL_IMAGE=%s\n' "$caddy_id" "$portal_id" > "$stage/offline.env"
  (cd "$stage" && find . -type f ! -name SHA256SUMS -print0 | sort -z | xargs -0 sha256sum > SHA256SUMS)
fi
archive="pagehub-$version-$mode-$arch.tar.gz"
tar -C "$stage" -czf "$work/$archive" .
(cd "$work" && sha256sum "$archive" > "$archive.sha256")
mv -fT -- "$work/$archive" "$output/$archive"
mv -fT -- "$work/$archive.sha256" "$output/$archive.sha256"
log "$output/$archive"
