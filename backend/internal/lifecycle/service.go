package lifecycle

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/double-cloth-studio/PageHub/backend/internal/adapters"
	"github.com/double-cloth-studio/PageHub/backend/internal/gateway"
	"github.com/double-cloth-studio/PageHub/backend/internal/importer"
	"github.com/double-cloth-studio/PageHub/backend/internal/manifests"
	"github.com/double-cloth-studio/PageHub/backend/internal/registry"
)

type Service struct {
	Store   registry.Store
	Adapter adapters.Builtin
	Gateway gateway.Gateway
}

// 先验证 ID 再创建锁文件，锁内读取并核验实际操作的登记版本。
func (s Service) lockRecord(id string) (registry.Record, func(), error) {
	if !manifests.IDPattern.MatchString(id) {
		return registry.Record{}, nil, errors.New("应用 ID 无效")
	}
	unlock, err := registry.Lock(s.Store.Path("state", "locks", id+".lock"))
	if err != nil {
		return registry.Record{}, nil, err
	}
	a, err := s.Store.Get(id)
	if err == nil {
		err = s.Store.Validate(a)
	}
	if err != nil {
		unlock()
		return registry.Record{}, nil, err
	}
	return a, unlock, nil
}

func (s Service) Execute(ctx context.Context, p adapters.ExecutionPlan) (err error) {
	defer func() {
		if !manifests.IDPattern.MatchString(p.ID) {
			return
		}
		state := "succeeded"
		message := ""
		if err != nil {
			state = "error"
			message = err.Error()
		}
		if auditErr := registry.WriteJSON(s.Store.Path("state", "operations", fmt.Sprintf("%d.json", time.Now().UnixNano())), map[string]any{"id": p.ID, "action": p.Action, "state": state, "error": message, "at": time.Now().UTC()}, 0600); auditErr != nil {
			err = errors.Join(err, fmt.Errorf("运维记录写入失败，请核对实际服务状态: %w", auditErr))
		}
	}()
	if !validAction(p.Action) {
		return errors.New("动作不在白名单")
	}
	global, err := registry.Lock(s.Store.Path("state", "platform.lock"))
	if err != nil {
		return err
	}
	defer global()
	a, unlock, err := s.lockRecord(p.ID)
	if err != nil {
		return err
	}
	defer unlock()
	if p.Fingerprint != registry.Fingerprint(a) {
		return errors.New("执行计划已过期")
	}
	if !a.Allows(p.Action) {
		return errors.New("应用未授权此操作")
	}
	if a.Managed != nil && a.Manifest.Kind == "static" {
		return s.setRoute(ctx, a, p.Action == "stop")
	}
	wasRunning := false
	if a.Managed != nil {
		status := s.Adapter.Inspect(ctx, a)
		if status.State == "unknown" || status.State == "error" {
			return errors.New("无法确认托管容器状态，请核对镜像和数据卷")
		}
		wasRunning = status.Running
	}
	if p.Action == "stop" || p.Action == "restart" {
		if err = s.Adapter.Stop(ctx, a); err != nil {
			return err
		}
	}
	if p.Action == "start" || p.Action == "restart" {
		if err = s.Adapter.Start(ctx, a); err != nil {
			return err
		}
	}
	if a.Managed != nil {
		if err = s.setRoute(ctx, a, p.Action == "stop"); err != nil {
			recovery, cancel := context.WithTimeout(context.Background(), time.Minute)
			defer cancel()
			if wasRunning {
				return errors.Join(err, s.Adapter.Start(recovery, a))
			}
			return errors.Join(err, s.Adapter.Stop(recovery, a))
		}
	}
	return nil
}

func (s Service) setRoute(ctx context.Context, a registry.Record, disabled bool) (err error) {
	unlock, err := registry.Lock(s.Store.Path("state", "routes.lock"))
	if err != nil {
		return err
	}
	defer unlock()
	r, err := s.Store.Load()
	if err != nil {
		return err
	}
	if err = r.CheckRegistration(a, &a); err != nil {
		return fmt.Errorf("路由切换前登记复核失败: %w", err)
	}
	next := registry.Registry{SchemaVersion: r.SchemaVersion, Apps: append([]registry.Record{}, r.Apps...)}
	for i := range next.Apps {
		if next.Apps[i].Manifest.ID == a.Manifest.ID {
			next.Apps[i].Disabled = disabled
		}
	}
	if err = s.Gateway.Validate(ctx, next); err != nil {
		return err
	}
	defer func() {
		if err != nil {
			recovery, cancel := context.WithTimeout(context.Background(), time.Minute)
			defer cancel()
			err = errors.Join(err, s.Gateway.Commit(recovery, r), s.Store.Save(r))
		}
	}()
	if err = s.Gateway.Commit(ctx, next); err != nil {
		return err
	}
	return s.Store.Save(next)
}

func validAction(action string) bool {
	return action == "start" || action == "stop" || action == "restart"
}

func (s Service) Recover(ctx context.Context, force, check bool) error {
	r, err := s.Store.Load()
	if err != nil {
		return err
	}
	failures := []error{}
	for _, a := range r.Apps {
		if err = s.Store.Validate(a); err != nil {
			failures = append(failures, fmt.Errorf("%s: %w", a.Manifest.ID, err))
			continue
		}
		status := s.Adapter.Inspect(ctx, a)
		fmt.Printf("%s\t%s\t%s\n", a.Manifest.ID, a.Manifest.Startup, status.State)
		if check {
			if a.Manifest.Startup == "always" && !a.Disabled && status.State != "healthy" && a.Manifest.Visibility == "public" {
				failures = append(failures, fmt.Errorf("%s 尚未健康", a.Manifest.ID))
			}
			continue
		}
		if a.Manifest.Startup != "always" || a.Manifest.Kind == "static" || a.Disabled {
			continue
		}
		unlock, lockErr := registry.Lock(s.Store.Path("state", "locks", a.Manifest.ID+".lock"))
		if lockErr != nil {
			failures = append(failures, lockErr)
			continue
		}
		var operationErr error
		current, getErr := s.Store.Get(a.Manifest.ID)
		if getErr != nil || registry.Fingerprint(current) != registry.Fingerprint(a) {
			unlock()
			failures = append(failures, errors.New("恢复过程中登记版本发生变化，请重试"))
			continue
		}
		if force {
			operationErr = s.Adapter.Stop(ctx, a)
		}
		if operationErr == nil {
			operationErr = s.Adapter.Start(ctx, a)
		}
		if operationErr == nil && a.Manifest.Visibility == "public" {
			operationErr = (importer.Importer{Store: s.Store, Adapter: s.Adapter, Gateway: s.Gateway}).WaitHealthy(ctx, a)
		}
		unlock()
		if operationErr != nil {
			failures = append(failures, fmt.Errorf("%s: %w", a.Manifest.ID, operationErr))
		}
	}
	return errors.Join(failures...)
}

func (s Service) Remove(ctx context.Context, id string) error {
	return s.RemoveApproved(ctx, id, "")
}

func (s Service) RemoveApproved(ctx context.Context, id, fingerprint string) error {
	a, u, err := s.lockRecord(id)
	if err != nil {
		return err
	}
	defer u()
	if fingerprint != "" && fingerprint != registry.Fingerprint(a) {
		return errors.New("移除目标已变更")
	}
	if a.Managed != nil {
		return errors.New("应用已转为托管，请重新检查登记并使用托管卸载")
	}
	return s.RemoveLocked(ctx, a)
}

// RemoveLocked 由持有应用锁且已核验登记的调用方使用。托管卸载还需在同一锁内提交配置和清理产物。
func (s Service) RemoveLocked(ctx context.Context, a registry.Record) (err error) {
	g, err := registry.Lock(s.Store.Path("state", "routes.lock"))
	if err != nil {
		return err
	}
	defer g()
	r, err := s.Store.Load()
	if err != nil {
		return err
	}
	next := registry.Registry{SchemaVersion: 1, Apps: []registry.Record{}}
	found := false
	for _, entry := range r.Apps {
		if entry.Manifest.ID != a.Manifest.ID {
			next.Apps = append(next.Apps, entry)
			continue
		}
		if found || registry.Fingerprint(entry) != registry.Fingerprint(a) {
			return errors.New("移除期间应用登记已变更")
		}
		found = true
	}
	if !found {
		return errors.New("移除目标不存在")
	}
	if err = s.Gateway.Validate(ctx, next); err != nil {
		return err
	}
	defer func() {
		if err != nil {
			recovery, cancel := context.WithTimeout(context.Background(), time.Minute)
			defer cancel()
			err = errors.Join(err, s.Gateway.Commit(recovery, r), s.Store.Save(r))
		}
	}()
	if err = s.Gateway.Commit(ctx, next); err != nil {
		return err
	}
	if a.Manifest.OwnsContainers() {
		args := []string{"down", "--timeout", "30"}
		if a.Managed != nil {
			args = []string{"down"}
		}
		if _, err = s.Adapter.Docker.Compose(ctx, a, args...); err != nil {
			return err
		}
	}
	return s.Store.Save(next)
}

func (s Service) Rollback(ctx context.Context, id, receipt string) (err error) {
	a, u, err := s.lockRecord(id)
	if err != nil {
		return err
	}
	defer u()
	if a.Previous == nil {
		return errors.New("没有可回退的版本")
	}
	if a.Managed != nil {
		return errors.New("应用已转为托管，请重新检查登记并使用托管回滚")
	}
	if err = importer.CheckMaintenance(ctx, receipt, a); err != nil {
		return err
	}
	g, err := registry.Lock(s.Store.Path("state", "routes.lock"))
	if err != nil {
		return err
	}
	defer g()
	r, err := s.Store.Load()
	if err != nil {
		return err
	}
	oldRegistry := registry.Registry{SchemaVersion: r.SchemaVersion, Apps: append([]registry.Record{}, r.Apps...)}
	previous := *a.Previous
	if previous.Manifest.ID != id || previous.Project != a.Project || previous.Manifest.Kind != a.Manifest.Kind {
		return errors.New("历史版本与当前应用不匹配")
	}
	if err = r.CheckRegistration(previous, &a); err != nil {
		return err
	}
	if err = s.Store.Validate(previous); err != nil {
		return err
	}
	previous.UpdatedAt = time.Now().UTC()
	a.Previous = nil
	previous.Previous = &a
	for index := range r.Apps {
		if r.Apps[index].Manifest.ID == id {
			r.Apps[index] = previous
		}
	}
	if err = s.Gateway.Validate(ctx, r); err != nil {
		return err
	}
	changed, wasRunning := false, false
	defer func() {
		if err == nil {
			return
		}
		restoreCtx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		if changed {
			err = errors.Join(err, s.Adapter.Stop(restoreCtx, previous))
			if wasRunning {
				err = errors.Join(err, s.Adapter.Start(restoreCtx, a))
			}
		}
		err = errors.Join(err, s.Gateway.Commit(restoreCtx, oldRegistry), s.Store.Save(oldRegistry))
	}()
	if a.Manifest.OwnsContainers() {
		status := s.Adapter.Inspect(ctx, a)
		if status.State == "unknown" {
			return errors.New("无法确认原容器状态，未回滚应用版本")
		}
		wasRunning = status.Running
		changed = true
		if err = s.Adapter.Stop(ctx, a); err != nil {
			return err
		}
		if previous.Manifest.Startup == "always" {
			if err = s.Adapter.Start(ctx, previous); err != nil {
				return err
			}
		}
	}
	if err = s.Gateway.Commit(ctx, r); err != nil {
		return err
	}
	if previous.Manifest.Startup == "always" && previous.Manifest.Visibility == "public" {
		if err = (importer.Importer{Store: s.Store, Adapter: s.Adapter, Gateway: s.Gateway}).WaitHealthy(ctx, previous); err != nil {
			return err
		}
	}
	return s.Store.Save(r)
}

func (s Service) Doctor(ctx context.Context) error {
	if _, err := os.Stat(s.Store.Path("state", "install-state.json")); err != nil {
		return errors.New("安装状态缺失，请先执行 install.sh")
	}
	if _, err := s.Adapter.Docker.Run(ctx, "", "info"); err != nil {
		return err
	}
	return s.Recover(ctx, false, true)
}
