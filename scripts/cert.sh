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
  setup)
    [[ $# -le 2 ]] || die '请勿在命令行传入凭据'
    method="${2:-}"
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
        printf '%s\n%s\n' "$id" "$token" | runner cert setup "$method"
        unset id token
        log '已选择 Caddy DNS-01。请核对穿透目标并关闭 frpc 自动 HTTPS。'
        ;;
      *) die '不支持的证书方式' ;;
    esac
    ;;
  *) die '用法: pagehub cert status|setup|check|renew|import|logs' ;;
esac
