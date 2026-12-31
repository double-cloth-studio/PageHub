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
PAGEHUB_PUBLIC_ORIGIN='http://example.org:65535' check_install_endpoints
if (PAGEHUB_PUBLIC_ORIGIN='https://[a::b::1]' check_install_endpoints) 2>/dev/null; then die '未拒绝无效 IPv6 地址'; fi
if (PAGEHUB_PUBLIC_ORIGIN='https://example.org:0' check_install_endpoints) 2>/dev/null; then die '未拒绝零端口'; fi
if (PAGEHUB_ADMIN_PORT="$PAGEHUB_GATEWAY_PORT" check_install_endpoints) 2>/dev/null; then die '未拒绝端口冲突'; fi
if (PAGEHUB_ADMIN_PORT='70000' check_install_endpoints) 2>/dev/null; then die '未拒绝管理端口越界'; fi
if (PAGEHUB_PUBLIC_ORIGIN='https://example.org:65536' check_install_endpoints) 2>/dev/null; then die '未拒绝公开入口端口越界'; fi

mkdir "$work/src" "$work/unpacked"
(
  chown() { :; }
  printf 'original\n' | write_initial_file "$work/config" 0600
  if printf 'changed\n' | write_initial_file "$work/config" 0600 2>/dev/null; then die '初始化不能覆盖已有文件'; fi
  grep -Fxq original "$work/config"
  if write_initial_file "$work/empty" </dev/null 2>/dev/null; then die '初始化不应提交空文件'; fi
  [[ ! -e "$work/empty" && -z "$(find "$work" -name '*.pending-*' -print -quit)" ]]
)
copy_release_source "$work/src"
export PAGEHUB_SOURCE="$work/src"
mkdir -p "$work/src/"{images,bin,frontend/dist,frontend/node_modules}
for path in config/settings.local.json config/profile.local.json config/managed-apps.yaml config/certificate.json \
  frontend/public/assets/avatar.webp docs/images/pagehub.png \
  frontend/.npmrc apps/_template/.netrc backend/id_ed25519 scripts/signing.p12 frontend/private.pfx \
  pagehub.yaml .env frontend/.env.local config/apps.yaml config/pagehub.env backend/dev.key frontend/private.pem scripts/local.pyc \
  runtime.env offline.env images/runtime.tar bin/other frontend/dist/index.html frontend/node_modules/local; do
  printf 'fixture\n' > "$work/src/$path"
done
bash "$work/src/scripts/package-release.sh" source
(cd "$work/src/dist" && sha256sum --check ./*.sha256)
tar -C "$work/unpacked" -xzf "$work/src"/dist/*.tar.gz
for path in config/settings.local.json config/profile.local.json config/managed-apps.yaml config/certificate.json \
  frontend/public/assets/avatar.webp docs/images/pagehub.png \
  frontend/.npmrc apps/_template/.netrc backend/id_ed25519 scripts/signing.p12 frontend/private.pfx \
  pagehub.yaml .env frontend/.env.local config/apps.yaml config/pagehub.env backend/dev.key frontend/private.pem scripts/local.pyc \
  runtime.env offline.env images bin frontend/dist frontend/node_modules; do
  [[ ! -e "$work/unpacked/$path" ]] || die "源码包泄露本机文件 $path"
done
for path in VERSION .env.example apps/_template/.env.example apps/examples/static-site/dist/index.html \
  config/pagehub.yaml.example config/managed-apps.yaml.example config/schema/pagehub.schema.json \
  scripts/lib/release.sh scripts/go-version.sh install.sh source-version.json backend/go.mod \
  infrastructure/https/go.mod infrastructure/https/go.sum config/certificate.json.example config/schema/certificate.schema.json \
  scripts/https.sh scripts/cert.sh package.json frontend/dev/example.mjs config/settings.example.json frontend/public/assets/default-avatar.webp; do
  [[ -f "$work/unpacked/$path" ]] || die "源码包缺少 $path"
  cmp -- "$work/src/$path" "$work/unpacked/$path" || die "源码包内容不一致 $path"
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
systemctl() {
  printf '%s\n' "$*" >> "$PAGEHUB_ROOT/state/units"
  if [[ "$1" == show || "$1" == is-active ]]; then
    local state=active
    if [[ "${!#}" == pagehub-manager ]]; then state="${MANAGER_STATE:-active}"; fi
    if [[ "$state" == unavailable ]]; then return 1; fi
    if [[ "$1" == show ]]; then printf '%s\n' "$state"; else [[ "$state" == active ]]; fi
  fi
}
install() {
  if [[ "$1" == -d ]]; then mkdir -p -- "${!#}"; else cp -- "${@: -2}"; fi
}
mv() {
  if [[ "${FAIL_PORTAL_CONFIG:-}" == true && "${!#}" == "$PAGEHUB_ROOT/state/portal/ui-settings.json" ]]; then
    return 1
  fi
  command mv "$@"
}
# Git Bash 不支持 mkdir -m，Linux CI 仍运行原始权限命令。
if [[ "$OSTYPE" == msys* || "$OSTYPE" == cygwin* ]]; then
  mkdir() { if [[ "$1" == -m ]]; then shift 2; fi; command mkdir "$@"; }
fi
curl() {
  printf '%s\n' "$*" >> "$PAGEHUB_ROOT/state/probes"
  [[ "$*" != *"${FAIL_PROBE:-no-failure}"* ]]
}
SH
# 固定到解包副本和临时输出目录，禁止调用主机上的 systemctl。
units="$work/units"
commands="$work/commands"
mkdir -p "$units" "$commands" "$PAGEHUB_ROOT/current/infrastructure"
cp -r "$work/unpacked/infrastructure/systemd" "$PAGEHUB_ROOT/current/infrastructure/"
sed -e "s|/etc/systemd/system|$units|g" -e "s|/usr/local/bin|$commands|g" \
  "$scripts/enable-autostart.sh" > "$scripts/test-autostart.sh"
if grep -Eq '/etc/systemd/system|/usr/local/bin' "$scripts/test-autostart.sh"; then die '未隔离系统安装路径'; fi
cat >> "$scripts/lib/common.sh" <<'SH'
systemd-analyze() {
  [[ "$1" == verify && $# == 8 ]] || return 1
  shift
  for unit in "$@"; do [[ -s "$unit" ]] || return 1; done
  [[ "${FAIL_VERIFY:-}" != true ]]
}
SH
printf 'original\n' > "$units/pagehub.service"
printf 'original\n' > "$commands/pagehub"
if FAIL_VERIFY=true bash "$scripts/test-autostart.sh" 2>"$work/error"; then die '不应安装校验失败的单元'; fi
grep -Fxq original "$units/pagehub.service" && grep -Fxq original "$commands/pagehub" || die '校验失败覆盖了原单元或命令'
[[ ! -e "$PAGEHUB_ROOT/state/units" && ! -e "$units/pagehub-runner.service" ]] || die '校验失败仍启用了服务'
mkdir "$units/pagehub-wsl.service"
if bash "$scripts/test-autostart.sh" 2>"$work/error"; then die '拒绝覆盖异常单元路径'; fi
[[ ! -e "$units/pagehub-manager.service" ]] || die '目标异常时单元被部分替换'
rmdir "$units/pagehub-wsl.service"
bash "$scripts/test-autostart.sh"
grep -Fq "$PAGEHUB_ROOT/current/bin/pagehub-runner serve" "$units/pagehub-runner.service"
grep -Fq "$PAGEHUB_ROOT/current/pagehub.sh" "$commands/pagehub"
printf 'echo "$PAGEHUB_ROOT $1"\n' > "$PAGEHUB_ROOT/current/pagehub.sh"
[[ "$(PAGEHUB_ROOT= bash "$commands/pagehub" status)" == "$PAGEHUB_ROOT status" ]] || die '命令入口没有传递根目录和参数'
[[ -x "$commands/pagehub" && "$(find "$units" "$commands" -name '.pagehub-*' -print -quit)" == "" ]]
grep -Fxq daemon-reload "$PAGEHUB_ROOT/state/units"
rm -f -- "$PAGEHUB_ROOT/state/units"
mv "$PAGEHUB_ROOT/current" "$work/verified-services"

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

# 错位的预览参数不能在命令转发时丢失，否则会执行真实切换。
if PAGEHUB_SOURCE="$work/unpacked" bash "$scripts/../pagehub.sh" rollback self --dry-run 2>"$work/error"; then die '平台回滚不应忽略预览参数'; fi
if PAGEHUB_SOURCE="$work/unpacked" bash "$scripts/../pagehub.sh" platform-rollback --dry-run 2>"$work/error"; then die '回滚别名不应忽略预览参数'; fi
if bash "$scripts/../restart.sh" --boot --check 2>"$work/error"; then die '恢复脚本不应忽略检查参数'; fi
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
image_dir="$PAGEHUB_ROOT/state/portal/images"
mkdir "$image_dir"
touch "$PAGEHUB_ROOT/state/portal/settings.lock"
printf 'test-avatar' > "$work/avatar"
avatar="avatar-$(sha256sum "$work/avatar" | cut -d ' ' -f1).png"
cp "$work/avatar" "$image_dir/$avatar"
printf 'test-background' > "$work/background"
background="background-$(sha256sum "$work/background" | cut -d ' ' -f1).png"
cp "$work/background" "$image_dir/$background"
printf '{"schemaVersion":1,"revision":1,"profile":{"avatarPath":"/_pagehub/api/portal/images/%s","backgroundPaths":["/assets/landscape.jpg","/_pagehub/api/portal/images/%s"]}}\n' "$avatar" "$background" > "$settings"
bash "$scripts/portal-state.sh" backup
snapshots=("$PAGEHUB_ROOT/backups"/portal-*)
backup="${snapshots[0]}"
cp -a "$backup" "$work/incomplete"
grep -v messages.db "$backup/SHA256SUMS" > "$work/incomplete/SHA256SUMS"
: > "$PAGEHUB_ROOT/state/units"
if bash "$scripts/portal-state.sh" restore "$work/incomplete" 2>"$work/error"; then die '遗漏数据库摘要的快照应被拒绝'; fi
[[ ! -s "$PAGEHUB_ROOT/state/units" ]] || die '校验失败不应访问 systemd'
cp -a "$backup" "$work/no-image"
rm "$work/no-image/portal/images/$avatar"
grep -v "$avatar" "$backup/SHA256SUMS" > "$work/no-image/SHA256SUMS"
if bash "$scripts/portal-state.sh" restore "$work/no-image" 2>"$work/error"; then die '快照缺少已引用的头像应拒绝恢复'; fi
[[ ! -s "$PAGEHUB_ROOT/state/units" ]] || die '图片缺失不应停服'
for suffix in wal shm journal; do
  cp -a "$backup" "$work/sidecar-$suffix"
  (
    cd "$work/sidecar-$suffix"
    touch "messages.db-$suffix"
    sha256sum "./messages.db-$suffix" >> SHA256SUMS
  )
  if bash "$scripts/portal-state.sh" restore "$work/sidecar-$suffix" 2>"$work/error"; then die '不应忽略快照中的 SQLite 辅助文件'; fi
  [[ ! -s "$PAGEHUB_ROOT/state/units" ]] || die '快照不是独立数据库时不应停服'
done
for state in unavailable activating deactivating; do
  if MANAGER_STATE="$state" bash "$scripts/portal-state.sh" restore "$backup" 2>"$work/error"; then die '无法确认原服务状态时不应恢复'; fi
  if grep -q '^stop ' "$PAGEHUB_ROOT/state/units"; then die '服务状态未确认就停服'; fi
done
echo '{"schemaVersion":1,"revision":2}' > "$settings"
rm "$image_dir/$avatar" "$image_dir/$background"
MANAGER_STATE=inactive bash "$scripts/portal-state.sh" restore "$backup"
[[ "$(tail -1 "$PAGEHUB_ROOT/state/units")" == 'start pagehub-social' ]] || die '恢复后只应启动原先运行的服务'
grep -q '"revision":1' "$settings"
cmp "$work/avatar" "$image_dir/$avatar"
cmp "$work/background" "$image_dir/$background"
bash "$scripts/portal-state.sh" restore "$PAGEHUB_ROOT/backups"/portal-before-restore-*
grep -q '"revision":2' "$settings"
grep -q '^start pagehub-social pagehub-manager$' "$PAGEHUB_ROOT/state/units"
python3 - "$database" <<'PY'
import sqlite3, sys
with sqlite3.connect(sys.argv[1]) as db:
    db.execute("INSERT INTO messages VALUES('retained', '保留', 0, '', 1)")
PY
for suffix in wal shm journal; do printf '%s' "$suffix" > "$database-$suffix"; done
before="$(sha256sum "$database" "$settings" "$database"-*)"
: > "$PAGEHUB_ROOT/state/units"
if FAIL_PORTAL_CONFIG=true bash "$scripts/portal-state.sh" restore "$backup" 2>"$work/error"; then
  die '配置提交失败应使门户恢复失败'
fi
[[ "$(sha256sum "$database" "$settings" "$database"-*)" == "$before" ]] || die '配置提交失败后数据库与展示配置未同时回退'
grep -q '^start pagehub-social pagehub-manager$' "$PAGEHUB_ROOT/state/units"
[[ -z "$(find "$PAGEHUB_ROOT/state" -name '*.restore*' -print -quit)" ]] || die '门户恢复遗留临时副本'
cp -a "$backup" "$work/invalid"
echo '{"schemaVersion":true,"revision":"错误"}' > "$work/invalid/portal/ui-settings.json"
(cd "$work/invalid" && find . -type f ! -path ./SHA256SUMS -print0 | sort -z | xargs -0 sha256sum > SHA256SUMS)
: > "$PAGEHUB_ROOT/state/units"
if bash "$scripts/portal-state.sh" restore "$work/invalid" 2>"$work/error"; then die '展示配置类型错误应拒绝恢复'; fi
[[ ! -s "$PAGEHUB_ROOT/state/units" ]] || die '校验失败不应访问 systemd'
if bash "$scripts/portal-state.sh" backup extra 2>"$work/error"; then die '备份应拒绝多余参数'; fi
mv "$database" "$work/saved.db"
if bash "$scripts/portal-state.sh" backup 2>"$work/error"; then die '数据库缺失时不应生成新库'; fi
[[ ! -e "$database" ]]
mv "$work/saved.db" "$database"
log '门户备份、拒绝不完整快照和安全备份恢复通过'

bash tests/integration/entrypoint.sh
python3 -B tests/integration/transfer_test.py
