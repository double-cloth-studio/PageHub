#!/usr/bin/env bash
source "$(dirname -- "${BASH_SOURCE[0]}")/lib/common.sh"
require_root
check_install_endpoints
getent group pagehub >/dev/null || groupadd --system pagehub
id pagehub >/dev/null 2>&1 || useradd --system --gid pagehub --home-dir "$PAGEHUB_ROOT" --shell /usr/sbin/nologin pagehub
id pagehub-social >/dev/null 2>&1 || useradd --system --gid pagehub --home-dir "$PAGEHUB_ROOT/state/social" --shell /usr/sbin/nologin pagehub-social
chown root:pagehub "$PAGEHUB_ROOT"
chmod 0750 "$PAGEHUB_ROOT"
for directory in releases config gateway state apps; do install -d -m 0750 -o root -g pagehub "$PAGEHUB_ROOT/$directory"; done
chmod 2750 "$PAGEHUB_ROOT/config"
install -d -m 0710 -o root -g pagehub "$PAGEHUB_ROOT/secrets"
install -d -m 0700 "$PAGEHUB_ROOT/backups"
install -d -m 0750 -o pagehub -g pagehub "$PAGEHUB_ROOT/state/manager" "$PAGEHUB_ROOT/state/portal"
# 管理员通过 CLI 写入审核记录，Manager 以 pagehub 组只读访问。
install -d -m 2750 -o root -g pagehub "$PAGEHUB_ROOT/state/offline"
find "$PAGEHUB_ROOT/state/offline" -maxdepth 1 -type f -name '*.json' -exec chgrp pagehub {} +
install -d -m 0700 -o pagehub-social -g pagehub "$PAGEHUB_ROOT/state/social"
if [[ ! -f "$PAGEHUB_ROOT/config/pagehub.env" ]]; then
  origin="${PAGEHUB_PUBLIC_ORIGIN:-http://localhost:$PAGEHUB_GATEWAY_PORT}"
  {
    printf 'PAGEHUB_ROOT=%s\nPAGEHUB_PUBLIC_ORIGIN=%s\nPAGEHUB_GATEWAY_PORT=%s\nPAGEHUB_FRP_MODE=external\nPAGEHUB_ADMIN_ACCESS=local\nPAGEHUB_DEV_IMAGES=%s\nPAGEHUB_IMPORT_BUNDLED=%s\nPAGEHUB_OFFLINE=%s\nPAGEHUB_CADDY_IMAGE=%s\nPAGEHUB_PORTAL_IMAGE=%s\n' "$PAGEHUB_ROOT" "$origin" "$PAGEHUB_GATEWAY_PORT" "$PAGEHUB_DEV_IMAGES" "${PAGEHUB_IMPORT_BUNDLED:-true}" "$PAGEHUB_OFFLINE" "$PAGEHUB_CADDY_IMAGE" "$PAGEHUB_PORTAL_IMAGE"
    printf 'PAGEHUB_ADMIN_PORT=%s\n' "$PAGEHUB_ADMIN_PORT"
    if [[ -n "${PAGEHUB_CONFIG_FILE:-}" ]]; then printf 'PAGEHUB_CONFIG_FILE=%s\n' "$PAGEHUB_CONFIG_FILE"; fi
  } | write_initial_file "$PAGEHUB_ROOT/config/pagehub.env" 0600
fi
if [[ ! -f "$PAGEHUB_ROOT/secrets/admin.token" ]]; then
  token="$(python3 -c 'import secrets; print(secrets.token_urlsafe(48))')"
  printf '%s\n' "$token" | write_initial_file "$PAGEHUB_ROOT/secrets/admin.token" 0640
  unset token
fi
chown root:pagehub "$PAGEHUB_ROOT/secrets/admin.token"
chmod 640 "$PAGEHUB_ROOT/secrets/admin.token"
if [[ ! -f "$PAGEHUB_ROOT/config/apps.yaml" ]]; then
  printf '{"schema_version":1,"apps":[]}\n' | write_initial_file "$PAGEHUB_ROOT/config/apps.yaml" 0640
fi
chown root:pagehub "$PAGEHUB_ROOT/config/apps.yaml"
chmod 640 "$PAGEHUB_ROOT/config/apps.yaml"
