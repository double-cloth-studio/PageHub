package managed

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/double-cloth-studio/PageHub/backend/internal/docker"
	"github.com/double-cloth-studio/PageHub/backend/internal/registry"
)

func TestInitializeDiaryFromManager(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("使用 Linux 模拟日记镜像")
	}
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	stub := `#!/bin/sh
case "$*" in
 *"019625"*) exit 1;;
 *"ensureDataStructure"*) exit 0;;
 *"existsSync"*) test -f existing;;
 *"initializeAuthConfig"*)
   printf '初始化日记'
   read -r pin
   test "$pin" = "019625" || exit 1
   echo created > "$5/marker";;
 *) exit 1;;
esac
`
	if err := os.WriteFile(filepath.Join(dir, "docker"), []byte(stub), 0700); err != nil {
		t.Fatal(err)
	}
	terminal := &docker.Terminal{}
	s := Service{terminal: terminal, fromManager: true}
	a := registry.Record{Directory: dir, Project: "demo"}
	marker := filepath.Join(dir, "marker")
	done := make(chan error, 1)
	go func() { done <- s.initialize(t.Context(), a) }()
	deadline := time.Now().Add(4 * time.Second)
	for !strings.Contains(terminal.Screen().Output, "初始化日记") {
		if time.Now().After(deadline) {
			t.Fatal("未进入终端")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !terminal.Answer(0, "019625", false) {
		t.Fatal("发送失败")
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(marker); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "existing"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	s.terminal = nil
	if err := s.initialize(t.Context(), a); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatal("覆盖既有访问口令")
	}
}
