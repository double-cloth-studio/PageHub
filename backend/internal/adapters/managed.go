package adapters

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/double-cloth-studio/PageHub/backend/internal/registry"
)

func (b Builtin) CheckManagedVolume(ctx context.Context, a registry.Record) error {
	cfg := a.Managed.Config
	out, err := b.Docker.Run(ctx, "", "volume", "inspect", cfg.VolumeName())
	if err != nil {
		return errors.New("托管持久卷缺失，拒绝创建空卷替代，请检查备份恢复")
	}
	var volumes []struct {
		Driver  string
		Name    string
		Options map[string]string
		Labels  map[string]string
	}
	if json.Unmarshal(out, &volumes) != nil || len(volumes) != 1 {
		return errors.New("无法确认托管卷归属")
	}
	v := volumes[0]
	if v.Driver != "local" || len(v.Options) != 0 || v.Name != cfg.VolumeName() || v.Labels["com.docker.compose.project"] != a.Project || v.Labels["com.docker.compose.volume"] != cfg.Persistence.Volume {
		return errors.New("数据卷归属或存储驱动与登记不一致")
	}
	return nil
}

// PrepareManagedContainer 在切换镜像前确认原卷仍存在，停用的版本只创建容器。
func (b Builtin) PrepareManagedContainer(ctx context.Context, a registry.Record, start bool) error {
	if err := b.CheckManagedVolume(ctx, a); err != nil {
		return err
	}
	args := []string{"create", "--no-build", "--pull", "never", a.Manifest.Source.WebService}
	if start {
		args = []string{"up", "-d", "--no-build", "--pull", "never"}
	}
	_, err := b.Docker.Compose(ctx, a, args...)
	return err
}

func (b Builtin) inspectManaged(ctx context.Context, a registry.Record, status Status, items []map[string]any) Status {
	if len(items) != 1 {
		return Status{ID: a.Manifest.ID, State: "error", Message: "托管项目的实际服务数量与登记不一致", Running: status.Running}
	}
	id, ok := items[0]["ID"].(string)
	if !ok || id == "" {
		status.State = "unknown"
		status.Message = "无法识别实际容器 ID"
		return status
	}
	out, err := b.Docker.Run(ctx, "", "inspect", id)
	if err != nil {
		status.State = "unknown"
		status.Message = "无法核对实际容器镜像与挂载"
		return status
	}
	var containers []struct {
		Image  string `json:"Image"`
		Mounts []struct {
			Type        string `json:"Type"`
			Name        string `json:"Name"`
			Destination string `json:"Destination"`
			RW          bool   `json:"RW"`
		} `json:"Mounts"`
		HostConfig struct {
			Privileged   bool           `json:"Privileged"`
			PortBindings map[string]any `json:"PortBindings"`
			CapAdd       []string       `json:"CapAdd"`
			Devices      []any          `json:"Devices"`
			NetworkMode  string         `json:"NetworkMode"`
		} `json:"HostConfig"`
	}
	if json.Unmarshal(out, &containers) != nil || len(containers) != 1 {
		status.State = "unknown"
		return status
	}
	c := containers[0]
	status.Image = c.Image
	cfg, err := a.FrozenConfig()
	if err != nil || c.Image != a.Managed.Image || len(c.Mounts) != 1 || c.Mounts[0].Type != "volume" || c.Mounts[0].Name != a.Managed.Config.VolumeName() || c.Mounts[0].Destination != cfg.Persistence.Mount || !c.Mounts[0].RW || c.HostConfig.Privileged || c.HostConfig.NetworkMode == "host" || len(c.HostConfig.PortBindings) > 0 || len(c.HostConfig.CapAdd) > 0 || len(c.HostConfig.Devices) > 0 {
		status.State = "error"
		status.Message = "实际容器镜像、权限或数据卷与托管登记不一致"
	}
	return status
}
