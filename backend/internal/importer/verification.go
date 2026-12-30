package importer

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"time"

	"github.com/double-cloth-studio/PageHub/backend/internal/registry"
)

type BackupReceipt struct {
	ID       string            `json:"id"`
	Digest   string            `json:"digest"`
	Files    map[string]string `json:"files"`
	Verified bool              `json:"restore_verified"`
}

var volumeArchivePattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]*\.tar\.gz$`)

// FileDigest 仅对普通文件计算摘要，卷归档较大时响应上层取消。
func FileDigest(ctx context.Context, file string) (string, error) {
	info, err := os.Lstat(file)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", errors.New("备份含链接或特殊文件")
	}
	f, err := os.Open(file)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err = io.Copy(h, contextReader{ctx, f}); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// ReadBackup 供恢复和维护审批共用，确保两条路径认可完全相同的备份。
func ReadBackup(ctx context.Context, directory string, a registry.Record) (BackupReceipt, error) {
	var r BackupReceipt
	data, err := os.ReadFile(filepath.Join(directory, "receipt.json"))
	if err != nil {
		return r, err
	}
	if json.Unmarshal(data, &r) != nil || r.ID != a.Manifest.ID || r.Digest != a.Digest || len(r.Files) == 0 {
		return r, errors.New("备份与当前应用版本不匹配")
	}
	if a.Manifest.Kind == "static" {
		if len(r.Files) != 1 || r.Files["bundle.zip"] == "" {
			return r, errors.New("静态备份文件清单无效")
		}
	} else if a.Manifest.Backup.Mode != "volume" {
		return r, errors.New("该应用须使用外部恢复工具")
	}
	for name, expected := range r.Files {
		if (a.Manifest.Kind != "static" && !volumeArchivePattern.MatchString(name)) || len(expected) != sha256.Size*2 {
			return r, errors.New("备份文件清单无效")
		}
		actual, err := FileDigest(ctx, filepath.Join(directory, name))
		if err != nil {
			return r, err
		}
		if actual != expected {
			return r, errors.New("备份 SHA-256 校验失败")
		}
	}
	return r, nil
}

// MaintenanceReceipt 描述当前版本的运维确认。卷应用还必须核对实际备份和演练文件。
type MaintenanceReceipt struct {
	ID              string    `json:"id"`
	Digest          string    `json:"digest"`
	Backup          string    `json:"backup"`
	RestoreVerified bool      `json:"restore_verified"`
	Expires         time.Time `json:"expires_at"`
}

// CheckMaintenance 在读取一次维护声明后绑定版本、备份收据与实际演练结果。
func CheckMaintenance(ctx context.Context, file string, a registry.Record) error {
	if !a.Manifest.OwnsContainers() {
		return nil
	}
	if file == "" {
		return errors.New("容器更新需 --maintenance-receipt，记录外部备份、可恢复性和维护窗口")
	}
	b, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	var approval MaintenanceReceipt
	if json.Unmarshal(b, &approval) != nil || approval.ID != a.Manifest.ID || approval.Digest != a.Digest || approval.Backup == "" || !approval.RestoreVerified || !time.Now().Before(approval.Expires) {
		return errors.New("维护收据无效或已过期")
	}
	if a.Manifest.Backup.Mode != "volume" {
		return nil
	}
	if filepath.Base(approval.Backup) != "receipt.json" {
		return errors.New("卷备份维护收据必须引用 receipt.json")
	}
	directory := filepath.Dir(approval.Backup)
	receipt, err := ReadBackup(ctx, directory, a)
	if err != nil {
		return err
	}
	data, err := os.ReadFile(filepath.Join(directory, "verification.json"))
	if err != nil {
		return err
	}
	var result BackupReceipt
	if json.Unmarshal(data, &result) != nil || result.ID != receipt.ID || result.Digest != receipt.Digest || !result.Verified || !maps.Equal(result.Files, receipt.Files) {
		return errors.New("缺少与当前版本及备份收据匹配的恢复演练结果")
	}
	return nil
}
