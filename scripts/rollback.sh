#!/usr/bin/env bash
source "$(dirname -- "${BASH_SOURCE[0]}")/lib/common.sh"
source "$(dirname -- "${BASH_SOURCE[0]}")/lib/release.sh"
require_root
require_install
[[ $# == 0 ]] || die '用法: pagehub rollback self'
platform_lock
previous="$(cat "$PAGEHUB_ROOT/state/previous-release")"
releases="$(realpath -e -- "$PAGEHUB_ROOT/releases")"
[[ ! -L "$previous" ]] || die '上一个版本不能是符号链接'
previous="$(realpath -e -- "$previous")"
[[ "$(dirname -- "$previous")" == "$releases" && -x "$previous/bin/pagehub-runner" ]] || die '上一个版本无效'
current="$(readlink -f "$PAGEHUB_ROOT/current")"
[[ "$previous" != "$current" ]] || die '上一版本与当前版本相同'
if [[ -f "$PAGEHUB_ROOT/config/pagehub.yaml" ]]; then
  "$previous/bin/pagehub-runner" desired validate -c "$PAGEHUB_ROOT/config/pagehub.yaml"
fi
recover_current() {
  trap - EXIT
  log '回滚未通过验收，恢复切换前的版本及路由'
  set_current_release "$current"
  restore_platform_services
  exit 1
}
set_current_release "$previous"
trap recover_current EXIT
runner gateway reload
restart_platform_services
record_previous_release "$current"
trap - EXIT
