package managed

import (
	"github.com/double-cloth-studio/PageHub/backend/internal/registry"
	"os"
	"path/filepath"
	"runtime"
	"testing"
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
	s := Service{initialPassword: "019625"}
	a := registry.Record{Directory: dir, Project: "demo"}
	marker := filepath.Join(dir, "marker")
	if err := s.initialize(t.Context(), a); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(marker); err != nil {
		t.Fatal(err)
	}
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
