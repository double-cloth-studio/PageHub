package certificate

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/double-cloth-studio/PageHub/backend/internal/httpapi"
	"github.com/double-cloth-studio/PageHub/backend/internal/registry"
)

type object = map[string]any

// 入口只有一个站点。显式设置策略，避免非标准端口落入纯 HTTP 或为导入证书另行签发。
func (s Service) config(p Policy, a site) ([]byte, error) {
	listen := fmt.Sprintf(":%d", a.Port)
	if a.Mode != "server" {
		listen = "127.0.0.1" + listen
	}
	tlsPolicy := object{}
	if net.ParseIP(a.Host) != nil {
		// 使用 IP 的客户端通常不发 SNI，回环验收与外部连接应选中同一份证书。
		tlsPolicy["default_sni"] = a.Host
	}
	server := object{
		"listen":                  []string{listen},
		"tls_connection_policies": []object{tlsPolicy},
		"routes": []object{{
			"match":  []object{{"host": []string{a.Host}}},
			"handle": []object{{"handler": "reverse_proxy", "flush_interval": -1, "upstreams": []object{{"dial": fmt.Sprintf("127.0.0.1:%d", s.Gateway)}}}},
		}},
	}
	if p.Method != "auto" {
		server["automatic_https"] = object{"disable_redirects": true}
	}
	app := object{}
	base := "/etc/pagehub/" + p.Revision + "/"
	if p.Method == "import" {
		server["automatic_https"] = object{"disable": true}
		app["certificates"] = object{"load_files": []object{{"certificate": base + "fullchain.pem", "key": base + "private.key"}}}
	} else {
		issuer := object{"module": "pagehub"}
		if net.ParseIP(a.Host) != nil {
			issuer["profile"] = "shortlived"
		}
		if p.dns() {
			provider := object{"name": p.Method}
			id, token := "{file."+base+"id}", "{file."+base+"token}"
			switch p.Method {
			case "alidns":
				provider["access_key_id"], provider["access_key_secret"] = id, token
			case "tencentcloud":
				provider["SecretId"], provider["SecretKey"] = id, token
			case "cloudflare":
				provider["api_token"] = token
			}
			issuer["challenges"] = object{"dns": object{"provider": provider, "propagation_timeout": "5m", "propagation_delay": "5s"}}
		}
		app["cache"] = object{"capacity": 1}
		app["automation"] = object{"policies": []object{{"subjects": []string{a.Host}, "issuers": []object{issuer}}}}
	}
	return json.Marshal(object{
		"admin": object{"listen": "unix//data/pagehub.sock|0600", "config": object{"persist": false}},
		"apps":  object{"http": object{"servers": object{"pagehub": server}}, "tls": app},
	})
}

func (s Service) admin(ctx context.Context, method, path string, body []byte) (int, error) {
	return s.adminRequest(ctx, method, path, body, false)
}

func (s Service) adminRequest(ctx context.Context, method, path string, body []byte, revalidate bool) (int, error) {
	tr := httpapi.UnixTransport(s.Store.Path("state", "https", "pagehub.sock"))
	defer tr.CloseIdleConnections()
	req, err := http.NewRequestWithContext(ctx, method, "http://localhost"+path, bytes.NewReader(body))
	if err != nil {
		return 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	if revalidate {
		req.Header.Set("Cache-Control", "must-revalidate")
	}
	resp, err := tr.RoundTrip(req)
	if err != nil {
		return 0, errors.New("Caddy 管理套接字不可用")
	}
	defer resp.Body.Close()
	// 禁止把 Caddy 的响应体、原始日志和提供商错误转发给 Manager。
	if resp.StatusCode != 200 && resp.StatusCode != 204 {
		return 0, errors.New("Caddy 未完成操作，请查看证书事件")
	}
	return resp.StatusCode, nil
}

// 透传和直连共用一个进程，预切换期间仅凭 systemd 状态无法区分监听范围。
func (s Service) publicBinding(p Policy) bool {
	a, err := s.site(p, "server")
	if err != nil {
		return false
	}
	expected, err := s.config(p, a)
	if err != nil {
		return false
	}
	active, err := os.ReadFile(filepath.Join(s.secretDir(), "active.json"))
	return err == nil && bytes.Equal(active, expected)
}

func (s Service) checkMaterials(p Policy) error {
	if p.Revision != "" {
		dir := filepath.Join(s.secretDir(), p.Revision)
		if info, err := os.Lstat(dir); err != nil || !info.IsDir() || info.Mode().Perm()&0077 != 0 {
			return errors.New("证书材料目录缺失或权限不安全")
		}
		names := []string{"token"}
		if p.Method == "import" {
			names = []string{"fullchain.pem", "private.key"}
		} else if p.Method != "cloudflare" {
			names = append(names, "id")
		}
		for _, name := range names {
			info, err := os.Lstat(filepath.Join(dir, name))
			if err != nil || !info.Mode().IsRegular() || info.Size() == 0 || info.Mode().Perm()&0077 != 0 {
				return errors.New("证书材料缺失或权限不安全")
			}
		}
	}
	return nil
}

// 在平台锁内准备启动或热加载。Caddy 对 /load 执行事务校验，拒绝时继续使用上一套配置。
func (s Service) render(ctx context.Context, p Policy, a site, running bool) error {
	if !a.localTLS() {
		return errPolicy
	}
	if err := os.MkdirAll(s.secretDir(), 0700); err != nil {
		return err
	}
	if err := s.checkMaterials(p); err != nil {
		return err
	}
	candidate, err := s.config(p, a)
	if err != nil {
		return err
	}
	path := filepath.Join(s.secretDir(), "active.json")
	old, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	if !bytes.Equal(candidate, old) {
		if err = registry.AtomicWrite(path, candidate, 0600); err != nil {
			return err
		}
	}
	if !running {
		return nil
	}
	// 写盘后若意外中断，恢复时仍向运行实例提交。Caddy 会跳过未变化的配置。
	ctx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	if _, err = s.admin(ctx, "POST", "/load", candidate); err != nil {
		if len(old) > 0 {
			if restore := registry.AtomicWrite(path, old, 0600); restore != nil {
				return errors.New("入口加载和配置恢复均失败，请保留现场")
			}
			rollback, stop := context.WithTimeout(context.Background(), 25*time.Second)
			defer stop()
			_, _ = s.admin(rollback, "POST", "/load", old)
		}
		return err
	}
	return nil
}

// 只记录固定事件，忽略来自 DNS、ACME、请求及启动参数中的自由文本。
type Event struct {
	At      time.Time `json:"at"`
	Message string    `json:"message"`
}

type history struct {
	Events      []Event `json:"events"`
	LastRenewal *Event  `json:"last_renewal,omitempty"`
}

func (s Service) history() history {
	var h history
	b, err := os.ReadFile(s.Store.Path("state", "certificate-events.json"))
	if err == nil {
		_ = json.Unmarshal(b, &h)
	}
	return h
}

func (s Service) events(in io.Reader) error {
	h := s.history()
	return scanEvents(in, func(message string, renew bool) error {
		e := Event{time.Now().UTC(), message}
		h.Events = append([]Event{e}, h.Events[:min(len(h.Events), 19)]...)
		if renew {
			h.LastRenewal = &e
		}
		fmt.Println(message)
		return registry.WriteJSON(s.Store.Path("state", "certificate-events.json"), h, 0600)
	})
}
