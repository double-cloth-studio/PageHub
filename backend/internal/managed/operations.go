package managed

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"syscall"
)

func (s Service) Operations() ([]map[string]any, error) {
	dir := s.Legacy.Store.Path("state", "operations")
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return []map[string]any{}, nil
	}
	if err != nil {
		return nil, err
	}
	files := []os.FileInfo{}
	for _, entry := range entries {
		if entry.Type().IsRegular() && strings.HasSuffix(entry.Name(), ".json") {
			info, err := entry.Info()
			if err != nil {
				return nil, err
			}
			files = append(files, info)
		}
	}
	sort.Slice(files, func(i, j int) bool { return files[i].ModTime().After(files[j].ModTime()) })
	result := []map[string]any{}
	for _, file := range files[:min(200, len(files))] {
		item, err := readOperation(dir, file.Name())
		if err != nil {
			return nil, err
		}
		if item == nil {
			continue
		}
		result = append(result, item)
	}
	return result, nil
}

func readOperation(dir, name string) (map[string]any, error) {
	b, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		return nil, err
	}
	var record map[string]any
	if json.Unmarshal(b, &record) != nil || record["action"] == nil || record["state"] == nil || record["at"] == nil {
		return nil, nil
	}
	if record["state"] == "running" {
		pid, _ := record["pid"].(float64)
		boot, _ := record["boot_id"].(string)
		if operationInterrupted(int(pid), boot) {
			record["state"] = "error"
			record["error"] = "部署进程已中断，请核对实际状态与备份"
		}
	}
	item := map[string]any{"id": strings.TrimSuffix(name, ".json"), "app_id": record["id"], "created_at": record["at"]}
	for _, key := range []string{"action", "state", "error", "actor", "changes", "completed", "components", "commit", "backup_receipt"} {
		if value, ok := record[key]; ok {
			item[key] = value
		}
	}
	if item["app_id"] == nil {
		item["app_id"] = "self"
	}
	if record["action"] == "update-self" {
		item["app_id"] = "self"
	}

	return item, nil
}

type OperationBatch struct {
	Jobs    []map[string]any `json:"jobs"`
	Next    string           `json:"next"`
	Partial bool             `json:"partial"`
}

// 游标仅用于比较目录项，从不作为文件名。每批保留充足的响应空间给 JSON 包装字段。
func (s Service) OperationPage(ctx context.Context, after string) (OperationBatch, error) {
	batch := OperationBatch{Jobs: []map[string]any{}}
	dir := s.Legacy.Store.Path("state", "operations")
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return batch, nil
	}
	if err != nil {
		return batch, err
	}
	size := 0
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return batch, err
		}
		name := entry.Name()
		if name <= after || !strings.HasSuffix(name, ".json") {
			continue
		}
		if !entry.Type().IsRegular() {
			batch.Partial = true
			continue
		}
		item, err := readOperation(dir, name)
		if err != nil || item == nil {
			batch.Partial = true
			continue
		}
		b, err := json.Marshal(item)
		if err != nil || len(b) > 900<<10 {
			batch.Partial = true
			continue
		}
		if len(batch.Jobs) >= 256 || size+len(b) > 900<<10 {
			batch.Next = after
			return batch, nil
		}
		batch.Jobs = append(batch.Jobs, item)
		size += len(b) + 1
		after = name
	}
	return batch, nil
}

func operationInterrupted(pid int, bootID string) bool {
	if runtime.GOOS != "linux" || pid <= 0 {
		return false
	}
	boot, _ := os.ReadFile("/proc/sys/kernel/random/boot_id")
	process, err := os.FindProcess(pid)
	if err != nil {
		return true
	}
	defer process.Release()
	return process.Signal(syscall.Signal(0)) != nil || bootID != strings.TrimSpace(string(boot))
}

func (s Service) auditComponents() ([]map[string]any, error) {
	r, err := s.Legacy.Store.Load()
	if err != nil {
		return nil, err
	}
	components := []map[string]any{}
	for _, a := range r.Apps {
		if a.Managed != nil {
			components = append(components, map[string]any{"id": a.Manifest.ID, "commit": a.Managed.Commit, "image": a.Managed.Image, "asset_sha256": a.Managed.AssetSHA256, "digest": a.Digest, "backup_receipt": a.BackupReceipt, "disabled": a.Disabled})
		}
	}
	return components, nil
}
