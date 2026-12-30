package control

import (
	"context"
	"net/http"
	"path/filepath"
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
		if query != "" && !strings.Contains(strings.ToLower(strings.Join([]string{job.ID, job.AppID, job.Action, job.Actor, job.Error, job.Commit, job.Result["request_id"], job.Result["commit"]}, " ")), query) {
			return
		}
		total++
		jobs = append(jobs, job)
		if len(jobs) >= keep+max(keep, 256) {
			sort.Slice(jobs, newestFirst)
			jobs = jobs[:keep]
		}
	}
	for _, dir := range []string{"jobs", "audit"} {
		files, _ := filepath.Glob(m.Store.Path("state", "manager", dir, "*.json"))
		for _, file := range files {
			if r.Context().Err() != nil {
				return
			}
			if job, err := m.readJob(file); err == nil {
				add(job)
			}
		}
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	var operations []Job
	if m.Runner.Call(ctx, "GET", "/managed/operations", nil, &operations) == nil {
		for _, op := range operations {
			add(op)
		}
	}
	sort.Slice(jobs, newestFirst)
	jobs = jobs[min(len(jobs), p.Offset):min(len(jobs), keep)]
	for i := range jobs {
		m.refreshPlatformJob(ctx, &jobs[i])
	}
	if paged {
		httpapi.JSON(w, 200, map[string]any{"jobs": jobs, "total": total})
		return
	}
	httpapi.JSON(w, 200, jobs)
}
