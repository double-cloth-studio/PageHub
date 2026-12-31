//go:build !windows

package control

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/double-cloth-studio/PageHub/backend/internal/httpapi"
	"github.com/double-cloth-studio/PageHub/backend/internal/lifecycle"
	"github.com/double-cloth-studio/PageHub/backend/internal/registry"
)

func TestPendingPlatformJobBlocksDuplicate(t *testing.T) {
	store := registry.Store{Root: t.TempDir()}
	socket := store.Path("runner.sock")
	listener, err := httpapi.UnixListener(socket, 0600)
	if err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	var receipt atomic.Value
	receipt.Store(`{"state":"running"}`)
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/execute":
			if calls.Add(1) == 1 {
				_, _ = w.Write([]byte(`{"state":"running","request_id":"12345","commit":"target"}`))
				return
			}
			_, _ = w.Write([]byte(`{"state":"succeeded"}`))
		case "/managed/self/12345":
			_, _ = w.Write([]byte(receipt.Load().(string)))
		default:
			http.NotFound(w, r)
		}
	})}
	go server.Serve(listener)
	defer server.Close()
	manager := func() *Manager {
		m := &Manager{Store: store, Runner: RunnerClient{Socket: socket}}
		m.recoverJobs()
		return m
	}
	m := manager()
	job := Job{ID: strings.Repeat("c", 32), AppID: "self", Action: "update-self", CreatedAt: time.Now().UTC()}
	file := store.Path("state", "manager", "jobs", job.ID+".json")
	m.executeJob(job, file, "/execute", []byte("{}"))
	submit := func(want int) {
		t.Helper()
		w := httptest.NewRecorder()
		m.queueJob(t.Context(), w, "self", "update-self", "/execute", []byte("{}"), false)
		if w.Code == 202 {
			for deadline := time.Now().Add(2 * time.Second); ; {
				m.mu.Lock()
				active := m.active["self"]
				m.mu.Unlock()
				if !active {
					break
				}
				if time.Now().After(deadline) {
					t.Fatal("任务未结束")
				}
				time.Sleep(time.Millisecond)
			}
		}
		if w.Code != want {
			t.Errorf("提交返回 %d，期望 %d", w.Code, want)
		}
	}
	submit(409)
	m = manager()
	receipt.Store(`{}`)
	submit(409)
	receipt.Store(`{"state":"succeeded","commit":"other"}`)
	submit(409)
	pending, err := m.readJob(file)
	if err != nil || pending.State != "running" || pending.Result["commit"] != "target" {
		t.Fatalf("错误版本收据覆盖了原计划 %+v %v", pending, err)
	}
	// 即使没有浏览器轮询，下次提交也应能确认旧任务的终态。
	receipt.Store(`{"state":"succeeded","commit":"target"}`)
	submit(202)
	done, err := m.readJob(file)
	if err != nil || done.State != "succeeded" || calls.Load() != 2 {
		t.Fatalf("终态或执行次数错误 %+v %v %d", done, err, calls.Load())
	}
}

func TestPlatformJobSurvivesManagerRestart(t *testing.T) {
	store := registry.Store{Root: t.TempDir()}
	job := Job{ID: strings.Repeat("a", 32), AppID: "self", Action: "update-self", State: "running", Result: map[string]string{"request_id": "12345"}, CreatedAt: time.Now().UTC()}
	file := store.Path("state", "manager", "jobs", job.ID+".json")
	if err := registry.WriteJSON(file, job, 0600); err != nil {
		t.Fatal(err)
	}
	if err := registry.WriteJSON(store.Path("state", "self-results", "12345.json"), map[string]string{"state": "succeeded", "commit": strings.Repeat("b", 40)}, 0600); err != nil {
		t.Fatal(err)
	}
	socket := store.Path("runner.sock")
	listener, err := httpapi.UnixListener(socket, 0600)
	if err != nil {
		t.Fatal(err)
	}
	server := &http.Server{Handler: RunnerHandler(lifecycle.Service{Store: store})}
	go server.Serve(listener)
	defer server.Close()
	m := Manager{Store: store, Runner: RunnerClient{Socket: socket}, Frontend: store.Root}
	authorize := testSession(t, &m)
	handler := m.Admin()
	req := httptest.NewRequest("GET", "http://localhost/admin/api/jobs/"+job.ID, nil)
	authorize(req)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, req)
	var actual Job
	if response.Code != 200 || json.Unmarshal(response.Body.Bytes(), &actual) != nil || actual.State != "succeeded" {
		t.Fatal("重启后未续读独立平台更新收据", response.Body.String())
	}
	persisted, err := m.readJob(file)
	if err != nil || persisted.Result["state"] != actual.State || persisted.Result["commit"] != strings.Repeat("b", 40) || persisted.Result["request_id"] != "12345" {
		t.Fatalf("终态与持久化收据不一致 %+v %v", persisted, err)
	}
	// 模拟审计读到旧快照后，任务详情已经确认了终态。
	if err := registry.WriteJSON(store.Path("state", "self-results", "12345.json"), map[string]string{"state": "error"}, 0600); err != nil {
		t.Fatal(err)
	}
	m.refreshPlatformJob(t.Context(), &job)
	if job.State != persisted.State || !job.UpdatedAt.Equal(persisted.UpdatedAt) {
		t.Fatalf("延迟查询覆盖已确认的终态 %+v", job)
	}
	job.ID = strings.Repeat("b", 32)
	if err := registry.WriteJSON(file, job, 0600); err != nil {
		t.Fatal(err)
	}
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, req)
	if response.Code != 500 || strings.Contains(response.Body.String(), job.ID) {
		t.Fatalf("详情接口接受了其他任务的记录 %d %s", response.Code, response.Body)
	}
}
