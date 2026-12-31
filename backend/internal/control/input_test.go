package control

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/double-cloth-studio/PageHub/backend/internal/docker"
	"github.com/double-cloth-studio/PageHub/backend/internal/registry"
)

func TestManagerTerminal(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("使用隔离 Unix Socket")
	}
	root := t.TempDir()
	store := registry.Store{Root: root}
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
	m := Manager{Store: store, Runner: RunnerClient{Socket: socket}}
	authorize := testSession(t, &m)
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
			authorize(req)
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
	// 在真实的管道上先读取无换行提示，再由第一个回答决定下一个问题。
	// 路径只指向本次测试的替身，不能接触实际 Docker 守护进程。
	t.Setenv("PATH", root)
	stub := `#!/bin/sh
case "$*" in
 *"config --services") echo web; exit 0;;
 *"create --no-build"*) exit 0;;
 *"ps --all"*) printf '%064d' 1; exit 0;;
 "start --attach --interactive "*) ;;
 *) exit 2;;
esac
printf '用户名？'
IFS= read -r user || exit 1
case "$user" in
  guest) printf '继续匿名访问？' ;;
  editor) printf '编辑口令？' >&2 ;;
  *) exit 2 ;;
esac
IFS= read -r answer || exit 1
printf '已收到 %s' "$answer"
test "$answer" = "editor-demo-only"
`
	if err := os.WriteFile(store.Path("docker"), []byte(stub), 0700); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() {
		detach, err := term.Start(ctx, registry.Record{Directory: root, Project: "demo"}, "web")
		if err == nil {
			defer detach()
			for {
				_, closed := term.Status()
				if closed {
					break
				}
				if ctx.Err() != nil {
					err = ctx.Err()
					break
				}
				time.Sleep(10 * time.Millisecond)
			}
		}
		done <- err
	}()
	waitPrompt := func(message string, seq int) {
		t.Helper()
		for {
			var view terminalView
			data := call(id, "", true, 200)
			if err := json.Unmarshal([]byte(data), &view); err != nil {
				t.Fatal(err)
			}
			if view.Ready && view.Seq == seq && strings.Contains(view.Output, message) {
				return
			}
			if ctx.Err() != nil {
				t.Fatal("未收到命令行提示", message)
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	waitPrompt("用户名？", 0)
	call(id, `{"seq":0,"line":"editor"}`, true, 200)
	call(id, `{"seq":0,"line":"guest"}`, true, 409)
	waitPrompt("编辑口令？", 1)
	call(id, `{"seq":1,"line":"editor-demo-only"}`, true, 200)
	if err := <-done; err != nil {
		t.Fatal("子进程未收到预期回答", err)
	}
	data := call(id, "", true, 200)
	if strings.Contains(data, "demo-only") || !strings.Contains(data, "已收到 ••••") {
		t.Fatal("命令行回显未脱敏")
	}
	if state, err := os.ReadFile(path); err != nil || strings.Contains(string(state), "editor") {
		t.Fatal("任务快照包含交互内容或不可读取")
	}
	call(id, `{"seq":2,"line":"late"}`, true, 409)
	job.State = "succeeded"
	if err = m.writeJob(path, job); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(call(id, "", true, 200), "动态提示") {
		t.Fatal("任务结束后泄漏输出")
	}
	call(id, `{"seq":0,"line":"late"}`, true, 409)
}
