package social

import (
	"path/filepath"
	"testing"

	"github.com/double-cloth-studio/PageHub/backend/internal/httpapi"
)

func BenchmarkMessagePages(b *testing.B) {
	s, err := Open(filepath.Join(b.TempDir(), "messages.db"), "")
	if err != nil {
		b.Fatal(err)
	}
	defer s.Close()
	// 模拟达到保留上限后，管理员集中隐藏最近一批消息。
	_, err = s.db.Exec(`WITH RECURSIVE n(i) AS (VALUES(1) UNION ALL SELECT i+1 FROM n WHERE i < ?)
		INSERT INTO messages(id,content,created_at,sender_hash,visible)
		SELECT printf('%032x', i), '一条历史消息', strftime('%Y-%m-%dT%H:%M:%SZ', 1700000000+i, 'unixepoch'),
		       printf('%064x', i), i <= ? FROM n`, messageLimit, messageLimit-10000)
	if err != nil {
		b.Fatal(err)
	}
	b.Run("Admin", func(b *testing.B) {
		for b.Loop() {
			page, err := s.readMessages(b.Context(), " FROM messages WHERE visible=1", " DESC", &httpapi.Page{Limit: 20})
			if err != nil || len(page.Messages) != 20 || *page.Total != messageLimit-10000 {
				b.Fatal("管理分页结果错误", err)
			}
		}
	})
	b.Run("Public", func(b *testing.B) {
		for b.Loop() {
			page, err := s.readMessages(b.Context(), " FROM messages WHERE visible=1 AND rtrim(created_at,'Z') < rtrim(?,'Z')", " DESC", nil, "2025-01-01T00:00:00Z")
			if err != nil || len(page.Messages) != 50 || page.Total != nil {
				b.Fatal("公开历史结果错误", err)
			}
		}
	})
}
