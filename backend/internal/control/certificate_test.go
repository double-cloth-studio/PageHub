package control

import (
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/double-cloth-studio/PageHub/backend/internal/lifecycle"
	"github.com/double-cloth-studio/PageHub/backend/internal/registry"
)

func TestCertificatePermissions(t *testing.T) {
	t.Setenv("PAGEHUB_PUBLIC_ORIGIN", "http://localhost:8080")
	store := registry.Store{Root: t.TempDir()}
	m := Manager{Store: store, Runner: RunnerClient{Socket: store.Path("runner.sock")}}
	authorize := testSession(t, &m)
	l, err := net.Listen("unix", m.Runner.Socket)
	if err != nil {
		t.Fatal(err)
	}
	server := http.Server{Handler: RunnerHandler(lifecycle.Service{Store: store})}
	go server.Serve(l)
	defer server.Close()
	admin := m.Admin()
	const read = "/admin/api/certificate"
	const renew = "/admin/api/apps/self/cert-renew"
	approval := `{"confirm_id":"self","password":"temporary-test-password","approved_plan_sha256":"` + strings.Repeat("a", 64) + `"}`
	for _, tc := range []struct {
		handler    http.Handler
		path, body string
		auth       bool
		code       int
	}{
		{m.Public(), read, "", false, 404},
		{admin, read, "", false, 401},
		{admin, read, "", true, 200},
		{admin, renew, approval, false, 401},
		{admin, renew, `{"confirm_id":"self","password":"x"}`, true, 400},
		{admin, renew, strings.Replace(approval, "temporary-test-password", "wrong", 1), true, 401},
		{admin, renew, approval, true, 202},
	} {
		method := "GET"
		if tc.body != "" {
			method = "POST"
		}
		r := httptest.NewRequest(method, "http://localhost"+tc.path, strings.NewReader(tc.body))
		if tc.auth {
			authorize(r)
		}
		w := httptest.NewRecorder()
		tc.handler.ServeHTTP(w, r)
		if w.Code != tc.code || strings.Contains(w.Body.String(), "temporary-test-password") {
			t.Fatalf("%s %d %s", tc.path, w.Code, w.Body.String())
		}
		if tc.code == 200 && !strings.Contains(w.Body.String(), `"method":"http"`) {
			t.Fatal(w.Body.String())
		}
		if tc.code == 202 {
			var job Job
			if err := json.Unmarshal(w.Body.Bytes(), &job); err != nil {
				t.Fatal(err)
			}
			path := store.Path("state", "manager", "jobs", job.ID+".json")
			for i := 0; i < 200; i++ {
				job, err = m.readJob(path)
				if err == nil && job.State == "error" {
					break
				}
				time.Sleep(10 * time.Millisecond)
			}
			if err != nil || job.State != "error" || job.Action != "cert-renew" {
				t.Fatal("未拒绝不适用的续期", job, err)
			}
		}
	}
}
