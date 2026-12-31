package gateway

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/double-cloth-studio/PageHub/backend/internal/docker"
	"github.com/double-cloth-studio/PageHub/backend/internal/presentation"
	"github.com/double-cloth-studio/PageHub/backend/internal/registry"
)

type Gateway struct {
	Store  registry.Store
	Docker docker.Client
	Image  string
}

func Render(r registry.Registry) string {
	apps := append([]registry.Record{}, r.Apps...)
	sort.Slice(apps, func(i, j int) bool { return apps[i].Manifest.Path < apps[j].Manifest.Path })
	var s strings.Builder
	s.WriteString(`{
 auto_https off
}
:80 {
 route {
 respond /healthz 200
 @admin path /admin /admin/*
 handle @admin {
 reverse_proxy unix//run/pagehub-public/admin.sock {
 header_up X-PageHub-Client {remote_host}
 header_up -Authorization
 }
 }
 handle /_pagehub/catalog.json {
 root * /etc/caddy/public
 rewrite * /catalog.json
 header Cache-Control no-store
 file_server
 }
 handle /_pagehub/social/* {
 reverse_proxy unix//run/pagehub-social/public.sock {
 header_up X-PageHub-Client {remote_host}
 flush_interval -1
 }
 }
 handle /_pagehub/api/* {
 reverse_proxy unix//run/pagehub-public/manager.sock
 }
`)
	for _, a := range apps {
		m := a.Manifest
		fmt.Fprintf(&s, " route %s {\n rewrite * %s\n redir {uri} 308\n }\n", strings.TrimSuffix(m.Path, "/"), m.Path)
		directive := "handle_path"
		if m.RouteMode == "preserve_prefix" {
			directive = "handle"
		}
		fmt.Fprintf(&s, " %s %s* {\n", directive, m.Path)
		if a.Disabled {
			s.WriteString(" respond \"Application stopped\" 503\n")
		} else if m.Visibility == "private" {
			s.WriteString(" respond \"Private application\" 403\n")
		} else if m.Kind == "static" {
			if a.StaticRestore != "" {
				fmt.Fprintf(&s, " root * /apps/%s/restores/%s/%s\n", m.ID, a.StaticRestore, m.Source.StaticDir)
			} else {
				fmt.Fprintf(&s, " root * /apps/%s/releases/%s/%s\n", m.ID, a.Digest, m.Source.StaticDir)
			}
			if m.Source.Fallback != "" {
				fmt.Fprintf(&s, " try_files {path} /%s\n", m.Source.Fallback)
			}
			s.WriteString(" file_server\n")
		} else if m.Kind == "external" || m.Kind == "external-compose" {
			fmt.Fprintf(&s, " reverse_proxy %s\n", m.Source.Upstream)
		} else {
			fmt.Fprintf(&s, " reverse_proxy pagehub-%s-web:%d\n", m.ID, m.Source.ContainerPort)
		}
		s.WriteString(" }\n")
	}
	s.WriteString(" handle {\n reverse_proxy pagehub-portal-web:80\n }\n }\n handle_errors {\n respond \"Application temporarily unavailable\" 503\n }\n}\n")
	return s.String()
}

func (g Gateway) Validate(ctx context.Context, r registry.Registry) error {
	p := g.Store.Path("gateway", "Caddyfile.candidate")
	if err := registry.AtomicWrite(p, []byte(Render(r)), 0644); err != nil {
		return err
	}
	_, err := g.Docker.Run(ctx, "", "run", "--rm", "--pull", "never", "--network", "none", "-v", g.Store.Path("gateway")+":/etc/caddy:ro", g.Image, "caddy", "validate", "--config", "/etc/caddy/Caddyfile.candidate", "--adapter", "caddyfile")
	return err
}

// Commit 在调用方持有路由锁期间发布两个文件。失败时恢复原内容和存在状态。
func (g Gateway) Commit(ctx context.Context, r registry.Registry) (err error) {
	config := g.Store.Path("gateway", "Caddyfile")
	catalog := g.Store.Path("gateway", "public", "catalog.json")
	for _, name := range []string{config, catalog} {
		old, readErr := os.ReadFile(name)
		if readErr != nil && !os.IsNotExist(readErr) {
			return readErr
		}
		defer func() {
			if err == nil {
				return
			}
			if os.IsNotExist(readErr) {
				if removeErr := os.Remove(name); removeErr != nil && !os.IsNotExist(removeErr) {
					err = errors.Join(err, removeErr)
				}
			} else {
				err = errors.Join(err, registry.AtomicWrite(name, old, 0644))
			}
		}()
	}
	if err = registry.AtomicWrite(config, []byte(Render(r)), 0644); err != nil {
		return err
	}
	if err = registry.WriteJSON(catalog, presentation.Catalog(g.Store, r), 0644); err != nil {
		return err
	}
	// 首次安装时网关尚未启动，后续由安装流程启动。
	out, err := g.Docker.Run(ctx, "", "ps", "--filter", "label=com.docker.compose.project=pagehub-gateway", "--filter", "status=running", "--format", "{{.ID}}")
	if err != nil {
		return err
	}
	id := strings.TrimSpace(string(out))
	if id == "" {
		return nil
	}
	_, err = g.Docker.Run(ctx, "", "exec", id, "caddy", "reload", "--config", "/etc/caddy/Caddyfile", "--adapter", "caddyfile")
	return err
}

func (g Gateway) Reload(ctx context.Context) error {
	unlock, err := registry.Lock(g.Store.Path("state", "routes.lock"))
	if err != nil {
		return err
	}
	defer unlock()
	r, err := g.Store.Load()
	if err != nil {
		return err
	}
	if err = g.Validate(ctx, r); err != nil {
		return err
	}
	return g.Commit(ctx, r)
}
