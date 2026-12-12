package importer

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/double-cloth-studio/PageHub/backend/internal/manifests"
	"github.com/double-cloth-studio/PageHub/backend/internal/registry"
)

func TestVolumeMaintenanceBindsAllFiles(t *testing.T) {
	dir := t.TempDir()
	a := registry.Record{Manifest: manifests.Manifest{ID: "demo", Kind: "compose"}, Digest: strings.Repeat("a", 64)}
	a.Manifest.Backup.Mode = "volume"
	approvalPath := filepath.Join(dir, "approval.json")
	receiptPath := filepath.Join(dir, "receipt.json")
	verificationPath := filepath.Join(dir, "verification.json")
	archive := filepath.Join(dir, "data.tar.gz")
	write := func(path string, data any) {
		t.Helper()
		if err := registry.WriteJSON(path, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(archive, []byte("snapshot"), 0600); err != nil {
		t.Fatal(err)
	}
	digest, err := FileDigest(t.Context(), archive)
	if err != nil {
		t.Fatal(err)
	}
	approval := map[string]any{"id": "demo", "digest": a.Digest, "backup": receiptPath, "restore_verified": true, "expires_at": time.Now().Add(time.Hour)}
	r := BackupReceipt{ID: "demo", Digest: a.Digest, Files: map[string]string{"data.tar.gz": digest}}
	write(approvalPath, approval)
	write(receiptPath, r)
	r.Verified = true
	write(verificationPath, r)
	check := func(accepted bool) {
		t.Helper()
		if err := CheckMaintenance(t.Context(), approvalPath, a); (err == nil) != accepted {
			t.Fatalf("期望通过=%t，实际错误 %v", accepted, err)
		}
	}
	check(true)
	approval["backup"] = verificationPath
	write(approvalPath, approval)
	check(false)
	approval["backup"] = receiptPath
	write(approvalPath, approval)
	r.Files["missing.tar.gz"] = digest
	write(verificationPath, r)
	check(false)
	delete(r.Files, "missing.tar.gz")
	write(verificationPath, r)
	r.Files = map[string]string{"../data.tar.gz": digest}
	write(receiptPath, r)
	check(false)
	r.Files = map[string]string{"data.tar.gz": digest}
	write(receiptPath, r)
	check(true)
	if err := os.WriteFile(archive, []byte("changed"), 0600); err != nil {
		t.Fatal(err)
	}
	check(false)
}

func TestFileDigestCancellationAndType(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "data")
	if err := os.WriteFile(file, []byte("data"), 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := FileDigest(ctx, file); !errors.Is(err, context.Canceled) {
		t.Fatalf("未返回取消错误 %v", err)
	}
	if _, err := FileDigest(t.Context(), dir); err == nil {
		t.Fatal("目录不能作为归档")
	}
	if link := filepath.Join(dir, "link"); os.Symlink(file, link) == nil {
		if _, err := FileDigest(t.Context(), link); err == nil {
			t.Fatal("符号链接不能作为归档")
		}
	}
}

func TestRegistrationRevalidation(t *testing.T) {
	old := registry.Record{Manifest: manifests.Manifest{ID: "demo", Kind: "static", Path: "/demo/"}, Project: "pagehub-demo"}
	candidate := old
	candidate.Digest = strings.Repeat("a", 64)
	other := registry.Record{Manifest: manifests.Manifest{ID: "other", Path: "/other/"}, Project: "pagehub-other"}
	changed := old
	changed.StaticRestore = "restore-42"
	projectConflict := other
	projectConflict.Project = old.Project
	routeConflict := other
	routeConflict.Manifest.Path = "/demo/child/"
	for _, tc := range []struct {
		name    string
		records []registry.Record
		old     *registry.Record
		valid   bool
	}{
		{"新导入", []registry.Record{other}, nil, true},
		{"更新时其他应用变更", []registry.Record{old, other}, &old, true},
		{"新导入期间ID被占用", []registry.Record{old}, nil, false},
		{"更新期间目标移除", []registry.Record{other}, &old, false},
		{"同摘要恢复目录变更", []registry.Record{changed}, &old, false},
		{"工程冲突", []registry.Record{projectConflict}, nil, false},
		{"路由冲突", []registry.Record{old, routeConflict}, &old, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := (registry.Registry{Apps: tc.records}).CheckRegistration(candidate, tc.old)
			if (err == nil) != tc.valid {
				t.Fatalf("登记预期有效=%t，得到 %v", tc.valid, err)
			}
		})
	}
}

func TestReservedComposeProject(t *testing.T) {
	for _, project := range []string{"pagehub-portal", "pagehub-gateway"} {
		a := registry.Record{Manifest: manifests.Manifest{Kind: "compose"}, Project: project}
		if err := (registry.Registry{}).CheckRegistration(a, nil); err == nil {
			t.Fatalf("工程 %s 应由平台保留", project)
		}
	}
}
