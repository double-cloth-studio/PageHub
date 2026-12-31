package certificate

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"math/big"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/double-cloth-studio/PageHub/backend/internal/registry"
)

func testSite(t *testing.T) Service {
	return Service{registry.Store{Root: t.TempDir()}, "https://hub.example.org:63445", 8080, 8091}
}

func TestPolicyAndListeners(t *testing.T) {
	s := testSite(t)
	p, err := s.policy()
	if err != nil || p.Method != "auto" {
		t.Fatal(p, err)
	}
	for mode, method := range map[string]string{"server": "auto", "wsl": "sakura", "local": "external"} {
		a, err := s.site(p, mode)
		if err != nil || a.Method != method || a.Port != 63445 {
			t.Fatal(a, err)
		}
	}
	for _, method := range []string{"alidns", "cloudflare", "tencentcloud", "import"} {
		p := Policy{Method: method, Revision: strings.Repeat("a", 26)}
		for _, mode := range []string{"server", "wsl"} {
			a, err := s.site(p, mode)
			if err != nil || a.Method != method {
				t.Fatal(a, err)
			}
			b, err := s.config(p, a)
			if err != nil || !json.Valid(b) || !bytes.Contains(b, []byte("127.0.0.1:8080")) || bytes.Contains(b, []byte("8091")) {
				t.Fatal("上游错误", err)
			}
			if (mode == "wsl") != strings.Contains(string(b), "127.0.0.1:63445") {
				t.Fatalf("错误监听 %s", b)
			}
			if p.dns() != strings.Contains(string(b), "propagation_timeout") || p.dns() != a.automatic() {
				t.Fatal("不匹配的策略")
			}
		}
	}
	for _, origin := range []string{"https://192.0.2.17", "https://[2001:db8::123]:63445"} {
		s.Origin = origin
		a, err := s.site(p, "server")
		if err != nil {
			t.Fatal(err)
		}
		config, err := s.config(p, a)
		if err != nil || !bytes.Contains(config, []byte(`"profile":"shortlived"`)) || !bytes.Contains(config, []byte("default_sni")) {
			t.Fatal("公网 IP 缺少短期证书配置", err)
		}
		if _, err = s.site(Policy{Method: "alidns"}, "server"); err == nil {
			t.Fatal("IP 不能通过 DNS-01 验证")
		}
	}
	for _, origin := range []string{"https://127.0.0.1", "https://192.168.1.1", "https://bad..org", "https://hub.example.org:8091", "https://hub.example.org:8080", "http://hub.example.org", "https://hub.example.org:80"} {
		s.Origin = origin
		if _, err = s.site(p, "server"); err == nil {
			t.Fatal(origin)
		}
	}
	s.Origin = "http://localhost:8080"
	st, err := s.Inspect(t.Context())
	if err != nil || st.Method != "http" || st.CanRenew || st.Automatic || st.Verified {
		t.Fatal(st, err)
	}
}

func TestSecretsAndPolicyValidation(t *testing.T) {
	s := testSite(t)
	for _, input := range []string{`{"method":"custom"}`, `{"method":"auto","token":"private"}`, `{"method":"import","revision":"../key"}`, `{"method":"auto"}{}`} {
		if err := registry.AtomicWrite(s.Store.Path("config", "certificate.json"), []byte(input), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := s.policy(); err == nil {
			t.Fatal("接受非法策略", input)
		}
	}
	const secret = "mock-secret-token"
	if _, err := s.prepare([]string{"cloudflare"}, strings.NewReader("\nshort\n")); err == nil {
		t.Fatal("非法令牌")
	}
	if _, err := s.prepare([]string{"alidns"}, strings.NewReader("mock-id\nsecret\nextra")); err == nil {
		t.Fatal("多行输入")
	}
	if runtime.GOOS == "windows" {
		t.Skip("文件权限与运维锁仅在 Linux 上验证")
	}
	if err := s.configure(t.Context(), []string{"alidns"}, strings.NewReader("mock-id\n"+secret+"\n")); err != nil {
		t.Fatal(err)
	}
	p, err := s.policy()
	if err != nil {
		t.Fatal(err)
	}
	a, _ := s.site(p, "wsl")
	if err = s.render(t.Context(), p, a, false); err != nil {
		t.Fatal(err)
	}
	if s.publicBinding(p) {
		t.Fatal("回环监听误判为公网预切换")
	}
	public, _ := s.site(p, "server")
	if err = s.render(t.Context(), p, public, false); err != nil || !s.publicBinding(p) {
		t.Fatal("未识别公网预切换", err)
	}
	for _, f := range []string{s.Store.Path("config", "certificate.json"), filepath.Join(s.secretDir(), "active.json")} {
		b, err := os.ReadFile(f)
		if err != nil || strings.Contains(string(b), secret) {
			t.Fatal("配置泄密", err)
		}
	}
	token := filepath.Join(s.secretDir(), p.Revision, "token")
	if info, err := os.Stat(token); err != nil || info.Mode().Perm() != 0600 {
		t.Fatal("凭据权限", err)
	}
	if err = os.Chmod(token, 0644); err != nil {
		t.Fatal(err)
	}
	if err = s.render(t.Context(), p, a, false); err == nil {
		t.Fatal("允许不安全凭据")
	}
}

func TestImportVerification(t *testing.T) {
	now := time.Now()
	pub, private, _ := ed25519.GenerateKey(rand.Reader)
	ca := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "Mock Root"}, NotBefore: now.Add(-time.Hour), NotAfter: now.Add(24 * time.Hour), IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign}
	root, err := x509.CreateCertificate(rand.Reader, ca, ca, pub, private)
	if err != nil {
		t.Fatal(err)
	}
	ca, _ = x509.ParseCertificate(root)
	roots := x509.NewCertPool()
	roots.AddCert(ca)
	key := func(priv ed25519.PrivateKey) []byte {
		b, _ := x509.MarshalPKCS8PrivateKey(priv)
		return pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: b})
	}
	leafPub, leafKey, _ := ed25519.GenerateKey(rand.Reader)
	leaf := &x509.Certificate{SerialNumber: big.NewInt(2), DNSNames: []string{"hub.example.org"}, Subject: pkix.Name{CommonName: "hub.example.org"}, NotBefore: now.Add(-time.Hour), NotAfter: now.Add(10 * time.Hour)}
	issue := func(parent *x509.Certificate, signer ed25519.PrivateKey) []byte {
		b, err := x509.CreateCertificate(rand.Reader, leaf, parent, leafPub, signer)
		if err != nil {
			t.Fatal(err)
		}
		return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: b})
	}
	chain := issue(ca, private)
	if err = checkPair(chain, key(leafKey), "hub.example.org", roots); err != nil {
		t.Fatal(err)
	}
	if checkPair(chain, key(private), "hub.example.org", roots) == nil || checkPair(chain, key(leafKey), "wrong.example.org", roots) == nil || checkPair(chain, key(leafKey), "hub.example.org", x509.NewCertPool()) == nil || checkPair(append(chain, key(private)...), key(leafKey), "hub.example.org", roots) == nil {
		t.Fatal("错误的链、私钥或域名")
	}
	self := issue(leaf, leafKey)
	block, _ := pem.Decode(self)
	cert, _ := x509.ParseCertificate(block.Bytes)
	roots.AddCert(cert)
	if checkPair(self, key(leafKey), "hub.example.org", roots) == nil {
		t.Fatal("自签叶证书")
	}
	leaf.NotAfter = now.Add(-time.Minute)
	if checkPair(issue(ca, private), key(leafKey), "hub.example.org", roots) == nil {
		t.Fatal("过期证书")
	}
}

func TestNoRawLogs(t *testing.T) {
	s := testSite(t)
	if err := s.events(strings.NewReader(strings.Repeat("private", 10000) + "\n" + `{"logger":"tls.renew","msg":"could not get certificate from issuer","error":"429 private"}
{"logger":"tls.renew","msg":"private"}
{"logger":"tls.obtain","msg":"certificate obtained successfully","key":"private"}
`)); err != nil {
		t.Fatal(err)
	}
	h := s.history()
	b, _ := json.Marshal(h)
	if strings.Contains(string(b), "private") || len(h.Events) != 2 || h.LastRenewal == nil || !strings.Contains(h.LastRenewal.Message, "限流") {
		t.Fatalf("未脱敏或错误的续期状态 %s", b)
	}
}

func TestReloadFailureRollsBack(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix Socket")
	}
	s := testSite(t)
	dir := s.Store.Path("state", "https")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	l, err := net.Listen("unix", filepath.Join(dir, "pagehub.sock"))
	if err != nil {
		t.Fatal(err)
	}
	server := http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Error(w, "private", 400) })}
	go server.Serve(l)
	defer server.Close()
	p := Policy{Method: "auto"}
	a, _ := s.site(p, "server")
	path := filepath.Join(s.secretDir(), "active.json")
	if err = registry.AtomicWrite(path, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	err = s.render(t.Context(), p, a, true)
	if err == nil || strings.Contains(err.Error(), "private") {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(path)
	if string(b) != "{}" {
		t.Fatal("加载失败未恢复文件")
	}
}
