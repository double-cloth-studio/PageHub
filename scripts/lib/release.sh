#!/usr/bin/env bash

# 源码包与安装目录使用同一份清单，解压后的无 Git 目录也能再次发布。
copy_release_source() {
  local destination="$1" name
  local -a entries=(
    LICENSE README.md VERSION install.sh pagehub.sh restart.sh uninstall.sh
    .dockerignore apps backend config/policies config/schema
    config/apps.yaml.example config/pagehub.yaml.example config/managed-apps.yaml.example config/certificate.json.example config/settings.example.json
    docs frontend infrastructure scripts tests
  )
  for name in AGENTS.md DESIGN.md CLAUDE.md .github .gitattributes .gitignore package.json; do
    if [[ -e "$PAGEHUB_SOURCE/$name" ]]; then entries+=("$name"); fi
  done
  tar -C "$PAGEHUB_SOURCE" --exclude=.git --exclude=node_modules --exclude=frontend/dist \
    --exclude=frontend/public/assets/avatar.webp --exclude=docs/images/pagehub.png \
    --exclude=.env --exclude='.env.*' --exclude=.npmrc --exclude=.netrc --exclude=.git-credentials \
    --exclude=.ssh --exclude=id_rsa --exclude=id_ecdsa --exclude=id_ed25519 \
    --exclude='*.key' --exclude='*.pem' --exclude='*.p12' --exclude='*.pfx' \
    --exclude='*.log' --exclude=__pycache__ --exclude='*.pyc' --exclude='*.test' --exclude='*.exe' \
    --exclude=coverage --exclude=playwright-report --exclude=test-results \
    -cf - "${entries[@]}" | tar -C "$destination" -xf -
  for name in .env.example apps/_template/.env.example; do
    if [[ -f "$PAGEHUB_SOURCE/$name" ]]; then cp -a "$PAGEHUB_SOURCE/$name" "$destination/$name"; fi
  done
  python3 "$PAGEHUB_SOURCE/scripts/source-version.py" "$PAGEHUB_SOURCE" "$destination/source-version.json"
}

copy_release_build() {
  local destination="$1" binary
  [[ -f "$PAGEHUB_SOURCE/frontend/dist/index.html" ]] || die '请先执行 scripts/build.sh 构建前端'
  mkdir -p "$destination/bin" "$destination/frontend/dist"
  for binary in pagehub-runner pagehub-manager pagehub-social pagehub-caddy; do
    [[ -x "$PAGEHUB_SOURCE/bin/$binary" ]] || die "请先执行 scripts/build.sh 构建 $binary"
    cp -a "$PAGEHUB_SOURCE/bin/$binary" "$destination/bin/"
  done
  cp -a "$PAGEHUB_SOURCE/frontend/dist/." "$destination/frontend/dist/"
}

set_current_release() {
  ln -sfnT "$1" "$PAGEHUB_ROOT/current.pending"
  mv -Tf "$PAGEHUB_ROOT/current.pending" "$PAGEHUB_ROOT/current"
}

record_previous_release() {
  local path="$PAGEHUB_ROOT/state/previous-release"
  printf '%s\n' "$1" > "$path.pending"
  mv -Tf "$path.pending" "$path"
}

# 切换后由目标版本重新安装单元。start-services.sh 已包含完整健康检查。
restart_platform_services() (
  export PAGEHUB_SOURCE="$PAGEHUB_ROOT/current"
  bash "$PAGEHUB_SOURCE/scripts/enable-autostart.sh"
  systemctl restart pagehub-runner pagehub-manager
  if [[ -x "$PAGEHUB_SOURCE/bin/pagehub-social" ]]; then
    systemctl restart pagehub-social
  elif systemctl is-active --quiet pagehub-social; then
    systemctl stop pagehub-social
  fi
  bash "$PAGEHUB_SOURCE/scripts/start-services.sh"
)

# 回退时网关自身也可能处于故障状态，仍须尝试恢复旧服务。
restore_platform_services() {
  runner gateway reload || log '原路由重载失败，恢复服务后请核对网关并执行 pagehub gateway reload'
  restart_platform_services
}
