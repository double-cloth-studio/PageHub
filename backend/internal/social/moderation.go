package social

import (
	"context"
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
	where := " FROM messages WHERE visible=1"
	var args []any
	if p.Days > 0 {
		where += " AND rtrim(created_at,'Z')>rtrim(?,'Z')"
		args = append(args, time.Now().AddDate(0, 0, -p.Days).UTC().Format(time.RFC3339Nano))
	}
	if p.Query != "" {
		where += " AND (instr(lower(content), lower(?))>0 OR instr(lower(id), lower(?))>0)"
		args = append(args, p.Query, p.Query)
	}
	sort := " DESC"
	if order == "old" {
		sort = " ASC"
	}
	page, err := s.readMessages(r.Context(), where, sort, &p, args...)
	if err != nil {
		httpapi.Fail(w, 503, "读取弹幕失败")
		return
	}
	httpapi.JSON(w, 200, page)
}

type messagePage struct {
	Messages []Message `json:"messages"`
	Enabled  bool      `json:"enabled"`
	Total    *int      `json:"total,omitempty"`
}

// 发布开关、总数和消息来自同一快照。公开历史不统计总数，筛选值只通过参数绑定。
func (s *Service) readMessages(ctx context.Context, where, order string, admin *httpapi.Page, args ...any) (messagePage, error) {
	page := messagePage{Messages: []Message{}}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return page, err
	}
	defer tx.Rollback()
	if err := tx.QueryRowContext(ctx, "SELECT enabled FROM settings WHERE id=1").Scan(&page.Enabled); err != nil {
		return page, err
	}
	limit, offset := 50, 0
	if admin != nil {
		limit, offset = admin.Limit, admin.Offset
		page.Total = new(int)
		if err := tx.QueryRowContext(ctx, "SELECT count(*)"+where, args...).Scan(page.Total); err != nil {
			return page, err
		}
	}
	query := "SELECT id,content,created_at" + where + " ORDER BY rtrim(created_at,'Z')" + order + ",id" + order + " LIMIT ? OFFSET ?"
	rows, err := tx.QueryContext(ctx, query, append(args, limit, offset)...)
	if err != nil {
		return page, err
	}
	defer rows.Close()
	var m Message
	for rows.Next() {
		if err := rows.Scan(&m.ID, &m.Content, &m.CreatedAt); err != nil {
			return page, err
		}
		if len(page.Messages) == 0 {
			page.Messages = make([]Message, 0, limit)
		}
		page.Messages = append(page.Messages, m)
	}
	return page, rows.Err()
}
