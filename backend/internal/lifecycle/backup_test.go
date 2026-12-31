package lifecycle

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/double-cloth-studio/PageHub/backend/internal/importer"
	"github.com/double-cloth-studio/PageHub/backend/internal/manifests"
	"github.com/double-cloth-studio/PageHub/backend/internal/registry"
)

func TestStaticBackupAndVerify(t *testing.T) {
	const manifest = "schema_version: 1\nid: demo\nname: 测试\nversion: 1\nkind: static\npath: /demo/\nstartup: always\nvisibility: public\nroute_mode: strip_prefix\nsource:\n  static_dir: dist\n  fallback: index.html\nbackup:\n  mode: external\n"
	m, err := manifests.Decode([]byte(manifest), false)
	if err != nil {
		t.Fatal(err)
	}
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	store := registry.Store{Root: root}
	service := Service{Store: store}
	a := registry.Record{Manifest: m, Project: "pagehub-demo", Digest: strings.Repeat("a", 64)}
	a.Directory = store.Path("apps", "demo", "releases", a.Digest)
	if err = os.MkdirAll(filepath.Join(a.Directory, "dist"), 0755); err != nil {
		t.Fatal(err)
	}
	write := func(name, contents string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(a.Directory, name), []byte(contents), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("app.yaml", manifest)
	write("dist/index.html", "demo")
	repeated := strings.Repeat("abcd", 1<<18)
	write("dist/repeated.txt", repeated)
	if err = os.Mkdir(filepath.Join(a.Directory, "dist", "empty"), 0755); err != nil {
		t.Fatal(err)
	}
	write("pagehub.runtime.json", "{}")
	if err = store.Save(registry.Registry{SchemaVersion: 1, Apps: []registry.Record{a}}); err != nil {
		t.Fatal(err)
	}
	dir, err := service.backupLocked(t.Context(), a, false)
	if err != nil {
		t.Fatal(err)
	}
	if err = service.VerifyBackup(t.Context(), "demo", dir); err != nil {
		t.Fatal(err)
	}
	receipt, err := importer.ReadBackup(t.Context(), dir, a)
	if err != nil {
		t.Fatal(err)
	}
	if err = service.extractStatic(t.Context(), a, dir, t.TempDir(), strings.Repeat("0", 64)); err == nil {
		t.Fatal("未拒绝与原校验结果不符的静态包")
	}
	if len(receipt.Files) != 1 || receipt.Files["bundle.zip"] == "" {
		t.Fatalf("收据缺少有效静态包 %v", receipt.Files)
	}
	stage := t.TempDir()
	if err = service.extractStatic(t.Context(), a, dir, stage, receipt.Files["bundle.zip"]); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(filepath.Join(stage, "dist", "empty")); err != nil || !info.IsDir() {
		t.Fatalf("空目录在备份恢复后丢失 %v", err)
	}
	if data, err := os.ReadFile(filepath.Join(stage, "dist", "repeated.txt")); err != nil || string(data) != repeated {
		t.Fatalf("高重复内容未正确恢复 %v", err)
	}
	write("app.yaml", strings.Replace(manifest, "id: demo", "id: other", 1))
	otherDir, err := service.backupLocked(t.Context(), a, false)
	if err != nil {
		t.Fatal(err)
	}
	write("app.yaml", manifest)
	if err = service.VerifyBackup(t.Context(), "demo", otherDir); err == nil || !strings.Contains(err.Error(), "清单") {
		t.Fatalf("未拒绝包内错误应用身份 %v", err)
	}
	if _, err = os.Stat(filepath.Join(otherDir, "verification.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("验证失败仍写出演练成功记录")
	}
}

func TestVolumeRestoreRequiresExactSet(t *testing.T) {
	files := map[string]string{"db.tar.gz": "a", "data.tar.gz": "b"}
	if err := checkVolumeSet([]string{"data", "db"}, files); err != nil {
		t.Fatal(err)
	}
	for _, volumes := range [][]string{{"db"}, {"db", "cache"}, {"db", "data", "logs"}} {
		if err := checkVolumeSet(volumes, files); err == nil {
			t.Fatalf("错误接受不完整或外部卷集合 %v", volumes)
		}
	}
}

func TestBackupServiceState(t *testing.T) {
	running, err := parseRunningServices([]map[string]any{
		{"Service": "db", "State": "running"},
		{"Service": "web", "State": "restarting"},
		{"Service": "stopped", "State": "exited"},
		{"Service": "new", "State": "created"},
	})
	if err != nil || !slices.Equal(running, []string{"db", "web"}) {
		t.Fatalf("应仅恢复原先运行或重启中的服务 %v %v", running, err)
	}
	for _, invalid := range []map[string]any{{"State": "running"}, {"State": "paused"}, {"State": "removing"}, {}} {
		if _, err = parseRunningServices([]map[string]any{invalid}); err == nil {
			t.Fatalf("容器状态不明确时仍继续备份 %v", invalid)
		}
	}
}

func TestValidateVolumeArchive(t *testing.T) {
	for _, tc := range []struct {
		name     string
		path     string
		kind     byte
		truncate bool
		valid    bool
	}{
		{"正常卷", "./file", tar.TypeReg, false, true},
		{"目录", "./data/", tar.TypeDir, false, true},
		{"绝对路径", "/tmp/file", tar.TypeReg, false, false},
		{"越界", "../file", tar.TypeReg, false, false},
		{"符号链接", "link", tar.TypeSymlink, false, false},
		{"硬链接", "link", tar.TypeLink, false, false},
		{"缺失压缩校验尾", "file", tar.TypeReg, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			file := filepath.Join(t.TempDir(), "data.tar.gz")
			f, err := os.Create(file)
			if err != nil {
				t.Fatal(err)
			}
			gz := gzip.NewWriter(f)
			tw := tar.NewWriter(gz)
			if err = tw.WriteHeader(&tar.Header{Name: tc.path, Typeflag: tc.kind}); err != nil {
				t.Fatal(err)
			}
			if err = errors.Join(tw.Close(), gz.Close(), f.Close()); err != nil {
				t.Fatal(err)
			}
			if tc.truncate {
				info, err := os.Stat(file)
				if err != nil {
					t.Fatal(err)
				}
				if err = os.Truncate(file, info.Size()-4); err != nil {
					t.Fatal(err)
				}
			}
			if err = validateVolumeArchive(t.Context(), file); (err == nil) != tc.valid {
				t.Fatalf("归档预期有效=%t，得到 %v", tc.valid, err)
			}
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			if err = validateVolumeArchive(ctx, file); !errors.Is(err, context.Canceled) {
				t.Fatalf("未返回取消错误 %v", err)
			}
		})
	}
}

func TestInvalidRestoreIDCannotCreateLockFile(t *testing.T) {
	store := registry.Store{Root: t.TempDir()}
	s := Service{Store: store}
	if err := s.Restore(t.Context(), "../../bad", t.TempDir(), false); err == nil || !strings.Contains(err.Error(), "ID") {
		t.Fatalf("未在获取锁之前校验 ID %v", err)
	}
	if _, err := os.Stat(store.Path("bad.lock")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("意外创建锁文件 %v", err)
	}
}
