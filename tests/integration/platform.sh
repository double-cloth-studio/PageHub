#!/usr/bin/env bash
# 仅在独立临时目录运行真实打包、升级、回滚入口，替换 systemd 和容器调用。
set -Eeuo pipefail
cd -- "$(dirname -- "${BASH_SOURCE[0]}")/../.."
work="$(mktemp -d /tmp/pagehub-test-XXXXXXXX)"
trap 'rm -rf -- "$work"' EXIT
export PAGEHUB_ROOT="$work/root" PAGEHUB_SOURCE="$PWD"
source scripts/lib/common.sh
source scripts/lib/release.sh
if PAGEHUB_ROOT=/// bash scripts/lib/common.sh 2>/dev/null; then die '不应允许安装到文件系统根目录'; fi
PAGEHUB_PUBLIC_ORIGIN='https://[::1]:8443' check_install_endpoints
if (PAGEHUB_ADMIN_PORT="$PAGEHUB_GATEWAY_PORT" check_install_endpoints) 2>/dev/null; then die '未拒绝端口冲突'; fi
if (PAGEHUB_ADMIN_PORT='70000' check_install_endpoints) 2>/dev/null; then die '未拒绝管理端口越界'; fi
if (PAGEHUB_PUBLIC_ORIGIN='https://example.org:65536' check_install_endpoints) 2>/dev/null; then die '未拒绝公开入口端口越界'; fi

mkdir "$work/src" "$work/unpacked"
copy_release_source "$work/src"
export PAGEHUB_SOURCE="$work/src"
mkdir -p "$work/src/"{images,bin,frontend/dist,frontend/node_modules}
for path in pagehub.yaml .env frontend/.env.local config/apps.yaml config/pagehub.env \
  runtime.env offline.env images/runtime.tar bin/other frontend/dist/index.html frontend/node_modules/local; do
  printf 'fixture\n' > "$work/src/$path"
done
bash "$work/src/scripts/package-release.sh" source
(cd "$work/src/dist" && sha256sum --check ./*.sha256)
tar -C "$work/unpacked" -xzf "$work/src"/dist/*.tar.gz
for path in pagehub.yaml .env frontend/.env.local config/apps.yaml config/pagehub.env \
  runtime.env offline.env images bin frontend/dist frontend/node_modules; do
  [[ ! -e "$work/unpacked/$path" ]] || die "源码包泄露本机文件 $path"
done
for path in .env.example apps/_template/.env.example apps/examples/static-site/dist/index.html \
  scripts/lib/release.sh scripts/go-version.sh install.sh source-version.json backend/go.mod; do
  [[ -f "$work/unpacked/$path" ]] || die "源码包缺少 $path"
done
version="$(bash "$work/unpacked/scripts/go-version.sh")"
grep -Fxq "toolchain go$version" "$work/unpacked/backend/go.mod"
printf 'toolchain go-invalid\n' >> "$work/unpacked/backend/go.mod"
if bash "$work/unpacked/scripts/go-version.sh" 2>/dev/null; then die '不应接受无效的工具链版本'; fi

mkdir -p "$PAGEHUB_ROOT/"{state,config,secrets,backups}
touch "$PAGEHUB_ROOT/state/install-state.json"
scripts="$work/unpacked/scripts"
cat >> "$scripts/lib/common.sh" <<'SH'
require_root() { :; }
platform_lock() { :; }
systemctl() { printf '%s\n' "$*" >> "$PAGEHUB_ROOT/state/units"; }
install() { cp -- "${@: -2}"; }
# Git Bash 不支持 mkdir -m，Linux CI 仍运行原始权限命令。
if [[ "$OSTYPE" == msys* || "$OSTYPE" == cygwin* ]]; then
  mkdir() { if [[ "$1" == -m ]]; then shift 2; fi; command mkdir "$@"; }
fi
curl() {
  printf '%s\n' "$*" >> "$PAGEHUB_ROOT/state/probes"
  [[ "$*" != *"${FAIL_PROBE:-no-failure}"* ]]
}
SH
for name in current previous candidate; do
  release="$PAGEHUB_ROOT/releases/$name"
  mkdir -p "$release/"{bin,scripts}
  touch "$release/scripts/enable-autostart.sh" "$release/bin/pagehub-social"
  cat > "$release/bin/pagehub-runner" <<'SH'
#!/usr/bin/env bash
echo "$(readlink -f "$PAGEHUB_ROOT/current") $*" >> "$PAGEHUB_ROOT/state/runner"
SH
  chmod +x "$release/bin/"*
  cat > "$release/scripts/start-services.sh" <<'SH'
release="$(readlink -f "$PAGEHUB_ROOT/current")"
echo "$release" >> "$PAGEHUB_ROOT/state/start"
[[ "${release##*/}" != "${FAIL_RELEASE:-}" ]]
SH
done
current="$PAGEHUB_ROOT/releases/current"
previous="$PAGEHUB_ROOT/releases/previous"
candidate="$PAGEHUB_ROOT/releases/candidate"
export MSYS=winsymlinks:nativestrict
set_current_release "$current"
record_previous_release "$previous"
check_release() {
  [[ "$(readlink -f "$PAGEHUB_ROOT/current")" == "$1" ]]
  [[ "$(cat "$PAGEHUB_ROOT/state/previous-release")" == "$2" ]]
  [[ "$(tail -1 "$PAGEHUB_ROOT/state/start")" == "$1" ]]
  [[ "$(tail -1 "$PAGEHUB_ROOT/state/runner")" == "$1 gateway reload" ]]
}
if FAIL_RELEASE=previous bash "$scripts/rollback.sh" 2>"$work/error"; then die '异常版本回滚应失败'; fi
grep -Fxq "$previous" "$PAGEHUB_ROOT/state/start"
check_release "$current" "$previous"
bash "$scripts/rollback.sh"
check_release "$previous" "$current"

touch "$candidate/VERSION" "$candidate/scripts/build.sh" "$candidate/scripts/configure.sh"
cat > "$candidate/scripts/deploy.sh" <<'SH'
set -Eeuo pipefail
touch "$PAGEHUB_ROOT/config/offline-images.json"
echo invalid > "$PAGEHUB_ROOT/state/previous-release"
ln -sfnT "$PAGEHUB_SOURCE" "$PAGEHUB_ROOT/current"
SH
if FAIL_RELEASE=candidate bash "$scripts/update.sh" "$candidate" 2>"$work/error"; then die '异常版本升级应失败'; fi
grep -Fxq "$candidate" "$PAGEHUB_ROOT/state/start"
check_release "$previous" "$current"
[[ ! -e "$PAGEHUB_ROOT/config/offline-images.json" ]]
if FAIL_PROBE=social bash "$scripts/healthcheck.sh" 2>"$work/error"; then die '探测失败应影响退出状态'; fi
[[ "$(grep -c -- '--max-time 5 --retry-max-time 60' "$PAGEHUB_ROOT/state/probes")" == 4 ]]
grep -q 'recover --check' "$PAGEHUB_ROOT/state/runner"
bash "$scripts/healthcheck.sh"
log '发布内容、升级失败恢复、回滚及健康检查通过'

# 在临时数据库中验证真正的摘要与安全快照，替代命令仅复制已关闭的测试库。
mkdir -p "$PAGEHUB_ROOT/state/"{social,portal}
cat > "$previous/bin/pagehub-social" <<'SH'
#!/usr/bin/env bash
[[ "$1" == backup ]] || exit 1
cp -- "$PAGEHUB_ROOT/state/social/messages.db" "$2"
SH
database="$PAGEHUB_ROOT/state/social/messages.db"
settings="$PAGEHUB_ROOT/state/portal/ui-settings.json"
python3 - "$database" <<'PY'
import sqlite3, sys
connection = sqlite3.connect(sys.argv[1])
connection.executescript('''
CREATE TABLE messages(id, content, created_at, sender_hash, visible);
CREATE TABLE settings(id, enabled);
INSERT INTO settings VALUES(1,1);
''')
connection.close()
PY
echo '{"schemaVersion":1,"revision":1}' > "$settings"
bash "$scripts/portal-state.sh" backup
snapshots=("$PAGEHUB_ROOT/backups"/portal-*)
backup="${snapshots[0]}"
cp -a "$backup" "$work/incomplete"
grep -v messages.db "$backup/SHA256SUMS" > "$work/incomplete/SHA256SUMS"
: > "$PAGEHUB_ROOT/state/units"
if bash "$scripts/portal-state.sh" restore "$work/incomplete" 2>"$work/error"; then die '遗漏数据库摘要的快照应被拒绝'; fi
[[ ! -s "$PAGEHUB_ROOT/state/units" ]] || die '校验失败不应访问 systemd'
echo '{"schemaVersion":1,"revision":2}' > "$settings"
bash "$scripts/portal-state.sh" restore "$backup"
grep -q '"revision":1' "$settings"
bash "$scripts/portal-state.sh" restore "$PAGEHUB_ROOT/backups"/portal-before-restore-*
grep -q '"revision":2' "$settings"
grep -q '^start pagehub-social pagehub-manager$' "$PAGEHUB_ROOT/state/units"
log '门户备份、拒绝不完整快照和安全备份恢复通过'
