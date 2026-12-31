package lifecycle

import (
	"archive/zip"
	"compress/flate"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/double-cloth-studio/PageHub/backend/internal/docker"
	"github.com/double-cloth-studio/PageHub/backend/internal/importer"
	"github.com/double-cloth-studio/PageHub/backend/internal/registry"
)

func (s Service) Backup(ctx context.Context, id string) (string, error) {
	a, unlock, err := s.lockRecord(id)
	if err != nil {
		return "", err
	}
	defer unlock()
	return s.backupLocked(ctx, a, false)
}

func (s Service) backupLocked(ctx context.Context, a registry.Record, requireStopped bool) (string, error) {
	if a.Manifest.Backup.Mode == "none" {
		return "", errors.New("该应用声明 backup.mode=none")
	}
	if a.Manifest.Kind != "static" && a.Manifest.Backup.Mode != "volume" {
		return "", errors.New("该应用需要外部业务备份，请使用应用自身的备份工具")
	}
	id := a.Manifest.ID
	base := s.Store.Path("backups", id)
	if err := os.MkdirAll(base, 0700); err != nil {
		return "", err
	}
	dest := filepath.Join(base, time.Now().UTC().Format("20060102T150405.000000000Z"))
	if err := os.Mkdir(dest, 0700); err != nil {
		return "", err
	}
	checksums := map[string]string{}
	if a.Manifest.Kind == "static" {
		digest, err := backupStatic(ctx, a.ContentDirectory(), filepath.Join(dest, "bundle.zip"))
		if err != nil {
			return "", err
		}
		checksums["bundle.zip"] = digest
	} else {
		volumes, err := s.backupVolumes(ctx, a, dest, requireStopped)
		if err != nil {
			return "", err
		}
		// 导出完成即可恢复服务，文件摘要计算不占用停机时间。
		for _, v := range volumes {
			name := v + ".tar.gz"
			checksums[name], err = importer.FileDigest(ctx, filepath.Join(dest, name))
			if err != nil {
				return "", err
			}
		}
	}
	err := registry.WriteJSON(filepath.Join(dest, "receipt.json"), map[string]any{"id": id, "digest": a.Digest, "created_at": time.Now().UTC(), "files": checksums, "mode": a.Manifest.Backup.Mode, "restore_verified": false}, 0600)
	return dest, err
}

func backupStatic(ctx context.Context, content, destination string) (digest string, err error) {
	file, err := os.OpenFile(destination, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return "", err
	}
	defer func() { err = errors.Join(err, file.Close()) }()
	h := sha256.New()
	var limited map[string]bool
	for {
		retry, err := writeStaticZip(ctx, content, io.MultiWriter(file, h), limited)
		if err != nil {
			return "", err
		}
		if len(retry) == 0 {
			break
		}
		if limited != nil {
			return "", errors.New("静态备份超过恢复压缩比限制")
		}
		// 在应用锁内仅重试一次，改用纯 Huffman 编码限制高重复文件的压缩比。
		limited = retry
		if _, err = file.Seek(0, io.SeekStart); err != nil {
			return "", err
		}
		if err = file.Truncate(0); err != nil {
			return "", err
		}
		h.Reset()
	}
	info, err := file.Stat()
	if err != nil {
		return "", err
	}
	if info.Size() > importer.MaxArchive {
		return "", errors.New("静态备份超过恢复包大小限制")
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func writeStaticZip(ctx context.Context, content string, dest io.Writer, limited map[string]bool) (map[string]bool, error) {
	writer := zip.NewWriter(dest)
	var headers []*zip.FileHeader
	remaining := int64(importer.MaxExpanded)
	err := filepath.WalkDir(content, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if path == content {
			return nil
		}
		rel, err := filepath.Rel(content, path)
		if err != nil {
			return err
		}
		if strings.HasPrefix(rel, "pagehub.") {
			return nil
		}
		header := &zip.FileHeader{Name: filepath.ToSlash(rel), Method: zip.Deflate}
		if entry.IsDir() {
			// 非空目录可由子项重建，避免显式目录项挤占归档文件数限额。
			children, err := os.ReadDir(path)
			if err != nil || len(children) != 0 {
				return err
			}
			header.Name += "/"
		} else if !entry.Type().IsRegular() {
			return errors.New("备份目录含特殊文件")
		}
		if len(headers) >= importer.MaxFiles {
			return errors.New("静态备份超过恢复包文件数限制")
		}
		headers = append(headers, header)
		if limited[header.Name] {
			writer.RegisterCompressor(zip.Deflate, func(w io.Writer) (io.WriteCloser, error) {
				return flate.NewWriter(w, flate.HuffmanOnly)
			})
			defer writer.RegisterCompressor(zip.Deflate, nil)
		}
		output, err := writer.CreateHeader(header)
		if err != nil || entry.IsDir() {
			return err
		}
		input, err := os.Open(path)
		if err != nil {
			return err
		}
		n, copyErr := io.Copy(output, io.LimitReader(input, remaining+1))
		if err := errors.Join(copyErr, input.Close()); err != nil {
			return err
		}
		remaining -= n
		if remaining < 0 {
			return errors.New("静态备份超过恢复包展开大小限制")
		}
		return ctx.Err()
	})
	if err = errors.Join(err, writer.Close()); err != nil {
		return nil, err
	}
	retry := make(map[string]bool)
	for _, header := range headers {
		if header.UncompressedSize64 > max(header.CompressedSize64, 1)*importer.MaxCompressionRatio {
			retry[header.Name] = true
		}
	}
	return retry, nil
}

var volumePattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]*$`)

func (s Service) projectVolumes(ctx context.Context, a registry.Record) ([]string, error) {
	out, err := s.Adapter.Docker.Run(ctx, "", "volume", "ls", "--filter", "label=com.docker.compose.project="+a.Project, "--format", "{{.Name}}")
	if err != nil {
		return nil, err
	}
	volumes := strings.Fields(string(out))
	if len(volumes) == 0 {
		return nil, errors.New("未发现持久卷")
	}
	for _, volume := range volumes {
		if !volumePattern.MatchString(volume) {
			return nil, errors.New("卷名无效")
		}
	}
	return volumes, nil
}

func (s Service) runningServices(ctx context.Context, a registry.Record) ([]string, error) {
	states, err := s.Adapter.Docker.Compose(ctx, a, "ps", "--all", "--format", "json")
	if err != nil {
		return nil, err
	}
	containers, err := docker.DecodeObjects(states)
	if err != nil {
		return nil, err
	}
	return parseRunningServices(containers)
}

func parseRunningServices(containers []map[string]any) ([]string, error) {
	var running []string
	for _, container := range containers {
		switch container["State"] {
		case "running", "restarting":
			name, ok := container["Service"].(string)
			if !ok || name == "" {
				return nil, errors.New("无法识别原运行服务，拒绝备份")
			}
			running = append(running, name)
		case "created", "exited", "dead":
			// 已停止的服务在备份后仍应保持停止。
		default:
			return nil, errors.New("容器已暂停、正在移除或状态未知，请先确认服务状态")
		}
	}
	return running, nil
}

func (s Service) backupVolumes(ctx context.Context, a registry.Record, dest string, requireStopped bool) (volumes []string, err error) {
	volumes, err = s.projectVolumes(ctx, a)
	if err != nil {
		return nil, err
	}
	running, err := s.runningServices(ctx, a)
	if err != nil {
		return nil, err
	}
	if len(running) != 0 {
		if requireStopped {
			return nil, errors.New("请先停止应用后执行正式恢复")
		}
		// stop 可能只停掉部分服务，即使报错也尝试恢复原先运行的服务。
		defer func() {
			restoreCtx, cancel := context.WithTimeout(context.Background(), time.Minute)
			defer cancel()
			_, restoreErr := s.Adapter.Docker.Compose(restoreCtx, a, append([]string{"start"}, running...)...)
			if restoreErr != nil {
				err = errors.Join(err, fmt.Errorf("备份后恢复原运行服务失败: %w", restoreErr))
			}
		}()
		if err = s.Adapter.Stop(ctx, a); err != nil {
			return nil, err
		}
	}
	for _, volume := range volumes {
		err = s.BackupVolume(ctx, dest, volume)
		if err != nil {
			return nil, err
		}
	}
	return volumes, nil
}

func (s Service) BackupVolume(ctx context.Context, dest, volume string) error {
	if !volumePattern.MatchString(volume) {
		return errors.New("卷名无效")
	}
	_, err := s.Adapter.Docker.Run(ctx, "", "run", "--rm", "--pull", "never", "--network", "none", "--mount", "type=volume,src="+volume+",dst=/data,readonly,volume-nocopy", "--mount", "type=bind,src="+dest+",dst=/backup", "--entrypoint", "tar", s.Gateway.Image, "-C", "/data", "-czf", "/backup/"+volume+".tar.gz", ".")
	return err
}
