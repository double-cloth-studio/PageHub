package social

import (
	"net/http"
	"time"

	"github.com/double-cloth-studio/PageHub/backend/internal/httpapi"
)

// 管理查询与公开历史独立，避免遍历公开游标和占用访客配额。
func (s *Service) moderation(w http.ResponseWriter, r *http.Request) {
	p, ok := httpapi.ReadPage(r)
	order := r.URL.Query().Get("order")
	if !ok || (order != "" && order != "new" && order != "old") {
		httpapi.Fail(w, 400, "筛选条件无效")
		return
	}
	if p.Days == 0 || p.Days > 30 {
		p.Days = 30
	}
	since := time.Now().AddDate(0, 0, -p.Days).UTC().Format(time.RFC3339Nano)
	sort := " DESC"
	if order == "old" {
		sort = " ASC"
	}
	const where = " FROM messages WHERE visible=1 AND rtrim(created_at,'Z')>rtrim(?,'Z') AND (instr(lower(content), lower(?))>0 OR instr(lower(id), lower(?))>0)"
	s.mu.Lock()
	enabled := s.enabled
	s.mu.Unlock()
	fail := func() { httpapi.Fail(w, 503, "读取弹幕失败") }
	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		fail()
		return
	}
	defer tx.Rollback()
	var total int
	if err = tx.QueryRowContext(r.Context(), "SELECT count(*)"+where, since, p.Query, p.Query).Scan(&total); err != nil {
		fail()
		return
	}
	rows, err := tx.QueryContext(r.Context(), "SELECT id,content,created_at"+where+" ORDER BY rtrim(created_at,'Z')"+sort+",id"+sort+" LIMIT ? OFFSET ?", since, p.Query, p.Query, p.Limit, p.Offset)
	if err != nil {
		fail()
		return
	}
	defer rows.Close()
	messages := []Message{}
	for rows.Next() {
		var m Message
		if err := rows.Scan(&m.ID, &m.Content, &m.CreatedAt); err != nil {
			fail()
			return
		}
		messages = append(messages, m)
	}
	if rows.Err() != nil {
		fail()
		return
	}
	httpapi.JSON(w, 200, map[string]any{"messages": messages, "total": total, "enabled": enabled})
}
