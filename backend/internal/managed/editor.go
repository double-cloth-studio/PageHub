package managed

import (
	"context"
	"errors"
	"os"

	"github.com/double-cloth-studio/PageHub/backend/internal/desired"
	"github.com/double-cloth-studio/PageHub/backend/internal/docker"
)

// 管理页面只能改已审核来源的公开资料和分支，不能提供工程配置或挂载。
type AppEdit struct {
	ID, Driver, Name, Description, Path, Branch, Startup string
}

type AppCandidate struct {
	Plan Plan
	base string
	data []byte
}

func (s Service) PreviewApp(ctx context.Context, edit AppEdit) (AppCandidate, error) {
	data, err := os.ReadFile(s.ConfigFile())
	if err != nil {
		return AppCandidate{}, err
	}
	config, err := desired.Decode(data)
	if err != nil {
		return AppCandidate{}, err
	}
	var app desired.App
	for _, a := range config.Apps {
		if a.ID == edit.ID {
			app = a
			break
		}
	}
	if app.ID == "" {
		return AppCandidate{}, errors.New("请先在主机配置中审核该应用的 Git 来源和部署参数")
	}
	if app.Deployment.Driver != edit.Driver {
		return AppCandidate{}, errors.New("不允许切换托管驱动")
	}
	app.Name, app.Description, app.Path, app.Enabled, app.Startup = edit.Name, edit.Description, edit.Path, true, edit.Startup
	refresh := edit.Branch != "" && app.Source.Branch != edit.Branch
	if edit.Branch != "" {
		app.Source.Branch = edit.Branch
	}
	candidate, updated, err := desired.EditApp(data, app)
	if err != nil {
		return AppCandidate{}, err
	}
	plan, err := s.plan(ctx, candidate, planOptions{target: app.ID, refresh: refresh})
	if err != nil {
		return AppCandidate{}, err
	}
	return AppCandidate{Plan: plan, base: desired.Digest(data), data: updated}, nil
}

func (c AppCandidate) Base() string { return c.base }

func (s Service) ApplyApp(ctx context.Context, candidate AppCandidate, approved string, terminal *docker.Terminal) error {
	s.terminal = terminal
	return s.apply(ctx, candidate.Plan, approved, "", &candidate)
}
