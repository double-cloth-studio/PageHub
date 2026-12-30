package docker

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/double-cloth-studio/PageHub/backend/internal/registry"
)

var containerID = regexp.MustCompile(`^[a-f0-9]{64}$`)
var escape = regexp.MustCompile(`\x1b\[[0-?]*[ -/]*[@-~]|[\x00-\x08\x0b\x0c\x0e-\x1f\x7f]`)
var ErrTerminal = errors.New("部署终端已断开或等待超时，请检查应用启动状态")

// 只保留当前任务的有限输出。序号按回答递增，重连、超时重试或两个标签页都不能重复发送同一行。
type Terminal struct {
	mu                        sync.Mutex
	output                    []byte
	input                     *os.File
	sent                      []string
	private, finished, closed bool
}
type Screen struct {
	Output  string `json:"output,omitempty"`
	Ready   bool   `json:"ready"`
	Seq     int    `json:"seq"`
	Private bool   `json:"private,omitempty"`
}

func (t *Terminal) Write(data []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	const limit = 16384
	n := len(data)
	if n >= limit {
		t.output = append(t.output[:0], data[n-limit:]...)
	} else {
		if over := len(t.output) + n - limit; over > 0 {
			t.output = t.output[over:]
		}
		t.output = append(t.output, data...)
	}
	return n, nil
}

func (t *Terminal) Screen() Screen {
	t.mu.Lock()
	defer t.mu.Unlock()
	text := escape.ReplaceAllString(strings.ToValidUTF8(string(t.output), "�"), "")
	// 在原始文本中合并重叠命中，避免先替换用户名导致包含它的密码只遮住一部分。
	if len(t.sent) > 0 {
		mask := make([]int, len(text)+1)
		for _, v := range t.sent {
			if v == "" {
				continue
			}
			for start := 0; start < len(text); {
				offset := strings.Index(text[start:], v)
				if offset < 0 {
					break
				}
				start += offset
				mask[start]++
				mask[start+len(v)]--
				start++
			}
		}
		var clean strings.Builder
		active := 0
		for i := 0; i < len(text); i++ {
			if active == 0 && mask[i] > 0 {
				clean.WriteString("••••")
			}
			active += mask[i]
			if active == 0 {
				clean.WriteByte(text[i])
			}
		}
		text = clean.String()
	}
	return Screen{Output: text, Ready: t.input != nil && !t.finished, Seq: len(t.sent), Private: t.private}
}

func (t *Terminal) Answer(seq int, line string, finish bool) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.input == nil || t.finished || seq != len(t.sent) {
		return false
	}
	if finish {
		if !t.private || line != "" {
			return false
		}
		t.finished = true
		return true
	}
	if len(line) > 4095 || len(t.sent) >= 128 || strings.ContainsAny(line, "\r\n\x00") {
		return false
	}
	if t.input.SetWriteDeadline(time.Now().Add(time.Second)) != nil {
		return false
	}
	if _, err := io.WriteString(t.input, line+"\n"); err != nil {
		return false
	}
	t.sent = append(t.sent, line)
	return true
}

func (t *Terminal) Status() (bool, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.finished, t.closed
}

// 连接由 Runner 构造的固定 Docker 命令。调用方在任务结束时关闭进程组并回收管道。
func (t *Terminal) connect(cmd *exec.Cmd, private bool) (<-chan error, error) {
	r, w, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	defer r.Close()
	cmd.Stdin, cmd.Stdout, cmd.Stderr = r, t, t
	if err = cmd.Start(); err != nil {
		w.Close()
		return nil, ErrTerminal
	}
	t.mu.Lock()
	t.input = w
	t.private = private
	t.mu.Unlock()
	done := make(chan error, 1)
	go func() {
		err := cmd.Wait()
		t.mu.Lock()
		t.input = nil
		t.closed = true
		t.mu.Unlock()
		w.Close()
		done <- err
	}()
	return done, nil
}

func (t *Terminal) Initialize(ctx context.Context, dir string, args ...string) error {
	session, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	done, err := t.connect(command(session, dir, args...), false)
	if err != nil || <-done != nil {
		return ErrTerminal
	}
	return nil
}

// 单服务先创建再附加启动，保留首个不带换行符的提问。多服务保留 Compose 依赖调度，并补读启动日志。
func (t *Terminal) Start(ctx context.Context, a registry.Record, service string) (func(), error) {
	d := Client{}
	list, err := d.Compose(ctx, a, "config", "--services")
	if err != nil {
		return nil, err
	}
	single := strings.TrimSpace(string(list)) == service
	if single {
		_, err = d.Compose(ctx, a, "create", "--no-build", "--pull", "never")
	} else {
		_, err = d.Compose(ctx, a, "up", "-d", "--no-build", "--pull", "never")
	}
	if err != nil {
		return nil, err
	}
	out, err := d.Compose(ctx, a, "ps", "--all", "--quiet", "--no-trunc", service)
	id := strings.TrimSpace(string(out))
	if err != nil || !containerID.MatchString(id) {
		return nil, ErrTerminal
	}
	session, cancel := context.WithCancel(ctx)
	args := []string{"start", "--attach", "--interactive", id}
	if !single {
		args = []string{"attach", "--sig-proxy=false", id}
		logs := command(session, a.Directory, "logs", "--tail", "40", id)
		logs.Stdout, logs.Stderr = t, t
		_ = logs.Run()
	}
	done, err := t.connect(command(session, a.Directory, args...), a.Manifest.Visibility == "private")
	if err != nil {
		cancel()
		return nil, err
	}
	return func() { cancel(); <-done }, nil
}
