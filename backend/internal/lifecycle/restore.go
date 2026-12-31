package lifecycle

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path"
	"path/filepath"
	"reflect"
	"strings"
	"time"

	"github.com/double-cloth-studio/PageHub/backend/internal/importer"
	"github.com/double-cloth-studio/PageHub/backend/internal/manifests"
	"github.com/double-cloth-studio/PageHub/backend/internal/registry"
)

// VerifyBackup 在隔离目录或卷中实际解包，并保留文件校验清单。
func (s Service) VerifyBackup(ctx context.Context, id, directory string) error {
	a, err := s.Store.Get(id)
	if err != nil {
		return err
	}
	if err = s.Store.Validate(a); err != nil {
		return err
	}
	directory, err = filepath.Abs(directory)
	if err != nil {
		return err
	}
	receipt, err := importer.ReadBackup(ctx, directory, a)
	if err != nil {
		return err
	}
	_, err = s.verifyBackup(ctx, a, directory, receipt)
	return err
}

type fileChecksums map[string][sha256.Size]byte

func (s Service) verifyBackup(ctx context.Context, a registry.Record, directory string, receipt importer.BackupReceipt) (fileChecksums, error) {
	checksums := fileChecksums{}
	if a.Manifest.Kind == "static" {
		stage, err := os.MkdirTemp("", "pagehub-verify-")
		if err != nil {
			return nil, err
		}
		defer os.RemoveAll(stage)
		if err = s.extractStatic(ctx, a, directory, stage, receipt.Files["bundle.zip"]); err != nil {
			return nil, err
		}
	} else {
		for file := range receipt.Files {
			result, err := s.VerifyVolumeArchive(ctx, directory, file)
			if err != nil {
				return nil, err
			}
			if err := registry.AtomicWrite(filepath.Join(directory, file+".verified-files"), result, 0600); err != nil {
				return nil, err
			}
			checksums[file] = sha256.Sum256(result)
		}
	}
	return checksums, registry.WriteJSON(filepath.Join(directory, "verification.json"), map[string]any{"id": receipt.ID, "digest": receipt.Digest, "files": receipt.Files, "restore_verified": true, "verified_at": time.Now().UTC()}, 0600)
}

// VerifyVolumeArchive 在独立临时卷解包，返回按路径排序的文件摘要清单。
func (s Service) VerifyVolumeArchive(ctx context.Context, directory, file string) ([]byte, error) {
	if !volumePattern.MatchString(file) || !strings.HasSuffix(file, ".tar.gz") {
		return nil, errors.New("卷归档文件名无效")
	}
	if err := validateVolumeArchive(ctx, filepath.Join(directory, file)); err != nil {
		return nil, err
	}
	out, err := s.Adapter.Docker.Run(ctx, "", "volume", "create")
	if err != nil {
		return nil, err
	}
	volume := strings.TrimSpace(string(out))
	if !volumePattern.MatchString(volume) {
		return nil, errors.New("无法识别临时卷")
	}
	result, restoreErr := s.RestoreVolume(ctx, directory, file, volume)
	cleanupCtx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	_, cleanupErr := s.Adapter.Docker.Run(cleanupCtx, "", "volume", "rm", volume)
	return result, errors.Join(restoreErr, cleanupErr)
}

func (s Service) extractStatic(ctx context.Context, a registry.Record, directory, stage, expected string) error {
	digest, err := importer.Extract(ctx, filepath.Join(directory, "bundle.zip"), stage)
	if err != nil {
		return err
	}
	if digest != expected {
		return errors.New("静态备份在校验后已变更")
	}
	data, err := os.ReadFile(filepath.Join(stage, "app.yaml"))
	if err != nil {
		return err
	}
	m, err := manifests.Decode(data, s.Adapter.DevImages)
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(m, a.Manifest) {
		return errors.New("静态备份中的应用清单与登记版本不匹配")
	}
	return s.Adapter.Validate(ctx, registry.Record{Manifest: m, Directory: stage})
}

func validateVolumeArchive(ctx context.Context, file string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	f, err := os.Open(file)
	if err != nil {
		return err
	}
	defer f.Close()
	stop := context.AfterFunc(ctx, func() { _ = f.Close() })
	defer stop()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			// TAR 结束标记早于 gzip 校验尾，继续读完合法填充才可确认归档完整。
			tail, err := io.ReadAll(io.LimitReader(gz, (1<<20)+1))
			if err != nil {
				return err
			}
			if len(tail) > 1<<20 || len(bytes.Trim(tail, "\x00")) != 0 {
				return errors.New("卷归档尾部无效")
			}
			return nil
		}
		if err != nil {
			return err
		}
		name := path.Clean(h.Name)
		if path.IsAbs(name) || name == ".." || strings.HasPrefix(name, "../") || strings.Contains(name, "\\") || (h.Typeflag != tar.TypeReg && h.Typeflag != tar.TypeDir) {
			return errors.New("卷归档含越界路径、链接或特殊文件")
		}
	}
}

// 清理或读取任意文件失败都必须中止，否则两份不完整的清单也可能通过比对。
// 空卷无需执行 rm 或 sha256sum。
const restoreVolumeScript = `
set -o pipefail
cd "$1"
find . -mindepth 1 -maxdepth 1 -print0 | xargs -0 -r rm -rf
tar -xzf "$2"
find . -type f -print0 | xargs -0 -r sha256sum | LC_ALL=C sort
`

func (s Service) RestoreVolume(ctx context.Context, directory, file, volume string) ([]byte, error) {
	return s.Adapter.Docker.Run(ctx, "", "run", "--rm", "--pull", "never", "--network", "none",
		"--mount", "type=volume,src="+volume+",dst=/data,volume-nocopy",
		"--mount", "type=bind,src="+directory+",dst=/backup,readonly",
		"--entrypoint", "sh", s.Gateway.Image, "-ec", restoreVolumeScript, "restore", "/data", "/backup/"+file)
}

func (s Service) Restore(ctx context.Context, id, directory string, dry bool) (err error) {
	directory, err = filepath.Abs(directory)
	if err != nil {
		return err
	}
	a, unlock, err := s.lockRecord(id)
	if err != nil {
		return err
	}
	defer unlock()
	receipt, err := importer.ReadBackup(ctx, directory, a)
	if err != nil {
		return err
	}
	if !dry && a.Manifest.Kind != "static" {
		if err = s.checkRestoreTarget(ctx, a, receipt); err != nil {
			return err
		}
	}
	checksums, err := s.verifyBackup(ctx, a, directory, receipt)
	if err != nil || dry {
		return err
	}
	safety, err := s.backupLocked(ctx, a, true)
	if err != nil {
		return err
	}
	defer func() {
		state := "succeeded"
		if err != nil {
			state = "failed"
		}
		err = errors.Join(err, registry.WriteJSON(s.Store.Path("state", "restores", fmt.Sprintf("%d.json", time.Now().UnixNano())), map[string]any{"id": id, "backup": directory, "safety_backup": safety, "state": state, "at": time.Now().UTC()}, 0600))
	}()
	if a.Manifest.Kind == "static" {
		if err = s.VerifyBackup(ctx, id, safety); err != nil {
			return fmt.Errorf("安全备份不可恢复，保留当前静态内容: %w", err)
		}
		return s.restoreStatic(ctx, a, directory, receipt.Files["bundle.zip"])
	}
	// 如果当前卷含不支持恢复的链接或特殊文件，不能用这份安全备份兜底。
	for file := range receipt.Files {
		if err = validateVolumeArchive(ctx, filepath.Join(safety, file)); err != nil {
			return fmt.Errorf("安全备份不可恢复，保留当前卷: %w", err)
		}
	}
	// 安全备份可能耗时较长，覆盖数据前再次核对输入、卷集合和运行状态。
	current, err := importer.ReadBackup(ctx, directory, a)
	if err != nil {
		return err
	}
	if !maps.Equal(current.Files, receipt.Files) {
		return errors.New("卷备份在演练后已变更")
	}
	if err = s.checkRestoreTarget(ctx, a, receipt); err != nil {
		return err
	}
	for file := range receipt.Files {
		result, restoreErr := s.RestoreVolume(ctx, directory, file, strings.TrimSuffix(file, ".tar.gz"))
		if restoreErr != nil {
			return restoreErr
		}
		if sha256.Sum256(result) != checksums[file] {
			return errors.New("恢复后文件校验不一致，应用保持停止，请使用安全备份恢复")
		}
	}
	return nil
}

func (s Service) checkRestoreTarget(ctx context.Context, a registry.Record, receipt importer.BackupReceipt) error {
	running, err := s.runningServices(ctx, a)
	if err != nil {
		return err
	}
	if len(running) != 0 {
		return errors.New("请先停止应用后执行正式恢复")
	}
	volumes, err := s.projectVolumes(ctx, a)
	if err != nil {
		return err
	}
	return checkVolumeSet(volumes, receipt.Files)
}

func checkVolumeSet(volumes []string, files map[string]string) error {
	if len(volumes) == 0 || len(volumes) != len(files) {
		return errors.New("备份未完整覆盖当前工程卷")
	}
	for _, v := range volumes {
		if _, ok := files[v+".tar.gz"]; !ok {
			return errors.New("备份与当前工程卷不匹配")
		}
	}
	return nil
}

func (s Service) restoreStatic(ctx context.Context, a registry.Record, directory, expected string) (err error) {
	parent := s.Store.Path("apps", a.Manifest.ID, "restores")
	if err = os.MkdirAll(parent, 0755); err != nil {
		return err
	}
	stage, err := os.MkdirTemp(parent, "restore-")
	if err != nil {
		return err
	}
	// 失败目录保留用于诊断，避免网关回退失败时删除仍可能在使用的文件。
	if err = os.Chmod(stage, 0755); err != nil {
		return err
	}
	if err = s.extractStatic(ctx, a, directory, stage, expected); err != nil {
		return err
	}
	next := a
	next.StaticRestore = filepath.Base(stage)
	next.UpdatedAt = time.Now().UTC()
	if err = s.Store.Validate(next); err != nil {
		return err
	}
	unlock, err := registry.Lock(s.Store.Path("state", "routes.lock"))
	if err != nil {
		return err
	}
	defer unlock()
	r, err := s.Store.Load()
	if err != nil {
		return err
	}
	old := registry.Registry{SchemaVersion: r.SchemaVersion, Apps: append([]registry.Record{}, r.Apps...)}
	found := false
	for index, entry := range r.Apps {
		if entry.Manifest.ID == a.Manifest.ID {
			if registry.Fingerprint(entry) != registry.Fingerprint(a) {
				return errors.New("恢复过程中登记版本发生变化")
			}
			r.Apps[index] = next
			found = true
		}
	}
	if !found {
		return errors.New("恢复目标已被移除")
	}
	if err = s.Gateway.Validate(ctx, r); err != nil {
		return err
	}
	defer func() {
		if err != nil {
			recoveryCtx, cancel := context.WithTimeout(context.Background(), time.Minute)
			defer cancel()
			err = errors.Join(err, s.Gateway.Commit(recoveryCtx, old), s.Store.Save(old))
		}
	}()
	if err = s.Gateway.Commit(ctx, r); err != nil {
		return err
	}
	return s.Store.Save(r)
}
