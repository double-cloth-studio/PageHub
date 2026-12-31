package control

import (
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"testing"

	"github.com/double-cloth-studio/PageHub/backend/internal/auth"
	"github.com/double-cloth-studio/PageHub/backend/internal/lifecycle"
	"github.com/double-cloth-studio/PageHub/backend/internal/registry"
)

func testSession(t *testing.T, m *Manager) func(*http.Request) {
	t.Helper()
	const password = "temporary-test-password"
	file := m.Store.Path("secrets", "admin-password.json")
	if err := auth.SetPassword(file, password); err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("POST", "http://localhost/admin/api/session", nil)
	id, csrf, err := m.Sessions.Login(file, password, r)
	if err != nil {
		t.Fatal(err)
	}
	return func(r *http.Request) {
		r.AddCookie(&http.Cookie{Name: "pagehub_admin", Value: id})
		r.Header.Set("X-CSRF-Token", csrf)
	}
}

func TestPasswordChange(t *testing.T) {
	store := registry.Store{Root: t.TempDir()}
	m := Manager{Store: store, Runner: RunnerClient{Socket: store.Path("runner.sock")}}
	handler := m.Admin()
	authorize := testSession(t, &m)
	const change = `{"currentPassword":"temporary-test-password","newPassword":"new-test-password"}`
	call := func(body string, signed bool, status int) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest("POST", "http://localhost/admin/api/password", strings.NewReader(body))
		authorize(req)
		if !signed {
			req.Header.Del("X-CSRF-Token")
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if w.Code != status || strings.Contains(w.Body.String(), "test-password") {
			t.Fatalf("改密响应异常 %d，预期 %d", w.Code, status)
		}
		return w
	}
	call(change, false, 401)
	call(strings.Replace(change, "temporary", "incorrect", 1), true, 400)
	call(strings.Replace(change, "new-test-password", "short", 1), true, 400)
	call(strings.Replace(change, "new-test-password", "temporary-test-password", 1), true, 400)
	call(change, true, 503)
	if runtime.GOOS == "windows" {
		return
	}
	listener, err := net.Listen("unix", m.Runner.Socket)
	if err != nil {
		t.Fatal(err)
	}
	server := &http.Server{Handler: RunnerHandler(lifecycle.Service{Store: store})}
	go server.Serve(listener)
	defer server.Close()
	unlock, err := registry.Lock(store.Path("state", "platform.lock"))
	if err != nil {
		t.Fatal(err)
	}
	call(change, true, 503)
	unlock()
	if cookies := call(change, true, 200).Result().Cookies(); len(cookies) != 1 || cookies[0].MaxAge >= 0 {
		t.Fatal("未清除登录 Cookie")
	}
	call(change, true, 401)
	file := store.Path("secrets", "admin-password.json")
	if m.Sessions.VerifyPassword(file, "temporary-test-password", "") == nil || m.Sessions.VerifyPassword(file, "new-test-password", "") != nil {
		t.Fatal("未切换至新密码")
	}
}

func TestGatewayPasswordSession(t *testing.T) {
	const origin = "https://hub.example.org:63445"
	store := registry.Store{Root: t.TempDir()}
	m := Manager{Store: store, PublicOrigin: origin, Frontend: store.Path("frontend")}
	if err := registry.AtomicWrite(store.Path("frontend", "index.html"), []byte("登录页"), 0600); err != nil {
		t.Fatal(err)
	}
	gateway := m.GatewayAdmin()
	const login = "/admin/api/session"
	const restore = login + "/restore"
	const apps = "/admin/api/apps"
	var cookie *http.Cookie
	call := func(handler http.Handler, method, path, source, csrf, body string, status int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, "http://hub.example.org:63445"+path, strings.NewReader(body))
		r.Header.Set("Origin", source)
		r.Header.Set("Authorization", "Bearer test-token")
		r.Header.Set("X-PageHub-Client", "192.0.2.1")
		r.Header.Set("X-CSRF-Token", csrf)
		if cookie != nil {
			r.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%s %s 得到 %d，预期 %d", method, path, w.Code, status)
		}
		return w
	}
	for _, path := range []string{"/admin", "/admin/"} {
		if w := call(gateway, "GET", path, "", "", "", 200); w.Body.String() != "登录页" {
			t.Fatal("未展示管理登录页")
		}
	}
	call(m.Public(), "GET", apps, "", "", "", 404)
	call(gateway, "GET", "/_pagehub/api/apps", "", "", "", 404)
	call(gateway, "GET", apps, "", "", "", 401)
	call(gateway, "POST", login, origin, "", `{"password":"test-password"}`, 401)
	if err := auth.SetPassword(store.Path("secrets", "admin-password.json"), "test-password"); err != nil {
		t.Fatal(err)
	}
	for _, source := range []string{"", "https://other.example.org", "http://hub.example.org:63445"} {
		call(gateway, "POST", login, source, "", `{"password":"test-password"}`, 403)
	}
	call(gateway, "POST", login, origin, "", `{"password":"wrong"}`, 401)
	w := call(gateway, "POST", login, origin, "", `{"password":"test-password"}`, 200)
	var result struct{ CSRF string }
	if json.Unmarshal(w.Body.Bytes(), &result) != nil || result.CSRF == "" {
		t.Fatal("登录未返回 CSRF")
	}
	cookie = w.Result().Cookies()[0]
	if !cookie.Secure || !cookie.HttpOnly || cookie.SameSite != http.SameSiteStrictMode || cookie.MaxAge != 604800 || cookie.Path != "/admin/api" {
		t.Fatal("网关会话 Cookie 范围、属性或有效期错误")
	}
	checkRestore := func(expected string) {
		t.Helper()
		state := call(gateway, "GET", login, "", "", "", 200)
		var fields map[string]int64
		if json.Unmarshal(state.Body.Bytes(), &fields) != nil || len(fields) != 1 ||
			(fields["expiresInMs"] > 0) != (expected != "") || fields["expiresInMs"] > 604800000 ||
			state.Header().Get("Cache-Control") != "no-store" || len(state.Result().Cookies()) != 0 {
			t.Fatal("首页只能读取当前会话的剩余时间")
		}
		w := call(gateway, "POST", restore, origin, "", "", 200)
		var session map[string]string
		if json.Unmarshal(w.Body.Bytes(), &session) != nil || session["csrf"] != expected || len(session) != 1 ||
			w.Header().Get("Cache-Control") != "no-store" || len(w.Result().Cookies()) != 0 {
			t.Fatal("恢复接口返回状态不正确或意外续期")
		}
	}
	checkRestore(result.CSRF)
	call(gateway, "POST", restore, "https://evil.example", "", "", 403)
	call(gateway, "GET", apps, "", "", "", 401)
	call(gateway, "GET", apps, "", result.CSRF, "", 200)
	call(gateway, "POST", login+"/logout", origin, "wrong", "", 401)
	w = call(gateway, "POST", login+"/logout", origin, result.CSRF, "", 200)
	if cleared := w.Result().Cookies()[0]; cleared.MaxAge >= 0 || cleared.Path != cookie.Path {
		t.Fatal("未正确清除会话 Cookie")
	}
	checkRestore("")
	call(gateway, "GET", apps, "", result.CSRF, "", 401)
}
