package managed

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/double-cloth-studio/PageHub/backend/internal/desired"
	"github.com/double-cloth-studio/PageHub/backend/internal/manifests"
	"github.com/double-cloth-studio/PageHub/backend/internal/registry"
)

type adoption struct {
	ID    string `json:"Id"`
	Image string `json:"Image"`
	State struct {
		Status string `json:"Status"`
	} `json:"State"`
	Config struct {
		Env         []string          `json:"Env"`
		Cmd         []string          `json:"Cmd"`
		Entrypoint  []string          `json:"Entrypoint"`
		WorkingDir  string            `json:"WorkingDir"`
		User        string            `json:"User"`
		Labels      map[string]string `json:"Labels"`
		StopTimeout *int              `json:"StopTimeout"`
		Healthcheck *struct {
			Test                                          []string
			Retries                                       int
			Interval, Timeout, StartPeriod, StartInterval time.Duration
		} `json:"Healthcheck"`
	} `json:"Config"`
	HostConfig struct {
		Privileged     bool     `json:"Privileged"`
		NetworkMode    string   `json:"NetworkMode"`
		PidMode        string   `json:"PidMode"`
		IpcMode        string   `json:"IpcMode"`
		CapAdd         []string `json:"CapAdd"`
		CapDrop        []string `json:"CapDrop"`
		SecurityOpt    []string `json:"SecurityOpt"`
		Init           *bool    `json:"Init"`
		ReadonlyRootfs bool     `json:"ReadonlyRootfs"`
		LogConfig      struct {
			Type   string
			Config map[string]string
		} `json:"LogConfig"`
		Devices        []any          `json:"Devices"`
		DeviceRequests []any          `json:"DeviceRequests"`
		PortBindings   map[string]any `json:"PortBindings"`
		RestartPolicy  struct {
			Name string `json:"Name"`
		} `json:"RestartPolicy"`
	} `json:"HostConfig"`
	Mounts []struct {
		Type        string `json:"Type"`
		Name        string `json:"Name"`
		Destination string `json:"Destination"`
		RW          bool   `json:"RW"`
	} `json:"Mounts"`
	NetworkSettings struct {
		Networks map[string]struct {
			Aliases []string `json:"Aliases"`
		} `json:"Networks"`
	} `json:"NetworkSettings"`
}

func (s Service) inspectAdoption(ctx context.Context, app desired.App) (*adoption, error) {
	out, err := s.Legacy.Adapter.Docker.Run(ctx, "", "ps", "--all", "--filter", "label=com.docker.compose.project="+project(app), "--format", "{{.ID}}")
	if err != nil {
		return nil, err
	}
	ids := strings.Fields(string(out))
	if len(ids) == 0 {
		return nil, nil
	}
	if len(ids) != 1 {
		return nil, errors.New("接管要求原工程只有一个服务容器")
	}
	out, err = s.Legacy.Adapter.Docker.Run(ctx, "", "inspect", ids[0])
	if err != nil {
		return nil, err
	}
	var entries []adoption
	if err = json.Unmarshal(out, &entries); err != nil || len(entries) != 1 {
		return nil, errors.New("无法核对原容器")
	}
	a := entries[0]
	switch a.State.Status {
	case "running", "exited", "created":
	default:
		return nil, fmt.Errorf("当前容器状态为 %s，请在服务运行或停止后接管", a.State.Status)
	}
	if !manifests.ValidImage(a.Image, false) || a.Config.Labels["com.docker.compose.project"] != project(app) || a.Config.Labels["com.docker.compose.service"] != app.Deployment.Service {
		return nil, errors.New("原项目或服务标签不匹配")
	}
	h := a.HostConfig
	for _, option := range h.SecurityOpt {
		if option != "no-new-privileges" && option != "no-new-privileges:true" && option != "no-new-privileges=true" {
			return nil, errors.New("原容器的 security_opt 超出托管适配器支持范围")
		}
	}
	if h.LogConfig.Type != "" && h.LogConfig.Type != "json-file" && h.LogConfig.Type != "local" && h.LogConfig.Type != "none" {
		return nil, errors.New("原容器未使用本机日志驱动")
	}
	if h.Privileged || h.NetworkMode == "host" || h.PidMode != "" || h.IpcMode == "host" || len(h.PortBindings) > 0 || len(h.CapAdd) > 0 || len(h.Devices) > 0 || len(h.DeviceRequests) > 0 {
		return nil, errors.New("现有容器权限超出接管白名单")
	}
	if len(a.Mounts) != 1 || a.Mounts[0].Type != "volume" || a.Mounts[0].Name != app.VolumeName() || a.Mounts[0].Destination != app.Persistence.Mount || !a.Mounts[0].RW {
		return nil, errors.New("原持久卷名或挂载不匹配，禁止创建空卷替代")
	}
	return &a, nil
}

func (s Service) approvedAdoption(ctx context.Context, app desired.App, change Change, adopt bool) (*adoption, error) {
	existing, err := s.inspectAdoption(ctx, app)
	if err != nil {
		return nil, err
	}
	if existing == nil && change.Action == "install" && change.AdoptionSHA256 == "" {
		return nil, nil
	}
	if existing == nil || !adopt || change.Action != "adopt" || desired.Digest(existing) != change.AdoptionSHA256 {
		return nil, errors.New("原项目在审批后发生变化，请重新生成接管计划")
	}
	return existing, nil
}

func (s Service) captureAdoption(app desired.App, origin string, existing adoption) (registry.Record, error) {
	digest := desired.Digest(existing)
	dir := s.Legacy.Store.Path("apps", app.ID, "releases", digest)
	m := manifests.Manifest{SchemaVersion: 1, ID: app.ID, Name: app.Name, Description: app.Description, IconPath: app.IconPath, Version: "adopted", Kind: "compose", Path: app.Path, Startup: app.Startup, Visibility: "public", RouteMode: app.Deployment.RouteMode, Source: manifests.Source{ComposeFile: "pagehub.runtime.json", WebService: app.Deployment.Service, ContainerPort: app.Deployment.UpstreamPort}, Health: manifests.Health{Path: app.HealthPath(), TimeoutSeconds: 5, IntervalSeconds: 15}}
	m.Backup.Mode = "external"
	m.Lifecycle.Allow = []string{"start", "stop", "restart"}
	networks := map[string]any{}
	serviceNetworks := map[string]any{}
	for name, network := range existing.NetworkSettings.Networks {
		networks[name] = map[string]any{"external": true, "name": name}
		serviceNetworks[name] = map[string]any{"aliases": network.Aliases}
	}
	web := map[string]any{"image": existing.Image, "environment": existing.Config.Env, "command": existing.Config.Cmd, "entrypoint": existing.Config.Entrypoint, "working_dir": existing.Config.WorkingDir, "user": existing.Config.User, "restart": existing.HostConfig.RestartPolicy.Name, "volumes": []any{map[string]any{"type": "volume", "source": app.Persistence.Volume, "target": app.Persistence.Mount}}, "networks": serviceNetworks}
	h := existing.HostConfig
	if h.Init != nil {
		web["init"] = *h.Init
	}
	if h.ReadonlyRootfs {
		web["read_only"] = true
	}
	if len(h.CapDrop) != 0 {
		web["cap_drop"] = h.CapDrop
	}
	if len(h.SecurityOpt) != 0 {
		web["security_opt"] = h.SecurityOpt
	}
	if h.LogConfig.Type != "" {
		web["logging"] = map[string]any{"driver": h.LogConfig.Type, "options": h.LogConfig.Config}
	}
	if timeout := existing.Config.StopTimeout; timeout != nil {
		web["stop_grace_period"] = fmt.Sprintf("%ds", *timeout)
	}
	if check := existing.Config.Healthcheck; check != nil {
		health := map[string]any{"test": check.Test}
		if check.Retries > 0 {
			health["retries"] = check.Retries
		}
		for key, value := range map[string]time.Duration{"interval": check.Interval, "timeout": check.Timeout, "start_period": check.StartPeriod, "start_interval": check.StartInterval} {
			if value > 0 {
				health[key] = value.String()
			}
		}
		web["healthcheck"] = health
	}
	runtime := map[string]any{"services": map[string]any{app.Deployment.Service: web}, "networks": networks, "volumes": map[string]any{app.Persistence.Volume: map[string]any{"external": true, "name": app.VolumeName()}}}
	a := registry.Record{Manifest: m, Digest: digest, Directory: dir, Project: project(app), Adopted: true, Disabled: existing.State.Status != "running", UpdatedAt: time.Now().UTC(), Managed: &registry.Managed{Config: app, Origin: origin, SourceUnknown: true, Image: existing.Image, ConfigSHA256: desired.Digest(existing), RuntimeSHA256: desired.Digest(runtime)}}
	if _, err := os.Stat(dir); err == nil {
		return a, s.Legacy.Store.Validate(a)
	}
	if err := registry.WriteJSON(filepath.Join(dir, "app.yaml"), m, 0644); err != nil {
		return a, err
	}
	if err := registry.WriteJSON(filepath.Join(dir, "pagehub.runtime.json"), runtime, 0600); err != nil {
		return a, err
	}
	if err := registry.WriteJSON(filepath.Join(dir, "managed.json"), a, 0600); err != nil {
		return a, err
	}
	return a, s.Legacy.Store.Validate(a)
}
