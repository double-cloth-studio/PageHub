package social

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func post(service *Service, content string, cookie *http.Cookie) *httptest.ResponseRecorder {
	request := httptest.NewRequest("POST", "http://pagehub/_pagehub/social/messages", strings.NewReader(`{"content":`+strconvQuote(content)+`}`))
	request.Header.Set("Origin", "http://pagehub")
	request.Header.Set("Content-Type", "application/json")
	if cookie != nil {
		request.AddCookie(cookie)
	}
	result := httptest.NewRecorder()
	service.Public().ServeHTTP(result, request)
	return result
}
func strconvQuote(value string) string { data, _ := json.Marshal(value); return string(data) }
func TestMessagesPersistAndEnforceCooldown(t *testing.T) {
	path := filepath.Join(t.TempDir(), "messages.db")
	service, err := Open(path, "http://pagehub")
	if err != nil {
		t.Fatal(err)
	}
	first := post(service, "持久化测试 <script>alert(1)</script>", nil)
	if first.Code != 201 {
		t.Fatalf("发送失败 %d %s", first.Code, first.Body.String())
	}
	cookie := first.Result().Cookies()[0]
	second := post(service, "另一条弹幕", cookie)
	if second.Code != 429 {
		t.Fatalf("冷却未生效 %d", second.Code)
	}
	service.Close()
	service, err = Open(path, "http://pagehub")
	if err != nil {
		t.Fatal(err)
	}
	defer service.Close()
	third := post(service, "重启不能绕过冷却", cookie)
	if third.Code != 429 {
		t.Fatalf("重启后冷却未生效 %d", third.Code)
	}
	history := httptest.NewRecorder()
	service.Public().ServeHTTP(history, httptest.NewRequest("GET", "http://pagehub/_pagehub/social/messages", nil))
	var payload struct {
		Messages []Message `json:"messages"`
	}
	if json.Unmarshal(history.Body.Bytes(), &payload) != nil || len(payload.Messages) != 1 || !strings.Contains(payload.Messages[0].Content, "<script>") {
		t.Fatal("持久化历史不一致")
	}
	id := payload.Messages[0].ID
	deleted := httptest.NewRecorder()
	service.Admin().ServeHTTP(deleted, httptest.NewRequest("POST", "http://social/admin/api/social/messages/"+id+"/delete", nil))
	if deleted.Code != 200 {
		t.Fatal("管理删除失败")
	}
	history = httptest.NewRecorder()
	service.Public().ServeHTTP(history, httptest.NewRequest("GET", "http://pagehub/_pagehub/social/messages", nil))
	_ = json.Unmarshal(history.Body.Bytes(), &payload)
	if len(payload.Messages) != 0 {
		t.Fatal("删除的弹幕仍公开可见")
	}
}
func TestPublicRejectsCrossOriginAndOversizedContent(t *testing.T) {
	service, err := Open(filepath.Join(t.TempDir(), "messages.db"), "http://pagehub")
	if err != nil {
		t.Fatal(err)
	}
	defer service.Close()
	request := httptest.NewRequest("POST", "http://pagehub/_pagehub/social/messages", strings.NewReader(`{"content":"test"}`))
	request.Header.Set("Origin", "http://evil")
	request.Header.Set("Content-Type", "application/json")
	result := httptest.NewRecorder()
	service.Public().ServeHTTP(result, request)
	if result.Code != 403 {
		t.Fatal("跨来源发布未被拒绝")
	}
	if result = post(service, strings.Repeat("中", 101), nil); result.Code != 400 {
		t.Fatal("未限制 Unicode 字符长度")
	}
	result = httptest.NewRecorder()
	service.Public().ServeHTTP(result, httptest.NewRequest("POST", "http://pagehub/admin/api/social/messages/id/delete", nil))
	if result.Code != 404 {
		t.Fatal("公共接口暴露管理删除")
	}
}

func TestSocialRequestValidationAndBackup(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(filepath.Join(dir, "messages.db"), "http://pagehub")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for _, body := range []string{"{}", "null", `{"enabled":null}`, `{"enabled":false} {}`, `{"enabled":false,"extra":0}`} {
		w := httptest.NewRecorder()
		s.Admin().ServeHTTP(w, httptest.NewRequest("PUT", "http://social/admin/api/social/settings", strings.NewReader(body)))
		if w.Code != 400 || !s.enabled {
			t.Fatalf("无效设置导致状态变化 %q %d", body, w.Code)
		}
	}
	for _, tc := range []struct {
		body, media string
		status      int
	}{
		{`{"content":"hello"}`, "application/json-invalid", 415},
		{`{"content":"hello"} {}`, "application/json", 400},
		{`{"content":"hello"}` + strings.Repeat(" ", 2048), "application/json", 400},
		{`{"content":"hello"}`, "application/json; charset=utf-8", 201},
	} {
		req := httptest.NewRequest("POST", "http://pagehub/_pagehub/social/messages", strings.NewReader(tc.body))
		req.Header.Set("Origin", "http://pagehub")
		req.Header.Set("Content-Type", tc.media)
		w := httptest.NewRecorder()
		s.Public().ServeHTTP(w, req)
		if w.Code != tc.status {
			t.Fatalf("得到 %d %s", w.Code, w.Body.String())
		}
	}
	if w := post(s, "hello", nil); w.Code != 201 {
		t.Fatalf("另一访客应可发送相同内容 %d %s", w.Code, w.Body)
	}
	path := filepath.Join(dir, "snapshot's.db")
	if err := s.Backup(path); err != nil {
		t.Fatal(err)
	}
	copy, err := Open(path, "http://pagehub")
	if err != nil {
		t.Fatal(err)
	}
	defer copy.Close()
	var n int
	if err := copy.db.QueryRow("SELECT COUNT(*) FROM messages").Scan(&n); err != nil || n != 2 {
		t.Fatalf("快照不可用 %d %v", n, err)
	}
}

func TestSameContentRespectsSenderAndRateLimits(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "messages.db"), "http://pagehub")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	first := post(s, "哈哈哈", nil)
	if first.Code != 201 {
		t.Fatal(first.Body)
	}
	cookie := first.Result().Cookies()[0]
	if w := post(s, "哈哈哈", cookie); w.Code != 429 || w.Header().Get("Retry-After") != "15" {
		t.Fatal("同一会话必须等待冷却")
	}
	if _, err := s.db.Exec("UPDATE messages SET created_at=?", time.Now().UTC().Add(-16*time.Second).Format(time.RFC3339Nano)); err != nil {
		t.Fatal(err)
	}
	for _, visitor := range []*http.Cookie{cookie, nil, nil} {
		if w := post(s, "哈哈哈", visitor); w.Code != 201 {
			t.Fatal(w.Body)
		}
	}
	if w := post(s, "哈哈哈", nil); w.Code != 429 {
		t.Fatal("同一客户端每分钟最多请求发送 5 次")
	}
	s.rates = map[string][]time.Time{"global": make([]time.Time, 120)}
	for i := range s.rates["global"] {
		s.rates["global"][i] = time.Now()
	}
	if w := post(s, "你好", nil); w.Code != 429 {
		t.Fatal("全局发送配额未生效")
	}
}

func TestBoundedClientsAndRateBuckets(t *testing.T) {
	ch := make(chan event, 1)
	s := Service{clients: map[chan event]string{ch: "client"}, rates: map[string][]time.Time{}}
	s.broadcast(event{Kind: "message"})
	s.broadcast(event{Kind: "delete"})
	<-ch
	if _, ok := <-ch; ok || len(s.clients) != 0 {
		t.Fatal("积压连接未关闭")
	}
	for i := 0; i < 8300; i++ {
		s.permit(fmt.Sprint(i), 5)
	}
	if len(s.rates) != 8192 || s.permit("overflow", 5) || !s.permit("1", 5) {
		t.Fatal("限流容量越界或阻断已知客户端")
	}
	s.rates["1"] = []time.Time{time.Now().Add(-time.Hour)}
	s.nextSweep = time.Time{}
	if !s.permit("new", 5) || len(s.rates) != 8192 {
		t.Fatal("未回收过期限流记录")
	}
}

func TestSettingsWriteRequiresExistingRow(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "messages.db"), "http://pagehub")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, err = s.db.Exec("DELETE FROM settings"); err != nil {
		t.Fatal(err)
	}
	ch := make(chan event, 1)
	s.clients[ch] = "client"
	w := httptest.NewRecorder()
	s.Admin().ServeHTTP(w, httptest.NewRequest("PUT", "/admin/api/social/settings", strings.NewReader(`{"enabled":false}`)))
	if w.Code != 503 || !s.enabled || len(ch) != 0 {
		t.Fatalf("设置未写入数据库却改变运行状态 %d %v %d", w.Code, s.enabled, len(ch))
	}
}

func TestHistoryHasNoExpiry(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "messages.db"), "http://pagehub")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	old := time.Now().UTC().AddDate(0, 0, -45).Format(time.RFC3339Nano)
	if _, err = s.db.Exec("INSERT INTO messages(id,content,created_at,sender_hash) VALUES('old','以前的消息',?,'test')", old); err != nil {
		t.Fatal(err)
	}
	if response := post(s, "最新消息", nil); response.Code != 201 {
		t.Fatal(response.Body)
	}
	for _, tc := range []struct {
		handler http.Handler
		path    string
		count   int
	}{
		{s.Public(), "/_pagehub/social/messages", 2},
		{s.Admin(), "/admin/api/social/messages", 2},
		{s.Admin(), "/admin/api/social/messages?days=0", 2},
		{s.Admin(), "/admin/api/social/messages?days=30", 1},
		{s.Admin(), "/admin/api/social/messages?days=60&q=消息", 2},
	} {
		w := httptest.NewRecorder()
		tc.handler.ServeHTTP(w, httptest.NewRequest("GET", tc.path, nil))
		var page messagePage
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &page) != nil || len(page.Messages) != tc.count ||
			(tc.count == 2 && page.Messages[1].ID != "old") {
			t.Fatalf("%s 返回 %d %s", tc.path, w.Code, w.Body)
		}
	}
}

func TestHistoryRetentionOnSend(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "messages.db"), "http://pagehub")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	_, err = s.db.Exec(`WITH RECURSIVE n(i) AS (VALUES(1) UNION ALL SELECT i+1 FROM n WHERE i < 99998)
		INSERT INTO messages(id,content,created_at,sender_hash) SELECT i, 'test', '2020-01-01T00:00:00.1Z', 'test' FROM n`)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"b", "a"} {
		if _, err = s.db.Exec("INSERT INTO messages(id,content,created_at,sender_hash) VALUES(?, 'old', '2020-01-01T00:00:00Z', 'test')", id); err != nil {
			t.Fatal(err)
		}
	}
	if response := post(s, "最新消息", nil); response.Code != 201 {
		t.Fatal(response.Body.String())
	}
	var total, old, latest int
	if err = s.db.QueryRow("SELECT count(*), sum(id='a'), sum(content='最新消息') FROM messages").Scan(&total, &old, &latest); err != nil || total != 100_000 || old != 0 || latest != 1 {
		t.Fatalf("清理后消息数量错误 %d %d %d %v", total, old, latest, err)
	}
	var oldest string
	if err = s.db.QueryRow("SELECT id FROM messages ORDER BY rtrim(created_at,'Z'),id LIMIT 1").Scan(&oldest); err != nil || oldest != "b" {
		t.Fatalf("应保留同一秒内 ID 较大的记录 %q %v", oldest, err)
	}
}

func TestHistoryPaginatesWithinTheSameSecond(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "messages.db"), "http://pagehub")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	base := time.Now().UTC().Add(-time.Hour).Format("2006-01-02T15:04:05")
	for _, fraction := range []string{"Z", ".1Z", ".1001Z", ".9Z"} {
		if _, err = s.db.Exec("INSERT INTO messages(id,content,created_at,sender_hash) VALUES(?, 'test', ?, 'sender')", fraction, base+fraction); err != nil {
			t.Fatal(err)
		}
	}
	if _, err = s.db.Exec("INSERT INTO messages(id,content,created_at,sender_hash) VALUES('other', 'test', ?, 'sender')", base+".9Z"); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		before, want string
		code         int
	}{
		{"", "other,.9Z,.1001Z,.1Z,Z", 200},
		{base + ".1001Z", ".1Z,Z", 200},
		{base + ".000Z", "", 200},
		{"invalid", "", 400},
	} {
		w := httptest.NewRecorder()
		s.Public().ServeHTTP(w, httptest.NewRequest("GET", "http://pagehub/_pagehub/social/messages?before="+tc.before, nil))
		var payload struct{ Messages []Message }
		if w.Code != tc.code || json.Unmarshal(w.Body.Bytes(), &payload) != nil {
			t.Fatal(w.Code, w.Body.String())
		}
		var ids []string
		for _, m := range payload.Messages {
			ids = append(ids, m.ID)
		}
		if strings.Join(ids, ",") != tc.want {
			t.Fatalf("游标 %s 返回 %v", tc.before, ids)
		}
	}
}

func TestEmptyPagesAreArrays(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "messages.db"), "")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for _, tc := range []struct {
		handler http.Handler
		path    string
	}{
		{s.Public(), "/_pagehub/social/messages"},
		{s.Admin(), "/admin/api/social/messages?limit=20&offset=20"},
	} {
		w := httptest.NewRecorder()
		tc.handler.ServeHTTP(w, httptest.NewRequest("GET", tc.path, nil))
		var page messagePage
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &page) != nil || page.Messages == nil || len(page.Messages) != 0 {
			t.Fatal("空列表必须返回数组", w.Code, w.Body.String())
		}
	}
}

func TestModerationHistory(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "messages.db"), "http://pagehub")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	now := time.Now().UTC()
	for i := range 83 {
		_, err = s.db.Exec("INSERT INTO messages(id,content,created_at,sender_hash,visible) VALUES(?,?,?,?,?)", fmt.Sprintf("%03d", i), "检索 %_ Test", now.Add(-time.Duration(i)*time.Hour).Format(time.RFC3339Nano), "private", i != 0)
		if err != nil {
			t.Fatal(err)
		}
	}
	call := func(handler http.Handler, query string, status int) []byte {
		r := httptest.NewRequest("GET", "http://social/admin/api/social/messages"+query, nil)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != status || strings.Contains(w.Body.String(), "private") {
			t.Fatalf("响应 %d %s", w.Code, w.Body.String())
		}
		return w.Body.Bytes()
	}
	var result struct {
		Total    int
		Messages []Message
	}
	if json.Unmarshal(call(s.Admin(), "?q=%25_+test&page=4&limit=20", 200), &result) != nil || result.Total != 82 || len(result.Messages) != 20 || result.Messages[0].ID != "061" {
		t.Fatal("检索结果错误", result)
	}
	if json.Unmarshal(call(s.Admin(), "?days=1&order=old", 200), &result) != nil || result.Total != 23 || result.Messages[0].ID != "023" {
		t.Fatal("时间窗口错误", result)
	}
	call(s.Public(), "", 404)
	call(s.Admin(), "?page=0", 400)
}

type responseProbe struct {
	*httptest.ResponseRecorder
	check func()
}

func (w responseProbe) WriteHeader(status int) {
	w.check()
	w.ResponseRecorder.WriteHeader(status)
}

func TestResponseDoesNotHoldSocialResources(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "messages.db"), "http://pagehub")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	check := func() {
		if !s.mu.TryLock() {
			t.Error("写响应时仍占用广播锁")
		} else {
			s.mu.Unlock()
		}
		if s.db.Stats().InUse != 0 {
			t.Error("写响应时仍占用数据库连接")
		}
	}
	call := func(h http.Handler, method, path, body string, status int) []byte {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("Origin", s.Origin)
		r.Header.Set("Content-Type", "application/json")
		w := responseProbe{httptest.NewRecorder(), check}
		h.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%s 返回 %d %s", path, w.Code, w.Body)
		}
		return w.Body.Bytes()
	}
	const messages = "/_pagehub/social/messages"
	var message Message
	if err := json.Unmarshal(call(s.Public(), "POST", messages, `{"content":"你好"}`, 201), &message); err != nil {
		t.Fatal(err)
	}
	call(s.Admin(), "GET", "/admin/api/social/messages", "", 200)
	call(s.Admin(), "POST", "/admin/api/social/messages/"+message.ID+"/delete", "", 200)
	call(s.Admin(), "PUT", "/admin/api/social/settings", `{"enabled":false}`, 200)
	call(s.Public(), "POST", messages, `{"content":"已暂停"}`, 403)
	for _, data := range [][]byte{
		call(s.Public(), "GET", messages, "", 200),
		call(s.Admin(), "GET", "/admin/api/social/messages", "", 200),
	} {
		var page struct {
			Enabled  *bool
			Messages []Message
		}
		if json.Unmarshal(data, &page) != nil || page.Enabled == nil || *page.Enabled || page.Messages == nil || len(page.Messages) != 0 {
			t.Fatalf("删除并暂停后应返回空列表与暂停状态 %s", data)
		}
	}
}
