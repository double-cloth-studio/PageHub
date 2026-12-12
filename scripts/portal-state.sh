#!/usr/bin/env bash
source "$(dirname -- "${BASH_SOURCE[0]}")/lib/common.sh"
require_root
require_install
platform_lock

portal_checksums() (
  cd -- "$1"
  [[ -z "$(find . ! -type f ! -type d -print -quit)" ]] || die '门户快照中不允许链接或特殊文件'
  find . -type f ! -path ./SHA256SUMS -print0 | sort -z | xargs -0 sha256sum
)

backup_portal() {
  local target="$1" directory
  mkdir -m 0700 "$target"
  "$PAGEHUB_ROOT/current/bin/pagehub-social" backup "$target/messages.db"
  for directory in portal offline; do
    [[ ! -d "$PAGEHUB_ROOT/state/$directory" ]] || cp -a "$PAGEHUB_ROOT/state/$directory" "$target/$directory"
  done
  portal_checksums "$target" > "$target/SHA256SUMS"
  log "$target"
}

verify_portal() {
  local snapshot="$1" actual expected
  [[ -f "$snapshot/SHA256SUMS" && -f "$snapshot/messages.db" ]] || die '备份缺少数据库或校验清单'
  # 重新枚举所有文件，拒绝清单遗漏的数据库或展示配置，不跟随清单中给出的外部路径。
  actual="$(portal_checksums "$snapshot" | LC_ALL=C sort)"
  expected="$(LC_ALL=C sort "$snapshot/SHA256SUMS")"
  [[ "$actual" == "$expected" ]] || die '门户备份文件或摘要与清单不一致'
  python3 - "$snapshot" <<'PY'
import json, pathlib, sqlite3, sys
root = pathlib.Path(sys.argv[1])
database = sqlite3.connect((root / 'messages.db').as_uri() + '?mode=ro&immutable=1', uri=True)
try:
    database.execute('PRAGMA trusted_schema=OFF')
    if database.execute('PRAGMA quick_check').fetchone() != ('ok',):
        raise SystemExit('弹幕数据库完整性检查失败')
    database.execute('SELECT id, content, created_at, sender_hash, visible FROM messages LIMIT 0')
    if database.execute('SELECT enabled FROM settings WHERE id=1').fetchone() not in ((0,), (1,)):
        raise SystemExit('弹幕数据库缺少有效设置')
finally:
    database.close()
settings = root / 'portal/ui-settings.json'
if settings.exists():
    value = json.loads(settings.read_text(encoding='utf-8'))
    if not isinstance(value, dict) or value.get('schemaVersion') != 1:
        raise SystemExit('展示配置格式无效')
PY
}

case "${1:-}" in
  backup)
    backup_portal "$PAGEHUB_ROOT/backups/portal-$(date -u +%Y%m%dT%H%M%S)-$$"
    ;;
  restore)
    [[ $# == 2 && -d "$2" ]] || die '用法: portal-state.sh restore <备份目录>'
    snapshot="$(realpath -- "$2")"
    verify_portal "$snapshot"
    active=()
    for unit in pagehub-social pagehub-manager; do
      if systemctl is-active --quiet "$unit"; then active+=("$unit"); fi
    done
    trap 'if (( ${#active[@]} )); then systemctl start "${active[@]}"; fi' EXIT
    systemctl stop pagehub-social pagehub-manager
    # 安全备份与普通备份采用相同格式，失败后可直接交给同一恢复入口。
    safety="$PAGEHUB_ROOT/backups/portal-before-restore-$(date -u +%Y%m%dT%H%M%S)-$$"
    backup_portal "$safety"
    verify_portal "$safety"
    if [[ -f "$snapshot/portal/ui-settings.json" ]]; then
      install -m 0600 -o pagehub -g pagehub "$snapshot/portal/ui-settings.json" "$PAGEHUB_ROOT/state/portal/ui-settings.json.restore"
    fi
    install -m 0600 -o pagehub-social -g pagehub "$snapshot/messages.db" "$PAGEHUB_ROOT/state/social/messages.db.restore"
    rm -f -- "$PAGEHUB_ROOT/state/social/messages.db-wal" "$PAGEHUB_ROOT/state/social/messages.db-shm"
    mv -f -- "$PAGEHUB_ROOT/state/social/messages.db.restore" "$PAGEHUB_ROOT/state/social/messages.db"
    if [[ -f "$snapshot/portal/ui-settings.json" ]]; then
      mv -fT -- "$PAGEHUB_ROOT/state/portal/ui-settings.json.restore" "$PAGEHUB_ROOT/state/portal/ui-settings.json"
    fi
    log '弹幕与展示配置已恢复，离线审核记录须与当前登记版本重新核对'
    ;;
  *) die '用法: portal-state.sh [backup|restore <备份目录>]' ;;
esac
