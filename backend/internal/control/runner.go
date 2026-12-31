package control

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/double-cloth-studio/PageHub/backend/internal/adapters"
	"github.com/double-cloth-studio/PageHub/backend/internal/auth"
	"github.com/double-cloth-studio/PageHub/backend/internal/certificate"
	"github.com/double-cloth-studio/PageHub/backend/internal/httpapi"
	"github.com/double-cloth-studio/PageHub/backend/internal/lifecycle"
	"github.com/double-cloth-studio/PageHub/backend/internal/managed"
	"github.com/double-cloth-studio/PageHub/backend/internal/manifests"
	"github.com/double-cloth-studio/PageHub/backend/internal/registry"
)

type certificateChange struct {
	Action       string `json:"action"`
	Method       string `json:"method"`
	ApprovedPlan string `json:"approved_plan_sha256"`
}

func validPlanDigest(value string) bool {
	if len(value) != 64 {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}

func (p certificateChange) valid() bool {
	if !validPlanDigest(p.ApprovedPlan) {
		return false
	}
	switch p.Method {
	case "auto", "cloudflare", "alidns", "tencentcloud":
		return p.Action == "cert-issue" || p.Action == "cert-switch"
	case "external", "sakura", "import":
		return p.Action == "cert-switch"
	}
	return false
}

func maintenanceAction(action string) bool {
	switch action {
	case "backup", "restore", "update", "update-self", "rollback", "uninstall", "cert-renew":
		return true
	}
	return false
}

func RunnerHandler(service lifecycle.Service) http.Handler {
	mux := http.NewServeMux()
	runnerRegistrationRoutes(mux, service)
	certs := certificate.New(service.Store)
	mux.HandleFunc("GET /certificate", func(w http.ResponseWriter, r *http.Request) {
		status, err := certs.Inspect(r.Context())
		if err != nil {
			httpapi.Fail(w, 409, "入口或证书配置无效")
			return
		}
		httpapi.JSON(w, 200, status)
	})
	mux.HandleFunc("POST /certificate", func(w http.ResponseWriter, r *http.Request) {
		var change certificateChange
		if httpapi.Decode(w, r, 1024, &change) != nil || !change.valid() {
			httpapi.Fail(w, 400, "证书变更无效")
			return
		}
		if err := certs.Change(r.Context(), change.Action, change.Method, change.ApprovedPlan); err != nil {
			httpapi.JSON(w, 200, map[string]string{"state": "error", "error": err.Error()})
			return
		}
		httpapi.JSON(w, 200, map[string]string{"state": "succeeded", "method": change.Method})
	})
	mux.HandleFunc("POST /admin/password", func(w http.ResponseWriter, r *http.Request) {
		var change auth.PasswordChange
		if httpapi.Decode(w, r, 1024, &change) != nil {
			httpapi.Fail(w, 400, "密码变更请求无效")
			return
		}
		unlock, err := registry.Lock(service.Store.Path("state", "platform.lock"))
		if err != nil {
			httpapi.Fail(w, 409, "平台正忙")
			return
		}
		defer unlock()
		if err := change.Apply(service.Store.Path("secrets", "admin-password.json")); err != nil {
			httpapi.Fail(w, 409, "无法更新密码")
			return
		}
		httpapi.JSON(w, 200, map[string]bool{"ok": true})
	})
	mux.HandleFunc("GET /managed/self/{id}", func(w http.ResponseWriter, r *http.Request) {
		result, err := (managed.Service{Legacy: service}).SelfResult(r.Context(), r.PathValue("id"))
		if err != nil {
			httpapi.Fail(w, 409, err.Error())
			return
		}
		httpapi.JSON(w, 200, result)
	})
	mux.HandleFunc("GET /managed/operations", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Has("after") {
			batch, err := (managed.Service{Legacy: service}).OperationPage(r.Context(), r.URL.Query().Get("after"))
			if err != nil {
				httpapi.Fail(w, 409, "读取运维记录失败")
				return
			}
			httpapi.JSON(w, 200, batch)
			return
		}
		result, err := (managed.Service{Legacy: service}).Operations()
		if err != nil {
			httpapi.Fail(w, 409, "读取运维记录失败")
			return
		}
		httpapi.JSON(w, 200, result)
	})
	mux.HandleFunc("GET /managed/plan/{id}", func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		if !manifests.IDPattern.MatchString(id) {
			httpapi.Fail(w, 400, "应用 ID 无效")
			return
		}
		s := managed.Service{Legacy: service}
		if id == "self" {
			plan, err := s.SelfPlan(r.Context())
			if err != nil {
				httpapi.Fail(w, 409, err.Error())
				return
			}
			httpapi.JSON(w, 200, plan)
			return
		}
		c, err := s.Config()
		if err != nil {
			httpapi.Fail(w, 409, err.Error())
			return
		}
		plan, err := s.TargetPlan(r.Context(), c, id)
		if err != nil {
			httpapi.Fail(w, 409, err.Error())
			return
		}
		httpapi.JSON(w, 200, plan)
	})
	mux.HandleFunc("GET /status/{id}", func(w http.ResponseWriter, r *http.Request) {
		a, err := service.Store.Get(r.PathValue("id"))
		if err != nil {
			httpapi.Fail(w, 404, "应用未登记")
			return
		}
		if err = service.Store.Validate(a); err != nil {
			httpapi.Fail(w, 409, "登记版本校验失败")
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
		defer cancel()
		httpapi.JSON(w, 200, service.Adapter.Inspect(ctx, a))
	})
	mux.HandleFunc("POST /execute", func(w http.ResponseWriter, r *http.Request) {
		var p adapters.ExecutionPlan
		if httpapi.Decode(w, r, 4096, &p) != nil {
			httpapi.Fail(w, 400, "执行计划无效")
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 30*time.Minute)
		defer cancel()
		if p.Action == "cert-renew" {
			if p.ID != "self" || !validPlanDigest(p.ApprovedPlan) || p.Backup != "" {
				httpapi.Fail(w, 400, "证书目标无效")
				return
			}
			if certs.Renew(ctx, p.ApprovedPlan) != nil {
				httpapi.JSON(w, 200, map[string]string{"state": "error"})
				return
			}
			httpapi.JSON(w, 200, map[string]string{"state": "succeeded"})
			return
		}
		if maintenanceAction(p.Action) {
			result, err := (managed.Service{Legacy: service}).Execute(ctx, p)
			if err != nil {
				httpapi.Fail(w, 409, err.Error())
				return
			}
			httpapi.JSON(w, 200, result)
			return
		}
		if err := service.Execute(ctx, p); err != nil {
			httpapi.Fail(w, 409, err.Error())
			return
		}
		httpapi.JSON(w, 200, map[string]string{"state": "succeeded"})
	})
	return mux
}

type RunnerClient struct {
	Socket string
	once   sync.Once
	client *http.Client
}

func (c *RunnerClient) Call(ctx context.Context, method, path string, body io.Reader, out any) error {
	c.once.Do(func() {
		c.client = &http.Client{
			Transport: httpapi.UnixTransport(c.Socket), Timeout: 31 * time.Minute,
			// 私有接口没有跳转协议，不能因重定向重放执行计划。
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		}
	})
	req, err := http.NewRequestWithContext(ctx, method, "http://runner"+path, body)
	if err != nil {
		return err
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return errors.New("Runner 无法连接")
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return errors.New("Runner 拒绝或执行失败，请检查登记状态、任务锁及本机日志")
	}
	const maxResponse = 1 << 20
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse+1))
	if err != nil || len(data) > maxResponse || !utf8.Valid(data) {
		return errors.New("Runner 响应读取失败或超出大小限制")
	}
	data = bytes.TrimSpace(data)
	if len(data) == 0 || (data[0] != '{' && data[0] != '[') || json.Unmarshal(data, out) != nil {
		return errors.New("Runner 响应格式无效")
	}
	return nil
}
