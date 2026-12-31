#!/usr/bin/env bash
source "$(dirname -- "${BASH_SOURCE[0]}")/lib/common.sh"
require_root
unit_dir=/etc/systemd/system
bin_dir=/usr/local/bin
check_target() {
  [[ ! -L "$1" && ( ! -e "$1" || -f "$1" ) ]] || die "安装目标不是普通文件，请先核对 $1"
}
check_target "$bin_dir/pagehub"
staged="$(mktemp -d "$unit_dir/.pagehub-XXXXXXXX")"
launcher=
cleanup() {
  if [[ -n "$launcher" ]]; then rm -f -- "$launcher"; fi
  rm -f -- "$staged/"*.service
  rmdir -- "$staged"
}
trap cleanup EXIT

# 校验整组候选单元后再逐文件替换。临时文件和目标在同一文件系统。
for name in pagehub pagehub-runner pagehub-manager pagehub-social pagehub-updater pagehub-server pagehub-wsl; do
  check_target "$unit_dir/$name.service"
  sed "s|/srv/pagehub|$PAGEHUB_ROOT|g" "$PAGEHUB_ROOT/current/infrastructure/systemd/$name.service" > "$staged/$name.service"
done
chmod 0644 "$staged/"*.service
systemd-analyze verify "$staged/"*.service
launcher="$(mktemp "$bin_dir/.pagehub-XXXXXXXX")"
printf '#!/usr/bin/env bash\nexport PAGEHUB_ROOT=%q\nexec bash %q/current/pagehub.sh "$@"\n' "$PAGEHUB_ROOT" "$PAGEHUB_ROOT" > "$launcher"
chmod 0755 "$launcher"
for unit in "$staged/"*.service; do
  mv -fT -- "$unit" "$unit_dir/${unit##*/}"
done
mv -fT -- "$launcher" "$bin_dir/pagehub"
systemctl daemon-reload
systemctl enable docker.service pagehub.service pagehub-runner.service pagehub-manager.service pagehub-social.service
