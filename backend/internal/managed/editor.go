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
	Create                                               bool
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
	if !edit.Create && app.ID == "" {
		return AppCandidate{}, errors.New("未找到托管条目")
	}
	if app.ID != "" && app.Deployment.Driver != edit.Driver {
		return AppCandidate{}, errors.New("不允许切换托管驱动")
	}
	if app.ID == "" {
		app.ID = edit.ID
		app.Source = desired.Source{Type: "git", Branch: config.Update.DefaultBranch}
		app.Deployment = desired.Deployment{Driver: edit.Driver, RouteMode: "strip_prefix"}
		switch edit.Driver {
		case "managed-static":
			app.Source.Repository = desired.StaticRepository
			app.Source.SparsePaths = []string{"dist/Whalgebra.html"}
			app.Deployment.Publish = desired.Publish{SourceFile: "dist/Whalgebra.html", TargetFile: "index.html"}
			app.Persistence.Kind = "none"
		case "managed-compose":
			app.Source.Repository = desired.DiaryRepository
			app.Deployment.Project = edit.ID
			app.Deployment.IngressAlias = edit.ID
			app.Deployment.ComposeFiles = []string{"compose.yaml", "compose.build.yaml", "compose.portal.yaml"}
			app.Deployment.Service = "app"
			app.Deployment.UpstreamPort = 9000
			app.Settings = map[string]string{"TRAVEL_WRITE_MODE": "local"}
			app.Persistence = desired.Persistence{Kind: "compose-volume", Volume: "runtime", BackupDriver: "travel-diary-native", RetainOnUninstall: true}
		default:
			return AppCandidate{}, errors.New("未知托管驱动")
		}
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
	s.fromManager = true
	s.terminal = terminal
	return s.apply(ctx, candidate.Plan, approved, "", &candidate)
}
