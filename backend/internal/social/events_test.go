package social

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// 用真实 HTTP 流和 SQLite 验证写入、推送、删除及发布状态的顺序。
func TestEventsFollowCommittedChanges(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "social.db"), "")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	public := httptest.NewServer(s.Public())
	defer public.Close()
	admin := httptest.NewServer(s.Admin())
	defer admin.Close()
	s.Origin = public.URL
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	call := func(method, url, body string, status int) *http.Response {
		t.Helper()
		req, err := http.NewRequestWithContext(ctx, method, url, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Origin", public.URL)
		req.Header.Set("Content-Type", "application/json")
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		if res.StatusCode != status {
			res.Body.Close()
			t.Fatalf("%s 返回 %d", url, res.StatusCode)
		}
		return res
	}
	events := call("GET", public.URL+"/_pagehub/social/events", "", 200)
	defer events.Body.Close()
	stream := bufio.NewScanner(events.Body)
	next := func(want string) string {
		t.Helper()
		var kind string
		for stream.Scan() {
			line := stream.Text()
			if strings.HasPrefix(line, "event: ") {
				kind = strings.TrimPrefix(line, "event: ")
			}
			if data, ok := strings.CutPrefix(line, "data: "); ok {
				if kind != want {
					t.Fatalf("期待 %s，收到 %s", want, kind)
				}
				return data
			}
		}
		t.Fatalf("推送提前结束 %v", stream.Err())
		return ""
	}
	messages := public.URL + "/_pagehub/social/messages"
	call("POST", messages, `{"content":"第一条消息"}`, 201).Body.Close()
	var message Message
	if err = json.Unmarshal([]byte(next("message")), &message); err != nil || message.Content != "第一条消息" {
		t.Fatalf("消息不一致 %v %v", message, err)
	}
	var visible bool
	check := func(want bool) {
		t.Helper()
		if err := s.db.QueryRowContext(ctx, "SELECT visible FROM messages WHERE id=?", message.ID).Scan(&visible); err != nil || visible != want {
			t.Fatal("数据库状态与推送不符", err)
		}
	}
	check(true)
	call("POST", admin.URL+"/admin/api/social/messages/"+message.ID+"/delete", "", 200).Body.Close()
	if next("delete") != message.ID {
		t.Fatal("删除 ID 不一致")
	}
	check(false)
	call("POST", admin.URL+"/admin/api/social/messages/"+message.ID+"/delete", "", 200).Body.Close()
	call("POST", admin.URL+"/admin/api/social/messages/missing/delete", "", 404).Body.Close()
	call("PUT", admin.URL+"/admin/api/social/settings", `{"enabled":true}`, 200).Body.Close()
	call("PUT", admin.URL+"/admin/api/social/settings", `{"enabled":false}`, 200).Body.Close()
	if next("settings") != `{"enabled":false}` {
		t.Fatal("发布状态不一致")
	}
	call("POST", messages, `{"content":"已暂停"}`, 403).Body.Close()
}
