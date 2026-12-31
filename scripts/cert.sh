#!/usr/bin/env bash
source "$(dirname -- "${BASH_SOURCE[0]}")/lib/common.sh"
require_root
check_install_endpoints
case "${1:-status}" in
  status|logs|check|renew) runner cert "$@" ;;
  import)
    [[ $# == 3 ]] || die '用法: pagehub cert import <fullchain.pem> <private.key>'
    runner cert "$@"
    log '已校验证书、私钥与信任链。直连和穿透入口将使用导入证书，更新时请重新导入。'
    ;;
  unstage)
    [[ $# == 2 ]] || die '用法: pagehub cert unstage <alidns|tencentcloud|cloudflare|import>'
    runner cert "$@"
    log '已撤销备用材料，不影响当前入口。'
    ;;
  setup|stage)
    if [[ "$1" == stage && "${2:-}" == import && $# == 4 ]]; then
      runner cert "$@"
      log '已校验并准备导入证书，当前入口未变。'
      exit 0
    fi
    [[ $# -le 2 ]] || die '请勿在命令行传入凭据'
    method="${2:-}"
    if [[ "$1" == stage ]]; then
      case "$method" in
        alidns|tencentcloud|cloudflare) ;;
        *) die '用法: pagehub cert stage <alidns|tencentcloud|cloudflare> 或 stage import <fullchain.pem> <private.key>' ;;
      esac
    fi
    if [[ -z "$method" ]]; then
      log '直连推荐 auto，穿透自有域名推荐 alidns、tencentcloud 或 cloudflare，官方托管用 sakura。已有证书请用 cert import。'
      read -r -p '证书方式 (auto/sakura/alidns/tencentcloud/cloudflare): ' method
    fi
    case "$method" in
      auto|sakura)
        runner cert setup auto
        log '直连使用 Caddy 自动 HTTPS，穿透由 frpc 终止 TLS 并转发到公开 HTTP 网关。'
        ;;
      alidns|tencentcloud|cloudflare)
        set +x
        id=''
        if [[ "$method" != cloudflare ]]; then
          read -r -s -p 'AccessKey ID 或 SecretId: ' id
          printf '\n'
        fi
        read -r -s -p 'AccessKey Secret、SecretKey 或 Cloudflare API Token: ' token
        printf '\n'
        printf '%s\n%s\n' "$id" "$token" | runner cert "$1" "$method"
        unset id token
        if [[ "$1" == stage ]]; then
          log '已准备 DNS-01 凭据，当前入口未变。请在平台维护中检查证书并选择策略。'
        else
          log '已选择 Caddy DNS-01。请核对穿透目标并关闭 frpc 自动 HTTPS。'
        fi
        ;;
      *) die '不支持的证书方式' ;;
    esac
    ;;
  *) die '用法: pagehub cert status|setup|stage|unstage|check|renew|import|logs' ;;
esac
