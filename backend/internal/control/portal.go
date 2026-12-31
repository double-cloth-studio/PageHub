package control

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"time"

	"github.com/double-cloth-studio/PageHub/backend/internal/auth"
	"github.com/double-cloth-studio/PageHub/backend/internal/httpapi"
	"github.com/double-cloth-studio/PageHub/backend/internal/presentation"
	"github.com/double-cloth-studio/PageHub/backend/internal/registry"
)

func (m *Manager) portalRoutes(mux *http.ServeMux) {
	// 首页只需判断锁的状态，CSRF 只在进入管理页时返回。
	mux.HandleFunc("GET /admin/api/session", func(w http.ResponseWriter, r *http.Request) {
		session, _ := m.Sessions.Resume(r)
		httpapi.JSON(w, 200, map[string]int64{"expiresInMs": max(0, time.Until(session.Expires).Milliseconds())})
	})
	mux.HandleFunc("POST /admin/api/session", func(w http.ResponseWriter, r *http.Request) {
		if !auth.SafeOrigin(r) {
			httpapi.Fail(w, 403, "请求来源不允许")
			return
		}
		var body struct {
			Password string `json:"password"`
		}
		if httpapi.Decode(w, r, 1024, &body) != nil {
			httpapi.Fail(w, 400, "密码请求无效")
			return
		}
		id, csrf, err := m.Sessions.Login(m.Store.Path("secrets", "admin-password.json"), body.Password, r)
		if err != nil {
			httpapi.Fail(w, 401, err.Error())
			return
		}
		auth.Cookie(w, r, id)
		httpapi.JSON(w, 200, map[string]string{"csrf": csrf})
	})
	mux.HandleFunc("POST /admin/api/session/restore", func(w http.ResponseWriter, r *http.Request) {
		if !auth.SafeOrigin(r) {
			httpapi.Fail(w, 403, "请求来源不允许")
			return
		}
		session, _ := m.Sessions.Resume(r)
		httpapi.JSON(w, 200, map[string]string{"csrf": session.CSRF})
	})
	mux.HandleFunc("POST /admin/api/password", func(w http.ResponseWriter, r *http.Request) {
		if !m.authorized(w, r) {
			return
		}
		var body struct {
			Current string `json:"currentPassword"`
			Next    string `json:"newPassword"`
		}
		if httpapi.Decode(w, r, 4096, &body) != nil || body.Current == "" || body.Next == "" {
			httpapi.Fail(w, 400, "请输入当前密码和新密码")
			return
		}
		err := m.Sessions.ChangePassword(m.Store.Path("secrets", "admin-password.json"), body.Current, body.Next, r, func(change auth.PasswordChange) error {
			ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
			defer cancel()
			data, err := json.Marshal(change)
			if err != nil {
				return err
			}
			var result struct{ OK bool }
			if m.Runner.Call(ctx, "POST", "/admin/password", bytes.NewReader(data), &result) != nil || !result.OK {
				return auth.ErrPasswordWrite
			}
			return nil
		})
		if err != nil {
			status := 400
			if errors.Is(err, auth.ErrPasswordWrite) {
				status = 503
			}
			httpapi.Fail(w, status, err.Error())
			return
		}
		auth.Cookie(w, r, "")
		httpapi.JSON(w, 200, map[string]bool{"ok": true})
	})
	mux.HandleFunc("POST /admin/api/session/logout", func(w http.ResponseWriter, r *http.Request) {
		if !m.authorized(w, r) {
			return
		}
		auth.Cookie(w, r, "")
		if err := m.Sessions.Logout(r); err != nil {
			httpapi.Fail(w, 503, "未能保存注销状态")
			return
		}
		httpapi.JSON(w, 200, map[string]bool{"ok": true})
	})
	mux.HandleFunc("GET /admin/api/portal", func(w http.ResponseWriter, r *http.Request) {
		if !m.authorized(w, r) {
			return
		}
		settings, err := presentation.Load(m.Store)
		if err != nil {
			httpapi.Fail(w, 503, "读取展示配置失败")
			return
		}
		httpapi.JSON(w, 200, settings)
	})
	mux.HandleFunc("POST /admin/api/portal/images", func(w http.ResponseWriter, r *http.Request) {
		if !m.authorized(w, r) {
			return
		}
		var upload presentation.ImageUpload
		if httpapi.Decode(w, r, 2<<20, &upload) != nil {
			httpapi.Fail(w, 400, "图片格式无效或文件过大")
			return
		}
		path, err := presentation.UploadImage(m.Store, upload)
		if err != nil {
			httpapi.Fail(w, 400, err.Error())
			return
		}
		m.recordPortalAudit("portal.image", "portal", "succeeded")
		httpapi.JSON(w, 201, map[string]string{"path": path})
	})
	mux.HandleFunc("GET /admin/api/portal/images/{name}", func(w http.ResponseWriter, r *http.Request) {
		if !m.authorized(w, r) {
			return
		}
		data, err := presentation.ReadImage(m.Store, r.PathValue("name"), true)
		if err != nil {
			httpapi.Fail(w, 404, "图片不存在")
			return
		}
		httpapi.JSON(w, 200, map[string][]byte{"png": data})
	})
	mux.HandleFunc("PUT /admin/api/portal", func(w http.ResponseWriter, r *http.Request) {
		if !m.authorized(w, r) {
			return
		}
		var settings presentation.Settings
		if httpapi.Decode(w, r, 256*1024, &settings) != nil {
			httpapi.Fail(w, 400, "展示配置格式无效")
			return
		}
		result, err := presentation.Save(m.Store, settings)
		if errors.Is(err, presentation.ErrConflict) {
			httpapi.Fail(w, 409, err.Error())
			return
		}
		if err != nil {
			httpapi.Fail(w, 400, err.Error())
			return
		}
		if result.Revision != settings.Revision {
			m.recordPortalAudit("portal.update", "portal", "succeeded")
		}
		httpapi.JSON(w, 200, result)
	})
	socialURL, _ := url.Parse("http://social")
	proxy := httputil.NewSingleHostReverseProxy(socialURL)
	proxy.Transport = httpapi.UnixTransport("/run/pagehub-social/admin.sock")
	proxy.ErrorHandler = func(w http.ResponseWriter, r *http.Request, err error) {
		httpapi.Fail(w, 503, "弹幕管理服务暂不可用")
	}
	proxy.ModifyResponse = func(response *http.Response) error {
		if response.Request.Method == http.MethodGet {
			return nil
		}
		state := "succeeded"
		if response.StatusCode >= 400 {
			state = "error"
		}
		m.recordPortalAudit("social.manage", response.Request.URL.Path, state)
		return nil
	}
	publicProxy := httputil.NewSingleHostReverseProxy(socialURL)
	publicProxy.Transport = httpapi.UnixTransport("/run/pagehub-social/public.sock")
	publicProxy.ErrorHandler = proxy.ErrorHandler
	publicProxy.FlushInterval = -1
	mux.HandleFunc("/_pagehub/social/", func(w http.ResponseWriter, r *http.Request) {
		if !auth.SafeOrigin(r) {
			httpapi.Fail(w, 403, "请求来源不允许")
			return
		}
		host, _, _ := net.SplitHostPort(r.RemoteAddr)
		visitor, err := r.Cookie("pagehub_visitor")
		stripCredentials(r)
		if err == nil {
			r.AddCookie(visitor)
		}
		// 来源已在管理入口按实际 Host 和端口核验，转发时使用 Social 配置的公开 Origin。
		if r.Header.Get("Origin") != "" && m.PublicOrigin != "" {
			r.Header.Set("Origin", m.PublicOrigin)
		}
		r.Header.Set("X-PageHub-Client", host)
		if r.URL.Path == "/_pagehub/social/events" {
			_ = http.NewResponseController(w).SetWriteDeadline(time.Time{})
		}
		publicProxy.ServeHTTP(w, r)
	})
	mux.HandleFunc("/admin/api/social/", func(w http.ResponseWriter, r *http.Request) {
		if !m.authorized(w, r) {
			return
		}
		stripCredentials(r)
		proxy.ServeHTTP(w, r)
	})
}

func (m *Manager) recordPortalAudit(action, target, state string) {
	data := make([]byte, 16)
	if _, err := rand.Read(data); err != nil {
		log.Printf("生成审计标识失败: %v", err)
		return
	}
	id := hex.EncodeToString(data)
	now := time.Now().UTC()
	entry := Job{ID: id, AppID: target, Action: action, State: state, Actor: "local-admin", CreatedAt: now, UpdatedAt: now}
	if err := registry.WriteJSON(m.Store.Path("state", "manager", "audit", id+".json"), entry, 0600); err != nil {
		log.Printf("持久化管理审计失败: %v", err)
	}
}

func stripCredentials(r *http.Request) {
	r.Header.Del("Authorization")
	r.Header.Del("Cookie")
	r.Header.Del("X-CSRF-Token")
}
