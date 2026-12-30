package control

import (
	"crypto/rand"
	"errors"
	"strings"
	"time"
	"unicode"

	"github.com/double-cloth-studio/PageHub/backend/internal/importer"
	"github.com/double-cloth-studio/PageHub/backend/internal/registry"
)

type maintenanceConfirmation struct {
	Backup          string `json:"backup"`
	RestoreVerified bool   `json:"restore_verified"`
}

func (m maintenanceConfirmation) valid() bool {
	return m.RestoreVerified && m.Backup != "" && strings.TrimSpace(m.Backup) == m.Backup && len(m.Backup) <= 1024 && strings.IndexFunc(m.Backup, unicode.IsControl) < 0
}

// 仅记录管理员对外部备份的明确确认。此处不读取用户指定的主机路径，卷备份仍走原有实物核验。
func (m maintenanceConfirmation) record(store registry.Store, old registry.Record) (string, error) {
	if !m.valid() || !old.Manifest.OwnsContainers() || old.Manifest.Backup.Mode == "volume" || old.Managed != nil || old.Adopted {
		return "", errors.New("该应用不能在线确认维护")
	}
	file := store.Path("state", "maintenance", "approved", old.Manifest.ID+"-"+rand.Text()+".json")
	receipt := importer.MaintenanceReceipt{
		ID: old.Manifest.ID, Digest: old.Digest, Backup: m.Backup, RestoreVerified: m.RestoreVerified, Expires: time.Now().UTC().Add(15 * time.Minute),
	}
	if registry.WriteJSON(file, receipt, 0600) != nil {
		return "", errors.New("保存维护收据失败")
	}
	return file, nil
}
