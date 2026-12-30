package social

import (
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"mime"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/double-cloth-studio/PageHub/backend/internal/httpapi"
	_ "modernc.org/sqlite"
)

type Message struct {
	ID        string `json:"id"`
	Content   string `json:"content"`
	CreatedAt string `json:"created_at"`
}
type event struct {
	Kind string
	ID   string
	Data any
}
type Service struct {
	db        *sql.DB
	mu        sync.Mutex
	clients   map[chan event]string
	rates     map[string][]time.Time
	nextSweep time.Time
	enabled   bool
	Origin    string
}

func Open(path, origin string) (*Service, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	// 历史时间为 UTC RFC3339Nano，小数位数可变。按去除 Z 后的时间建索引，
	// 整秒与其后的小数秒可按前缀正确排序，旧数据库无需改写历史行。
	_, err = db.Exec(`PRAGMA journal_mode=WAL; PRAGMA busy_timeout=5000;
 CREATE TABLE IF NOT EXISTS messages (id TEXT PRIMARY KEY, content TEXT NOT NULL, created_at TEXT NOT NULL, sender_hash TEXT NOT NULL, visible INTEGER NOT NULL DEFAULT 1);
 CREATE INDEX IF NOT EXISTS messages_utc ON messages(rtrim(created_at,'Z'));
 CREATE TABLE IF NOT EXISTS settings (id INTEGER PRIMARY KEY, enabled INTEGER NOT NULL);
 INSERT OR IGNORE INTO settings(id,enabled) VALUES(1,1);`)
	if err != nil {
		db.Close()
		return nil, err
	}
	s := &Service{db: db, clients: map[chan event]string{}, rates: map[string][]time.Time{}, Origin: origin, enabled: true}
	if err = db.QueryRow("SELECT enabled FROM settings WHERE id=1").Scan(&s.enabled); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}
func (s *Service) Close() error { return s.db.Close() }

// SQLite 自身生成一致性快照，运行中的 WAL 写入不会造成半份备份。
func (s *Service) Backup(path string) error {
	_, err := s.db.Exec("VACUUM INTO ?", path)
	return err
}
func randomID() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}
func digest(value string) string {
	hash := sha256.Sum256([]byte(value))
	return hex.EncodeToString(hash[:])
}
func client(r *http.Request) string {
	// 生产仅通过 Unix Socket 接收 Caddy 覆盖写入的客户端地址。
	if ip := r.Header.Get("X-PageHub-Client"); ip != "" {
		return digest(ip)
	}
	host, _, _ := net.SplitHostPort(r.RemoteAddr)
	return digest(host)
}
func (s *Service) broadcast(value event) {
	for ch := range s.clients {
		select {
		case ch <- value:
		default:
			// 慢客户端不能静默丢失删除或暂停事件，关闭后由客户端重连同步。
			delete(s.clients, ch)
			close(ch)
		}
	}
}
func (s *Service) permit(key string, limit int) bool {
	now := time.Now()
	if !now.Before(s.nextSweep) {
		for id, values := range s.rates {
			if len(values) == 0 || now.Sub(values[len(values)-1]) >= time.Minute {
				delete(s.rates, id)
			}
		}
		s.nextSweep = now.Add(15 * time.Second)
	}
	times := s.rates[key]
	if len(times) == 0 && len(s.rates) >= 8192 {
		return false
	}
	fresh := times[:0]
	for _, value := range times {
		if now.Sub(value) < time.Minute {
			fresh = append(fresh, value)
		}
	}
	if len(fresh) >= limit {
		s.rates[key] = fresh
		return false
	}
	s.rates[key] = append(fresh, now)
	return true
}
func (s *Service) Public() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /_pagehub/social/health", func(w http.ResponseWriter, r *http.Request) {
		if s.db.PingContext(r.Context()) != nil {
			httpapi.Fail(w, 503, "数据库不可用")
			return
		}
		httpapi.JSON(w, 200, map[string]bool{"ok": true})
	})
	mux.HandleFunc("GET /_pagehub/social/messages", s.history)
	mux.HandleFunc("POST /_pagehub/social/messages", s.send)
	mux.HandleFunc("GET /_pagehub/social/events", s.events)
	return mux
}
func (s *Service) history(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	permitted := s.permit("history:"+client(r), 60)
	enabled := s.enabled
	s.mu.Unlock()
	if !permitted {
		w.Header().Set("Retry-After", "60")
		httpapi.Fail(w, 429, "读取过于频繁，请稍后重试")
		return
	}
	before := r.URL.Query().Get("before")
	if before == "" {
		before = time.Now().Add(time.Second).UTC().Format(time.RFC3339Nano)
	} else {
		cursor, err := time.Parse(time.RFC3339Nano, before)
		if err != nil {
			httpapi.Fail(w, 400, "分页时间无效")
			return
		}
		before = cursor.UTC().Format(time.RFC3339Nano)
	}
	rows, err := s.db.QueryContext(r.Context(), "SELECT id,content,created_at FROM messages WHERE visible=1 AND rtrim(created_at,'Z') < rtrim(?,'Z') AND rtrim(created_at,'Z') > rtrim(?,'Z') ORDER BY rtrim(created_at,'Z') DESC LIMIT 50", before, time.Now().Add(-30*24*time.Hour).UTC().Format(time.RFC3339Nano))
	if err != nil {
		httpapi.Fail(w, 503, "弹幕历史暂不可用")
		return
	}
	defer rows.Close()
	messages := []Message{}
	for rows.Next() {
		var m Message
		if err = rows.Scan(&m.ID, &m.Content, &m.CreatedAt); err != nil {
			httpapi.Fail(w, 503, "读取历史失败")
			return
		}
		messages = append(messages, m)
	}
	if rows.Err() != nil {
		httpapi.Fail(w, 503, "读取历史失败")
		return
	}
	httpapi.JSON(w, 200, map[string]any{"messages": messages, "enabled": enabled})
}
func (s *Service) send(w http.ResponseWriter, r *http.Request) {
	origin := r.Header.Get("Origin")
	if origin == "" || origin != s.Origin || r.Header.Get("Sec-Fetch-Site") == "cross-site" {
		httpapi.Fail(w, 403, "请求来源不允许")
		return
	}
	if media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || media != "application/json" {
		httpapi.Fail(w, 415, "需要 JSON 格式")
		return
	}
	var body struct {
		Content string `json:"content"`
	}
	if httpapi.Decode(w, r, 2048, &body) != nil {
		httpapi.Fail(w, 400, "弹幕格式无效")
		return
	}
	body.Content = strings.TrimSpace(strings.Map(func(char rune) rune {
		if unicode.IsControl(char) {
			return -1
		}
		return char
	}, body.Content))
	if body.Content == "" || utf8.RuneCountInString(body.Content) > 100 {
		httpapi.Fail(w, 400, "弹幕长度须为 1–100 个字符")
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.enabled {
		httpapi.Fail(w, 403, "弹幕发布已暂停")
		return
	}
	if !s.permit("send:"+client(r), 5) || !s.permit("global", 120) {
		w.Header().Set("Retry-After", "15")
		httpapi.Fail(w, 429, "发送过于频繁，请稍后重试")
		return
	}
	cookie, err := r.Cookie("pagehub_visitor")
	visitor := ""
	if err == nil && len(cookie.Value) == 32 {
		visitor = cookie.Value
	}
	if visitor == "" {
		visitor = randomID()
		http.SetCookie(w, &http.Cookie{Name: "pagehub_visitor", Value: visitor, Path: "/_pagehub/social", HttpOnly: true, Secure: strings.HasPrefix(s.Origin, "https://"), SameSite: http.SameSiteStrictMode, MaxAge: 86400 * 30})
	}
	sender := digest(visitor)
	var last, duplicate bool
	now := time.Now().UTC()
	err = s.db.QueryRowContext(r.Context(), `SELECT
		EXISTS(SELECT 1 FROM messages WHERE sender_hash=? AND rtrim(created_at,'Z') > rtrim(?,'Z')),
		EXISTS(SELECT 1 FROM messages WHERE content=? AND rtrim(created_at,'Z') > rtrim(?,'Z'))`,
		sender, now.Add(-15*time.Second).Format(time.RFC3339Nano),
		body.Content, now.Add(-time.Minute).Format(time.RFC3339Nano)).Scan(&last, &duplicate)
	if err != nil {
		httpapi.Fail(w, 503, "弹幕服务暂不可用")
		return
	}
	if last {
		w.Header().Set("Retry-After", "15")
		httpapi.Fail(w, 429, "每 15 秒只能发送一条弹幕")
		return
	}
	if duplicate {
		w.Header().Set("Retry-After", "60")
		httpapi.Fail(w, 429, "相同内容已发送，请稍后再试")
		return
	}
	message := Message{ID: randomID(), Content: body.Content, CreatedAt: now.Format(time.RFC3339Nano)}
	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		httpapi.Fail(w, 503, "无法保存弹幕")
		return
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(r.Context(), "INSERT INTO messages(id,content,created_at,sender_hash) VALUES(?,?,?,?)", message.ID, message.Content, message.CreatedAt, sender); err == nil {
		_, err = tx.ExecContext(r.Context(), "DELETE FROM messages WHERE rtrim(created_at,'Z') < rtrim(?,'Z') OR id IN (SELECT id FROM messages ORDER BY rtrim(created_at,'Z') DESC LIMIT -1 OFFSET 5000)", time.Now().Add(-30*24*time.Hour).UTC().Format(time.RFC3339Nano))
	}
	if err != nil {
		httpapi.Fail(w, 503, "无法保存弹幕")
		return
	}
	if err = tx.Commit(); err != nil {
		httpapi.Fail(w, 503, "无法提交弹幕")
		return
	}
	s.broadcast(event{Kind: "message", ID: message.ID, Data: message})
	httpapi.JSON(w, 201, message)
}
func (s *Service) events(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		httpapi.Fail(w, 503, "流式连接不可用")
		return
	}
	s.mu.Lock()
	ip := client(r)
	count := 0
	for _, value := range s.clients {
		if value == ip {
			count++
		}
	}
	if len(s.clients) >= 256 || count >= 6 {
		s.mu.Unlock()
		w.Header().Set("Retry-After", "5")
		httpapi.Fail(w, 429, "实时连接已达上限")
		return
	}
	ch := make(chan event, 32)
	s.clients[ch] = ip
	s.mu.Unlock()
	defer func() { s.mu.Lock(); delete(s.clients, ch); s.mu.Unlock() }()
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Accel-Buffering", "no")
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(30 * time.Second))
	if _, err := fmt.Fprint(w, "retry: 5000\n: connected\n\n"); err != nil {
		return
	}
	flusher.Flush()
	ticker := time.NewTicker(20 * time.Second)
	defer ticker.Stop()
	for {
		_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(30 * time.Second))
		select {
		case <-r.Context().Done():
			return
		case <-ticker.C:
			if _, err := fmt.Fprint(w, ": heartbeat\n\n"); err != nil {
				return
			}
			flusher.Flush()
		case value, ok := <-ch:
			if !ok {
				return
			}
			data, _ := json.Marshal(value.Data)
			if value.Kind == "delete" {
				data = []byte(value.ID)
			}
			if _, err := fmt.Fprintf(w, "event: %s\nid: %s\ndata: %s\n\n", value.Kind, value.ID, data); err != nil {
				return
			}
			flusher.Flush()
		}
	}
}

// Admin 仅绑定受文件系统权限保护的独立 Unix Socket。
func (s *Service) Admin() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /admin/api/social/messages", s.moderation)
	mux.HandleFunc("POST /admin/api/social/messages/{id}/delete", func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		defer s.mu.Unlock()
		result, err := s.db.ExecContext(r.Context(), "UPDATE messages SET visible=0 WHERE id=?", r.PathValue("id"))
		if err != nil {
			httpapi.Fail(w, 503, "删除失败")
			return
		}
		count, err := result.RowsAffected()
		if err != nil {
			httpapi.Fail(w, 503, "无法确认删除结果")
			return
		}
		if count == 0 {
			httpapi.Fail(w, 404, "弹幕不存在")
			return
		}
		s.broadcast(event{Kind: "delete", ID: r.PathValue("id")})
		httpapi.JSON(w, 200, map[string]bool{"ok": true})
	})
	mux.HandleFunc("PUT /admin/api/social/settings", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Enabled *bool `json:"enabled"`
		}
		if httpapi.Decode(w, r, 1024, &body) != nil || body.Enabled == nil {
			httpapi.Fail(w, 400, "设置无效")
			return
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		var enabled bool
		if err := s.db.QueryRowContext(r.Context(), "UPDATE settings SET enabled=? WHERE id=1 RETURNING enabled", *body.Enabled).Scan(&enabled); err != nil {
			httpapi.Fail(w, 503, "更新失败")
			return
		}
		s.enabled = enabled
		s.broadcast(event{Kind: "settings", Data: body})
		httpapi.JSON(w, 200, body)
	})
	return mux
}
