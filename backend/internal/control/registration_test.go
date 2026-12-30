package control

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/double-cloth-studio/PageHub/backend/internal/auth"
	"github.com/double-cloth-studio/PageHub/backend/internal/gateway"
	"github.com/double-cloth-studio/PageHub/backend/internal/lifecycle"
	"github.com/double-cloth-studio/PageHub/backend/internal/manifests"
	"github.com/double-cloth-studio/PageHub/backend/internal/registry"
)

func TestRegistrationAccess(t *testing.T) {
	root := t.TempDir()
	store := registry.Store{Root: root}
	file := store.Path("token")
	if err := os.WriteFile(file, []byte("token"), 0600); err != nil {
		t.Fatal(err)
	}
	m := Manager{Store: store, TokenFile: file, Frontend: root}
	handler := m.Admin()
	for _, tc := range []struct {
		path, body string
		auth       bool
		code       int
	}{
		{"github/resolve", "{}", false, 401},
		{"github/resolve", `{"type":"node","source":{"kind":"git","repository":"https://host/user/app"}}`, true, 400},
		{"archives/zip", "", false, 401},
		{"archives/exe", "", true, 400},
		{"archives/discard", "{}", false, 401},
		{"archives/discard", "{}", true, 400},
		{"registrations/preview", "{}", false, 401},
		{"registrations/preview", `{"change":{"id":"self","mode":"create","type":"static"}}`, true, 400},
		{"registrations/apply", `{"change":{"id":"demo","mode":"replace","type":"image"},"confirm_id":"wrong"}`, true, 400},
		{"registrations/apply", `{"change":{"id":"demo","mode":"remove","type":"image"},"confirm_id":"demo","approved_plan_sha256":"` + strings.Repeat("a", 64) + `","password":"invalid"}`, true, 401},
	} {
		req := httptest.NewRequest("POST", "http://localhost/admin/api/"+tc.path, strings.NewReader(tc.body))
		if tc.auth {
			req.Header.Set("Authorization", "Bearer token")
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if w.Code != tc.code {
			t.Fatalf("%s: %d %s", tc.path, w.Code, w.Body)
		}
	}
}

func staticRegistrationArchive(t *testing.T, name string) bytes.Buffer {
	t.Helper()
	var data bytes.Buffer
	zw := zip.NewWriter(&data)
	for path, body := range map[string]string{"dist/index.html": "hello", "app.yaml": `schema_version: 1
id: demo
name: ` + name + `
version: 1.0.0
kind: static
path: /demo/
startup: always
visibility: private
route_mode: strip_prefix
source:
  static_dir: dist
lifecycle:
  allow: []
backup:
  mode: none
`} {
		w, err := zw.Create(path)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = w.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}

	return data
}

func TestRegistrationLifecycle(t *testing.T) {
	root := t.TempDir()
	store := registry.Store{Root: root}
	service := lifecycle.Service{Store: store, Gateway: gateway.Gateway{Store: store}}
	if runtime.GOOS == "linux" {
		// 只有隔离的模拟网关，测试不能调用宿主机 Docker。
		if err := os.WriteFile(filepath.Join(root, "docker"), []byte("#!/bin/sh\nexit 0\n"), 0700); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", root)
	}
	archives := archiveStore{slots: make(chan struct{}, 1)}
	stage := func(name string) string {
		t.Helper()
		data := staticRegistrationArchive(t, name)
		req := httptest.NewRequest("POST", "/archives/zip", &data)
		req.SetPathValue("format", "zip")
		resp := httptest.NewRecorder()
		archives.upload(resp, req)
		var receipt uploadReceipt
		if json.Unmarshal(resp.Body.Bytes(), &receipt) != nil || len(receipt.SHA256) != 64 || receipt.Token == "" {
			t.Fatal(resp.Body.String())
		}
		t.Cleanup(func() { archives.discard(receipt.Token) })
		return receipt.Token
	}
	req := registrationRequest{Change: registration{ID: "demo", Type: "static", Mode: "create", Archive: stage("第一版")}}
	preview := func() registrationPreview {
		t.Helper()
		plan, err := archives.run(t.Context(), service, req)
		if err != nil || len(plan.SHA256) != 64 {
			t.Fatalf("计划异常 %v %v", plan, err)
		}
		return plan
	}
	plan := preview()
	if _, err := store.Get("demo"); !os.IsNotExist(err) {
		t.Fatal("预览不应写入登记")
	}
	if plan.Visibility != "private" || plan.Name != "第一版" {
		t.Fatal(plan)
	}
	req.Approved = strings.Repeat("d", 64)
	if _, err := archives.run(t.Context(), service, req); err == nil || !strings.Contains(err.Error(), "重新预览") {
		t.Fatalf("错误摘要 %v", err)
	}
	req.Approved = ""
	req.Change.ID = "other"
	if _, err := archives.run(t.Context(), service, req); err == nil || strings.Contains(err.Error(), root) {
		t.Fatal("不应接受错误目标或泄露文件路径")
	}
	req.Change.ID = "demo"
	archives.discard(req.Change.Archive)
	if _, err := archives.run(t.Context(), service, req); err == nil {
		t.Fatal("废弃的上传仍可使用")
	}
	if runtime.GOOS != "linux" {
		return
	}
	for _, mode := range []string{"create", "replace", "remove"} {
		req = registrationRequest{Change: registration{ID: "demo", Type: "static", Mode: mode}}
		if mode != "remove" {
			req.Change.Archive = stage(mode)
		}
		req.Approved = preview().SHA256
		if _, err := archives.run(t.Context(), service, req); err != nil {
			t.Fatalf("%s: %v", mode, err)
		}
		archives.discard(req.Change.Archive)
		a, err := store.Get("demo")
		if mode == "remove" {
			if !os.IsNotExist(err) {
				t.Fatal("没有移除登记")
			}
		} else if err != nil || a.Manifest.Name != mode {
			t.Fatal(mode, err)
		}
	}
}

func TestInlineRegistrationStable(t *testing.T) {
	req := registration{ID: "demo", Type: "image", Name: "示例", Path: "/demo/", Port: 8080, Startup: "manual", RouteMode: "strip_prefix", Health: "/", Visibility: "private", Image: "example/app@sha256:" + strings.Repeat("a", 64)}
	s := archiveStore{}
	var first []byte
	for range 2 {
		file, err := s.prepare(t.Context(), req, t.TempDir(), manifests.Manifest{})
		if err != nil {
			t.Fatal(err)
		}
		raw, err := os.ReadFile(file)
		if err != nil || len(raw) == 0 || (first != nil && !bytes.Equal(first, raw)) {
			t.Fatal("手工登记的应用包应当可重现")
		}
		first = raw
	}
}

func TestInlineEditPreservesSettings(t *testing.T) {
	m := manifests.Manifest{SchemaVersion: 1, ID: "demo", Name: "测试", Kind: "image", Version: "1.2.3", Path: "/demo/", Startup: "manual", Visibility: "private", RouteMode: "preserve_prefix", Health: manifests.Health{Path: "/ready", IntervalSeconds: 60, TimeoutSeconds: 4}, Source: manifests.Source{Image: "example/app@sha256:" + strings.Repeat("a", 64), ContainerPort: 8088}}
	m.Lifecycle.Allow = []string{"start"}
	m.Backup.Mode = "volume"
	edit := registration{ID: "demo", Type: "image", Mode: "replace", Name: "新名称", Path: m.Path, Startup: m.Startup}
	out, err := (&archiveStore{}).prepare(t.Context(), edit, t.TempDir(), m)
	if err != nil {
		t.Fatal(err)
	}
	file, err := zip.OpenReader(out)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	data, err := file.Open("app.yaml")
	if err != nil {
		t.Fatal(err)
	}
	defer data.Close()
	var changed manifests.Manifest
	if err = json.NewDecoder(data).Decode(&changed); err != nil {
		t.Fatal(err)
	}
	m.Name = edit.Name
	if !reflect.DeepEqual(m, changed) {
		t.Fatalf("编辑名称改变了原配置 %v", changed)
	}
}

func TestManagerRegistrationJob(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("在 Linux 使用隔离的网关和文件锁")
	}
	root := t.TempDir()
	store := registry.Store{Root: root}
	if err := os.WriteFile(store.Path("docker"), []byte("#!/bin/sh\nexit 0\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", root)
	const password = "temporary-test-password"
	if err := auth.SetPassword(store.Path("secrets", "admin-password.json"), password); err != nil {
		t.Fatal(err)
	}
	token := store.Path("token")
	if err := os.WriteFile(token, []byte("test-only-token"), 0600); err != nil {
		t.Fatal(err)
	}
	socket := store.Path("runner.sock")
	listener, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	service := lifecycle.Service{Store: store, Gateway: gateway.Gateway{Store: store}}
	server := &http.Server{Handler: RunnerHandler(service)}
	go server.Serve(listener)
	defer server.Close()
	m := Manager{Store: store, TokenFile: token, Runner: RunnerClient{Socket: socket}}
	handler := m.Admin()
	request := func(path string, payload any, status int, dst any) {
		t.Helper()
		method, media := "POST", "application/json"
		data, ok := payload.([]byte)
		if payload == nil {
			method = "GET"
		} else if ok {
			media = "application/octet-stream"
		} else {
			data, err = json.Marshal(payload)
			if err != nil {
				t.Fatal(err)
			}
		}
		r := httptest.NewRequest(method, "http://localhost/admin/api/"+path, bytes.NewReader(data))
		r.Header.Set("Authorization", "Bearer test-only-token")
		r.Header.Set("Content-Type", media)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != status || json.Unmarshal(w.Body.Bytes(), dst) != nil {
			t.Fatalf("%s %d %s", path, w.Code, w.Body)
		}
	}
	var staged uploadReceipt
	request("archives/html", []byte("<h1>你好</h1>"), 200, &staged)
	raw := registration{Mode: "create", Type: "static", ID: "single", Name: "单页", Archive: staged.Token, Files: true, Path: "/single/", Visibility: "private", Startup: "always", RouteMode: "strip_prefix"}
	var single registrationPreview
	request("registrations/preview", registrationRequest{Change: raw}, 200, &single)
	if single.Name != raw.Name || single.Path != raw.Path {
		t.Fatal("生成的单文件计划不匹配")
	}
	var discarded map[string]bool
	for range 2 {
		request("archives/discard", archiveCancellation{Token: staged.Token}, 200, &discarded)
		if !discarded["ok"] {
			t.Fatal("移除暂存失败")
		}
	}
	var gone map[string]string
	request("registrations/preview", registrationRequest{Change: raw}, 409, &gone)
	data := staticRegistrationArchive(t, "门户测试")
	var upload uploadReceipt
	request("archives/zip?manifest=1", data.Bytes(), 200, &upload)
	if upload.ID != "demo" || upload.Kind != "static" {
		t.Fatal("未读取安装包的应用 ID 和类型")
	}
	c := registration{Mode: "create", Type: "static", ID: "demo", Archive: upload.Token}
	var plan registrationPreview
	request("registrations/preview", registrationRequest{Change: c}, 200, &plan)
	if plan.Source != upload.SHA256 || plan.Name != "门户测试" {
		t.Fatal("预检摘要或名称不一致")
	}
	var job Job
	request("registrations/apply", map[string]any{"change": c, "password": password, "confirm_id": c.ID, "approved_plan_sha256": plan.SHA256}, 202, &job)
	if job.State != "queued" || job.Action != "register" {
		t.Fatal(job)
	}
	deadline := time.Now().Add(5 * time.Second)
	for job.State != "succeeded" {
		if job.State == "error" || time.Now().After(deadline) {
			t.Fatal(job)
		}
		time.Sleep(10 * time.Millisecond)
		request("jobs/"+job.ID, nil, 200, &job)
	}
	saved, err := os.ReadFile(store.Path("state", "manager", "jobs", job.ID+".json"))
	if err != nil || bytes.Contains(saved, []byte(password)) || bytes.Contains(saved, []byte(upload.Token)) {
		t.Fatal("任务快照未正确隔离凭据")
	}
	if _, err = store.Get("demo"); err != nil {
		t.Fatal(err)
	}
}
