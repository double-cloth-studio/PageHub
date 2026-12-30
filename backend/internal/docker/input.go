package docker

import (
	"context"
	"errors"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/double-cloth-studio/PageHub/backend/internal/registry"
)

var containerID = regexp.MustCompile(`^[a-f0-9]{64}$`)

// SendInput 只连接当前工程的单个 Web 容器。宿主机不解释回答，也不收集回显。
func (d Client) SendInput(ctx context.Context, a registry.Record, service string, lines []string) error {
	out, err := d.Compose(ctx, a, "ps", "--quiet", "--no-trunc", service)
	id := strings.TrimSpace(string(out))
	if err != nil || !containerID.MatchString(id) {
		return errors.New("无法唯一确定 Web 容器")
	}
	return attachInput(ctx, a.Directory, id, lines, 3*time.Second)
}

func attachInput(ctx context.Context, dir, id string, lines []string, window time.Duration) error {
	data := strings.Join(lines, "\n") + "\n"
	if len(data) > 4096 {
		return errors.New("启动输入超过上限")
	}
	input, writer, err := os.Pipe()
	if err != nil {
		return err
	}
	defer input.Close()
	defer writer.Close()
	// attach 在读完输入后还会跟随前台服务输出。仅结束 CLI，禁止向服务转发信号。
	session, stop := context.WithTimeout(ctx, window)
	defer stop()
	cmd := command(session, dir, "attach", "--sig-proxy=false", id)
	cmd.Stdin = input
	if err = cmd.Start(); err != nil {
		return err
	}
	_, writeErr := writer.WriteString(data)
	writer.Close()
	err = cmd.Wait()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if writeErr != nil || err != nil && session.Err() == nil {
		return errors.New("连接标准输入失败")
	}
	// CLI 未读完就超时或退出，不能将这些凭据转发给之后启动的其他实例。
	var rest [1]byte
	if n, _ := input.Read(rest[:]); n != 0 {
		return errors.New("容器输入未发送")
	}
	return nil
}
