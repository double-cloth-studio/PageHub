package docker

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/double-cloth-studio/PageHub/backend/internal/registry"
)

func TestFirstStartInput(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("使用独立 Linux 进程组和模拟 Docker")
	}
	root := t.TempDir()
	t.Setenv("PATH", root)
	id := strings.Repeat("b", 64)
	t.Setenv("UNRELATED", "unrelated-secret")
	stub := `#!/bin/sh
case "$*" in
 *"test-user"*|*"initial-pass"*) exit 11;;
 *"ps --quiet --no-trunc web") echo ` + id + `;;
 *"ps --quiet --no-trunc bad") echo ` + id + `; echo ` + id + `;;
 "attach --sig-proxy=false ` + id + `")
    test -z "$UNRELATED" || exit 12
    test -f skip && exit 0
    read -r user && read -r password && read -r blank || exit 13
    test "$user/$password/$blank" = 'test-user/initial-pass/' || exit 14
    echo "$password" >&2
    echo ok > sent
    if test -f follow; then /bin/sleep 60; fi
    exit 0;;
 *) exit 15;;
esac
`
	if err := os.WriteFile(filepath.Join(root, "docker"), []byte(stub), 0700); err != nil {
		t.Fatal(err)
	}
	a := registry.Record{Directory: root, Project: "example"}
	d := Client{}
	lines := []string{"test-user", "initial-pass", ""}
	if err := d.SendInput(t.Context(), a, "bad", lines); err == nil {
		t.Fatal("不允许向多容器发送")
	}
	if err := d.SendInput(t.Context(), a, "web", lines); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "sent")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "follow"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := attachInput(t.Context(), root, id, lines, 200*time.Millisecond); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "skip"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := d.SendInput(t.Context(), a, "web", lines); err == nil {
		t.Fatal("未读取回答不能算成功")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := d.SendInput(ctx, a, "web", lines); err == nil {
		t.Fatal("已取消的操作仍发出了输入")
	}
}
