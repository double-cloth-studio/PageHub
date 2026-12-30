package control

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/double-cloth-studio/PageHub/backend/internal/docker"
	"github.com/double-cloth-studio/PageHub/backend/internal/httpapi"
)

var terminalID = regexp.MustCompile(`^[a-f0-9]{32}$`)

type terminalReply struct {
	Seq    int     `json:"seq"`
	Line   *string `json:"line,omitempty"`
	Finish bool    `json:"finish,omitempty"`
}
type terminalView struct {
	docker.Screen
	State    string `json:"state,omitempty"`
	Accepted bool   `json:"accepted,omitempty"`
}

func readReply(w http.ResponseWriter, r *http.Request, reply *terminalReply) bool {
	if httpapi.Decode(w, r, 16384, reply) != nil || reply.Seq < 0 || (reply.Line == nil) != reply.Finish ||
		reply.Line != nil && (len(*reply.Line) > 4095 || strings.ContainsAny(*reply.Line, "\r\n\x00")) {
		httpapi.Fail(w, 400, "一次只能发送一行，最多 4095 字节")
		return false
	}
	return true
}
func (m *Manager) terminalRoutes(mux *http.ServeMux) {
	handle := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if !m.authorized(w, r) {
			return
		}
		id := r.PathValue("id")
		if !terminalID.MatchString(id) {
			httpapi.Fail(w, 404, "终端不存在")
			return
		}
		job, err := m.readJob(m.Store.Path("state", "manager", "jobs", id+".json"))
		if err != nil || job.ID != id || !job.Terminal || job.Action != "register" {
			httpapi.Fail(w, 404, "终端不存在")
			return
		}
		var view terminalView
		var body []byte
		if r.Method == "POST" {
			var reply terminalReply
			if !readReply(w, r, &reply) {
				return
			}
			body, _ = json.Marshal(reply)
			defer clear(body)
		}
		if job.State == "running" {
			ctx, cancel := context.WithTimeout(r.Context(), 4*time.Second)
			defer cancel()
			if err = m.Runner.Call(ctx, r.Method, "/terminals/"+id, bytes.NewReader(body), &view); err != nil {
				httpapi.Fail(w, 503, "终端连接暂时中断")
				return
			}
		}
		if r.Method == "POST" && !view.Accepted {
			httpapi.Fail(w, 409, "输入未发送，请刷新终端状态后核对最新提示")
			return
		}
		view.State = job.State
		httpapi.JSON(w, 200, view)
	}
	mux.HandleFunc("GET /admin/api/jobs/{id}/terminal", handle)
	mux.HandleFunc("POST /admin/api/jobs/{id}/terminal", handle)
}

func runnerTerminalRoutes(mux *http.ServeMux, sessions *sync.Map) {
	handle := func(w http.ResponseWriter, r *http.Request) {
		var view terminalView
		if value, ok := sessions.Load(r.PathValue("id")); ok {
			t := value.(*docker.Terminal)
			if r.Method == "POST" {
				var reply terminalReply
				if !readReply(w, r, &reply) {
					return
				}
				var line string
				if reply.Line != nil {
					line = *reply.Line
				}
				view.Accepted = t.Answer(reply.Seq, line, reply.Finish)
			}
			view.Screen = t.Screen()
		}
		httpapi.JSON(w, 200, view)
	}
	mux.HandleFunc("GET /terminals/{id}", handle)
	mux.HandleFunc("POST /terminals/{id}", handle)
}
