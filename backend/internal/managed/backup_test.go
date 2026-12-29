package managed

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/double-cloth-studio/PageHub/backend/internal/gateway"
	"github.com/double-cloth-studio/PageHub/backend/internal/lifecycle"
	"github.com/double-cloth-studio/PageHub/backend/internal/manifests"
	"github.com/double-cloth-studio/PageHub/backend/internal/registry"
)

func TestBackupRejectsUnknownContainerState(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	s := Service{}
	record := registry.Record{Manifest: manifests.Manifest{ID: "diary", Kind: "compose"}, Managed: &registry.Managed{}}
	if _, err := s.backupLocked(context.Background(), record, true); err == nil || !strings.Contains(err.Error(), "无法确认日记容器状态") {
		t.Fatal("查询 Docker 失败后继续执行了备份", err)
	}
}

func TestFailedDiaryStopResumesRunningService(t *testing.T) {
	if filepath.Separator == '\\' {
		t.Skip("需要 Linux 命令夹具")
	}
	root := t.TempDir()
	cmd := filepath.Join(root, "docker")
	script := `#!/bin/sh
case "$*" in
  "compose "*" ps --all --format json") echo '{"ID":"container","State":"running","Health":"starting"}';;
  "inspect container") echo '[{"Image":"image","Mounts":[{"Type":"volume","Name":"diary_runtime","Destination":"/var/lib/travel-diary","RW":true}]}]';;
  "image inspect "*|"volume inspect "*) ;;
  "compose "*" stop") echo stop >> actions; exit 1;;
  "compose "*" up -d "*) echo resume >> actions;;
  *) echo unexpected >> actions; exit 1;;
esac
`
	if err := os.WriteFile(cmd, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", root)
	a := registry.Record{Manifest: manifests.Manifest{ID: "diary", Kind: "compose"}, Project: "diary", Directory: root, Managed: &registry.Managed{Image: "image"}}
	if _, err := (Service{}).backupLocked(t.Context(), a, false); err == nil {
		t.Fatal("停机报错后仍继续切换")
	}
	if actions, err := os.ReadFile(filepath.Join(root, "actions")); err != nil || string(actions) != "stop\nresume\n" {
		t.Fatalf("停机失败后未恢复原服务 %q %v", actions, err)
	}
}

func TestRouteLockFailureResumesDiaryAfterBackup(t *testing.T) {
	if filepath.Separator == '\\' {
		t.Skip("需要 Linux 运维锁和 Docker 命令夹具")
	}
	s := Service{Legacy: lifecycle.Service{Store: registry.Store{Root: t.TempDir()}}}
	cmd := filepath.Join(t.TempDir(), "docker")
	if err := os.WriteFile(cmd, []byte("#!/bin/sh\necho \"$*\" >> \"$0.log\"\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", filepath.Dir(cmd))
	unlock, err := registry.Lock(s.Legacy.Store.Path("state", "routes.lock"))
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	old := registry.Record{
		Manifest: manifests.Manifest{ID: "diary", Kind: "compose"},
		Project:  "previous", Directory: s.Legacy.Store.Root, Managed: &registry.Managed{},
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

func TestStoppedDiarySwitchUsesCandidateImage(t *testing.T) {
	if filepath.Separator == '\\' {
		t.Skip("需要 Linux 运维锁和命令夹具")
	}
	store := registry.Store{Root: t.TempDir()}
	s := Service{Legacy: lifecycle.Service{Store: store, Gateway: gateway.Gateway{Store: store}}}
	cmd := store.Path("docker")
	if err := os.WriteFile(cmd, []byte("#!/bin/sh\necho \"$*\" >> \"$0.log\"\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", store.Root)
	old := registry.Record{Manifest: manifests.Manifest{ID: "diary", Kind: "compose", Path: "/diary/"}, Project: "diary", Directory: store.Root, Digest: "old", Managed: &registry.Managed{Image: "old"}, Disabled: true}
	if err := store.Save(registry.Registry{SchemaVersion: 1, Apps: []registry.Record{old}}); err != nil {
		t.Fatal(err)
	}
	next := old
	next.Digest = "new"
	next.Managed = &registry.Managed{Image: "new"}
	if err := s.switchRelease(t.Context(), next, &old, &old); err != nil {
		t.Fatal(err)
	}
	log, err := os.ReadFile(cmd + ".log")
	if err != nil || !strings.Contains(string(log), " create --no-build --pull never app") || strings.Contains(string(log), " up -d ") {
		t.Fatalf("停用时应切换容器镜像并保持停止 %q %v", log, err)
	}
}
