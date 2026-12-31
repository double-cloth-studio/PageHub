#!/usr/bin/env bash
set -Eeuo pipefail
source "$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)/scripts/lib/common.sh"
require_root
command="${1:-status}"
[[ $# == 0 ]] || shift
if [[ "$command" == uninstall && ( $# == 0 || "$1" == self || "$1" == --dry-run || "$1" == --yes ) ]]; then
  if [[ "${1:-}" == self ]]; then shift; fi
  exec bash "$PAGEHUB_SOURCE/uninstall.sh" "$@"
fi
require_install
case "$command" in
  cert) bash "$PAGEHUB_ROOT/current/scripts/cert.sh" "$@" ;;
  export) bash "$PAGEHUB_ROOT/current/scripts/transfer.sh" export "$@" ;;
  mode|tunnel)
    [[ "${1:-}" != recover ]] || die '内部启动命令不可直接使用'
    platform_lock
    if [[ "$command" == tunnel ]]; then
      bash "$PAGEHUB_ROOT/current/scripts/entrypoint.sh" configure "$@"
    else
      [[ "${1:-}" != configure ]] || die '使用 pagehub tunnel set 配置隧道'
      bash "$PAGEHUB_ROOT/current/scripts/entrypoint.sh" "$@"
    fi
    ;;
  plan|apply|uninstall) runner desired "$command" "$@" ;;
  start|stop|restart) runner app "$command" "$@" ;;
  admin)
    [[ $# == 1 && "$1" == set-password ]] || die '用法: pagehub.sh admin set-password'
    platform_lock
    read -r -s -p '设置管理员密码（至少 6 个字符，最多 256 字节）: ' password; printf '\n'
    read -r -s -p '再次输入密码: ' repeated; printf '\n'
    [[ "$password" == "$repeated" ]] || die '两次密码不一致'
    printf '%s\n' "$password" | "$PAGEHUB_ROOT/current/bin/pagehub-manager" set-password
    chown root:pagehub "$PAGEHUB_ROOT/secrets/admin-password.json"
    systemctl restart pagehub-manager
    ;;
  offline)
    case "${1:-}" in
      fingerprint) "$PAGEHUB_ROOT/current/bin/pagehub-manager" offline-fingerprint "${@:2}" ;;
      approve) platform_lock; "$PAGEHUB_ROOT/current/bin/pagehub-manager" approve-offline "${@:2}"; runner gateway reload ;;
      *) die '用法: pagehub.sh offline [fingerprint <app-id>|approve <app-id> <记录.json>]' ;;
    esac
    ;;
  backup|restore)
    if [[ "${1:-}" == portal ]]; then
      shift
      bash "$PAGEHUB_ROOT/current/scripts/portal-state.sh" "$command" "$@"
    else
      runner "$command" "$@"
    fi
    ;;
  status|compose-review|app|doctor|remove-app|gateway) runner "$command" "$@" ;;
  rollback)
    if [[ "${1:-}" == self ]]; then
      [[ $# == 1 ]] || die '用法: pagehub rollback self'
      bash "$PAGEHUB_ROOT/current/scripts/rollback.sh"
    else
      runner rollback "$@"
    fi
    ;;
  pack-node) runner pack-node "$@" ;;
  add-node)
    [[ $# -ge 2 ]] || die '用法: pagehub add-node <id> <源码目录> [打包选项] [--dry-run|--approved-sha256 摘要]'
    id="$1"; directory="$2"; shift 2
    stage="$(mktemp -d)"
    trap 'rm -rf -- "$stage"' EXIT
    pack_args=(); import_args=()
    while (( $# )); do
      case "$1" in
        --dry-run|--approved-sha256=*) import_args+=("$1"); shift ;;
        --approved-sha256) [[ $# -ge 2 ]] || die '缺少应用包摘要'; import_args+=("$1" "$2"); shift 2 ;;
        *) pack_args+=("$1"); shift ;;
      esac
    done
    runner pack-node "$id" "$directory" "$stage/node.zip" "${pack_args[@]}"
    bash "$PAGEHUB_ROOT/current/pagehub.sh" add-app "$stage/node.zip" "${import_args[@]}"
    ;;
  add-app|update|adopt-app)
    if [[ "$command" == update && ( $# -lt 2 || "${1:-}" == --* || "${2:-}" == --* ) ]]; then
      runner desired update "$@"
      exit
    fi
    [[ $# -gt 0 ]] || die '需要应用包路径，update 还需应用 ID'
    dry=false; approved=false
    for arg in "$@"; do [[ "$arg" != --dry-run ]] || dry=true; [[ "$arg" != --approved-sha256* ]] || approved=true; done
    if [[ "$dry" == true || "$approved" == true ]]; then runner "$command" "$@"; exit; fi
    preview="$(runner "$command" "$@" --dry-run)"
    printf '%s\n' "$preview"
    [[ -t 0 ]] || die '非交互导入需要审核来源并传入 --approved-sha256 <精确包摘要>'
    read -r -p '已审核应用来源、代码、权限和持久化影响？输入 TRUST 确认: ' answer
    [[ "$answer" == TRUST ]] || die '未确认导入'
    digest="$(printf '%s' "$preview" | python3 -c 'import json,sys; print(json.load(sys.stdin)["sha256"])')"
    runner "$command" "$@" --approved-sha256 "$digest"
    ;;
  logs)
    case "${1:-}" in
      server) runner cert logs ;;
      tunnel|wsl) journalctl -u pagehub-wsl -n 100 --no-pager ;;
      gateway|portal) platform_compose "$1" logs --tail 100 ;;
      manager|runner|social|updater) journalctl -u "pagehub-$1" -n 100 --no-pager ;;
      --app) shift; runner logs "$@" ;;
      *) runner logs "$@" ;;
    esac
    ;;
  platform-update) bash "$PAGEHUB_ROOT/current/scripts/update.sh" "$@" ;;
  platform-rollback)
    [[ $# == 0 ]] || die '用法: pagehub platform-rollback'
    bash "$PAGEHUB_ROOT/current/scripts/rollback.sh"
    ;;
  *) die '未知命令，参见 README.md' ;;
esac
