//go:build !windows

package control

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/double-cloth-studio/PageHub/backend/internal/httpapi"
	"github.com/double-cloth-studio/PageHub/backend/internal/lifecycle"
	"github.com/double-cloth-studio/PageHub/backend/internal/registry"
)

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
