package control

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/double-cloth-studio/PageHub/backend/internal/importer"
	"github.com/double-cloth-studio/PageHub/backend/internal/manifests"
	"github.com/double-cloth-studio/PageHub/backend/internal/registry"
)

func TestGitHubMaintenanceConfirmation(t *testing.T) {
	store := registry.Store{Root: t.TempDir()}
	a := registry.Record{Manifest: manifests.Manifest{ID: "demo", Kind: "image"}, Digest: strings.Repeat("b", 64)}
	a.Manifest.Backup.Mode = "none"
	confirm := maintenanceConfirmation{Backup: "archive/verified-1", RestoreVerified: true}
	req := registrationRequest{Change: registration{Mode: "replace", Type: "image"}, Maintenance: &confirm}
	if req.validApproval() {
		t.Fatal("预览不能提前提交维护确认")
	}
	req.Approved = strings.Repeat("a", 64)
	if !req.validApproval() {
		t.Fatal("明确确认应可用于更新审批")
	}
	for _, invalid := range []maintenanceConfirmation{{Backup: "test"}, {RestoreVerified: true}, {Backup: "  ", RestoreVerified: true}, {Backup: "test\nnext", RestoreVerified: true}} {
		if _, err := invalid.record(store, a); err == nil {
			t.Fatal("接受了无效的备份确认")
		}
	}
	before := time.Now()
	file, err := confirm.record(store, a)
	if err != nil || importer.CheckMaintenance(t.Context(), file, a) != nil {
		t.Fatal("维护声明不可用", err)
	}
	data, err := os.ReadFile(file)
	var receipt importer.MaintenanceReceipt
	if err != nil || json.Unmarshal(data, &receipt) != nil || receipt.Backup != confirm.Backup || receipt.Expires.Before(before.Add(15*time.Minute)) || receipt.Expires.After(time.Now().Add(15*time.Minute)) {
		t.Fatal("声明未绑定备份记录和维护窗口")
	}
	a.Digest = strings.Repeat("c", 64)
	if importer.CheckMaintenance(t.Context(), file, a) == nil {
		t.Fatal("收据被其他版本复用")
	}
	a.Manifest.Backup.Mode = "volume"
	if _, err = confirm.record(store, a); err == nil {
		t.Fatal("卷应用不可使用在线声明替代演练")
	}
	a.Manifest.Backup.Mode = "none"
	a.Adopted = true
	if _, err = confirm.record(store, a); err == nil {
		t.Fatal("不允许为接管工程开具声明")
	}
}
