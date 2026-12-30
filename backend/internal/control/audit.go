package control

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/double-cloth-studio/PageHub/backend/internal/httpapi"
)

func (m *Manager) audit(w http.ResponseWriter, r *http.Request) {
	if !m.authorized(w, r) {
		return
	}
	p, ok := httpapi.ReadPage(r)
	state, action := r.URL.Query().Get("state"), r.URL.Query().Get("action")
	if !ok || len(state) > 24 || len(action) > 64 {
		httpapi.Fail(w, 400, "筛选条件无效")
		return
	}
	paged := r.URL.RawQuery != ""
	if !paged {
		p.Limit = 200
	}
	since := time.Now().AddDate(0, 0, -p.Days)
	query := strings.ToLower(p.Query)
	jobs := []Job{}
	total := 0
	newestFirst := func(i, j int) bool {
		if jobs[i].CreatedAt.Equal(jobs[j].CreatedAt) {
			return jobs[i].ID > jobs[j].ID
		}
		return jobs[i].CreatedAt.After(jobs[j].CreatedAt)
	}
	// 审计目录可能很大。扫描时分批截断，只保留到所需页为止的最新匹配项。
	keep := p.Offset + p.Limit
	add := func(job Job) {
		if (p.Days > 0 && job.CreatedAt.Before(since)) || (state != "" && job.State != state) || (action != "" && job.Action != action) {
			return
		}
		if query != "" && !strings.Contains(strings.ToLower(strings.Join([]string{job.ID, job.AppID, job.Action, job.Actor, job.Error, job.Commit, job.Result["request_id"], job.Result["commit"], job.Result["backup"], job.Result["plan_sha256"]}, " ")), query) {
			return
		}
		total++
		jobs = append(jobs, job)
		if len(jobs) >= keep+max(keep, 256) {
			sort.Slice(jobs, newestFirst)
			jobs = jobs[:keep]
		}
	}
	ctx, cancel := context.WithTimeout(r.Context(), 18*time.Second)
	defer cancel()
	partial := m.localAudit(ctx, add)
	if m.runnerAudit(ctx, add) {
		partial = true
	}
	if r.Context().Err() != nil {
		return
	}
	sort.Slice(jobs, newestFirst)
	jobs = jobs[min(len(jobs), p.Offset):min(len(jobs), keep)]
	if paged {
		httpapi.JSON(w, 200, map[string]any{"jobs": jobs, "total": total, "partial": partial})
		return
	}
	httpapi.JSON(w, 200, jobs)
}

func validAuditJob(job Job) bool {
	return job.ID != "" && job.State != "" && job.Action != "" && !job.CreatedAt.IsZero()
}

func (m *Manager) localAudit(ctx context.Context, add func(Job)) (partial bool) {
	for _, dir := range []string{"jobs", "audit"} {
		files, err := os.ReadDir(m.Store.Path("state", "manager", dir))
		if err != nil && !os.IsNotExist(err) {
			partial = true
		}
		for _, entry := range files {
			if ctx.Err() != nil {
				return true
			}
			id, ok := strings.CutSuffix(entry.Name(), ".json")
			if !ok {
				continue
			}
			if !entry.Type().IsRegular() {
				partial = true
				continue
			}
			job, err := m.readJob(m.Store.Path("state", "manager", dir, entry.Name()))
			if err != nil || job.ID != id || !validAuditJob(job) {
				partial = true
				continue
			}
			m.refreshPlatformJob(ctx, &job)
			add(job)
		}
	}
	return partial
}

// 分条解码，避免单条格式异常使同批可用收据全部丢失。
func (m *Manager) runnerAudit(ctx context.Context, add func(Job)) (partial bool) {
	for after := ""; ; {
		var result struct {
			Jobs    []json.RawMessage `json:"jobs"`
			Next    string            `json:"next"`
			Partial bool              `json:"partial"`
		}
		if m.Runner.Call(ctx, "GET", "/managed/operations?after="+url.QueryEscape(after), nil, &result) != nil || result.Jobs == nil {
			return true
		}
		partial = partial || result.Partial
		for _, data := range result.Jobs {
			var op Job
			if json.Unmarshal(data, &op) != nil || !validAuditJob(op) {
				partial = true
				continue
			}
			add(op)
		}
		if result.Next == "" {
			return partial
		}
		if result.Next <= after {
			return true
		}
		after = result.Next
	}
}
