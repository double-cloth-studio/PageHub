#!/usr/bin/env bash
source "$(dirname -- "${BASH_SOURCE[0]}")/lib/common.sh"
source "$(dirname -- "${BASH_SOURCE[0]}")/lib/release.sh"
require_root
require_install
platform_lock
if [[ $# == 2 && "$2" == --self ]]; then
  # prepare-self 与本脚本分别持锁，切换前须排除两次加锁间的平台或配置漂移。
  approved_stage="$(runner desired verify-self)"
  [[ "$approved_stage" == "$1" ]] || die '平台暂存目录与审批不一致'
  set -- "$1"
fi
[[ $# == 1 && -d "$1" ]] || die '用法: pagehub.sh platform-update <已解压版本目录>'
export PAGEHUB_SOURCE="$(cd -- "$1" && pwd)"
[[ -f "$PAGEHUB_SOURCE/VERSION" && -f "$PAGEHUB_SOURCE/scripts/deploy.sh" ]] || die '版本目录无效'
snapshot="$PAGEHUB_ROOT/backups/platform-$(date -u +%Y%m%dT%H%M%S)-$$"
mkdir -m 700 "$snapshot"
cp -a "$PAGEHUB_ROOT/config" "$PAGEHUB_ROOT/secrets" "$snapshot/"
old="$(readlink -f "$PAGEHUB_ROOT/current")"
if [[ -f "$PAGEHUB_ROOT/state/previous-release" ]]; then cp -a "$PAGEHUB_ROOT/state/previous-release" "$snapshot/previous-release"; fi
bash "$PAGEHUB_SOURCE/scripts/build.sh"
if [[ -f "$PAGEHUB_ROOT/config/pagehub.yaml" ]]; then
  "$PAGEHUB_SOURCE/bin/pagehub-runner" desired validate -c "$PAGEHUB_ROOT/config/pagehub.yaml"
fi
recover_old() {
  trap - EXIT
  log '升级失败，恢复旧平台版本'
  set_current_release "$old"
  cp -a "$snapshot/config/." "$PAGEHUB_ROOT/config/"
  cp -a "$snapshot/secrets/." "$PAGEHUB_ROOT/secrets/"
  if [[ ! -f "$snapshot/config/offline-images.json" ]]; then rm -f "$PAGEHUB_ROOT/config/offline-images.json"; fi
  if [[ -f "$snapshot/previous-release" ]]; then record_previous_release "$(cat "$snapshot/previous-release")"; else rm -f "$PAGEHUB_ROOT/state/previous-release"; fi
  restore_platform_services
  exit 1
}
trap recover_old EXIT
bash "$PAGEHUB_SOURCE/scripts/configure.sh"
bash "$PAGEHUB_SOURCE/scripts/deploy.sh"
restart_platform_services
date -u +%FT%TZ > "$PAGEHUB_ROOT/current/.pagehub-verified"
trap - EXIT
if [[ -f "$PAGEHUB_ROOT/config/pagehub.yaml" ]]; then
  retain="$(runner desired retention)"
  if ! python3 "$PAGEHUB_ROOT/current/scripts/prune-platform.py" "$PAGEHUB_ROOT" "$retain"; then log '历史版本清理失败，请检查权限与 previous-release 引用'; fi
fi
log '平台更新完成，应用数据与独立版本保持在稳定目录'
