package managed

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/double-cloth-studio/PageHub/backend/internal/desired"
	"github.com/double-cloth-studio/PageHub/backend/internal/importer"
	"github.com/double-cloth-studio/PageHub/backend/internal/manifests"
	"github.com/double-cloth-studio/PageHub/backend/internal/registry"
)

func (s Service) Apply(ctx context.Context, p Plan, approved string) error {
	return s.apply(ctx, p, approved, "", nil)
}

func (s Service) apply(ctx context.Context, p Plan, approved, currentPlatform string, candidate *AppCandidate) (err error) {
	if approved == "" || approved != p.SHA256 {
		return errors.New("执行需要与计划精确匹配的 --approved-plan 摘要")
	}
	check := p
	check.SHA256 = ""
	if desired.Digest(check) != p.SHA256 {
		return errors.New("计划摘要不匹配")
	}
	unlock, err := registry.Lock(s.Legacy.Store.Path("state", "platform.lock"))
	if err != nil {
		return err
	}
	defer unlock()
	if currentPlatform != "" {
		if err = s.checkSelfCurrent(currentPlatform); err != nil {
			return err
		}
	}
	// 配置及登记在审批后发生变化时，禁止执行旧计划。
	configFile := s.ConfigFile()
	configData, err := os.ReadFile(configFile)
	if err != nil {
		return err
	}
	if candidate != nil {
		if desired.Digest(configData) != candidate.base {
			return errors.New("托管配置已变更，请重新核对")
		}
		configData = candidate.data
	}
	currentConfig, err := desired.Decode(configData)
	if err != nil {
		return err
	}
	if desired.Digest(currentConfig) != desired.Digest(p.Config) {
		return errors.New("配置已变更，请重新生成计划")
	}
	apps, err := s.verifyChanges(ctx, p)
	if err != nil {
		return err
	}
	completed := []string{}
	operationFile := s.Legacy.Store.Path("state", "operations", fmt.Sprintf("apply-%d.json", time.Now().UnixNano()))
	actor := "root"
	if s.ExpectedFingerprint != "" || candidate != nil {
		actor = "admin"
	}
	boot, _ := os.ReadFile("/proc/sys/kernel/random/boot_id")
	operation := map[string]any{"action": "apply", "state": "running", "plan_sha256": p.SHA256, "changes": p.Changes, "completed": completed, "actor": actor, "pid": os.Getpid(), "boot_id": strings.TrimSpace(string(boot)), "at": time.Now().UTC()}
	if err = registry.WriteJSON(operationFile, operation, 0600); err != nil {
		return err
	}
	defer func() {
		state := "succeeded"
		message := ""
		if err != nil {
			state = "error"
			message = err.Error()
		}
		operation["state"] = state
		operation["error"] = message
		operation["completed"] = completed
		components, loadErr := s.auditComponents()
		operation["components"] = components
		auditErr := registry.WriteJSON(operationFile, operation, 0600)
		err = errors.Join(err, loadErr, auditErr)
	}()
	if candidate != nil {
		// 切换发行版本后若快照或正式文件提交失败，保留已审核候选用于恢复。
		evidence := operationFile + ".yaml"
		if err = registry.AtomicWrite(evidence, configData, 0600); err != nil {
			return err
		}
		defer func() {
			if err == nil {
				_ = os.Remove(evidence)
			}
		}()
	}
	for i, change := range p.Changes {
		if change.Action == "noop" {
			continue
		}
		if err = s.applyApp(ctx, apps[i], p.Config.Platform.PublicOrigin, change, p.Adopt); err != nil {
			return fmt.Errorf("%s 失败，已完成 %v，后续组件未执行: %w", change.ID, completed, err)
		}
		completed = append(completed, change.ID)
		operation["completed"] = completed
		if err = registry.WriteJSON(operationFile, operation, 0600); err != nil {
			return err
		}
	}
	if candidate != nil {
		current, readErr := os.ReadFile(configFile)
		if readErr != nil || desired.Digest(current) != candidate.base {
			return errors.New("正式配置已变更，已保留候选文件")
		}
	}
	if err = s.SaveConfig(p.Config); err != nil {
		return err
	}
	if err = s.WriteVersions(ctx); err != nil {
		return err
	}
	if err = s.retain(p.Config.Update.RetainReleases); err != nil {
		return err
	}
	// 持锁提交已核对的候选文件，避免部署期间编辑源文件使未审批配置进入正式路径。
	if candidate != nil && configFile != s.Legacy.Store.Path("config", "pagehub.yaml") {
		return registry.AtomicWrite(configFile, configData, 0600)
	}
	if canonical := os.Getenv("PAGEHUB_CONFIG_FILE"); canonical != "" && canonical != configFile {
		return registry.AtomicWrite(canonical, configData, 0600)
	}
	return nil
}

// 审批后只复核本地状态和接管对象，不重新解析已经冻结的远程分支。
func (s Service) verifyChanges(ctx context.Context, p Plan) ([]desired.App, error) {
	current, err := s.localChanges(p.Config, p.Adopt)
	if err != nil {
		return nil, err
	}
	if len(current) != len(p.Changes) {
		return nil, errors.New("计划与配置的应用数量不符")
	}
	indices := make(map[string]int, len(current))
	for i, change := range current {
		indices[change.ID] = i
	}
	apps := make([]desired.App, len(current))
	for i, change := range p.Changes {
		index, ok := indices[change.ID]
		if !ok || change.Fingerprint != current[index].Fingerprint || change.ConfigSHA256 != current[index].ConfigSHA256 {
			return nil, errors.New("登记状态已变更，请重新生成计划")
		}
		delete(indices, change.ID)
		apps[i] = p.Config.Apps[index]
		if change.Action != "noop" && current[index].needsAdoptionCheck() {
			if _, err = s.approvedAdoption(ctx, apps[i], change, p.Adopt); err != nil {
				return nil, err
			}
		}
	}
	return apps, nil
}

func (s Service) applyApp(ctx context.Context, app desired.App, origin string, change Change, adopt bool) error {
	unlock, err := registry.Lock(s.Legacy.Store.Path("state", "locks", app.ID+".lock"))
	if err != nil {
		return err
	}
	defer unlock()
	old, err := loadRecord(s.Legacy.Store, app.ID)
	if err != nil {
		return err
	}
	if (old == nil && change.Fingerprint != "") || (old != nil && registry.Fingerprint(*old) != change.Fingerprint) {
		return errors.New("应用计划已过期")
	}
	if change.Action == "disable" {
		if old == nil {
			return nil
		}
		candidate := *old
		candidate.Disabled = true
		return s.switchRelease(ctx, candidate, old, old)
	}
	// 接管时用于恢复的容器基线可能尚未登记，路由锁内仍需核对原登记。
	registered := old
	if (old == nil || old.Managed == nil) && app.Deployment.Driver == "managed-compose" {
		existing, err := s.approvedAdoption(ctx, app, change, adopt)
		if err != nil {
			return err
		}
		if existing != nil {
			baseline, err := s.captureAdoption(app, origin, *existing)
			if err != nil {
				return err
			}
			old = &baseline
		}
	}
	candidate, err := s.prepare(ctx, app, origin, change.TargetCommit)
	if err != nil {
		return err
	}
	candidate.UpdatedAt = time.Now().UTC()
	candidate.Disabled = !app.Enabled
	if app.Startup == "manual" {
		candidate.Disabled = old == nil || old.Disabled
	}
	if old != nil && candidate.Digest != old.Digest {
		previous := *old
		previous.Previous = nil
		candidate.Previous = &previous
	}
	if old != nil && candidate.Digest == old.Digest {
		candidate.Previous = old.Previous
		candidate.StaticRestore = old.StaticRestore
	}
	if candidate.Manifest.Kind == "compose" {
		if app.Settings["TRAVEL_WRITE_MODE"] == "remote" {
			request, err := http.NewRequestWithContext(ctx, "GET", origin+"/healthz", nil)
			if err != nil {
				return err
			}
			client := http.Client{Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
			response, err := client.Do(request)
			if err != nil {
				return errors.New("启用远程写入前 HTTPS 入口须通过证书验证")
			}
			response.Body.Close()
			if response.StatusCode != http.StatusOK {
				return errors.New("公开 HTTPS 网关健康检查未通过")
			}
		}
		if old == nil {
			if err = s.initialize(ctx, candidate); err != nil {
				return err
			}
		} else {
			if candidate.BackupReceipt, err = s.backupLocked(ctx, *old, false); err != nil {
				return fmt.Errorf("升级前原生备份失败，未切换日记版本: %w", err)
			}
		}
	}
	if err = s.switchRelease(ctx, candidate, old, registered); err != nil && candidate.BackupReceipt != "" {
		return fmt.Errorf("%w；升级前已验证备份 %s", err, candidate.BackupReceipt)
	}
	return err
}

func (s Service) switchRelease(ctx context.Context, candidate registry.Record, old, registered *registry.Record) (err error) {
	// 升级备份后旧服务已停写。取路由锁、读取登记或校验候选路由失败时仍需恢复它。
	switching := false
	defer func() {
		if err == nil || switching || old == nil || old.Disabled || old.Manifest.Kind != "compose" || candidate.BackupReceipt == "" {
			return
		}
		recovery, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Minute)
		defer cancel()
		err = errors.Join(err, s.Legacy.Adapter.Start(recovery, *old))
	}()
	unlock, err := registry.Lock(s.Legacy.Store.Path("state", "routes.lock"))
	if err != nil {
		return err
	}
	defer unlock()
	r, err := s.Legacy.Store.Load()
	if err != nil {
		return err
	}
	if err = r.CheckRegistration(candidate, registered); err != nil {
		return err
	}
	next := registry.Registry{SchemaVersion: 1, Apps: []registry.Record{}}
	for _, entry := range r.Apps {
		if entry.Manifest.ID == candidate.Manifest.ID {
			continue
		}
		next.Apps = append(next.Apps, entry)
	}
	next.Apps = append(next.Apps, candidate)
	if err = s.Legacy.Gateway.Validate(ctx, next); err != nil {
		return err
	}
	switching = true
	defer func() {
		if err == nil {
			return
		}
		recovery, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
		defer cancel()
		if candidate.Manifest.Kind == "compose" {
			stopErr := s.Legacy.Adapter.Stop(recovery, candidate)
			if old != nil && old.Managed != nil && candidate.Managed.Image != old.Managed.Image {
				restoreErr := stopErr
				if restoreErr == nil {
					restoreErr = s.verifyBackupFor(recovery, *old, candidate.BackupReceipt)
				}
				if restoreErr == nil {
					restoreErr = s.native(recovery, *old, candidate.BackupReceipt, "restore", "/var/lib/travel-diary", "/backups/data", fmt.Sprintf("/backups/pre-recovery-%d", time.Now().UnixNano()), "--confirm")
				}
				if restoreErr != nil {
					for i := range r.Apps {
						if r.Apps[i].Manifest.ID == old.Manifest.ID {
							r.Apps[i].Disabled = true
						}
					}
					err = errors.Join(err, stopErr, restoreErr, errors.New("自动数据恢复失败，应用保持维护状态，请核对备份后恢复"))
					old = nil
				}
			}
			if old != nil && !old.Disabled {
				err = errors.Join(err, stopErr, s.Legacy.Adapter.Start(recovery, *old))
			} else if old != nil && old.Managed != nil && old.Digest != candidate.Digest && stopErr == nil {
				err = errors.Join(err, s.Legacy.Adapter.PrepareManagedContainer(recovery, *old, false))
			} else {
				err = errors.Join(err, stopErr)
			}
		}
		err = errors.Join(err, s.Legacy.Gateway.Commit(recovery, r), s.Legacy.Store.Save(r))
	}()
	if candidate.Manifest.Kind == "compose" {
		if candidate.Disabled {
			err = s.Legacy.Adapter.Stop(ctx, candidate)
			if err == nil && old != nil && old.Digest != candidate.Digest {
				err = s.Legacy.Adapter.PrepareManagedContainer(ctx, candidate, false)
			}
		} else {
			err = s.Legacy.Adapter.Start(ctx, candidate)
		}
		if err != nil {
			return err
		}
	}
	if err = s.Legacy.Gateway.Commit(ctx, next); err != nil {
		return err
	}
	if !candidate.Disabled {
		if err = (importer.Importer{Store: s.Legacy.Store, Adapter: s.Legacy.Adapter, Gateway: s.Legacy.Gateway}).WaitHealthy(ctx, candidate); err != nil {
			return err
		}
	}
	return s.Legacy.Store.Save(next)
}

// lockManaged 在平台锁内获取应用锁。锁文件名仅来自合法 ID，登记和审批指纹均在锁内复核。
func (s Service) lockManaged(id string) (registry.Record, func(), error) {
	if !manifests.IDPattern.MatchString(id) {
		return registry.Record{}, nil, errors.New("应用 ID 无效")
	}
	unlock, err := registry.Lock(s.Legacy.Store.Path("state", "locks", id+".lock"))
	if err != nil {
		return registry.Record{}, nil, err
	}
	a, err := s.Legacy.Store.Get(id)
	if err == nil {
		err = s.checkRecord(a)
	}
	if err == nil && a.Managed == nil {
		err = errors.New("目标应用已不再托管，请重新核对登记")
	}
	if err != nil {
		unlock()
		return registry.Record{}, nil, err
	}
	return a, unlock, nil
}

func (s Service) Rollback(ctx context.Context, id string) error {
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
	if a.Previous == nil {
		return errors.New("没有可回退的托管版本")
	}
	previous := *a.Previous
	if previous.Manifest.ID != id || previous.Project != a.Project || previous.Manifest.Kind != a.Manifest.Kind || (a.Manifest.Kind == "compose" && previous.Managed == nil) {
		return errors.New("历史版本与当前托管应用不匹配")
	}
	if err = s.Legacy.Store.Validate(previous); err != nil {
		return err
	}
	if a.Manifest.Kind == "compose" {
		if previous.BackupReceipt, err = s.backupLocked(ctx, a, false); err != nil {
			return err
		}
	}
	a.Previous = nil
	previous.Previous = &a
	previous.Disabled = a.Disabled
	return s.switchRelease(ctx, previous, &a, &a)
}

func (s Service) Uninstall(ctx context.Context, id string) error {
	return s.uninstall(ctx, id, nil)
}

type purgeRequest struct {
	backup string
	volume string
}

func (s Service) Purge(ctx context.Context, id, backup, confirmation string) error {
	return s.uninstall(ctx, id, &purgeRequest{backup: backup, volume: confirmation})
}

func (s Service) uninstall(ctx context.Context, id string, purge *purgeRequest) error {
	u, err := registry.Lock(s.Legacy.Store.Path("state", "platform.lock"))
	if err != nil {
		return err
	}
	defer u()
	// 包导入只需要应用锁。配置提交、失败恢复与最终清理结束前都不能释放它。
	a, unlock, err := s.lockManaged(id)
	if err != nil {
		return err
	}
	defer unlock()
	if purge != nil {
		if a.Manifest.Kind != "compose" || purge.volume != a.Project+"_runtime" {
			return errors.New("确认的卷名与应用不一致")
		}
		if err = s.verifyBackupFor(ctx, a, purge.backup); err != nil {
			return err
		}
	}
	// 配置保留禁用条目，再次 apply 不会重新安装已卸载应用。
	data, err := os.ReadFile(s.ConfigFile())
	if err != nil {
		return err
	}
	original, disabled, err := desired.DisableApp(data, id)
	if err != nil {
		return err
	}
	c, err := desired.Decode(disabled)
	if err != nil {
		return err
	}
	if err = s.Legacy.RemoveLocked(ctx, a); err != nil {
		return err
	}
	if err = s.SaveConfig(c); err != nil {
		return errors.Join(err, s.switchRelease(ctx, a, nil, nil))
	}
	if err = registry.AtomicWrite(s.ConfigFile(), disabled, 0600); err != nil {
		return errors.Join(err, s.SaveConfig(original), s.switchRelease(ctx, a, nil, nil))
	}
	if a.Manifest.Kind == "static" {
		return os.RemoveAll(s.Legacy.Store.Path("apps", id, "releases"))
	}
	if purge != nil {
		_, err = s.Legacy.Adapter.Docker.Run(ctx, "", "volume", "rm", purge.volume)
		return err
	}
	return nil
}
