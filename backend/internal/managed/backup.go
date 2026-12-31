package managed

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/double-cloth-studio/PageHub/backend/internal/importer"
	"github.com/double-cloth-studio/PageHub/backend/internal/manifests"
	"github.com/double-cloth-studio/PageHub/backend/internal/registry"
)

var backupNamePattern = regexp.MustCompile(`^volume-[0-9T-]+$`)

// 初次部署通过 Compose 创建受控卷。后续启停必须核对原卷，不能补建空卷。
func (s Service) initialize(ctx context.Context, a registry.Record) error {
	if _, err := s.Legacy.Adapter.Docker.Compose(ctx, a, "create", "--no-build", "--pull", "never", a.Manifest.Source.WebService); err != nil {
		return err
	}
	return s.Legacy.Adapter.CheckManagedVolume(ctx, a)
}

type BackupReceipt struct {
	ArchiveSHA256 string    `json:"archive_sha256"`
	FilesSHA256   string    `json:"files_sha256"`
	ID            string    `json:"id"`
	Digest        string    `json:"digest"`
	Commit        string    `json:"commit"`
	Image         string    `json:"image"`
	Volume        string    `json:"volume"`
	Verified      bool      `json:"verified"`
	CreatedAt     time.Time `json:"created_at"`
}

func (s Service) Backup(ctx context.Context, id string) (string, error) {
	global, err := registry.Lock(s.Legacy.Store.Path("state", "platform.lock"))
	if err != nil {
		return "", err
	}
	defer global()
	current, err := s.Legacy.Store.Get(id)
	if err != nil {
		return "", err
	}
	if current.Manifest.Kind == "static" {
		if err = s.checkRecord(current); err != nil {
			return "", err
		}
		dir, err := s.Legacy.Backup(ctx, id)
		if err != nil {
			return "", err
		}
		return dir, s.Legacy.VerifyBackup(ctx, id, dir)
	}
	a, unlock, err := s.lockManaged(id)
	if err != nil {
		return "", err
	}
	defer unlock()
	return s.backupLocked(ctx, a, true)
}

func (s Service) backupLocked(ctx context.Context, a registry.Record, resume bool) (destination string, err error) {
	if a.Managed == nil || a.Manifest.Kind != "compose" {
		return "", errors.New("该驱动没有持久化数据备份")
	}
	status := s.Legacy.Adapter.Inspect(ctx, a)
	if status.State == "unknown" {
		return "", errors.New("无法确认托管容器状态，未停止服务或执行备份")
	}
	if status.State == "error" {
		return "", errors.New("实际容器与托管登记不一致，请先核对原数据卷与镜像")
	}
	if err = s.Legacy.Adapter.CheckManagedVolume(ctx, a); err != nil {
		return "", err
	}
	if _, err = s.Legacy.Adapter.Docker.Run(ctx, "", "image", "inspect", s.Legacy.Gateway.Image, "--format", "{{.Id}}"); err != nil {
		return "", fmt.Errorf("无法使用网关镜像执行卷备份: %w", err)
	}
	if status.Running && !a.Disabled {
		// stop 返回失败时容器也可能已停止，必须在停写前登记恢复操作。
		defer func() {
			// 升级只在已有可用备份时继续停写，备份失败时恢复原服务。
			if !resume && err == nil {
				return
			}
			restartCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Minute)
			defer cancel()
			err = errors.Join(err, s.Legacy.Adapter.Start(restartCtx, a))
		}()
	}
	if err = s.Legacy.Adapter.Stop(ctx, a); err != nil {
		return "", err
	}
	base := s.Legacy.Store.Path("backups", a.Manifest.ID)
	if err = os.MkdirAll(base, 0700); err != nil {
		return "", err
	}
	dest, err := os.MkdirTemp(base, "volume-"+time.Now().UTC().Format("20060102T150405")+"-")
	if err != nil {
		return "", err
	}
	volume := a.Managed.Config.VolumeName()
	if err = s.checkStoppedVolume(ctx, a); err != nil {
		return "", err
	}
	if err = s.Legacy.BackupVolume(ctx, dest, volume); err != nil {
		return "", err
	}
	file := volume + ".tar.gz"
	digest, err := importer.FileDigest(ctx, filepath.Join(dest, file))
	if err != nil {
		return "", err
	}
	result, err := s.Legacy.VerifyVolumeArchive(ctx, dest, file)
	if err != nil {
		return "", err
	}
	receipt := BackupReceipt{ID: a.Manifest.ID, Digest: a.Digest, Commit: a.Managed.Commit, Image: a.Managed.Image, Volume: volume, Verified: true, ArchiveSHA256: digest, FilesSHA256: filesDigest(result), CreatedAt: time.Now().UTC()}
	if err = registry.WriteJSON(filepath.Join(dest, "receipt.json"), receipt, 0600); err != nil {
		return "", err
	}
	return dest, nil
}

func filesDigest(result []byte) string {
	digest := sha256.Sum256(result)
	return hex.EncodeToString(digest[:])
}

func (s Service) backupReceipt(id, dir string) (BackupReceipt, error) {
	var receipt BackupReceipt
	base := s.Legacy.Store.Path("backups", id)
	if filepath.Dir(filepath.Clean(dir)) != base || !backupNamePattern.MatchString(filepath.Base(dir)) {
		return receipt, errors.New("备份须位于该应用的受控备份目录")
	}
	real, err := filepath.EvalSymlinks(dir)
	if err != nil || real != dir {
		return receipt, errors.New("备份路径无效或包含链接")
	}
	file := filepath.Join(dir, "receipt.json")
	info, err := os.Lstat(file)
	if err != nil {
		return receipt, err
	}
	if !info.Mode().IsRegular() {
		return receipt, errors.New("备份收据必须为普通文件")
	}
	b, err := os.ReadFile(file)
	if err != nil {
		return receipt, err
	}
	if json.Unmarshal(b, &receipt) != nil || receipt.ID != id || !receipt.Verified || !manifests.ValidImage(receipt.Image, false) || len(receipt.ArchiveSHA256) != 64 || len(receipt.FilesSHA256) != 64 {
		return receipt, errors.New("备份收据无效")
	}
	return receipt, nil
}

func (s Service) VerifyBackup(ctx context.Context, id, dir string) error {
	a, err := s.Legacy.Store.Get(id)
	if err != nil {
		return err
	}
	if err = s.checkRecord(a); err != nil {
		return err
	}
	return s.verifyBackupFor(ctx, a, dir)
}

func (s Service) verifyBackupFor(ctx context.Context, a registry.Record, dir string) error {
	_, err := s.verifiedReceipt(ctx, a, dir)
	return err
}

func (s Service) verifiedReceipt(ctx context.Context, a registry.Record, dir string) (BackupReceipt, error) {
	r, err := s.backupReceipt(a.Manifest.ID, dir)
	if err != nil {
		return r, err
	}
	if a.Managed == nil || a.Manifest.Kind != "compose" || r.Volume != a.Managed.Config.VolumeName() {
		return r, errors.New("备份卷与应用不一致")
	}
	file := r.Volume + ".tar.gz"
	actual, err := importer.FileDigest(ctx, filepath.Join(dir, file))
	if err != nil {
		return r, err
	}
	if actual != r.ArchiveSHA256 {
		return r, errors.New("卷归档与收据摘要不符")
	}
	result, err := s.Legacy.VerifyVolumeArchive(ctx, dir, file)
	if err != nil {
		return r, err
	}
	if filesDigest(result) != r.FilesSHA256 {
		return r, errors.New("卷归档演练的文件清单与收据不符")
	}
	return r, nil
}

func (s Service) checkStoppedVolume(ctx context.Context, a registry.Record) error {
	if err := s.Legacy.Adapter.CheckManagedVolume(ctx, a); err != nil {
		return err
	}
	active, err := s.Legacy.Adapter.Docker.Run(ctx, "", "ps", "--quiet", "--filter", "volume="+a.Managed.Config.VolumeName())
	if err != nil {
		return err
	}
	if strings.TrimSpace(string(active)) != "" {
		return errors.New("持久卷仍有运行中的容器，请先停写")
	}
	return nil
}

func (s Service) restoreBackup(ctx context.Context, a registry.Record, dir string) error {
	r, err := s.verifiedReceipt(ctx, a, dir)
	if err != nil {
		return err
	}
	if err = s.checkStoppedVolume(ctx, a); err != nil {
		return err
	}
	file := r.Volume + ".tar.gz"
	actual, err := importer.FileDigest(ctx, filepath.Join(dir, file))
	if err != nil {
		return err
	}
	if actual != r.ArchiveSHA256 {
		return errors.New("恢复前归档已变更")
	}
	result, err := s.Legacy.RestoreVolume(ctx, dir, file, r.Volume)
	if err != nil {
		return err
	}
	if filesDigest(result) != r.FilesSHA256 {
		return errors.New("恢复后卷文件与备份清单不一致")
	}
	return nil
}

func (s Service) Restore(ctx context.Context, id, dir string, confirmed bool) error {
	if !confirmed {
		return errors.New("恢复会替换持久卷数据，需要二次确认")
	}
	global, err := registry.Lock(s.Legacy.Store.Path("state", "platform.lock"))
	if err != nil {
		return err
	}
	defer global()
	a, unlock, err := s.lockManaged(id)
	if err != nil {
		return err
	}
	defer unlock()
	if err = s.verifyBackupFor(ctx, a, dir); err != nil {
		return err
	}
	if _, err = s.backupLocked(ctx, a, false); err != nil {
		return err
	}
	if err = s.restoreBackup(ctx, a, dir); err != nil {
		return fmt.Errorf("恢复失败，应用保持停止，请检查安全备份及维护记录: %w", err)
	}
	if !a.Disabled {
		return s.Legacy.Adapter.Start(ctx, a)
	}
	return nil
}
