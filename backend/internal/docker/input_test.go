package docker

import (
	"context"
	"github.com/double-cloth-studio/PageHub/backend/internal/registry"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestStartTerminal(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("使用独立 Linux 进程组和模拟 Docker")
	}
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	id := strings.Repeat("c", 64)
	stub := `#!/bin/sh
case "$*" in
 *"config --services") echo web;;
 *"up -d --no-build --pull never") exit 0;;
 *"create --no-build --pull never") exit 0;;
 *"ps --all --quiet --no-trunc web") echo ` + id + `;;
 *"ps --all --quiet --no-trunc bad") echo ` + id + `; echo ` + id + `;;
 "start --attach --interactive ` + id + `")
   printf '\033[33m账号?\033[0m'
   read -r user
   if test "$user" = test; then printf '令牌?' >&2; else printf '密码?'; fi
   read -r password
   echo "回答 $password"
   /bin/sleep 60;;
 *) exit 1;;
esac
`
	if err := os.WriteFile(filepath.Join(dir, "docker"), []byte(stub), 0700); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	term := &Terminal{}
	a := registry.Record{Directory: dir, Project: "demo"}
	if _, err := term.Start(ctx, a, "bad"); err == nil {
		t.Fatal("选择了多个容器")
	}
	closeSession, err := term.Start(ctx, a, "web")
	if err != nil {
		t.Fatal(err)
	}
	await := func(prompt string) {
		t.Helper()
		for !strings.Contains(term.Screen().Output, prompt) {
			if ctx.Err() != nil {
				t.Fatal(term.Screen())
			}
			time.Sleep(5 * time.Millisecond)
		}
	}
	await("账号?")
	if term.Screen().Output != "账号?" || !term.Answer(0, "test", false) || term.Answer(0, "test", false) {
		t.Fatal("控制字符或重复提交处理失败")
	}
	await("令牌?")
	if term.Answer(1, "a\nb", false) || !term.Answer(1, "private-test", false) {
		t.Fatal("输入校验失败")
	}
	await("回答")
	if strings.Contains(term.Screen().Output, "private") {
		t.Fatal("泄漏回显")
	}
	closeSession()
	if term.Answer(2, "stale", false) || term.Screen().Ready {
		t.Fatal("终端未关闭")
	}
}
func TestTerminalLimit(t *testing.T) {
	term := &Terminal{}
	_, _ = term.Write([]byte(strings.Repeat("a", 20000)))
	if len(term.Screen().Output) > 16384 {
		t.Fatal("缓存超过限制")
	}
}
