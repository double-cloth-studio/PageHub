package control

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/double-cloth-studio/PageHub/backend/internal/desired"
	"github.com/double-cloth-studio/PageHub/backend/internal/httpapi"
	"github.com/double-cloth-studio/PageHub/backend/internal/importer"
	"github.com/double-cloth-studio/PageHub/backend/internal/lifecycle"
	"github.com/double-cloth-studio/PageHub/backend/internal/managed"
	"github.com/double-cloth-studio/PageHub/backend/internal/manifests"
	"github.com/double-cloth-studio/PageHub/backend/internal/registry"
)

type registration struct {
	ID          string   `json:"id"`
	Mode        string   `json:"mode"`
	Type        string   `json:"type"`
	Name        string   `json:"name,omitempty"`
	Description string   `json:"description,omitempty"`
	Path        string   `json:"path,omitempty"`
	Health      string   `json:"health,omitempty"`
	Port        int      `json:"port,omitempty"`
	Upstream    string   `json:"upstream,omitempty"`
	Image       string   `json:"image,omitempty"`
	Archive     string   `json:"archive,omitempty"`
	Script      string   `json:"script,omitempty"`
	Startup     string   `json:"startup,omitempty"`
	Branch      string   `json:"branch,omitempty"`
	Visibility  string   `json:"visibility,omitempty"`
	RouteMode   string   `json:"routeMode,omitempty"`
	Files       bool     `json:"files,omitempty"`
	Version     string   `json:"version,omitempty"`
	StaticDir   string   `json:"staticDir,omitempty"`
	Fallback    string   `json:"fallback,omitempty"`
	ComposeFile string   `json:"composeFile,omitempty"`
	WebService  string   `json:"webService,omitempty"`
	Project     string   `json:"project,omitempty"`
	Directory   string   `json:"directory,omitempty"`
	Actions     []string `json:"actions,omitempty"`
}

type registrationRequest struct {
	Change        registration `json:"change"`
	Reviewed      []string     `json:"reviewed,omitempty"`
	DiaryPassword string       `json:"diaryPassword,omitempty"`
	InitialInput  []string     `json:"initialInput,omitempty"`
	Approved      string       `json:"approved_plan_sha256,omitempty"`
}

var diaryDigits = regexp.MustCompile(`^[0-9]{6}$`)

func (r registrationRequest) validApproval() bool {
	if r.Approved == "" {
		return r.DiaryPassword == "" && len(r.Reviewed) == 0 && r.InitialInput == nil
	}
	if r.InitialInput != nil {
		if r.Change.Mode != "create" || !slices.Contains([]string{"node", "image", "compose"}, r.Change.Type) ||
			len(r.InitialInput) == 0 || len(r.InitialInput) > 16 {
			return false
		}
		size := 0
		for _, line := range r.InitialInput {
			size += len(line) + 1
			if size > 4096 || strings.ContainsAny(line, "\r\n\x00") {
				return false
			}
		}
	}
	if len(r.Reviewed) > 0 && (r.Change.Type != "external-compose" || r.Change.Mode == "remove") {
		return false
	}
	return r.DiaryPassword == "" || r.Change.Mode == "create" && r.Change.Type == "managed-compose" && diaryDigits.MatchString(r.DiaryPassword)
}

// 不向页面返回部署清单、宿主机路径和预检命令输出。
type registrationPreview struct {
	ID           string   `json:"id"`
	Name         string   `json:"name"`
	Path         string   `json:"path"`
	Startup      string   `json:"startup"`
	Visibility   string   `json:"visibility"`
	Version      string   `json:"version,omitempty"`
	Actions      []string `json:"actions"`
	Warnings     []string `json:"warnings,omitempty"`
	SHA256       string   `json:"sha256"`
	Source       string   `json:"source,omitempty"`
	Problem      string   `json:"problem,omitempty"`
	ConfigSHA256 string   `json:"configSha256,omitempty"`
	ReviewFields []string `json:"reviewFields,omitempty"`
}

func (c registration) action() string {
	if c.Files && (c.Archive == "" || c.Type != "static" && c.Type != "compose" || c.Mode == "remove") {
		return ""
	}
	if !manifests.IDPattern.MatchString(c.ID) || c.ID == "self" || c.ID == "pagehub" {
		return ""
	}
	switch c.Type {
	case "static", "image", "compose", "node", "external", "external-compose", "managed-static", "managed-compose":
	default:
		return ""
	}
	switch c.Mode {
	case "create":
		return "register"
	case "replace", "remove":
		return c.Mode
	}
	return ""
}

func (m *Manager) registrationRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /admin/api/archives/{format}", m.uploadArchive)
	mux.HandleFunc("POST /admin/api/archives/discard", func(w http.ResponseWriter, r *http.Request) {
		if !m.authorized(w, r) {
			return
		}
		var payload archiveCancellation
		if httpapi.Decode(w, r, 256, &payload) != nil || payload.Token == "" {
			httpapi.Fail(w, 400, "请提供暂存凭据")
			return
		}
		body, _ := json.Marshal(payload)
		var result struct {
			OK bool `json:"ok"`
		}
		if err := m.Runner.Call(r.Context(), "POST", "/archives/discard", bytes.NewReader(body), &result); err != nil || !result.OK {
			httpapi.Fail(w, 409, "未能清除暂存文件，将自动过期")
			return
		}
		httpapi.JSON(w, 200, result)
	})
	mux.HandleFunc("POST /admin/api/registrations/preview", func(w http.ResponseWriter, r *http.Request) {
		if !m.authorized(w, r) {
			return
		}
		var req registrationRequest
		if httpapi.Decode(w, r, 16384, &req) != nil || req.Change.action() == "" || req.Approved != "" || !req.validApproval() {
			httpapi.Fail(w, 400, "请检查应用 ID、类型和操作")
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
		defer cancel()
		payload, _ := json.Marshal(req)
		var plan registrationPreview
		if err := m.Runner.Call(ctx, "POST", "/registrations/preview", bytes.NewReader(payload), &plan); err != nil {
			httpapi.Fail(w, 409, err.Error())
			return
		}
		if plan.Problem != "" {
			httpapi.Fail(w, 409, plan.Problem)
			return
		}
		if plan.ID != req.Change.ID || len(plan.SHA256) != 64 {
			httpapi.Fail(w, 409, "变更计划不完整")
			return
		}
		httpapi.JSON(w, 200, plan)
	})
	mux.HandleFunc("POST /admin/api/registrations/apply", func(w http.ResponseWriter, r *http.Request) {
		if !m.authorized(w, r) {
			return
		}
		var approval struct {
			registrationRequest
			ConfirmID string `json:"confirm_id"`
			Password  string `json:"password"`
		}
		if httpapi.Decode(w, r, 16384, &approval) != nil || approval.Change.action() == "" || approval.ConfirmID != approval.Change.ID || len(approval.Approved) != 64 {
			httpapi.Fail(w, 400, "需要核对变更计划并确认目标应用")
			return
		}
		if !approval.validApproval() {
			httpapi.Fail(w, 400, "请检查审批字段及日记的六位数字访问口令")
			return
		}
		if _, err := hex.DecodeString(approval.Approved); err != nil {
			httpapi.Fail(w, 400, "计划摘要无效")
			return
		}
		if err := m.Sessions.VerifyPassword(m.Store.Path("secrets", "admin-password.json"), approval.Password, r.RemoteAddr); err != nil {
			httpapi.Fail(w, 401, "需要重新验证管理员密码")
			return
		}
		payload, _ := json.Marshal(approval.registrationRequest)
		m.queueJob(w, approval.Change.ID, approval.Change.action(), "/registrations/apply", payload)
	})
}

func runnerRegistrationRoutes(mux *http.ServeMux, service lifecycle.Service) {
	archives := &archiveStore{slots: make(chan struct{}, 8)}
	mux.HandleFunc("POST /archives/{format}", archives.upload)
	mux.HandleFunc("POST /archives/discard", func(w http.ResponseWriter, r *http.Request) {
		var payload archiveCancellation
		if httpapi.Decode(w, r, 256, &payload) != nil || payload.Token == "" {
			httpapi.Fail(w, 400, "缺少暂存凭据")
			return
		}
		archives.discard(payload.Token)
		httpapi.JSON(w, 200, map[string]bool{"ok": true})
	})
	for _, step := range []string{"preview", "apply"} {
		mux.HandleFunc("POST /registrations/"+step, func(w http.ResponseWriter, r *http.Request) {
			var req registrationRequest
			apply := step == "apply"
			if httpapi.Decode(w, r, 16384, &req) != nil || req.Change.action() == "" || apply != (req.Approved != "") || !req.validApproval() {
				httpapi.Fail(w, 400, "登记操作无效")
				return
			}
			ctx, cancel := context.WithTimeout(r.Context(), 30*time.Minute)
			defer cancel()
			plan, err := archives.run(ctx, service, req)
			if !apply {
				if err != nil {
					plan = registrationPreview{Problem: err.Error()}
				}
				httpapi.JSON(w, 200, plan)
				return
			}
			if err != nil {
				httpapi.JSON(w, 200, map[string]string{"state": "error", "error": err.Error()})
				return
			}
			archives.discard(req.Change.Archive)
			httpapi.JSON(w, 200, map[string]string{"state": "succeeded", "plan_sha256": plan.SHA256})
		})
	}
}

func registrationType(a registry.Record) string {
	if a.Managed != nil {
		return a.Managed.Config.Deployment.Driver
	}
	if a.Node && a.Manifest.Kind == "compose" {
		return "node"
	}
	return a.Manifest.Kind
}

func (s *archiveStore) run(ctx context.Context, service lifecycle.Service, req registrationRequest) (registrationPreview, error) {
	c := req.Change
	var plan registrationPreview
	old, err := service.Store.Get(c.ID)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return plan, errors.New("读取应用登记失败")
	}
	if (err == nil) == (c.Mode == "create") {
		return plan, errors.New("应用已登记或已移除，请刷新后重试")
	}
	fingerprint := ""
	if err == nil {
		if registrationType(old) != c.Type {
			return plan, errors.New("应用类型不一致，不允许直接切换工程")
		}
		fingerprint = registry.Fingerprint(old)
	}
	var apply func() error
	var base string
	switch {
	case strings.HasPrefix(c.Type, "managed-"):
		if c.Mode == "remove" || c.Archive != "" {
			return plan, errors.New("托管项目请使用托管卸载或编辑入口")
		}
		svc := managed.Service{Legacy: service}
		candidate, e := svc.PreviewApp(ctx, managed.AppEdit{ID: c.ID, Driver: c.Type, Name: c.Name, Description: c.Description, Path: c.Path, Startup: c.Startup, Branch: c.Branch, Create: c.Mode == "create"})
		if e != nil {
			return plan, errors.New("无法生成托管计划，请核对来源分支、应用路径、现有工程和平台配置")
		}
		for _, change := range candidate.Plan.Changes {
			if change.ID == c.ID {
				if change.Action == "noop" {
					return plan, errors.New("托管配置没有变化")
				}
				plan.Version = change.TargetCommit
			}
		}
		plan.ID, plan.Name, plan.Path, plan.Startup, plan.Visibility = c.ID, c.Name, c.Path, c.Startup, "public"
		plan.Source, base = candidate.Plan.SHA256, candidate.Base()
		plan.Actions = []string{"start", "stop", "restart"}
		apply = func() error { return svc.ApplyApp(ctx, candidate, candidate.Plan.SHA256, req.DiaryPassword) }
	case c.Mode == "remove":
		m := old.Manifest
		plan = summary(m, old.Digest)
		apply = func() error { return service.RemoveApproved(ctx, c.ID, fingerprint) }
	default:
		dir, e := os.MkdirTemp("", "pagehub-registration-")
		if e != nil {
			return plan, errors.New("无法准备暂存目录")
		}
		defer os.RemoveAll(dir)
		var path string
		if c.Type == "external-compose" && c.Archive == "" {
			path, e = externalPackage(ctx, service.Adapter, c, dir, old.Manifest)
		} else {
			path, e = s.prepare(ctx, c, dir, old.Manifest)
		}
		if e != nil {
			return plan, e
		}
		imp := importer.Importer{Store: service.Store, Adapter: service.Adapter, Gateway: service.Gateway}
		opts := importer.Options{ExpectedID: c.ID, ExpectedKind: c.Type, ExpectedFingerprint: fingerprint, Update: c.Mode == "replace", DryRun: true, MaintenanceReceipt: service.Store.Path("state", "maintenance", c.ID+".json")}
		if c.Type == "node" {
			opts.ExpectedKind = "compose"
		}
		preview, e := imp.Import(ctx, path, opts)
		if e != nil {
			return plan, errors.New("预检未通过，请检查应用包、清单中的 ID 和类型、路径冲突及运行环境")
		}
		if opts.Update {
			if preview.SHA256 == old.Digest {
				return plan, errors.New("该版本已经登记，无需重复提交")
			}
			if importer.CheckMaintenance(ctx, opts.MaintenanceReceipt, old) != nil {
				return plan, errors.New("容器更新需要服务器上有效的维护收据和已验证备份")
			}
		}
		plan = summary(preview.Manifest, preview.SHA256)
		if c.Type == "external-compose" && c.Archive == "" {
			plan.ConfigSHA256 = preview.Manifest.Source.ConfigSHA256
			plan.ReviewFields = slices.Sorted(maps.Keys(preview.Manifest.Source.Approvals))
		}
		for _, check := range preview.Preflight {
			if check.State == "warning" {
				plan.Warnings = append(plan.Warnings, check.Name)
			}
		}
		if len(req.InitialInput) > 0 {
			if !preview.Manifest.OwnsContainers() || preview.Manifest.Startup != "always" {
				return plan, errors.New("只有首次部署的常驻容器支持启动输入")
			}
			opts.InitialInput = req.InitialInput
		}
		opts.DryRun, opts.ApprovedSHA256 = false, preview.SHA256
		apply = func() error { _, e := imp.Import(ctx, path, opts); return e }
	}
	plan.SHA256 = desired.Digest(struct {
		Change            registration
		Fingerprint, Base string
		Plan              registrationPreview
	}{c, fingerprint, base, plan})
	if req.Approved == "" {
		return plan, nil
	}
	if !slices.Equal(req.Reviewed, plan.ReviewFields) {
		return plan, errors.New("请逐项确认既有工程权限并重新预览")
	}
	if req.Approved != plan.SHA256 {
		return plan, errors.New("应用登记、来源或预检结果已变化，请重新预览")
	}
	if !strings.HasPrefix(c.Type, "managed-") {
		unlock, e := registry.Lock(service.Store.Path("state", "platform.lock"))
		if e != nil {
			return plan, errors.New("平台正在维护，请稍后重试")
		}
		defer unlock()
	}
	if err := apply(); err != nil {
		if errors.Is(err, managed.ErrDiaryUninitialized) {
			return plan, managed.ErrDiaryUninitialized
		}
		if errors.Is(err, importer.ErrInitialInput) {
			return plan, importer.ErrInitialInput
		}
		return plan, errors.New("执行变更失败，请检查当前登记、维护收据与服务器运维记录")
	}
	return plan, nil
}

func summary(m manifests.Manifest, source string) registrationPreview {
	return registrationPreview{ID: m.ID, Name: m.Name, Path: m.Path, Startup: m.Startup, Visibility: m.Visibility, Version: m.Version, Actions: m.Lifecycle.Allow, Source: source}
}
