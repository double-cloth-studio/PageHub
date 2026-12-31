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
  [[ -f "$PAGEHUB_ROOT/state/social/messages.db" && -s "$PAGEHUB_ROOT/state/social/messages.db" && ! -L "$PAGEHUB_ROOT/state/social/messages.db" ]] || die '弹幕数据库缺失或无效，拒绝创建空备份'
  mkdir -m 0700 "$target"
  "$PAGEHUB_ROOT/current/bin/pagehub-social" backup "$target/messages.db"
  for directory in portal offline; do
    [[ -d "$PAGEHUB_ROOT/state/$directory" ]] || continue
    if [[ "$directory" == portal && -f "$PAGEHUB_ROOT/state/portal/settings.lock" ]]; then
      flock -s "$PAGEHUB_ROOT/state/portal/settings.lock" cp -a "$PAGEHUB_ROOT/state/portal" "$target/portal"
    else
      cp -a "$PAGEHUB_ROOT/state/$directory" "$target/$directory"
    fi
  done
  portal_checksums "$target" > "$target/SHA256SUMS"
  verify_portal "$target"
  log "$target"
}

verify_portal() {
  local snapshot="$1" actual expected
  [[ -f "$snapshot/SHA256SUMS" && -f "$snapshot/messages.db" ]] || die '备份缺少数据库或校验清单'
  # 重新枚举所有文件，拒绝清单遗漏的数据库或展示配置，不跟随清单中给出的外部路径。
  actual="$(portal_checksums "$snapshot" | LC_ALL=C sort)"
  expected="$(LC_ALL=C sort "$snapshot/SHA256SUMS")"
  [[ "$actual" == "$expected" ]] || die '门户备份文件或摘要与清单不一致'
  python3 "$(dirname -- "${BASH_SOURCE[0]}")/portal_snapshot.py" "$snapshot" "${2:-}"
}

finish_restore() {
  local result=$? name
  trap - EXIT
  if [[ -n "$stage" ]]; then
    if [[ "$committed" != true ]]; then
      # 最后一次重命名失败时，只有完整放回数据库及其日志后才允许服务重启。
      for name in messages.db "${journals[@]}"; do
        if [[ -f "$stage/$name" && ! "$stage/$name" -ef "$social/$name" ]]; then
          mv -fT -- "$stage/$name" "$social/$name" || die "数据库回退失败，保持停服，请检查 $stage 和 $safety"
        fi
      done
    fi
    rm -f -- "$stage/"{messages.db,candidate,images,image} "${journals[@]/#/$stage/}"
    rmdir -- "$stage"
  fi
  if [[ -n "$pending" ]]; then rm -f -- "$pending"; fi
  if (( ${#active[@]} )); then systemctl start "${active[@]}"; fi
  exit "$result"
}

case "${1:-}" in
  backup)
    [[ $# == 1 ]] || die '用法: portal-state.sh backup'
    backup_portal "$PAGEHUB_ROOT/backups/portal-$(date -u +%Y%m%dT%H%M%S)-$$"
    ;;
  restore)
    [[ $# == 2 && -d "$2" ]] || die '用法: portal-state.sh restore <备份目录>'
    snapshot="$(realpath -- "$2")"
    verify_portal "$snapshot"
    active=()
    for unit in pagehub-social pagehub-manager; do
      state="$(systemctl show --property=ActiveState --value "$unit")" || die "无法查询 $unit 的状态，取消恢复"
      case "$state" in
        active) active+=("$unit") ;;
        inactive|failed) ;;
        *) die "$unit 状态不稳定，取消恢复" ;;
      esac
    done
    journals=(messages.db-wal messages.db-shm messages.db-journal)
    social="$PAGEHUB_ROOT/state/social"
    settings="$PAGEHUB_ROOT/state/portal/ui-settings.json"
    stage='' pending='' committed=false
    trap finish_restore EXIT
    systemctl stop pagehub-social pagehub-manager
    # 安全备份与普通备份采用相同格式，失败后可直接交给同一恢复入口。
    safety="$PAGEHUB_ROOT/backups/portal-before-restore-$(date -u +%Y%m%dT%H%M%S)-$$"
    backup_portal "$safety"
    stage="$(mktemp -d "$social/.restore-XXXXXXXX")"
    install -m 0600 -o pagehub-social -g pagehub "$snapshot/messages.db" "$stage/candidate"
    if [[ -f "$snapshot/portal/ui-settings.json" ]]; then
      pending="$(mktemp "$settings.restore-XXXXXXXX")"
      install -m 0600 -o pagehub -g pagehub "$snapshot/portal/ui-settings.json" "$pending"
    fi
    verify_portal "$snapshot" "$stage/images"
    cmp -- "$snapshot/messages.db" "$stage/candidate"
    if [[ -n "$pending" ]]; then cmp -- "$snapshot/portal/ui-settings.json" "$pending"; fi
    # 先恢复按内容命名的图片。直到配置提交成功，旧配置和图片仍可使用。
    if [[ -s "$stage/images" ]]; then
      images="$PAGEHUB_ROOT/state/portal/images"
      [[ ! -L "$images" ]] || die '展示图片目录不能是链接'
      install -d -m 0750 -o pagehub -g pagehub "$images"
      while IFS= read -r name; do
        install -m 0600 -o pagehub -g pagehub "$snapshot/portal/images/$name" "$stage/image"
        digest="${name##*-}"
        [[ "$(sha256sum "$stage/image" | cut -d ' ' -f1)" == "${digest%.png}" ]] || die '待恢复图片摘要不一致'
        mv -fT -- "$stage/image" "$images/$name"
      done < "$stage/images"
    fi
    ln -- "$social/messages.db" "$stage/messages.db"
    for name in "${journals[@]}"; do
      if [[ -f "$social/$name" ]]; then mv -T -- "$social/$name" "$stage/$name"; fi
    done
    mv -fT -- "$stage/candidate" "$social/messages.db"
    if [[ -n "$pending" ]]; then mv -fT -- "$pending" "$settings"; fi
    committed=true
    log '弹幕与展示配置已恢复，离线审核记录须与当前登记版本重新核对'
    ;;
  *) die '用法: portal-state.sh [backup|restore <备份目录>]' ;;
esac
