package control

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/double-cloth-studio/PageHub/backend/internal/gateway"
	"github.com/double-cloth-studio/PageHub/backend/internal/lifecycle"
	"github.com/double-cloth-studio/PageHub/backend/internal/presentation"
	"github.com/double-cloth-studio/PageHub/backend/internal/registry"
)

type githubTransport func(*http.Request) *http.Response

func (f githubTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r), nil }
func fixture(body string) *http.Response {
	return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{}}
}

func TestGitHubInputs(t *testing.T) {
	for _, g := range []registry.GitHub{
		{Kind: "git", Repository: "https://alice:pass@host/x"},
		{Kind: "git", Repository: "../local", Ref: "main"},
		{Kind: "git", Repository: "org/name", Ref: "-x"},
		{Kind: "git", Repository: "org/name", Directory: "../web"},
		{Kind: "git", Repository: "org/name", Revision: strings.Repeat("a", 40)},
		{Kind: "release", Repository: "org/name", Asset: "../../f.zip"},
		{Kind: "release", Repository: "org/name", Asset: "*a*.zip"},
		{Kind: "ghcr", Repository: "org/../foo", Ref: "latest"},
	} {
		if (githubInput{Type: "static", Source: g}).valid() {
			t.Fatal("非法来源", g)
		}
	}
	for _, dest := range []string{"https://127.0.0.1/", "https://release-assets.githubusercontent.com@localhost/", "http://objects.githubusercontent.com/x", "https://objects.githubusercontent.com:9000/"} {
		req, _ := http.NewRequest("GET", dest, nil)
		src, _ := http.NewRequest("GET", "https://api.github.com/repos/org/app/releases/assets/2", nil)
		if githubRedirect(req, []*http.Request{src}) == nil {
			t.Fatal("意外重定向", dest)
		}
	}
}

func TestGitHubReleaseUpdate(t *testing.T) {
	root := t.TempDir()
	store := registry.Store{Root: root}
	service := lifecycle.Service{Store: store, Gateway: gateway.Gateway{Store: store}}
	health := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/web/" {
			http.NotFound(w, r)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer health.Close()
	service.Adapter.GatewayURL = health.URL
	if runtime.GOOS == "linux" {
		if err := os.WriteFile(filepath.Join(root, "docker"), []byte("#!/bin/sh\nexit 0\n"), 0700); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", root)
	}
	s := archiveStore{slots: make(chan struct{}, 2)}
	input := githubInput{Type: "static", Source: registry.GitHub{Kind: "release", Repository: "org/app", Asset: "site-*.html"}}
	body := "<h1>v1</h1>"
	version := 1
	broken := false
	client := &http.Client{CheckRedirect: githubRedirect, Transport: githubTransport(func(r *http.Request) *http.Response {
		if r.Header.Get("Authorization") != "" {
			t.Fatal("不应发送凭据")
		}
		switch r.URL.String() {
		case "https://api.github.com/repos/org/app/releases/latest":
			return fixture(fmt.Sprintf(`{"tag_name":"v%d","assets":[{"id":11,"name":"site-%d.html","size":%d,"state":"uploaded","digest":"sha256:%x"}]}`, version, version, len(body), sha256.Sum256([]byte(body))))
		case "https://api.github.com/repos/org/app/releases/assets/11":
			res := fixture("")
			res.StatusCode = 302
			res.Header.Set("Location", "https://release-assets.githubusercontent.com/staged")
			return res
		case "https://release-assets.githubusercontent.com/staged":
			if broken {
				return fixture(strings.Repeat("!", len(body)))
			}
			return fixture(body)
		}
		t.Fatal("未知请求", r.URL)
		return nil
	})}
	stage := func() string {
		result, err := s.stageGitHub(t.Context(), client, input)
		if err != nil || result.GitHub == nil || result.Bytes != int64(len(body)) {
			t.Fatal(err, result)
		}
		t.Cleanup(func() { s.discard(result.Token) })
		return result.Token
	}
	broken = true
	if _, err := s.stageGitHub(t.Context(), client, input); err == nil || len(s.slots) != 0 {
		t.Fatal("未拦截下载摘要变化或未释放名额")
	}
	broken = false
	req := registrationRequest{Change: registration{ID: "web", Type: "static", Mode: "create", Archive: stage(), Path: "/web/", Visibility: "public", Name: "测试站", Startup: "always", RouteMode: "strip_prefix"}}
	plan, err := s.run(t.Context(), service, req)
	if err != nil || plan.GitHub == nil || plan.GitHub.Revision != "v1" {
		t.Fatal(plan, err)
	}
	if runtime.GOOS != "linux" {
		return
	}
	body = "<h1>v2</h1>"
	version = 2
	req.Approved = plan.SHA256
	if _, err := s.run(t.Context(), service, req); err != nil {
		t.Fatal(err)
	}
	current, err := store.Get("web")
	if err != nil || current.GitHub == nil || current.GitHub.Revision != "v1" {
		t.Fatal("未固定预览时的附件", err)
	}
	public, _ := json.Marshal(presentation.Catalog(store, registry.Registry{Apps: []registry.Record{current}}))
	admin := presentation.AdminCatalog(store, registry.Registry{Apps: []registry.Record{current}})
	if strings.Contains(string(public), "org/app") || strings.Contains(string(public), "github") || admin[0].GitHub == nil {
		t.Fatal("目录来源隔离失败")
	}
	req = registrationRequest{Change: registration{Mode: "replace", Refresh: true, Type: "static", ID: "web", Path: "/altered/", Archive: stage()}}
	plan, err = s.run(t.Context(), service, req)
	if err != nil || plan.Path != "/web/" || plan.GitHub.Revision != "v2" {
		t.Fatal(err, plan)
	}
	req.Approved = plan.SHA256
	if _, err = s.run(t.Context(), service, req); err != nil {
		t.Fatal(err)
	}
	updated, err := store.Get("web")
	if err != nil || updated.GitHub.Revision != "v2" || updated.Project != current.Project || updated.Previous.GitHub.Revision != "v1" {
		t.Fatal("未保留原工程与回退来源", err)
	}
	req.Approved = ""
	if _, err = s.run(t.Context(), service, req); err == nil || !strings.Contains(err.Error(), "无需重复") {
		t.Fatal("重复更新", err)
	}
	s.discard(req.Change.Archive)
	input.Source.Asset = "*.html"
	req.Change.Archive = stage()
	if _, err = s.run(t.Context(), service, req); err == nil || !strings.Contains(err.Error(), "来源") {
		t.Fatal("接受了未经核对的来源", err)
	}
}

func TestGitHubScriptsAndPackage(t *testing.T) {
	s := archiveStore{slots: make(chan struct{}, 1)}
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	file, _ := z.Create("web/package.json")
	file.Write([]byte(`{"scripts":{"serve":"node app","start:prod":"node server"}}`))
	z.Close()
	body := b.String()
	multiple := true
	client := &http.Client{Transport: githubTransport(func(r *http.Request) *http.Response {
		if strings.HasSuffix(r.URL.Path, "/tags/v1") {
			item := fmt.Sprintf(`{"id":11,"state":"uploaded","name":"site.zip","size":%d}`, len(body))
			if multiple {
				item += "," + item
			}
			return fixture(`{"tag_name":"v1","assets":[` + item + `]}`)
		}
		return fixture(body)
	})}
	input := githubInput{Type: "node", Source: registry.GitHub{Kind: "release", Repository: "org/node", Ref: "v1", Asset: "*.zip", Directory: "web"}}
	if _, err := s.stageGitHub(t.Context(), client, input); err == nil || !strings.Contains(err.Error(), "多个") {
		t.Fatal(err)
	}
	multiple = false
	got, err := s.stageGitHub(t.Context(), client, input)
	if err != nil || strings.Join(got.Scripts, ",") != "serve,start:prod" {
		t.Fatal(got, err)
	}
	s.discard(got.Token)
	p := staticRegistrationArchive(t, "静态包")
	body = p.String()
	input.Type = "static"
	input.Source.Directory = ""
	input.Source.Package = true
	got, err = s.stageGitHub(t.Context(), client, input)
	if err != nil || got.ID != "demo" || got.Kind != "static" {
		t.Fatal(got, err)
	}
	s.discard(got.Token)
}

func TestGHCRFreeze(t *testing.T) {
	body := `{"schemaVersion":2,"manifests":[]}`
	digest := fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(body)))
	client := &http.Client{CheckRedirect: githubRedirect, Transport: githubTransport(func(r *http.Request) *http.Response {
		if r.URL.Host != "ghcr.io" {
			t.Fatal(r.URL)
		}
		if r.URL.Path == "/token" && r.URL.Query().Get("scope") == "repository:acme/api:pull" {
			return fixture(`{"token":"test-anonymous-read"}`)
		}
		if r.URL.Path != "/v2/acme/api/manifests/stable" || r.Header.Get("Authorization") != "Bearer test-anonymous-read" {
			t.Fatal("镜像请求错误", r.URL)
		}
		res := fixture(body)
		res.Header.Set("Docker-Content-Digest", digest)
		return res
	})}
	in := githubInput{Type: "image", Source: registry.GitHub{Kind: "ghcr", Repository: "acme/api", Ref: "stable"}}
	s := archiveStore{slots: make(chan struct{}, 1)}
	got, err := s.stageGitHub(t.Context(), client, in)
	if err != nil || got.Image != "ghcr.io/acme/api@"+digest {
		t.Fatal(err, got)
	}
	c := registration{Type: "image", Archive: got.Token, Image: "ignored"}
	if _, err := s.bindSource(&c, registry.Record{}); err != nil || c.Image != got.Image || c.Archive != "" {
		t.Fatal(err, c)
	}
	s.discard(got.Token)
	digest = "sha256:" + strings.Repeat("b", 64)
	if _, err := s.stageGitHub(t.Context(), client, in); err == nil {
		t.Fatal("未拒绝镜像摘要变化")
	}
}

// 仅在显式启用时读取公开仓库、公开镜像清单，不构建或运行外部代码。
func TestPublicGitHubSources(t *testing.T) {
	if os.Getenv("PAGEHUB_TEST_GIT_NETWORK") != "true" {
		t.Skip("需显式开启 GitHub 网络验证")
	}
	s := archiveStore{slots: make(chan struct{}, 1)}
	for _, in := range []githubInput{
		{Type: "static", Source: registry.GitHub{Kind: "git", Repository: "octocat/Hello-World"}},
		{Type: "static", Source: registry.GitHub{Kind: "release", Repository: "twbs/bootstrap", Asset: "bootstrap-*-dist.zip"}},
		{Type: "image", Source: registry.GitHub{Kind: "ghcr", Repository: "stefanprodan/podinfo", Ref: "latest"}},
	} {
		t.Run(in.Source.Kind, func(t *testing.T) {
			got, err := s.stageGitHub(t.Context(), &http.Client{CheckRedirect: githubRedirect}, in)
			if err != nil {
				t.Fatal(err)
			}
			defer s.discard(got.Token)
			if got.GitHub == nil || !got.GitHub.Valid(in.Type) {
				t.Fatal("未取得固定版本")
			}
			t.Log("公开来源", got.GitHub.Revision)
		})
	}
}
