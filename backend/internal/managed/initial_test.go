package managed

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"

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
   read -r pin
   test "$pin" = "019625" || exit 1
   echo created > "$5/marker";;
 *) exit 1;;
esac
`
	if err := os.WriteFile(filepath.Join(dir, "docker"), []byte(stub), 0700); err != nil {
		t.Fatal(err)
	}
	pin := ""
	s := Service{initialPassword: &pin}
	a := registry.Record{Directory: dir, Project: "demo"}
	marker := filepath.Join(dir, "marker")
	if err := s.initialize(t.Context(), a); !errors.Is(err, ErrDiaryUninitialized) {
		t.Fatal("网页未提供口令时不能回退到终端", err)
	}
	pin = "019625"
	if err := s.initialize(t.Context(), a); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(marker); err != nil {
		t.Fatal(err)
	}
	pin = ""
	if err := os.WriteFile(filepath.Join(dir, "existing"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := s.initialize(t.Context(), a); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatal("覆盖既有访问口令")
	}
}
