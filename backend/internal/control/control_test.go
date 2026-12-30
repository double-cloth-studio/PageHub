package control

import (
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/double-cloth-studio/PageHub/backend/internal/lifecycle"
	"github.com/double-cloth-studio/PageHub/backend/internal/manifests"
	"github.com/double-cloth-studio/PageHub/backend/internal/presentation"
	"github.com/double-cloth-studio/PageHub/backend/internal/registry"
)

func TestRunnerResponseBoundary(t *testing.T) {
	store := registry.Store{Root: t.TempDir()}
	app := registry.Record{Manifest: manifests.Manifest{ID: "demo", Visibility: "public"}}
	invalid := registry.Record{Manifest: manifests.Manifest{ID: "invalid", Visibility: "public"}}
	if err := store.Save(registry.Registry{SchemaVersion: 1, Apps: []registry.Record{app, invalid}}); err != nil {
		t.Fatal(err)
	}
	socket := store.Path("runner.sock")
	listener, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/status/demo":
			_, _ = w.Write([]byte(`{"id":"other","state":"healthy","running":"invalid","message":"private"}`))
		case "/status/invalid":
			_, _ = w.Write([]byte(`{"id":"invalid","state":"unexpected","running":true,"message":"private"}`))
		case "/large":
			_, _ = w.Write([]byte(`{}` + strings.Repeat(" ", 1<<20)))
		case "/null":
			_, _ = w.Write([]byte("null"))
		case "/execute":
			_, _ = w.Write([]byte("{}"))
		default:
			_, _ = w.Write([]byte(`{"state":"succeeded"} {}`))
		}
	})}
	go server.Serve(listener)
	defer server.Close()
	m := Manager{Store: store, Runner: RunnerClient{Socket: socket}, active: map[string]bool{"demo": true}}
	for _, path := range []string{"/large", "/null", "/trailing"} {
		var result map[string]string
		if err := m.Runner.Call(t.Context(), "GET", path, nil, &result); err == nil {
			t.Errorf("未拒绝异常响应 %s", path)
		}
	}
	w := httptest.NewRecorder()
	m.Public().ServeHTTP(w, httptest.NewRequest("GET", "/_pagehub/api/apps/demo/status", nil))
	if got := strings.TrimSpace(w.Body.String()); got != `{"id":"demo","state":"unknown","running":false}` {
		t.Errorf("公开响应保留了无效的部分结果 %s", got)
	}
	w = httptest.NewRecorder()
	m.Public().ServeHTTP(w, httptest.NewRequest("GET", "/_pagehub/api/apps/invalid/status", nil))
	if got := strings.TrimSpace(w.Body.String()); got != `{"id":"invalid","state":"unknown","running":false}` {
		t.Errorf("公开响应未限制状态字段 %s", got)
	}
	file := store.Path("job.json")
	m.executeJob(Job{ID: "job", AppID: "demo", Action: "start"}, file, "/execute", []byte(`{"id":"demo","action":"start"}`))
	if job, err := m.readJob(file); err != nil || job.State != "error" || job.Error == "" {
		t.Errorf("缺少执行结果时任务未报错 %+v %v", job, err)
	}
}

func TestCatalogAppLinksOnAdminPort(t *testing.T) {
	store := registry.Store{Root: t.TempDir()}
	app := registry.Record{Manifest: manifests.Manifest{ID: "travel-diary", Path: "/family/diary/", Visibility: "public"}}
	if err := store.Save(registry.Registry{SchemaVersion: 1, Apps: []registry.Record{app}}); err != nil {
		t.Fatal(err)
	}
	token := store.Path("token")
	if err := os.WriteFile(token, []byte("test-token"), 0600); err != nil {
		t.Fatal(err)
	}
	m := Manager{Store: store, TokenFile: token, PublicOrigin: "https://diary.example:63445"}
	admin := m.Admin()
	for _, tc := range []struct {
		handler http.Handler
		path    string
		wantURL string
	}{
		{admin, "/admin/api/apps", "https://diary.example:63445/family/diary/"},
		{admin, "/_pagehub/api/apps", "https://diary.example:63445/family/diary/"},
		{m.Public(), "/_pagehub/api/apps", ""},
	} {
		r := httptest.NewRequest(http.MethodGet, "http://localhost"+tc.path, nil)
		r.Header.Set("Authorization", "Bearer test-token")
		w := httptest.NewRecorder()
		tc.handler.ServeHTTP(w, r)
		var apps []presentation.AppEntry
		if err := json.Unmarshal(w.Body.Bytes(), &apps); err != nil || w.Code != 200 || len(apps) != 1 || apps[0].Path != app.Manifest.Path || apps[0].PublicURL != tc.wantURL {
			t.Fatalf("应用访问地址不匹配: %s %s", tc.path, w.Body.String())
		}
	}
}

func TestAdminAuthentication(t *testing.T) {
	root := t.TempDir()
	tokenFile := filepath.Join(root, "token")
	os.WriteFile(tokenFile, []byte("test-only-token"), 0600)
	m := Manager{Store: registry.Store{Root: root}, TokenFile: tokenFile, Frontend: root}
	handler := m.Admin()
	for _, tc := range []struct {
		token, origin string
		status        int
	}{{"", "", 401}, {"wrong", "", 401}, {"test-only-token", "http://evil.example", 403}, {"test-only-token", "", 200}} {
		r := httptest.NewRequest("GET", "http://localhost/admin/api/apps", nil)
		if tc.token != "" {
			r.Header.Set("Authorization", "Bearer "+tc.token)
		}
		r.Header.Set("Origin", tc.origin)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != tc.status {
			t.Fatalf("得到 %d，预期 %d", w.Code, tc.status)
		}
	}
}

func TestMaintenanceRequiresTargetAndReauthentication(t *testing.T) {
	store := registry.Store{Root: t.TempDir()}
	if err := store.Save(registry.Registry{SchemaVersion: 1, Apps: []registry.Record{{Manifest: manifests.Manifest{ID: "managed-app"}, Managed: &registry.Managed{}}}}); err != nil {
		t.Fatal(err)
	}
	token := store.Path("token")
	if err := os.WriteFile(token, []byte("test-token"), 0600); err != nil {
		t.Fatal(err)
	}
	m := Manager{Store: store, TokenFile: token, Frontend: store.Root}
	handler := m.Admin()
	for _, test := range []struct {
		body   string
		status int
	}{
		{`{}`, 400},
		{`{"confirm_id":"other","password":"value"}`, 400},
		{`{"confirm_id":"managed-app","password":"value","unknown":true}`, 400},
		{`{"confirm_id":"managed-app","password":"value"}`, 401},
	} {
		req := httptest.NewRequest("POST", "http://localhost/admin/api/apps/managed-app/uninstall", strings.NewReader(test.body))
		req.Header.Set("Authorization", "Bearer test-token")
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, req)
		if response.Code != test.status {
			t.Fatalf("得到 %d，预期 %d", response.Code, test.status)
		}
	}
}

func TestPublicPrivacy(t *testing.T) {
	s := registry.Store{Root: t.TempDir()}
	if err := s.Save(registry.Registry{SchemaVersion: 1, Apps: []registry.Record{{Manifest: manifests.Manifest{ID: "secret", Visibility: "private"}}}}); err != nil {
		t.Fatal(err)
	}
	m := Manager{Store: s}
	r := httptest.NewRequest(http.MethodGet, "http://localhost/_pagehub/api/apps/secret/status", nil)
	w := httptest.NewRecorder()
	m.Public().ServeHTTP(w, r)
	if w.Code != 404 {
		t.Fatal("私有应用状态泄漏")
	}
}

func TestJobSnapshotAndConcurrentSubmission(t *testing.T) {
	store := registry.Store{Root: t.TempDir()}
	app := registry.Record{Manifest: manifests.Manifest{ID: "demo", Visibility: "public"}, Disabled: true}
	app.Manifest.Lifecycle.Allow = []string{"start"}
	if err := store.Save(registry.Registry{SchemaVersion: 1, Apps: []registry.Record{app}}); err != nil {
		t.Fatal(err)
	}
	token := store.Path("token")
	if err := os.WriteFile(token, []byte("test"), 0600); err != nil {
		t.Fatal(err)
	}
	socket := store.Path("runner.sock")
	listener, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	release := make(chan struct{})
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
			return
		}
		_, _ = w.Write([]byte(`{"state":"succeeded"}`))
	})}
	go server.Serve(listener)
	defer server.Close()
	m := Manager{Store: store, Runner: RunnerClient{Socket: socket}, TokenFile: token}
	handler := m.Admin()
	call := func(method, path, auth string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "http://localhost"+path, nil)
		r.Header.Set("Authorization", auth)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}
	if w := call("GET", "/_pagehub/api/apps/demo/status", ""); w.Code != 404 {
		t.Fatalf("已禁用应用仍可查询 %d", w.Code)
	}
	if w := call("GET", "/admin/api/apps", "test"); w.Code != 401 {
		t.Fatal("未验证 Bearer 认证方案")
	}
	w := call("POST", "/admin/api/apps/demo/start", "Bearer test")
	var job Job
	if w.Code != 202 || json.Unmarshal(w.Body.Bytes(), &job) != nil || job.State != "queued" {
		t.Fatalf("错误响应 %s", w.Body.String())
	}
	handler = m.Admin()
	if w := call("POST", "/admin/api/apps/demo/start", "Bearer test"); w.Code != 409 {
		t.Fatalf("未拒绝重复提交 %d", w.Code)
	}
	close(release)
	for stop := time.Now().Add(5 * time.Second); time.Now().Before(stop); {
		got := call("GET", "/admin/api/jobs/"+job.ID, "Bearer test")
		var current Job
		if got.Code != 200 || json.Unmarshal(got.Body.Bytes(), &current) != nil || current.State == "error" {
			t.Fatalf("任务查询或执行失败 %d %s", got.Code, got.Body.String())
		}
		if current.State == "succeeded" {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("未读到任务最终状态", call("GET", "/admin/api/jobs/"+job.ID, "Bearer test").Body.String())
}

func TestAuditPages(t *testing.T) {
	root := t.TempDir()
	m := Manager{Store: registry.Store{Root: root}, TokenFile: filepath.Join(root, "token")}
	if err := os.WriteFile(m.TokenFile, []byte("test-only-token"), 0600); err != nil {
		t.Fatal(err)
	}
	for i := range 240 {
		job := Job{ID: time.Unix(int64(i), 0).UTC().Format("150405"), AppID: "demo", State: "succeeded", Action: "start", CreatedAt: time.Unix(int64(i), 0)}
		if i < 25 {
			job.State = "error"
			job.Error = "旧的任务"
		}
		if err := m.writeJob(m.Store.Path("state", "manager", "audit", job.ID+".json"), job); err != nil {
			t.Fatal(err)
		}
	}
	handler := m.Admin()
	call := func(query string, status int) []byte {
		r := httptest.NewRequest("GET", "http://localhost/admin/api/audit"+query, nil)
		r.Header.Set("Authorization", "Bearer test-only-token")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("响应 %d %s", w.Code, w.Body.String())
		}
		return w.Body.Bytes()
	}
	var old []Job
	if json.Unmarshal(call("", 200), &old) != nil || len(old) != 200 {
		t.Fatal("原接口返回不正确")
	}
	var result struct {
		Total int
		Jobs  []Job
	}
	if json.Unmarshal(call("?q=旧的&state=error&action=start&page=2&limit=20", 200), &result) != nil || result.Total != 25 || len(result.Jobs) != 5 || result.Jobs[0].ID != "000004" {
		t.Fatal("筛选分页不正确", result)
	}
	call("?limit=101", 400)
}

func TestAuditRunnerHistory(t *testing.T) {
	store := registry.Store{Root: t.TempDir()}
	token := store.Path("token")
	if err := os.WriteFile(token, []byte("test-only-token"), 0600); err != nil {
		t.Fatal(err)
	}
	for i := range 301 {
		name := time.Unix(int64(i), 0).UTC().Format("150405")
		item := map[string]any{"id": "demo", "at": time.Unix(int64(i), 0), "state": "succeeded", "action": "apply"}
		if err := registry.WriteJSON(store.Path("state", "operations", name+".json"), item, 0600); err != nil {
			t.Fatal(err)
		}
	}
	socket := store.Path("runner.sock")
	listener, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	server := &http.Server{Handler: RunnerHandler(lifecycle.Service{Store: store})}
	go server.Serve(listener)
	defer server.Close()
	m := Manager{Store: store, TokenFile: token, Runner: RunnerClient{Socket: socket}}
	handler := m.Admin()
	check := func(t *testing.T, query string, total int, partial bool) {
		t.Helper()
		req := httptest.NewRequest("GET", "http://localhost/admin/api/audit"+query, nil)
		req.Header.Set("Authorization", "Bearer test-only-token")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		var page struct {
			Jobs    []Job
			Total   int
			Partial bool
		}
		if err := json.Unmarshal(w.Body.Bytes(), &page); err != nil || page.Partial != partial || page.Total != total ||
			len(page.Jobs) != 1 || page.Jobs[0].ID != "000000" {
			t.Fatalf("%s: %s", query, w.Body)
		}
	}
	const last = "?limit=20&page=16"
	check(t, last, 301, false)
	check(t, "?q=000000", 1, false)
	for _, dir := range []string{"operations", "manager/audit", "manager/jobs"} {
		t.Run(dir, func(t *testing.T) {
			path := store.Path("state", dir, "000000-broken.json")
			defer os.Remove(path)
			for _, record := range []string{"{", "null", `{"action":"apply","state":"running","at":"invalid"}`} {
				if err := registry.AtomicWrite(path, []byte(record), 0600); err != nil {
					t.Fatal(err)
				}
				check(t, last, 301, true)
			}
		})
	}
}
