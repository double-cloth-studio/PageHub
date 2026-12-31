package auth

import (
	"bytes"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

func TestPasswordLength(t *testing.T) {
	for _, password := range []string{"12345", "密码测试一", "1234🔒", strings.Repeat("界", 86)} {
		if validatePassword(password) == nil {
			t.Errorf("接受了长度不合规的密码（%d 字节）", len(password))
		}
	}
	for _, password := range []string{"123456", "密码测试一二", "12345🔒", strings.Repeat("界", 85) + "a"} {
		if err := validatePassword(password); err != nil {
			t.Errorf("拒绝了长度合规的密码：%v", err)
		}
	}
}

func TestChangePasswordRevokesAllSessions(t *testing.T) {
	dir := t.TempDir()
	password, sessions := filepath.Join(dir, "password.json"), filepath.Join(dir, "sessions.json")
	const oldPassword, newPassword = "old-test-password", "new-test-password"
	if err := SetPassword(password, oldPassword); err != nil {
		t.Fatal(err)
	}
	restart := func() *Store {
		t.Helper()
		store := &Store{}
		if err := store.LoadSessions(sessions, password); err != nil {
			t.Fatal(err)
		}
		return store
	}
	store := restart()
	login := func(secret string) *http.Request {
		t.Helper()
		r := httptest.NewRequest("POST", "http://localhost/admin/api/password", nil)
		id, csrf, err := store.Login(password, secret, r)
		if err != nil {
			t.Fatal(err)
		}
		r.AddCookie(&http.Cookie{Name: "pagehub_admin", Value: id})
		r.Header.Set("X-CSRF-Token", csrf)
		return r
	}
	first, second := login(oldPassword), login(oldPassword)
	var applied PasswordChange
	if err := store.ChangePassword(password, oldPassword, newPassword, first, func(change PasswordChange) error {
		applied = change
		return change.Apply(password)
	}); err != nil {
		t.Fatal(err)
	}
	if store.Authorized(first) || store.Authorized(second) || restart().Authorized(second) {
		t.Fatal("修改密码后仍然接受旧会话")
	}
	if applied.Apply(password) == nil {
		t.Fatal("同一变更被重复提交")
	}
	r := login(newPassword)
	err := store.ChangePassword(password, newPassword, oldPassword, r, func(change PasswordChange) error {
		if err := change.Apply(password); err != nil {
			t.Fatal(err)
		}
		return errors.New("模拟响应丢失")
	})
	if !errors.Is(err, ErrPasswordWrite) || store.Authorized(r) || restart().Authorized(r) {
		t.Fatal("响应丢失后没有拒绝旧盐签发的会话")
	}
}

func TestSessionWeekAndRestart(t *testing.T) {
	dir := t.TempDir()
	password, sessions := filepath.Join(dir, "password.json"), filepath.Join(dir, "sessions.json")
	const secret = "test-password-only"
	if err := SetPassword(password, secret); err != nil {
		t.Fatal(err)
	}
	synctest.Test(t, func(t *testing.T) {
		restart := func() *Store {
			t.Helper()
			store := &Store{}
			if err := store.LoadSessions(sessions, password); err != nil {
				t.Fatal(err)
			}
			return store
		}
		store := restart()
		login := func() *http.Request {
			t.Helper()
			r := httptest.NewRequest("POST", "http://localhost:8091/admin/api/session", nil)
			id, csrf, err := store.Login(password, secret, r)
			if err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(sessions)
			if err != nil || bytes.Contains(data, []byte(id)) || bytes.Contains(data, []byte(secret)) {
				t.Fatal("会话文件未写入或包含原始凭据")
			}
			r.AddCookie(&http.Cookie{Name: "pagehub_admin", Value: id})
			r.Header.Set("X-CSRF-Token", csrf)
			return r
		}
		r := login()
		loggedOut := login()
		if err := store.Logout(loggedOut); err != nil {
			t.Fatal(err)
		}
		time.Sleep(7*24*time.Hour - time.Second)
		store = restart()
		if !store.Authorized(r) || store.Authorized(loggedOut) {
			t.Fatal("重启后有效会话丢失或已注销会话恢复")
		}
		time.Sleep(time.Second)
		if store.Authorized(r) || restart().Authorized(r) {
			t.Fatal("恢复会话延长了七天的绝对有效期")
		}
		r = login()
		if err := SetPassword(password, secret); err != nil {
			t.Fatal(err)
		}
		if restart().Authorized(r) {
			t.Fatal("密码重设后仍可使用旧会话")
		}
	})
}

func TestPasswordSessionCSRFAndLogout(t *testing.T) {
	path := filepath.Join(t.TempDir(), "password.json")
	if err := SetPassword(path, "valid-test-password"); err != nil {
		t.Fatal(err)
	}
	var store Store
	req := httptest.NewRequest("PUT", "http://localhost/admin/api/portal", nil)
	if _, _, err := store.Login(path, "wrong", req); err == nil {
		t.Fatal("错误密码被接受")
	}
	id, csrf, err := store.Login(path, "valid-test-password", req)
	if err != nil {
		t.Fatal(err)
	}
	req.AddCookie(&http.Cookie{Name: "pagehub_admin", Value: id})
	if store.Authorized(req) {
		t.Fatal("缺少 CSRF 被接受")
	}
	req.Header.Set("X-CSRF-Token", csrf)
	if !store.Authorized(req) {
		t.Fatal("有效会话被拒绝")
	}
	req.Header.Set("Origin", "http://evil")
	if store.Authorized(req) {
		t.Fatal("跨来源会话被接受")
	}
	req.Header.Del("Origin")
	store.Logout(req)
	if store.Authorized(req) {
		t.Fatal("退出后会话仍有效")
	}
}

func TestReauthenticationDoesNotCreateSessions(t *testing.T) {
	path := filepath.Join(t.TempDir(), "password.json")
	if err := SetPassword(path, "valid-test-password"); err != nil {
		t.Fatal(err)
	}
	store := Store{sessions: make(map[string]Session)}
	stored, err := readPassword(path)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 100; i++ {
		store.sessions[fmt.Sprint(i)] = Session{Salt: stored.Salt, Expires: time.Now().Add(time.Hour)}
	}
	if err := store.VerifyPassword(path, "valid-test-password", "127.0.0.1:9000"); err != nil || len(store.sessions) != 100 {
		t.Fatalf("二次验证不应依赖会话容量 %v", err)
	}
	if _, _, err := store.Login(path, "valid-test-password", httptest.NewRequest("POST", "http://localhost/admin/api/session", nil)); err == nil {
		t.Fatal("未限制登录会话数量")
	}
}
