// Package certificate 负责单站点入口配置与验收，不实现 ACME 客户端。
package certificate

import (
	"bytes"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/double-cloth-studio/PageHub/backend/internal/registry"
)

type Service struct {
	Store   registry.Store
	Origin  string
	Gateway int
	Admin   int
}

func New(store registry.Store) Service {
	port := func(name string, fallback int) int {
		if os.Getenv(name) == "" {
			return fallback
		}
		n, _ := strconv.Atoi(os.Getenv(name))
		return n
	}
	gateway := port("PAGEHUB_GATEWAY_PORT", 8080)
	origin := os.Getenv("PAGEHUB_PUBLIC_ORIGIN")
	if origin == "" {
		origin = fmt.Sprintf("http://localhost:%d", gateway)
	}
	return Service{store, origin, gateway, port("PAGEHUB_ADMIN_PORT", 8091)}
}

type Policy struct {
	Method   string `json:"method"`
	Revision string `json:"revision,omitempty"`
	LocalTLS bool   `json:"local_tls,omitempty"`
}

var (
	revisionPattern = regexp.MustCompile("^[a-z2-7]{26}$")
	secretPattern   = regexp.MustCompile("^[A-Za-z0-9_+./=-]{6,512}$")
	cloudflareToken = regexp.MustCompile(`^([A-Za-z0-9_-]{35,50}|cf(ut|at)_[A-Za-z0-9_-]{32,256})$`)
	domainPattern   = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]([a-z0-9-]{0,61}[a-z0-9])?$`)
	errPolicy       = errors.New("证书配置无效，请通过 pagehub cert setup 重新配置")
)

func (p Policy) dns() bool {
	return p.Method == "alidns" || p.Method == "tencentcloud" || p.Method == "cloudflare"
}

func (p Policy) valid() bool {
	if p.Method == "auto" {
		return p.Revision == "" && !p.LocalTLS
	}
	return (p.dns() || p.Method == "import") && revisionPattern.MatchString(p.Revision)
}

func (s Service) policy() (Policy, error) {
	p, err := readPolicy(s.Store.Path("config", "certificate.json"))
	if os.IsNotExist(err) {
		return Policy{Method: "auto"}, nil
	}
	// 整机恢复会先移除入口选择。未在目标机选定入口前，只恢复 HTTP 网关。
	if p.LocalTLS {
		if _, e := os.Stat(s.Store.Path("config", "entrypoint")); os.IsNotExist(e) {
			p.LocalTLS = false
		}
	}
	return p, err
}

func readPolicy(path string) (Policy, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return Policy{}, err
	}
	var p Policy
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if d.Decode(&p) != nil || d.Decode(new(any)) != io.EOF || !p.valid() {
		return Policy{}, errPolicy
	}
	return p, nil
}

func (s Service) mode() (string, error) {
	b, err := os.ReadFile(s.Store.Path("config", "entrypoint"))
	if os.IsNotExist(err) {
		return "local", nil
	}
	m := strings.TrimSpace(string(b))
	if m == "tunnel" {
		m = "wsl"
	}
	if err != nil || (m != "local" && m != "server" && m != "wsl") {
		return "", errors.New("入口状态无效")
	}
	return m, nil
}

type site struct {
	Host   string `json:"domain"`
	Port   int    `json:"port"`
	Method string `json:"method"`
	Mode   string `json:"mode"`
}

func (s Service) site(p Policy, mode string) (site, error) {
	u, err := url.Parse(s.Origin)
	if err != nil || u.Hostname() == "" || u.User != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
		return site{}, errors.New("公开地址无效")
	}
	a := site{strings.ToLower(u.Hostname()), 443, p.Method, mode}
	if u.Scheme == "http" {
		a.Port = 80
	}
	if u.Port() != "" {
		a.Port, _ = strconv.Atoi(u.Port())
	}
	if a.Port < 1 || a.Port > 65535 {
		return site{}, errors.New("公开端口无效")
	}
	if mode == "local" && (!p.LocalTLS || u.Scheme == "http") {
		a.Method = "external"
		if u.Scheme == "http" {
			a.Method = "http"
		}
		return a, nil
	}
	if u.Scheme != "https" {
		return site{}, errors.New("托管入口要求 HTTPS")
	}
	if mode == "wsl" {
		a.Mode = "tunnel"
		if p.Method == "auto" {
			a.Method = "sakura"
			return a, nil
		}
	} else if mode != "server" && mode != "local" {
		return site{}, errors.New("未知入口模式")
	}
	if a.Port == 80 || a.Port == s.Gateway || a.Port == s.Admin || s.Gateway < 1024 || s.Gateway > 65535 {
		return site{}, errors.New("HTTPS 监听端口无效或冲突")
	}
	if ip := net.ParseIP(a.Host); ip != nil {
		if p.dns() || mode != "server" || !ip.IsGlobalUnicast() || ip.IsPrivate() {
			return site{}, errors.New("IP 证书仅用于公网直连，DNS-01 和穿透请使用域名")
		}
		a.Host = ip.String()
		return a, nil
	}
	if len(a.Host) > 253 || !domainPattern.MatchString(a.Host) || strings.HasSuffix(a.Host, ".localhost") || strings.HasSuffix(a.Host, ".local") {
		return site{}, errors.New("Caddy 托管入口需要有效域名，请检查 public_origin")
	}
	return a, nil
}

func (a site) localTLS() bool {
	return a.Method != "external" && a.Method != "sakura" && a.Method != "http"
}
func (a site) automatic() bool { return a.localTLS() && a.Method != "import" }

// 同时检查链顺序和系统信任路径，拒绝附加无关证书、私钥混入链文件及自签叶证书。
func checkPair(chain, key []byte, host string, roots *x509.CertPool) error {
	pair, err := tls.X509KeyPair(chain, key)
	if err != nil {
		return errors.New("PEM 无效、私钥已加密或与证书不匹配")
	}
	block, rest := pem.Decode(key)
	if block == nil || len(bytes.TrimSpace(rest)) != 0 || !strings.HasSuffix(block.Type, "PRIVATE KEY") || !bytes.HasPrefix(bytes.TrimSpace(key), []byte("-----BEGIN "+block.Type+"-----")) {
		return errors.New("需要单个未加密 PEM 私钥")
	}
	var certs []*x509.Certificate
	for len(bytes.TrimSpace(chain)) > 0 {
		if !bytes.HasPrefix(bytes.TrimSpace(chain), []byte("-----BEGIN CERTIFICATE-----")) {
			return errors.New("证书链含非证书内容")
		}
		b, next := pem.Decode(chain)
		if b == nil || b.Type != "CERTIFICATE" {
			return errors.New("证书链格式无效")
		}
		c, e := x509.ParseCertificate(b.Bytes)
		if e != nil {
			return errors.New("无法解析证书")
		}
		if n := len(certs); n > 0 && certs[n-1].CheckSignatureFrom(c) != nil {
			return errors.New("证书链顺序或签名无效")
		}
		certs = append(certs, c)
		chain = next
	}
	if len(pair.Certificate) != len(certs) || !trusted(certs, host, roots) {
		return errors.New("证书域名、有效期、用途或信任链校验失败，请提供完整服务器链")
	}
	return nil
}

func trusted(certs []*x509.Certificate, host string, roots *x509.CertPool) bool {
	if len(certs) == 0 {
		return false
	}
	leaf := certs[0]
	if leaf.IsCA || bytes.Equal(leaf.RawIssuer, leaf.RawSubject) && leaf.CheckSignature(leaf.SignatureAlgorithm, leaf.RawTBSCertificate, leaf.Signature) == nil {
		return false
	}
	pool := x509.NewCertPool()
	for _, c := range certs[1:] {
		pool.AddCert(c)
	}
	_, err := leaf.Verify(x509.VerifyOptions{DNSName: host, Roots: roots, Intermediates: pool})
	return err == nil
}

func readPEM(path string) ([]byte, error) {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > 1<<20 {
		return nil, errors.New("请提供不超过 1 MiB 的普通 PEM 文件")
	}
	return os.ReadFile(path)
}

func (s Service) secretDir() string { return s.Store.Path("secrets", "https") }

func (s Service) prepare(args []string, input io.Reader) (Policy, error) {
	p := Policy{Method: args[0]}
	if p.Method == "auto" && len(args) == 1 {
		return p, nil
	}
	p.Revision = strings.ToLower(rand.Text())
	if !p.valid() {
		return Policy{}, errPolicy
	}
	a, err := s.site(p, "server")
	if err != nil {
		return Policy{}, err
	}
	files := map[string][]byte{}
	if p.Method == "import" && len(args) == 3 {
		chain, err := readPEM(args[1])
		if err != nil {
			return Policy{}, err
		}
		key, err := readPEM(args[2])
		if err != nil {
			return Policy{}, err
		}
		if err = checkPair(chain, key, a.Host, nil); err != nil {
			return Policy{}, err
		}
		files["fullchain.pem"], files["private.key"] = chain, key
	} else if p.dns() && len(args) == 1 {
		b, err := io.ReadAll(io.LimitReader(input, 1027))
		parts := strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")
		if err != nil || len(parts) != 2 || !secretPattern.MatchString(parts[1]) || (p.Method != "cloudflare" && !secretPattern.MatchString(parts[0])) || (p.Method == "cloudflare" && (parts[0] != "" || !cloudflareToken.MatchString(parts[1]))) {
			return Policy{}, errors.New("DNS API 凭据格式无效")
		}
		if parts[0] != "" {
			files["id"] = []byte(parts[0])
		}
		files["token"] = []byte(parts[1])
	} else {
		return Policy{}, errPolicy
	}
	dir := filepath.Join(s.secretDir(), p.Revision)
	if err = os.MkdirAll(s.secretDir(), 0700); err != nil {
		return Policy{}, err
	}
	if err = os.Mkdir(dir, 0700); err != nil {
		return Policy{}, err
	}
	for name, data := range files {
		if err = registry.AtomicWrite(filepath.Join(dir, name), data, 0600); err != nil {
			return Policy{}, err
		}
	}
	return p, nil
}
