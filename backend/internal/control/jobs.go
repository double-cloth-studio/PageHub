package control

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"log"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/double-cloth-studio/PageHub/backend/internal/adapters"
	"github.com/double-cloth-studio/PageHub/backend/internal/httpapi"
	"github.com/double-cloth-studio/PageHub/backend/internal/managed"
	"github.com/double-cloth-studio/PageHub/backend/internal/manifests"
	"github.com/double-cloth-studio/PageHub/backend/internal/registry"
)

type Job struct {
	Terminal  bool              `json:"terminal,omitempty"`
	Changes   []managed.Change  `json:"changes,omitempty"`
	Commit    string            `json:"commit,omitempty"`
	Result    map[string]string `json:"result,omitempty"`
	ID        string            `json:"id"`
	AppID     string            `json:"app_id"`
	Action    string            `json:"action"`
	State     string            `json:"state"`
	Error     string            `json:"error,omitempty"`
	Actor     string            `json:"actor,omitempty"`
	CreatedAt time.Time         `json:"created_at"`
	UpdatedAt time.Time         `json:"updated_at"`
}

func (m *Manager) startJob(w http.ResponseWriter, r *http.Request) {
	if !m.authorized(w, r) {
		return
	}
	id, action := r.PathValue("id"), r.PathValue("action")
	if action == "cert-issue" || action == "cert-switch" {
		var approval struct {
			Method       string `json:"method"`
			Password     string `json:"password"`
			ConfirmID    string `json:"confirm_id"`
			ApprovedPlan string `json:"approved_plan_sha256"`
		}
		if id != "self" || httpapi.Decode(w, r, 4096, &approval) != nil || approval.ConfirmID != "self" {
			httpapi.Fail(w, 400, "请确认平台证书操作")
			return
		}
		change := certificateChange{action, approval.Method, approval.ApprovedPlan}
		if !change.valid() {
			httpapi.Fail(w, 400, "请重新检查证书并选择策略")
			return
		}
		if err := m.Sessions.VerifyPassword(m.Store.Path("secrets", "admin-password.json"), approval.Password, r.RemoteAddr); err != nil {
			httpapi.Fail(w, 401, "需要重新验证管理员密码")
			return
		}
		payload, _ := json.Marshal(change)
		m.queueJob(r.Context(), w, id, action, "/certificate", payload, false)
		return
	}
	if !manifests.IDPattern.MatchString(id) {
		httpapi.Fail(w, 404, "应用不存在")
		return
	}
	platform := id == "self" && (action == "update-self" || action == "cert-renew")
	var a registry.Record
	var err error
	if !platform {
		a, err = m.Store.Get(id)
		if err != nil {
			httpapi.Fail(w, 404, "应用不存在")
			return
		}
	}
	maintenance := maintenanceAction(action) && (action != "update-self" && action != "cert-renew" || platform)
	if action != "start" && action != "stop" && action != "restart" && !maintenance {
		httpapi.Fail(w, 400, "操作无效")
		return
	}
	var approval struct {
		Backup       string `json:"backup"`
		Password     string `json:"password"`
		ConfirmID    string `json:"confirm_id"`
		ApprovedPlan string `json:"approved_plan_sha256"`
	}
	if maintenance {
		if !platform && a.Managed == nil {
			httpapi.Fail(w, 403, "应用尚未托管")
			return
		}
		if httpapi.Decode(w, r, 4096, &approval) != nil || approval.ConfirmID != id {
			httpapi.Fail(w, 400, "需要确认目标应用")
			return
		}
		if action == "restore" && (a.Manifest.Kind != "compose" || approval.Backup == "") {
			httpapi.Fail(w, 400, "管理端恢复需要托管 Compose 应用和已验证的备份目录")
			return
		}
		if (action == "update" || action == "update-self") && !validPlanDigest(approval.ApprovedPlan) {
			httpapi.Fail(w, 400, "需要确认更新计划摘要")
			return
		}
		if action == "cert-renew" && (!validPlanDigest(approval.ApprovedPlan) || approval.Backup != "") {
			httpapi.Fail(w, 400, "请重新检查证书")
			return
		}
		if err := m.Sessions.VerifyPassword(m.Store.Path("secrets", "admin-password.json"), approval.Password, r.RemoteAddr); err != nil {
			httpapi.Fail(w, 401, "需要重新验证管理员密码")
			return
		}
	}
	if !maintenance && !a.Allows(action) {
		httpapi.Fail(w, 403, "应用未授权该操作")
		return
	}
	payload, _ := json.Marshal(adapters.ExecutionPlan{ID: id, Action: action, Fingerprint: registry.Fingerprint(a), ApprovedPlan: approval.ApprovedPlan, Backup: approval.Backup})
	m.queueJob(r.Context(), w, id, action, "/execute", payload, false)
}

func (m *Manager) queueJob(ctx context.Context, w http.ResponseWriter, id, action, endpoint string, payload []byte, terminal bool) {
	m.mu.Lock()
	if m.active[id] {
		m.mu.Unlock()
		httpapi.Fail(w, 409, "该应用有未完成任务")
		return
	}
	m.active[id] = true
	m.mu.Unlock()
	if id == "self" && m.platformBusy(ctx) {
		m.release(id)
		httpapi.Fail(w, 409, "平台更新尚未确认结束，请核对任务与审计")
		return
	}
	random := make([]byte, 16)
	if _, err := rand.Read(random); err != nil {
		m.release(id)
		httpapi.Fail(w, 500, "生成任务失败")
		return
	}
	job := Job{Terminal: terminal, ID: hex.EncodeToString(random), AppID: id, Action: action, State: "queued", CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC()}
	file := m.Store.Path("state", "manager", "jobs", job.ID+".json")
	if err := m.writeJob(file, job); err != nil {
		m.release(id)
		httpapi.Fail(w, 500, "持久化任务失败")
		return
	}
	// 按值交给执行协程，202 响应始终返回已持久化的 queued 快照。
	go m.executeJob(job, file, endpoint, payload)
	httpapi.JSON(w, 202, job)
}

func (m *Manager) executeJob(job Job, file, endpoint string, payload []byte) {
	defer m.release(job.AppID)
	defer clear(payload)
	job.State = "running"
	job.UpdatedAt = time.Now().UTC()
	if err := m.writeJob(file, job); err != nil {
		job.State, job.Error = "error", "任务运行状态持久化失败"
		m.saveJob(file, job)
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 31*time.Minute)
	defer cancel()
	var result map[string]string
	if job.Terminal {
		endpoint += "?job=" + job.ID
	}
	err := m.Runner.Call(ctx, "POST", endpoint, bytes.NewReader(payload), &result)
	switch {
	case err != nil:
		job.State = "error"
		job.Error = err.Error()
	case job.Action == "cert-renew" && result["state"] == "error":
		job.State, job.Error = "error", "续期未确认，请重新检查证书与近期事件"
	case (endpoint == "/certificate" || strings.HasPrefix(endpoint, "/registrations/apply")) && result["state"] == "error" && result["error"] != "":
		job.State, job.Error = "error", result["error"]
	case result["state"] == "succeeded" && result["error"] == "" && result["request_id"] == "" && matchesApproval(job.Action, payload, result):
		job.State, job.Result = "succeeded", result
	case job.Action == "update-self" && result["state"] == "running" && managed.ValidSelfRequestID(result["request_id"]):
		job.State, job.Result = "running", result
	default:
		job.State, job.Error = "error", "Runner 返回的执行结果无效，请核对实际状态"
	}
	job.UpdatedAt = time.Now().UTC()
	m.saveJob(file, job)
}

// 仅核对 Runner 承诺回传的审批字段，避免将错误目标的收据记为成功。
func matchesApproval(action string, payload []byte, result map[string]string) bool {
	switch action {
	case "register", "replace", "remove":
		var request struct {
			Approved string `json:"approved_plan_sha256"`
		}
		return json.Unmarshal(payload, &request) == nil && validPlanDigest(request.Approved) && result["plan_sha256"] == request.Approved
	case "cert-issue", "cert-switch":
		var request certificateChange
		return json.Unmarshal(payload, &request) == nil && request.Method != "" && result["method"] == request.Method
	}
	return true
}

// 任务由同一 Manager 管理。读写互斥，避免 Windows 在替换快照时短暂拒绝并发打开。
func (m *Manager) readJob(file string) (Job, error) {
	m.jobFiles.RLock()
	defer m.jobFiles.RUnlock()
	return readJobFile(file)
}

func readJobFile(file string) (Job, error) {
	b, err := os.ReadFile(file)
	var job Job
	if err == nil {
		err = json.Unmarshal(b, &job)
	}
	return job, err
}

func (m *Manager) writeJob(file string, job Job) error {
	m.jobFiles.Lock()
	defer m.jobFiles.Unlock()
	return registry.WriteJSON(file, job, 0600)
}

func (m *Manager) saveJob(file string, job Job) {
	m.jobFiles.Lock()
	defer m.jobFiles.Unlock()
	if job.State == "running" && job.Action == "update-self" {
		m.pendingSelf[file] = true
	}
	saveJobLocked(file, job)
}

func saveJobLocked(file string, job Job) bool {
	if err := registry.WriteJSON(file, job, 0600); err != nil {
		log.Printf("任务 %s 状态 %s 持久化失败: %v", job.ID, job.State, err)
		return false
	}
	return true
}
func (m *Manager) release(id string) { m.mu.Lock(); delete(m.active, id); m.mu.Unlock() }

// 独立更新可能跨越 Manager 重启。无人轮询时也要在下一次提交前核对收据。
func (m *Manager) platformBusy(ctx context.Context) bool {
	m.jobFiles.RLock()
	files := maps.Clone(m.pendingSelf)
	m.jobFiles.RUnlock()
	for file := range files {
		job, err := m.readJob(file)
		if err != nil {
			return true
		}
		m.refreshPlatformJob(ctx, &job)
		if job.State != "succeeded" && job.State != "error" {
			return true
		}
	}
	return false
}

func (m *Manager) refreshPlatformJob(ctx context.Context, job *Job) {
	id := job.Result["request_id"]
	if job.Action != "update-self" || !managed.ValidSelfRequestID(id) || (job.State != "running" && job.State != "queued") {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	var result map[string]string
	if m.Runner.Call(ctx, "GET", "/managed/self/"+id, nil, &result) != nil {
		return
	}
	state := result["state"]
	if state != "succeeded" && state != "error" {
		return
	}
	// 不在锁内等待 Runner。详情与审计可能同时查询，以先落盘的终态为准。
	file := m.Store.Path("state", "manager", "jobs", job.ID+".json")
	m.jobFiles.Lock()
	defer m.jobFiles.Unlock()
	current, err := readJobFile(file)
	if err != nil || current.ID != job.ID || current.Result["request_id"] != id || current.Action != job.Action {
		return
	}
	if current.State != "running" && current.State != "queued" {
		*job = current
		return
	}
	if ctx.Err() != nil || state == "succeeded" && !managed.ConfirmedSelfUpdate(current.Result["commit"], result) {
		return
	}
	current.State = state
	current.Error = result["error"]
	current.Result["state"] = state
	if commit := result["commit"]; commit != "" {
		current.Result["commit"] = commit
	}
	current.UpdatedAt = time.Now().UTC()
	if saveJobLocked(file, current) {
		delete(m.pendingSelf, file)
		*job = current
	}
}

func (m *Manager) recoverJobs() {
	m.active = map[string]bool{}
	m.pendingSelf = map[string]bool{}
	// 将进程退出时未完成的任务标为失败，避免重启后永远显示 running。
	files, _ := filepath.Glob(m.Store.Path("state", "manager", "jobs", "*.json"))
	for _, file := range files {
		if job, err := m.readJob(file); err == nil && filepath.Base(file) == job.ID+".json" && (job.State == "running" || job.State == "queued") {
			if job.Action == "update-self" && managed.ValidSelfRequestID(job.Result["request_id"]) {
				m.pendingSelf[file] = true
				continue
			}
			job.State = "error"
			job.Error = "Manager 重启中断任务，请检查实际容器状态"
			job.UpdatedAt = time.Now().UTC()
			m.saveJob(file, job)
		}
	}
}
