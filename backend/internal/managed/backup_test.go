package managed

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/double-cloth-studio/PageHub/backend/internal/desired"
	"github.com/double-cloth-studio/PageHub/backend/internal/gateway"
	"github.com/double-cloth-studio/PageHub/backend/internal/lifecycle"
	"github.com/double-cloth-studio/PageHub/backend/internal/manifests"
	"github.com/double-cloth-studio/PageHub/backend/internal/registry"
)

func TestBackupRejectsUnknownContainerState(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	s := Service{}
	record := registry.Record{Manifest: manifests.Manifest{ID: "board", Kind: "compose"}, Managed: &registry.Managed{}}
	if _, err := s.backupLocked(context.Background(), record, true); err == nil || !strings.Contains(err.Error(), "无法确认托管容器状态") {
		t.Fatal("查询 Docker 失败后继续执行了备份", err)
	}
}

func TestFailedComposeStopResumesRunningService(t *testing.T) {
	if filepath.Separator == '\\' {
		t.Skip("需要 Linux 命令夹具")
	}
	root := t.TempDir()
	cmd := filepath.Join(root, "docker")
	script := `#!/bin/sh
case "$*" in
  "compose "*" ps --all --format json") echo '{"ID":"container","State":"running","Health":"starting"}';;
  "inspect container") echo '[{"Image":"image","Mounts":[{"Type":"volume","Name":"board_files","Destination":"/srv/uploads","RW":true}]}]';;
  "image inspect "*) ;;
  "volume inspect board_files") echo '[{"Name":"board_files","Driver":"local","Labels":{"com.docker.compose.project":"board","com.docker.compose.volume":"files"}}]';;
  "compose "*" stop") echo stop >> actions; exit 1;;
  "compose "*" up -d "*) echo resume >> actions;;
  *) echo unexpected >> actions; exit 1;;
esac
`
	if err := os.WriteFile(cmd, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", root)
	a := registry.Record{Manifest: manifests.Manifest{ID: "board", Kind: "compose"}, Project: "board", Directory: root, Managed: &registry.Managed{Image: "image", Config: desired.App{Deployment: desired.Deployment{Project: "board"}, Persistence: desired.Persistence{Volume: "files", Mount: "/srv/uploads"}}}}
	if _, err := (Service{}).backupLocked(t.Context(), a, false); err == nil {
		t.Fatal("停机报错后仍继续切换")
	}
	if actions, err := os.ReadFile(filepath.Join(root, "actions")); err != nil || string(actions) != "stop\nresume\n" {
		t.Fatalf("停机失败后未恢复原服务 %q %v", actions, err)
	}
}

func mockCompose(t *testing.T, cmd, project string) desired.App {
	t.Helper()
	script := `#!/bin/sh
echo "$*" >> "$0.log"
case "$*" in
 "volume inspect "*) echo '[{"Name":"PROJECT_files","Driver":"local","Labels":{"com.docker.compose.project":"PROJECT","com.docker.compose.volume":"files"}}]';;
esac
`
	if err := os.WriteFile(cmd, []byte(strings.ReplaceAll(script, "PROJECT", project)), 0700); err != nil {
		t.Fatal(err)
	}
	return desired.App{Deployment: desired.Deployment{Project: project}, Persistence: desired.Persistence{Volume: "files"}}
}

func TestRouteLockFailureResumesComposeAfterBackup(t *testing.T) {
	if filepath.Separator == '\\' {
		t.Skip("需要 Linux 运维锁和 Docker 命令夹具")
	}
	s := Service{Legacy: lifecycle.Service{Store: registry.Store{Root: t.TempDir()}}}
	cmd := filepath.Join(t.TempDir(), "docker")
	cfg := mockCompose(t, cmd, "previous")
	t.Setenv("PATH", filepath.Dir(cmd))
	unlock, err := registry.Lock(s.Legacy.Store.Path("state", "routes.lock"))
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	old := registry.Record{
		Manifest: manifests.Manifest{ID: "board", Kind: "compose"},
		Project:  "previous", Directory: s.Legacy.Store.Root, Managed: &registry.Managed{Config: cfg},
	}
	candidate := old
	candidate.BackupReceipt = "verified"
	candidate.Project = "candidate"
	if err = s.switchRelease(context.Background(), candidate, &old, &old); err == nil {
		t.Fatal("忽略了路由锁冲突")
	}
	log, err := os.ReadFile(cmd + ".log")
	if err != nil || !strings.Contains(string(log), "--project-name previous") || !strings.Contains(string(log), " up -d ") || strings.Contains(string(log), "candidate") {
		t.Fatalf("未恢复旧项目 %q，错误 %v", log, err)
	}
}

func TestStoppedComposeSwitchUsesCandidateImage(t *testing.T) {
	if filepath.Separator == '\\' {
		t.Skip("需要 Linux 运维锁和命令夹具")
	}
	store := registry.Store{Root: t.TempDir()}
	s := Service{Legacy: lifecycle.Service{Store: store, Gateway: gateway.Gateway{Store: store}}}
	cmd := store.Path("docker")
	cfg := mockCompose(t, cmd, "board")
	t.Setenv("PATH", store.Root)
	old := registry.Record{Manifest: manifests.Manifest{ID: "board", Kind: "compose", Path: "/board/", Source: manifests.Source{WebService: "backend"}}, Project: "board", Directory: store.Root, Digest: "old", Managed: &registry.Managed{Image: "old", Config: cfg}, Disabled: true}
	if err := store.Save(registry.Registry{SchemaVersion: 1, Apps: []registry.Record{old}}); err != nil {
		t.Fatal(err)
	}
	next := old
	next.Digest = "new"
	next.Managed = &registry.Managed{Image: "new", Config: cfg}
	if err := s.switchRelease(t.Context(), next, &old, &old); err != nil {
		t.Fatal(err)
	}
	log, err := os.ReadFile(cmd + ".log")
	if err != nil || !strings.Contains(string(log), " create --no-build --pull never backend") || strings.Contains(string(log), " up -d ") {
		t.Fatalf("停用时应切换容器镜像并保持停止 %q %v", log, err)
	}
}

func TestManagedBackupRejectsForeignOrDamagedArchive(t *testing.T) {
	s := Service{Legacy: lifecycle.Service{Store: registry.Store{Root: t.TempDir()}}}
	dir := s.Legacy.Store.Path("backups", "board", "volume-20261201T100000-1234")
	cfg := desired.App{Deployment: desired.Deployment{Project: "team"}, Persistence: desired.Persistence{Volume: "db"}}
	a := registry.Record{Managed: &registry.Managed{Config: cfg}, Manifest: manifests.Manifest{Kind: "compose", ID: "board"}}
	receipt := BackupReceipt{ID: "board", Verified: true, Image: "sha256:" + strings.Repeat("a", 64), Volume: "team_other", ArchiveSHA256: strings.Repeat("b", 64), FilesSHA256: strings.Repeat("c", 64)}
	if err := registry.WriteJSON(filepath.Join(dir, "receipt.json"), receipt, 0600); err != nil {
		t.Fatal(err)
	}
	if err := s.verifyBackupFor(t.Context(), a, dir); err == nil || !strings.Contains(err.Error(), "备份卷") {
		t.Fatal("错误的卷被接受", err)
	}
	receipt.Volume = "team_db"
	if err := registry.WriteJSON(filepath.Join(dir, "receipt.json"), receipt, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "team_db.tar.gz"), []byte("damaged"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := s.verifyBackupFor(t.Context(), a, dir); err == nil || !strings.Contains(err.Error(), "摘要") {
		t.Fatal("损坏的卷归档被接受", err)
	}
}
