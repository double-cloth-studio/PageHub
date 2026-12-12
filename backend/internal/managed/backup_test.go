package managed

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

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
