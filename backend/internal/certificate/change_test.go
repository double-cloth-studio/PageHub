package certificate

import (
	"encoding/json"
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

func choice(t *testing.T, options []Option, method string) Option {
	t.Helper()
	for _, item := range options {
		if item.Method == method {
			return item
		}
	}
	t.Fatalf("没有 %s 选项: %v", method, options)
	return Option{}
}

func TestWebStrategies(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("需要 Linux 文件权限及平台锁")
	}
	s := testSite(t)
	p := Policy{Method: "auto"}
	for _, provider := range []string{"cloudflare", "tencentcloud", "alidns"} {
		input := "mock-id\nmock-secret\n"
		if provider == "cloudflare" {
			input = "\n" + strings.Repeat("c", 40) + "\n"
		}
		if err := s.stage([]string{provider}, strings.NewReader(input), false); err != nil {
			t.Fatal(err)
		}
	}
	if current, err := s.policy(); err != nil || current != p {
		t.Fatal("准备材料改变了入口", current, err)
	}
	for mode, fallback := range map[string]string{"server": "auto", "wsl": "sakura", "local": "external"} {
		a, err := s.site(p, mode)
		if err != nil {
			t.Fatal(err)
		}
		st := Status{site: a}
		options := s.options(st, mode, p)
		for _, method := range []string{"cloudflare", "alidns", "tencentcloud"} {
			option := choice(t, options, method)
			if option.Action != "cert-issue" || len(option.Fingerprint) != 64 {
				t.Fatal(option)
			}
			next, err := s.site(option.target, mode)
			if err != nil || next.Method != method || !next.automatic() {
				t.Fatal(next, err)
			}
			b, err := s.config(option.target, next)
			if err != nil || strings.Contains(string(b), "127.0.0.1:63445") != (mode != "server") {
				t.Fatal("错误的监听范围", mode, err)
			}
			view, _ := json.Marshal(options)
			if strings.Contains(string(view), option.target.Revision) || strings.Contains(string(view), "mock-secret") || strings.Contains(string(view), s.secretDir()) {
				t.Fatal("状态包含主机材料")
			}
			if method == "cloudflare" {
				now := time.Now()
				issued := Status{site: next, NotBefore: &now}
				changes := s.options(issued, mode, option.target)
				for _, o := range changes {
					if o.Action != "cert-switch" || o.Method == "cloudflare" {
						t.Fatal("证书存在时不应重复申领", o)
					}
				}
				if choice(t, changes, fallback).target != p {
					t.Fatal("默认策略映射错误")
				}
			}
		}
		if imp := choice(t, options, "import"); imp.Fingerprint != "" || !imp.NeedsMaterial {
			t.Fatal(imp)
		}
	}
	s.Origin = "https://192.0.2.17"
	a, _ := s.site(p, "server")
	options := s.options(Status{site: a}, "server", p)
	if len(options) != 2 || choice(t, options, "auto").Action != "cert-issue" {
		t.Fatal("IP 不允许 DNS 验证", options)
	}
	if opts := s.options(Status{site: site{Method: "http"}}, "local", p); len(opts) != 0 {
		t.Fatal(opts)
	}
}

func TestWebStrategyApproval(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("需要 Linux 文件权限及平台锁")
	}
	s := testSite(t)
	modeFile := s.Store.Path("config", "entrypoint")
	if err := registry.AtomicWrite(modeFile, []byte("server\n"), 0600); err != nil {
		t.Fatal(err)
	}
	stage := func() Option {
		t.Helper()
		if err := s.stage([]string{"alidns"}, strings.NewReader("mock-id\nmock-secret\n"), false); err != nil {
			t.Fatal(err)
		}
		st, err := s.Inspect(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		return choice(t, st.Options, "alidns")
	}
	old := stage()
	next := stage()
	if _, err := os.Stat(filepath.Join(s.secretDir(), old.target.Revision)); !os.IsNotExist(err) {
		t.Fatal("旧备用材料未收回")
	}
	if old.Fingerprint == next.Fingerprint || s.Change(t.Context(), old.Action, old.Method, old.Fingerprint) == nil {
		t.Fatal("材料更新后仍接受旧确认")
	}
	if s.Change(t.Context(), next.Action, "auto", next.Fingerprint) == nil || s.Change(t.Context(), "cert-switch", next.Method, next.Fingerprint) == nil {
		t.Fatal("摘要未绑定目标和操作")
	}
	unlock, err := registry.Lock(s.Store.Path("state", "platform.lock"))
	if err != nil {
		t.Fatal(err)
	}
	err = s.Change(t.Context(), next.Action, next.Method, next.Fingerprint)
	unlock()
	if err == nil || !strings.Contains(err.Error(), "正忙") {
		t.Fatal("跳过平台锁")
	}
	bin := s.Store.Path("bin")
	if err := registry.AtomicWrite(filepath.Join(bin, "systemctl"), []byte("#!/bin/sh\nexit 0\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	if err := s.Change(t.Context(), next.Action, next.Method, next.Fingerprint); err == nil || !strings.Contains(err.Error(), "预切换") {
		t.Fatal(err)
	}
	if err := s.stage([]string{"alidns"}, nil, true); err != nil {
		t.Fatal(err)
	}
	st, err := s.Inspect(t.Context())
	if err != nil || choice(t, st.Options, "alidns").Fingerprint != "" {
		t.Fatal(st, err)
	}
	st.Events = []Event{{At: time.Now(), Message: "签发失败（CA 限流）"}}
	if item := choice(t, s.options(st, "server", Policy{Method: "auto"}), "auto"); item.Fingerprint != "" || !strings.Contains(item.Reason, "限流") {
		t.Fatal(item)
	}
}

func TestIssueRevalidatesAndHidesCaddyErrors(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("需要 Linux 文件权限及平台锁")
	}
	s := testSite(t)
	for name, value := range map[string]string{"config/entrypoint": "server", "bin/systemctl": "#!/bin/sh\nexit 3\n"} {
		if err := registry.AtomicWrite(s.Store.Path(name), []byte(value), 0700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", s.Store.Path("bin")+":"+os.Getenv("PATH"))
	dir := s.Store.Path("state", "https")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	l, err := net.Listen("unix", filepath.Join(dir, "pagehub.sock"))
	if err != nil {
		t.Fatal(err)
	}
	called := make(chan bool, 1)
	server := http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called <- r.Method == "POST" && r.URL.Path == "/load" && r.Header.Get("Cache-Control") == "must-revalidate"
		http.Error(w, "private-test-detail", 500)
	})}
	go server.Serve(l)
	defer server.Close()
	st, err := s.Inspect(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	item := choice(t, st.Options, "auto")
	err = s.Change(t.Context(), item.Action, item.Method, item.Fingerprint)
	if err == nil || !strings.Contains(err.Error(), "Caddy") || strings.Contains(err.Error(), "private") || len(called) != 1 || !<-called {
		t.Fatal("签发请求或错误脱敏不正确", err)
	}
}
