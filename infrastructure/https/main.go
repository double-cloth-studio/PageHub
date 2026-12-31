// PageHub 的独立入口只服务一个域名。所有签发、存储锁和自动续期均由 Caddy 管理。
package main

import (
	"net/http"
	"time"

	_ "github.com/caddy-dns/alidns"
	_ "github.com/caddy-dns/cloudflare"
	_ "github.com/caddy-dns/tencentcloud"
	"github.com/caddyserver/caddy/v2"
	caddycmd "github.com/caddyserver/caddy/v2/cmd"
	"github.com/caddyserver/caddy/v2/modules/caddytls"
	_ "github.com/caddyserver/caddy/v2/modules/standard"
	"github.com/caddyserver/certmagic"
)

func main() {
	// 部分 DNS 模块查询区域时使用独立的后台上下文，限制网络故障时单次调用的等待。
	http.DefaultClient.Timeout = 45 * time.Second
	caddy.RegisterModule(issuer{})
	caddy.RegisterModule(renewAPI{})
	caddycmd.Main()
}

// 仅保留当前策略使用的 CertMagic 配置。原生 ACMEIssuer 负责挑战和账户管理。
type issuer struct {
	caddytls.ACMEIssuer
	config *certmagic.Config
}

func (issuer) CaddyModule() caddy.ModuleInfo {
	return caddy.ModuleInfo{ID: "tls.issuance.pagehub", New: func() caddy.Module { return new(issuer) }}
}

func (i *issuer) SetConfig(c *certmagic.Config) {
	i.ACMEIssuer.SetConfig(c)
	i.config = c
}

type renewAPI struct{ tls *caddytls.TLS }

func (renewAPI) CaddyModule() caddy.ModuleInfo {
	return caddy.ModuleInfo{ID: "admin.api.pagehub", New: func() caddy.Module { return new(renewAPI) }}
}

func (a *renewAPI) Provision(ctx caddy.Context) error {
	if app, err := ctx.AppIfConfigured("tls"); err == nil {
		a.tls = app.(*caddytls.TLS)
	}
	return nil
}

func (a *renewAPI) Routes() []caddy.AdminRoute {
	return []caddy.AdminRoute{{Pattern: "/pagehub/renew", Handler: caddy.AdminHandlerFunc(a.renew)}}
}

// 只在私有管理套接字接受请求。不能由调用者指定域名、强制忽略 ARI 或创建第二个签发任务。
func (a *renewAPI) renew(w http.ResponseWriter, r *http.Request) error {
	if r.Method != http.MethodGet && r.Method != http.MethodPost {
		w.WriteHeader(405)
		return nil
	}
	if a.tls != nil && a.tls.Automation != nil {
		for _, p := range a.tls.Automation.Policies {
			if len(p.Subjects()) != 1 || len(p.Issuers) != 1 {
				continue
			}
			i, ok := p.Issuers[0].(*issuer)
			if !ok || i.config == nil {
				continue
			}
			host := p.Subjects()[0]
			for _, cert := range caddytls.AllMatchingCertificates(host) {
				if !cert.NeedsRenewal(i.config) {
					continue
				}
				if r.Method == http.MethodPost {
					// 存储锁内再次检查有效期。仅当签发成功后才替换单站点缓存。
					if err := i.config.RenewCertSync(r.Context(), host, false); err != nil {
						w.WriteHeader(503)
						return nil
					}
					if _, err := i.config.CacheManagedCertificate(r.Context(), host); err != nil {
						w.WriteHeader(503)
						return nil
					}
				}
				w.WriteHeader(200)
				return nil
			}
		}
	}
	w.WriteHeader(204)
	return nil
}
