//go:build !windows

package lifecycle

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/double-cloth-studio/PageHub/backend/internal/gateway"
	"github.com/double-cloth-studio/PageHub/backend/internal/importer"
	"github.com/double-cloth-studio/PageHub/backend/internal/manifests"
	"github.com/double-cloth-studio/PageHub/backend/internal/registry"
)

func TestVolumeRestoreCommand(t *testing.T) {
	source := t.TempDir()
	archive := filepath.Join(t.TempDir(), "volume.tar.gz")
	target := t.TempDir()
	run := func() ([]byte, error) {
		return exec.CommandContext(t.Context(), "bash", "-ec", restoreVolumeScript, "restore", target, archive).Output()
	}
	pack := func() {
		t.Helper()
		if err := exec.CommandContext(t.Context(), "tar", "-czf", archive, "-C", source, ".").Run(); err != nil {
			t.Fatal(err)
		}
	}
	pack()
	if out, err := run(); err != nil || len(out) != 0 {
		t.Fatalf("空卷应生成空清单 %q %v", out, err)
	}
	if err := os.WriteFile(filepath.Join(source, "a b"), []byte("data"), 0600); err != nil {
		t.Fatal(err)
	}
	pack()
	if out, err := run(); err != nil || string(out) != fmt.Sprintf("%x  ./a b\n", sha256.Sum256([]byte("data"))) {
		t.Fatalf("恢复清单不匹配 %q %v", out, err)
	}
	for _, tool := range []string{"rm", "sha256sum", "find"} {
		t.Run(tool, func(t *testing.T) {
			bin := t.TempDir()
			if err := os.WriteFile(filepath.Join(bin, tool), []byte("#!/bin/sh\nexit 1\n"), 0755); err != nil {
				t.Fatal(err)
			}
			t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
			if _, err := run(); err == nil {
				t.Fatalf("%s 失败却报告恢复成功", tool)
			}
		})
	}
}

func TestVolumeBackupPreservesServiceState(t *testing.T) {
	root := t.TempDir()
	script := `#!/bin/sh
case "$*" in
  "volume ls "*) echo example_data;;
  "compose "*" ps --all --format json")
    echo '[{"Service":"web","State":"running"},{"Service":"db","State":"exited"}]';;
  "compose "*" stop --timeout 30") echo stop >> actions; exit 1;;
  "compose "*" start web") echo start-web >> actions;;
  *) echo unexpected >> actions; exit 1;;
esac
`
	if err := os.WriteFile(filepath.Join(root, "docker"), []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", root+string(os.PathListSeparator)+os.Getenv("PATH"))
	s := Service{}
	a := registry.Record{Manifest: manifests.Manifest{ID: "example", Kind: "compose"}, Project: "example", Directory: root}
	if _, err := s.backupVolumes(t.Context(), a, root, true); err == nil || !strings.Contains(err.Error(), "先停止") {
		t.Fatalf("正式恢复前应拒绝在线服务 %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "actions")); !os.IsNotExist(err) {
		t.Fatal("恢复前置检查不应操作在线服务")
	}
	if _, err := s.backupVolumes(t.Context(), a, root, false); err == nil {
		t.Fatal("停机失败却继续了备份")
	}
	actions, err := os.ReadFile(filepath.Join(root, "actions"))
	if err != nil || string(actions) != "stop\nstart-web\n" {
		t.Fatalf("停机失败后应仅尝试恢复原有运行服务 %q %v", actions, err)
	}
}

func TestRouteChangeRechecksRegistration(t *testing.T) {
	store := registry.Store{Root: t.TempDir()}
	s := Service{Store: store, Gateway: gateway.Gateway{Store: store}}
	a := registry.Record{Manifest: manifests.Manifest{ID: "demo", Kind: "static", Path: "/demo/"}}
	changed := a
	changed.StaticRestore = "restore-10"
	t.Setenv("PATH", t.TempDir())
	for _, apps := range [][]registry.Record{nil, {changed}, {a, a}} {
		if err := store.Save(registry.Registry{SchemaVersion: 1, Apps: apps}); err != nil {
			t.Fatal(err)
		}
		if err := s.setRoute(t.Context(), a, true); err == nil || !strings.Contains(err.Error(), "登记") {
			t.Fatalf("路由锁内未拒绝失效登记 %v", err)
		}
		if _, err := os.Stat(store.Path("gateway", "Caddyfile.candidate")); !os.IsNotExist(err) {
			t.Fatal("失效登记不应触发网关变更")
		}
	}
}

func TestStaticRestoreTransaction(t *testing.T) {
	for _, fail := range []bool{false, true} {
		name := "success"
		if fail {
			name = "reload-failure"
		}
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			store := registry.Store{Root: root}
			manifest := []byte("schema_version: 1\nid: demo\nname: 测试\nversion: 1\nkind: static\npath: /demo/\nstartup: always\nvisibility: public\nroute_mode: strip_prefix\nsource:\n  static_dir: dist\nbackup:\n  mode: external\n")
			m, err := manifests.Decode(manifest, false)
			if err != nil {
				t.Fatal(err)
			}
			a := registry.Record{Manifest: m, Digest: strings.Repeat("a", 64), Project: "pagehub-demo", Directory: store.Path("apps", "demo", "releases", strings.Repeat("a", 64))}
			if err = os.MkdirAll(filepath.Join(a.Directory, "dist"), 0755); err != nil {
				t.Fatal(err)
			}
			if err = os.WriteFile(filepath.Join(a.Directory, "app.yaml"), manifest, 0644); err != nil {
				t.Fatal(err)
			}
			if err = os.WriteFile(filepath.Join(a.Directory, "dist", "index.html"), []byte("original"), 0644); err != nil {
				t.Fatal(err)
			}
			if err = store.Save(registry.Registry{SchemaVersion: 1, Apps: []registry.Record{a}}); err != nil {
				t.Fatal(err)
			}
			backup := filepath.Join(root, "input")
			if err = os.Mkdir(backup, 0700); err != nil {
				t.Fatal(err)
			}
			f, err := os.Create(filepath.Join(backup, "bundle.zip"))
			if err != nil {
				t.Fatal(err)
			}
			w := zip.NewWriter(f)
			for path, body := range map[string]string{"app.yaml": string(manifest), "dist/index.html": "restored"} {
				entry, err := w.Create(path)
				if err != nil {
					t.Fatal(err)
				}
				if _, err = entry.Write([]byte(body)); err != nil {
					t.Fatal(err)
				}
			}
			if err = w.Close(); err != nil {
				t.Fatal(err)
			}
			if err = f.Close(); err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(filepath.Join(backup, "bundle.zip"))
			if err != nil {
				t.Fatal(err)
			}
			sum := sha256.Sum256(data)
			if err = registry.WriteJSON(filepath.Join(backup, "receipt.json"), importer.BackupReceipt{ID: "demo", Digest: a.Digest, Files: map[string]string{"bundle.zip": hex.EncodeToString(sum[:])}}, 0600); err != nil {
				t.Fatal(err)
			}
			script := "#!/bin/sh\ncase \"$1\" in\nps) echo gateway;;\nexec) if [ -f \"$(dirname \"$0\")/fail\" ]; then rm \"$(dirname \"$0\")/fail\"; exit 1; fi;;\nesac\n"
			if err = os.WriteFile(filepath.Join(root, "docker"), []byte(script), 0755); err != nil {
				t.Fatal(err)
			}
			if fail {
				if err = os.WriteFile(filepath.Join(root, "fail"), nil, 0600); err != nil {
					t.Fatal(err)
				}
			}
			t.Setenv("PATH", root+string(os.PathListSeparator)+os.Getenv("PATH"))
			service := Service{Store: store, Gateway: gateway.Gateway{Store: store, Image: "test"}}
			err = service.Restore(context.Background(), "demo", backup, false)
			if (err != nil) != fail {
				t.Fatalf("恢复结果 %v", err)
			}
			current, err := store.Get("demo")
			if err != nil {
				t.Fatal(err)
			}
			if (current.StaticRestore == "") != fail {
				t.Fatalf("登记恢复目录 %q", current.StaticRestore)
			}
			original, err := os.ReadFile(filepath.Join(a.Directory, "dist", "index.html"))
			if err != nil || string(original) != "original" {
				t.Fatalf("Release 被修改 %q %v", original, err)
			}
			routes, err := os.ReadFile(store.Path("gateway", "Caddyfile"))
			if err != nil {
				t.Fatal(err)
			}
			if fail && strings.Contains(string(routes), "/restores/") {
				t.Fatal("失败后路由未回退")
			}
			if !fail {
				if err = store.Validate(current); err != nil {
					t.Fatal(err)
				}
				content, err := os.ReadFile(filepath.Join(current.ContentDirectory(), "dist", "index.html"))
				if err != nil || string(content) != "restored" {
					t.Fatalf("恢复内容错误 %q %v", content, err)
				}
			}
		})
	}
}
