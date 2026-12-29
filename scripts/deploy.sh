#!/usr/bin/env bash
source "$(dirname -- "${BASH_SOURCE[0]}")/lib/common.sh"
source "$(dirname -- "${BASH_SOURCE[0]}")/lib/release.sh"
require_root
version="$(tr -d '\r\n' < "$PAGEHUB_SOURCE/VERSION")"
[[ "$version" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]] || die 'VERSION 格式无效'
release="$PAGEHUB_ROOT/releases/$version-$(date -u +%Y%m%dT%H%M%S)-$$"
mkdir "$release"
copy_release_source "$release"
copy_release_build "$release"
chmod +x "$release/bin/"* "$release/"*.sh "$release/scripts/"*.sh
chown -R root:pagehub "$release"
chmod -R g-w,o-rwx "$release"
if [[ -f "$PAGEHUB_SOURCE/offline.env" ]]; then source "$PAGEHUB_SOURCE/offline.env"; fi
caddy_id="$(docker image inspect "$PAGEHUB_CADDY_IMAGE" --format '{{.Id}}')"
portal_id="$(docker image inspect "$PAGEHUB_PORTAL_IMAGE" --format '{{.Id}}')"
if [[ "$PAGEHUB_OFFLINE" == true ]]; then
  install -m 0600 "$PAGEHUB_SOURCE/images/map.json" "$PAGEHUB_ROOT/config/offline-images.json"
fi
printf 'PAGEHUB_CADDY_IMAGE=%s\nPAGEHUB_PORTAL_IMAGE=%s\n' "$caddy_id" "$portal_id" > "$release/runtime.env"
chmod 0640 "$release/runtime.env"
chown root:pagehub "$release/runtime.env"
docker network inspect pagehub-ingress >/dev/null 2>&1 || docker network create pagehub-ingress >/dev/null
install -d -m 0755 "$PAGEHUB_ROOT/gateway/public" /run/pagehub-public
install -d -m 0755 -o pagehub-social -g pagehub /run/pagehub-social
for component in gateway portal; do
  docker compose --project-name "pagehub-$component" --env-file "$PAGEHUB_ROOT/config/pagehub.env" -f "$release/infrastructure/$component/compose.yaml" config -q
done
"$release/bin/pagehub-runner" gateway reload
if [[ -L "$PAGEHUB_ROOT/current" ]]; then record_previous_release "$(readlink -f "$PAGEHUB_ROOT/current")"; fi
set_current_release "$release"
