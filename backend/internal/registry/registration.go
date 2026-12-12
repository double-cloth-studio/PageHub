package registry

import (
	"errors"

	"github.com/double-cloth-studio/PageHub/backend/internal/manifests"
)

// CheckRegistration 在持有路由锁后复核候选版本，防止回滚或导入占用他人的路径和工程。
func (r Registry) CheckRegistration(candidate Record, old *Record) error {
	if candidate.Manifest.OwnsContainers() && !manifests.ValidProject(candidate.Project) {
		return errors.New("应用 Compose 工程名无效或已被平台保留")
	}
	found := false
	for _, entry := range r.Apps {
		if entry.Manifest.ID == candidate.Manifest.ID {
			if found || old == nil || Fingerprint(entry) != Fingerprint(*old) {
				return errors.New("登记版本已变更")
			}
			found = true
			continue
		}
		if entry.Project == candidate.Project {
			return errors.New("该 Compose 工程已被其他应用登记")
		}
		if manifests.Conflict(candidate.Manifest, entry.Manifest) {
			return errors.New("路径已被其他导入占用")
		}
	}
	if old != nil && !found {
		return errors.New("更新目标已被移除")
	}
	return nil
}
