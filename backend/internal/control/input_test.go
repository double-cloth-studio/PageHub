package control

import (
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"runtime"
	"strings"
	"sync"
	"testing"

	"github.com/double-cloth-studio/PageHub/backend/internal/docker"
	"github.com/double-cloth-studio/PageHub/backend/internal/registry"
)

func TestManagerTerminal(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("使用隔离 Unix Socket")
	}
	root := t.TempDir()
	store := registry.Store{Root: root}
	file := store.Path("token")
	if err := os.WriteFile(file, []byte("test-only"), 0600); err != nil {
		t.Fatal(err)
	}
	socket := store.Path("runner.sock")
	l, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	var sessions sync.Map
	runnerTerminalRoutes(mux, &sessions)
	server := &http.Server{Handler: mux}
	go server.Serve(l)
	defer server.Close()
	m := Manager{Store: store, TokenFile: file, Runner: RunnerClient{Socket: socket}}
	handler := m.Admin()
	id := strings.Repeat("a", 32)
	job := Job{ID: id, AppID: "new-app", Action: "register", State: "running", Terminal: true}
	path := store.Path("state", "manager", "jobs", id+".json")
	if err = m.writeJob(path, job); err != nil {
		t.Fatal(err)
	}
	term := &docker.Terminal{}
	_, _ = term.Write([]byte("动态提示"))
	sessions.Store(id, term)
	call := func(target, body string, auth bool, status int) string {
		t.Helper()
		method := "GET"
		if body != "" {
			method = "POST"
		}
		req := httptest.NewRequest(method, "http://localhost/admin/api/jobs/"+target+"/terminal", strings.NewReader(body))
		if auth {
			req.Header.Set("Authorization", "Bearer test-only")
		}
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if w.Code != status || !json.Valid(w.Body.Bytes()) || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatal(w.Code, w.Body.String())
		}
		return w.Body.String()
	}
	call(id, "", false, 401)
	call("unknown", "", true, 404)
	if !strings.Contains(call(id, "", true, 200), "动态提示") {
		t.Fatal("未转发输出")
	}
	call(id, `{"seq":0,"line":"bad\nresponse"}`, true, 400)
	call(id, `{"seq":0,"line":"too-early"}`, true, 409)
	job.State = "succeeded"
	if err = m.writeJob(path, job); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(call(id, "", true, 200), "动态提示") {
		t.Fatal("任务结束后泄漏输出")
	}
	call(id, `{"seq":0,"line":"late"}`, true, 409)
}
