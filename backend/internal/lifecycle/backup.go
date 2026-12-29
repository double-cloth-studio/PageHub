package lifecycle

import (
	"archive/zip"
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

func backupStatic(ctx context.Context, content, destination string) (string, error) {
	file, err := os.OpenFile(destination, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return "", err
	}
	h := sha256.New()
	writer := zip.NewWriter(io.MultiWriter(file, h))
	err = filepath.WalkDir(content, func(path string, entry os.DirEntry, walkErr error) error {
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
		if entry.IsDir() {
			// 非空目录可由子项重建，避免显式目录项挤占归档文件数限额。
			children, err := os.ReadDir(path)
			if err != nil || len(children) != 0 {
				return err
			}
			_, err = writer.Create(filepath.ToSlash(rel) + "/")
			return err
		}
		if !entry.Type().IsRegular() {
			return errors.New("备份目录含特殊文件")
		}
		output, err := writer.Create(filepath.ToSlash(rel))
		if err != nil {
			return err
		}
		input, err := os.Open(path)
		if err != nil {
			return err
		}
		defer input.Close()
		_, err = io.Copy(output, input)
		return err
	})
	if err = errors.Join(err, writer.Close(), file.Close()); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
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
		_, err = s.Adapter.Docker.Run(ctx, "", "run", "--rm", "--pull", "never", "--network", "none", "--mount", "type=volume,src="+volume+",dst=/data,readonly", "--mount", "type=bind,src="+dest+",dst=/backup", "--entrypoint", "tar", s.Gateway.Image, "-C", "/data", "-czf", "/backup/"+volume+".tar.gz", ".")
		if err != nil {
			return nil, err
		}
	}
	return volumes, nil
}
