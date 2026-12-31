package managed

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sort"

	"github.com/double-cloth-studio/PageHub/backend/internal/desired"
	"github.com/double-cloth-studio/PageHub/backend/internal/docker"
	"github.com/double-cloth-studio/PageHub/backend/internal/lifecycle"
	"github.com/double-cloth-studio/PageHub/backend/internal/manifests"
	"github.com/double-cloth-studio/PageHub/backend/internal/registry"
)

type Service struct {
	Legacy              lifecycle.Service
	ExpectedFingerprint string
	ConfigPath          string
	terminal            *docker.Terminal
}

func (s Service) checkRecord(a registry.Record) error {
	if s.ExpectedFingerprint != "" && registry.Fingerprint(a) != s.ExpectedFingerprint {
		return errors.New("执行计划已过期")
	}
	return s.Legacy.Store.Validate(a)
}

type Change struct {
	ID             string `json:"id"`
	Action         string `json:"action"`
	CurrentCommit  string `json:"current_commit,omitempty"`
	TargetCommit   string `json:"target_commit,omitempty"`
	ConfigSHA256   string `json:"config_sha256"`
	Project        string `json:"project,omitempty"`
	Volume         string `json:"volume,omitempty"`
	Path           string `json:"path"`
	Fingerprint    string `json:"fingerprint,omitempty"`
	AdoptionSHA256 string `json:"adoption_sha256,omitempty"`
	CurrentImage   string `json:"current_image,omitempty"`
}

type Plan struct {
	Config  desired.Config `json:"config"`
	Changes []Change       `json:"changes"`
	Adopt   bool           `json:"adopt"`
	SHA256  string         `json:"sha256"`
}

func configDigest(a desired.App, origin string) string {
	return desired.Digest(struct {
		App    desired.App
		Origin string
	}{a, origin})
}

func (s Service) Plan(ctx context.Context, c desired.Config, adopt bool, refresh bool) (Plan, error) {
	return s.plan(ctx, c, planOptions{adopt: adopt, refresh: refresh})
}

func (s Service) TargetPlan(ctx context.Context, c desired.Config, id string) (Plan, error) {
	if id == "" || id == "self" {
		return Plan{}, errors.New("需要指定应用 ID")
	}
	return s.plan(ctx, c, planOptions{target: id, refresh: true})
}

type planOptions struct {
	adopt   bool
	refresh bool
	target  string
}

func (s Service) plan(ctx context.Context, c desired.Config, opts planOptions) (Plan, error) {
	p := Plan{Config: c, Adopt: opts.adopt}
	changes, err := s.localChanges(c, opts.adopt)
	if err != nil {
		return p, err
	}
	found := opts.target == "" || opts.target == "self"
	type ref struct{ repository, branch string }
	// 同一计划中每个分支只冻结一次，避免多次查询期间分支移动。
	commits := make(map[ref]string)
	for i, app := range c.Apps {
		change := &changes[i]
		if opts.target != "" && app.ID != opts.target {
			change.Action = "noop"
			continue
		}
		found = true
		if !app.Enabled {
			continue
		}
		if change.needsAdoptionCheck() {
			existing, err := s.inspectAdoption(ctx, app)
			if err != nil {
				return p, err
			}
			if existing == nil && change.Action == "adopt" {
				return p, errors.New("接管目标不存在，请先核对原工程和数据卷")
			}
			if existing != nil {
				if !opts.adopt {
					return p, errors.New("发现现有 Compose 项目，必须用 --adopt 审核原镜像和实际数据卷")
				}
				change.AdoptionSHA256 = desired.Digest(existing)
				change.CurrentImage = existing.Image
				change.Action = "adopt"
			}
		}
		if change.CurrentCommit != "" && !opts.refresh {
			continue
		}
		key := ref{app.Source.Repository, app.Source.Branch}
		if _, ok := commits[key]; !ok {
			commits[key], err = remoteCommit(ctx, key.repository, key.branch)
			if err != nil {
				return p, fmt.Errorf("%s: %w", app.ID, err)
			}
		}
		change.TargetCommit = commits[key]
		if change.CurrentCommit != "" && change.CurrentCommit != change.TargetCommit {
			change.Action = "update"
		}
	}
	if !found {
		return p, errors.New("更新目标未出现在配置中")
	}
	p.Changes = changes
	sort.SliceStable(p.Changes, func(i, j int) bool { return p.Changes[i].Project == "" && p.Changes[j].Project != "" })
	p.SHA256 = desired.Digest(p)
	return p, nil
}

func (c Change) needsAdoptionCheck() bool {
	return c.Project != "" && (c.Action == "install" || c.Action == "adopt")
}

// 所有目标先核对完整配置与登记。返回顺序与配置一致，不访问 Docker 或远程仓库。
func (s Service) localChanges(c desired.Config, adopt bool) ([]Change, error) {
	if err := c.Validate(); err != nil {
		return nil, err
	}
	if err := s.checkPlatformConfig(c); err != nil {
		return nil, err
	}
	r, err := s.Legacy.Store.Load()
	if err != nil {
		return nil, err
	}
	seen := make(map[string]bool, len(c.Apps))
	changes := make([]Change, len(c.Apps))
	for i, a := range c.Apps {
		seen[a.ID] = true
		expectedProject := project(a)
		change := Change{ID: a.ID, Action: "install", ConfigSHA256: configDigest(a, c.Platform.PublicOrigin), Project: a.Deployment.Project, Path: a.Path}
		if !a.Enabled {
			change.Action = "noop"
		}
		if a.Deployment.Driver == "managed-compose" {
			change.Volume = a.VolumeName()
		}
		for _, old := range r.Apps {
			// 禁用项只协调自身已托管的部署，不接管或停用其他已有项目。
			if !a.Enabled && (old.Manifest.ID != a.ID || old.Managed == nil) {
				continue
			}
			if old.Manifest.ID != a.ID {
				if manifests.Conflict(old.Manifest, manifests.Manifest{ID: a.ID, Path: a.Path}) || old.Project == expectedProject {
					return nil, fmt.Errorf("%s 与现有登记路径或项目冲突", a.ID)
				}
				continue
			}
			change.Fingerprint = registry.Fingerprint(old)
			if err = s.Legacy.Store.Validate(old); err != nil {
				return nil, fmt.Errorf("%s 当前登记或发行文件校验失败: %w", a.ID, err)
			}
			if old.Managed == nil {
				if !adopt || old.Project != expectedProject || "managed-"+old.Manifest.Kind != a.Deployment.Driver {
					return nil, fmt.Errorf("%s 需要 --adopt 并保持原驱动和项目名", a.ID)
				}
				change.Action = "adopt"
				continue
			}
			frozen, err := old.FrozenConfig()
			if err != nil {
				return nil, err
			}
			if frozen.Deployment.Driver != a.Deployment.Driver || old.Project != expectedProject || frozen.Source.Repository != a.Source.Repository || frozen.Deployment.Service != a.Deployment.Service || frozen.Persistence != a.Persistence {
				return nil, errors.New("驱动、项目名、服务、持久卷或仓库变更需要独立迁移")
			}
			change.CurrentCommit = old.Managed.Commit
			change.TargetCommit = change.CurrentCommit
			change.Action = "noop"
			if !a.Enabled {
				if !old.Disabled {
					change.Action = "disable"
				}
			} else if change.ConfigSHA256 != old.Managed.ConfigSHA256 || (a.Startup == "always" && old.Disabled) {
				change.Action = "configure"
			}
		}
		changes[i] = change
	}
	for _, old := range r.Apps {
		if old.Managed != nil && !seen[old.Manifest.ID] {
			return nil, fmt.Errorf("配置缺少已托管应用 %s，请保留条目并设置 enabled: false，或显式卸载", old.Manifest.ID)
		}
	}
	return changes, nil
}

func project(a desired.App) string {
	if a.Deployment.Driver == "managed-compose" {
		return a.Deployment.Project
	}
	return "pagehub-" + a.ID
}

func (s Service) Config() (desired.Config, error) {
	return desired.Load(s.ConfigFile())
}

func (s Service) ConfigFile() string {
	if s.ConfigPath != "" {
		return s.ConfigPath
	}
	if file := os.Getenv("PAGEHUB_CONFIG_FILE"); file != "" {
		return file
	}
	return s.Legacy.Store.Path("config", "pagehub.yaml")
}

func (s Service) IsManaged(id string) bool {
	a, err := s.Legacy.Store.Get(id)
	return err == nil && a.Managed != nil
}

func (s Service) SaveConfig(c desired.Config) error {
	if err := registry.WriteJSON(s.Legacy.Store.Path("config", "pagehub.yaml"), c, 0600); err != nil {
		return err
	}
	return registry.AtomicWrite(s.Legacy.Store.Path("state", "desired-config.sha256"), []byte(desired.Digest(c)+"\n"), 0600)
}

func loadRecord(s registry.Store, id string) (*registry.Record, error) {
	a, err := s.Get(id)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if err = s.Validate(a); err != nil {
		return nil, err
	}
	return &a, nil
}
