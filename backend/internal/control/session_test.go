package control

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/double-cloth-studio/PageHub/backend/internal/auth"
	"github.com/double-cloth-studio/PageHub/backend/internal/registry"
)

func TestGatewayPasswordSession(t *testing.T) {
	const origin = "https://hub.example.org:63445"
	store := registry.Store{Root: t.TempDir()}
	m := Manager{Store: store, PublicOrigin: origin, Frontend: store.Path("frontend"), TokenFile: store.Path("token")}
	if err := registry.AtomicWrite(store.Path("frontend", "index.html"), []byte("登录页"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(m.TokenFile, []byte("test-token"), 0600); err != nil {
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
		var session struct {
			CSRF       string
			AllowToken bool
		}
		if json.Unmarshal(w.Body.Bytes(), &session) != nil || session.CSRF != expected || session.AllowToken ||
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
