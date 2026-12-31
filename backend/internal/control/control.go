package control

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/double-cloth-studio/PageHub/backend/internal/adapters"
	"github.com/double-cloth-studio/PageHub/backend/internal/auth"
	"github.com/double-cloth-studio/PageHub/backend/internal/httpapi"
	"github.com/double-cloth-studio/PageHub/backend/internal/managed"
	"github.com/double-cloth-studio/PageHub/backend/internal/manifests"
	"github.com/double-cloth-studio/PageHub/backend/internal/presentation"
	"github.com/double-cloth-studio/PageHub/backend/internal/registry"
)

type Manager struct {
	Store        registry.Store
	Runner       RunnerClient
	TokenFile    string
	Frontend     string
	PublicOrigin string
	Sessions     auth.Store
	mu           sync.Mutex
	initJobs     sync.Once
	jobFiles     sync.RWMutex
	active       map[string]bool
}

func (m *Manager) Public() http.Handler {
	return m.public("")
}

// GatewayAdmin 仅服务门户登录页和管理 API。网关不能使用本机的兼容 Token。
func (m *Manager) GatewayAdmin() http.Handler {
	admin := m.Admin()
	mux := http.NewServeMux()
	mux.Handle("GET /admin", admin)
	mux.Handle("GET /admin/{$}", admin)
	mux.HandleFunc("/admin/api/", func(w http.ResponseWriter, r *http.Request) {
		r, ok := auth.GatewayRequest(r, m.PublicOrigin)
		if !ok {
			httpapi.Fail(w, 403, "请通过配置的 HTTPS 地址或本机入口登录")
			return
		}
		r.Header.Del("Authorization")
		// 只读取网关覆盖后的连接地址，登录及敏感操作共用密码尝试限制。
		r.RemoteAddr = net.JoinHostPort(r.Header.Get("X-PageHub-Client"), "0")
		admin.ServeHTTP(w, r)
	})
	return mux
}

func writeCatalog(w http.ResponseWriter, apps []presentation.AppEntry, origin string) {
	if origin != "" {
		for i := range apps {
			apps[i].PublicURL = origin + apps[i].Path
		}
	}
	httpapi.JSON(w, 200, apps)
}

func (m *Manager) public(origin string) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET "+presentation.ImagePrefix+"{name}", func(w http.ResponseWriter, r *http.Request) {
		data, err := presentation.ReadImage(m.Store, r.PathValue("name"), false)
		if err != nil {
			httpapi.Fail(w, 404, "图片不存在")
			return
		}
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(data)
	})
	mux.HandleFunc("GET /_pagehub/api/portal", func(w http.ResponseWriter, r *http.Request) {
		settings, err := presentation.Public(m.Store)
		if err != nil {
			httpapi.Fail(w, 503, "展示配置暂不可用")
			return
		}
		httpapi.JSON(w, 200, settings)
	})
	mux.HandleFunc("GET /_pagehub/api/health", func(w http.ResponseWriter, r *http.Request) {
		httpapi.JSON(w, 200, map[string]string{"state": "healthy"})
	})
	mux.HandleFunc("GET /_pagehub/api/apps", func(w http.ResponseWriter, r *http.Request) {
		rgy, err := m.Store.Load()
		if err != nil {
			httpapi.Fail(w, 503, "应用清单暂不可用")
			return
		}
		writeCatalog(w, presentation.Catalog(m.Store, rgy), origin)
	})
	mux.HandleFunc("GET /_pagehub/api/apps/{id}/status", func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		a, err := m.Store.Get(id)
		if err != nil || !a.Public() {
			httpapi.Fail(w, 404, "应用不存在")
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
		defer cancel()
		status := m.status(ctx, id)
		status.Message = ""
		httpapi.JSON(w, 200, status)
	})
	return mux
}

func (m *Manager) status(ctx context.Context, id string) adapters.Status {
	var status adapters.Status
	if err := m.Runner.Call(ctx, "GET", "/status/"+id, nil, &status); err != nil {
		return adapters.Status{ID: id, State: "unknown", Message: err.Error()}
	}
	if status.ID == id {
		switch status.State {
		case "unknown", "stopped", "starting", "healthy", "unhealthy", "stopping", "error":
			return status
		}
	}
	return adapters.Status{ID: id, State: "unknown", Message: "Runner 返回的应用状态不匹配"}
}

func (m *Manager) authorized(w http.ResponseWriter, r *http.Request) bool {
	if m.Sessions.Authorized(r) {
		return true
	}
	value, bearer := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !bearer || value == "" || !auth.LocalAccess(r) {
		httpapi.Fail(w, 401, "需要管理员凭据")
		return false
	}
	b, err := os.ReadFile(m.TokenFile)
	if err != nil {
		httpapi.Fail(w, 503, "管理凭据不可用")
		return false
	}
	provided := sha256.Sum256([]byte(value))
	expected := sha256.Sum256([]byte(strings.TrimSpace(string(b))))
	if subtle.ConstantTimeCompare(provided[:], expected[:]) != 1 {
		httpapi.Fail(w, 401, "需要管理员凭据")
		return false
	}
	if !auth.SafeOrigin(r) {
		httpapi.Fail(w, 403, "请求来源不允许")
		return false
	}

	return true
}

func (m *Manager) Admin() http.Handler {
	m.initJobs.Do(m.recoverJobs)
	mux := http.NewServeMux()
	m.portalRoutes(mux)
	m.registrationRoutes(mux)
	mux.HandleFunc("GET /admin/api/apps/{id}/plan", func(w http.ResponseWriter, r *http.Request) {
		if !m.authorized(w, r) {
			return
		}
		id := r.PathValue("id")
		if !manifests.IDPattern.MatchString(id) {
			httpapi.Fail(w, 400, "应用 ID 无效")
			return
		}
		var plan managed.Plan
		ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
		defer cancel()
		if err := m.Runner.Call(ctx, "GET", "/managed/plan/"+id, nil, &plan); err != nil {
			httpapi.Fail(w, 409, err.Error())
			return
		}
		httpapi.JSON(w, 200, plan)
	})
	mux.Handle("/_pagehub/api/", m.public(m.PublicOrigin))
	mux.HandleFunc("GET /admin/api/apps", func(w http.ResponseWriter, r *http.Request) {
		if !m.authorized(w, r) {
			return
		}
		rgy, err := m.Store.Load()
		if err != nil {
			httpapi.Fail(w, 503, "读取失败")
			return
		}
		writeCatalog(w, presentation.AdminCatalog(m.Store, rgy), m.PublicOrigin)
	})
	mux.HandleFunc("GET /admin/api/apps/{id}/status", func(w http.ResponseWriter, r *http.Request) {
		if !m.authorized(w, r) {
			return
		}
		id := r.PathValue("id")
		if _, err := m.Store.Get(id); err != nil {
			httpapi.Fail(w, 404, "应用不存在")
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
		defer cancel()
		httpapi.JSON(w, 200, m.status(ctx, id))
	})
	mux.HandleFunc("POST /admin/api/apps/{id}/{action}", func(w http.ResponseWriter, r *http.Request) { m.startJob(w, r) })
	mux.HandleFunc("GET /admin/api/jobs/{id}", func(w http.ResponseWriter, r *http.Request) {
		if !m.authorized(w, r) {
			return
		}
		id := r.PathValue("id")
		if len(id) != 32 {
			httpapi.Fail(w, 404, "任务不存在")
			return
		}
		if _, err := hex.DecodeString(id); err != nil {
			httpapi.Fail(w, 404, "任务不存在")
			return
		}
		job, err := m.readJob(m.Store.Path("state", "manager", "jobs", id+".json"))
		if errors.Is(err, os.ErrNotExist) {
			httpapi.Fail(w, 404, "任务不存在")
			return
		}
		if err != nil {
			httpapi.Fail(w, 500, "任务记录读取失败")
			return
		}
		m.refreshPlatformJob(r.Context(), &job)
		httpapi.JSON(w, 200, job)
	})
	mux.HandleFunc("GET /admin/api/audit", m.audit)
	fs := http.FileServer(http.Dir(m.Frontend))
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data:; style-src 'self' 'unsafe-inline'; connect-src 'self'; frame-ancestors 'none'; base-uri 'self'")
		if r.URL.Path == "/admin" || r.URL.Path == "/admin/" {
			w.Header().Set("Cache-Control", "no-store")
			r.URL.Path = "/"
		} else if strings.HasPrefix(r.URL.Path, "/admin/api/") {
			httpapi.Fail(w, 404, "管理接口不存在")
			return
		}
		fs.ServeHTTP(w, r)
	})
	return mux
}
