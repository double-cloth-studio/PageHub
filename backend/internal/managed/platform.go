package managed

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/double-cloth-studio/PageHub/backend/internal/desired"
	"github.com/double-cloth-studio/PageHub/backend/internal/registry"
)

type SelfRequest struct {
	Stage         string    `json:"stage,omitempty"`
	ID            string    `json:"id"`
	Commit        string    `json:"commit"`
	CurrentSHA256 string    `json:"current_sha256"`
	ConfigSHA256  string    `json:"config_sha256"`
	RequestedAt   time.Time `json:"requested_at"`
}

func (s Service) checkSelfCurrent(approved string) error {
	// 单独绑定当前平台版本，避免 --all 中已成功的应用变更使平台审批失效。
	if approved != desired.Digest(s.SourceVersion()) {
		return errors.New("平台当前版本已变化，请重新生成计划")
	}
	return nil
}

func (s Service) checkSelfRequest(c desired.Config, request SelfRequest) error {
	if request.ConfigSHA256 != desired.Digest(c) || !commitPattern.MatchString(request.Commit) {
		return errors.New("平台更新配置已变化或请求无效")
	}
	return s.checkSelfCurrent(request.CurrentSHA256)
}

func (s Service) ScheduleSelf(ctx context.Context, request SelfRequest) (SelfRequest, error) {
	u, err := registry.Lock(s.Legacy.Store.Path("state", "self-request.lock"))
	if err != nil {
		return request, err
	}
	defer u()
	unit := "pagehub-updater.service"
	state, err := exec.CommandContext(ctx, "systemctl", "show", "--property=ActiveState", "--value", unit).Output()
	if err != nil {
		return request, errors.New("独立 updater 服务未安装或 systemd 不可用")
	}
	if value := strings.TrimSpace(string(state)); value != "inactive" && value != "failed" {
		return request, errors.New("平台更新正在执行")
	}
	request.RequestedAt = time.Now().UTC()
	request.ID = fmt.Sprint(request.RequestedAt.UnixNano())
	if err = s.publishSelf(request); err != nil {
		return request, err
	}
	cmd := exec.CommandContext(ctx, "systemctl", "start", "--no-block", unit)
	if err = cmd.Run(); err != nil {
		return request, errors.New("无法启动独立 systemd updater，请检查本机服务日志")
	}
	return request, nil
}

func (s Service) publishSelf(request SelfRequest) error {
	// 请求落盘后释放平台锁，独立 updater 启动时会重新获取并复核。
	unlock, err := registry.Lock(s.Legacy.Store.Path("state", "platform.lock"))
	if err != nil {
		return err
	}
	defer unlock()
	// --config 的候选文件已在 apply 中提交，updater 只读取正式配置。
	s.ConfigPath = ""
	c, err := s.Config()
	if err != nil {
		return err
	}
	if _, err = s.verifySelf(c, request); err != nil {
		return err
	}
	return registry.WriteJSON(s.Legacy.Store.Path("state", "self-request.json"), request, 0600)
}

// 旧任务或旧收据可以只记录请求号，两端都提供版本时必须一致。
func ConfirmedSelfUpdate(commit string, result map[string]string) bool {
	return result["state"] == "succeeded" && result["error"] == "" &&
		(commit == "" || result["commit"] == "" || result["commit"] == commit)
}

func (s Service) WaitSelf(ctx context.Context, request SelfRequest) error {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		result, err := s.SelfResult(ctx, request.ID)
		if err != nil {
			return err
		}
		switch result["state"] {
		case "succeeded":
			if !ConfirmedSelfUpdate(request.Commit, result) {
				return errors.New("平台更新收据与目标不符，请核对实际版本和独立运维记录")
			}
			return nil
		case "error":
			return errors.New("平台更新失败，请检查独立运维记录和 pagehub-updater 日志")
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}

// verifySelf 在调用方持有平台锁时使用，包括最终切换前的 update.sh。
func (s Service) verifySelf(c desired.Config, request SelfRequest) (string, error) {
	if err := s.checkSelfRequest(c, request); err != nil {
		return "", err
	}
	base := s.Legacy.Store.Path("state", "self-staging")
	if filepath.Dir(request.Stage) != base || !strings.HasPrefix(filepath.Base(request.Stage), request.Commit+"-") {
		return "", errors.New("平台暂存路径越界")
	}
	real, err := filepath.EvalSymlinks(request.Stage)
	if err != nil || real != request.Stage {
		return "", errors.New("平台暂存目录包含链接或不存在")
	}
	b, err := os.ReadFile(filepath.Join(request.Stage, "source-version.json"))
	if err != nil {
		return "", err
	}
	var version struct {
		Commit string `json:"commit"`
	}
	if json.Unmarshal(b, &version) != nil || version.Commit != request.Commit {
		return "", errors.New("暂存平台 commit 与审批不一致")
	}
	return request.Stage, nil
}

func (s Service) PrepareSelf(ctx context.Context, c desired.Config, request SelfRequest) (string, error) {
	u, err := registry.Lock(s.Legacy.Store.Path("state", "platform.lock"))
	if err != nil {
		return "", err
	}
	defer u()
	if request.Stage != "" {
		return s.verifySelf(c, request)
	}
	if err = s.checkSelfRequest(c, request); err != nil {
		return "", err
	}
	dir := s.Legacy.Store.Path("state", "self-staging", request.Commit+"-"+fmt.Sprint(time.Now().UnixNano()))
	if err = os.MkdirAll(filepath.Dir(dir), 0700); err != nil {
		return "", err
	}
	stage, err := os.MkdirTemp(filepath.Dir(dir), ".prepare-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(stage)
	if err = checkout(ctx, c.Platform.SourceDir, c.Platform.Repository, c.Platform.Branch, request.Commit, stage, nil); err != nil {
		return "", err
	}
	if _, err = os.Stat(filepath.Join(stage, "backend", "cmd", "runner", "main.go")); err != nil {
		return "", errors.New("平台源码缺少 Runner")
	}
	if err = registry.WriteJSON(filepath.Join(stage, "source-version.json"), map[string]string{"commit": request.Commit, "repository": c.Platform.Repository}, 0600); err != nil {
		return "", err
	}
	if _, err = os.Stat(dir); err == nil {
		return "", errors.New("该平台暂存版本已存在，请检查上次更新记录")
	}
	if err = os.Rename(stage, dir); err != nil {
		return "", err
	}
	return dir, nil
}

type ComponentStatus struct {
	ExpectedImage string `json:"expected_image,omitempty"`
	AssetSHA256   string `json:"asset_sha256,omitempty"`
	RouteEnabled  bool   `json:"route_enabled"`
	Dirty         bool   `json:"dirty,omitempty"`
	Version       string `json:"version,omitempty"`
	ID            string `json:"id"`
	Commit        string `json:"commit,omitempty"`
	Image         string `json:"image,omitempty"`
	Digest        string `json:"digest,omitempty"`
	Path          string `json:"path,omitempty"`
	Driver        string `json:"driver"`
	State         string `json:"state"`
	Running       bool   `json:"running"`
}

type SourceVersion struct {
	Commit string `json:"commit"`
	Dirty  bool   `json:"dirty"`
}

func (s Service) SourceVersion() SourceVersion {
	var version SourceVersion
	b, err := os.ReadFile(s.Legacy.Store.Path("current", "source-version.json"))
	if err != nil || json.Unmarshal(b, &version) != nil {
		version.Dirty = true
	}
	return version
}

func (s Service) Status(ctx context.Context) ([]ComponentStatus, error) {
	r, err := s.Legacy.Store.Load()
	if err != nil {
		return nil, err
	}
	result := []ComponentStatus{}
	for _, a := range r.Apps {
		if err = s.Legacy.Store.Validate(a); err != nil {
			result = append(result, ComponentStatus{ID: a.Manifest.ID, Driver: a.Manifest.Kind, State: "invalid"})
			continue
		}
		status := s.Legacy.Adapter.Inspect(ctx, a)
		entry := ComponentStatus{ID: a.Manifest.ID, Digest: a.Digest, Path: a.Manifest.Path, Driver: a.Manifest.Kind, State: status.State, Running: status.Running}
		entry.RouteEnabled = !a.Disabled
		if a.Managed != nil {
			entry.Commit = a.Managed.Commit
			entry.ExpectedImage = a.Managed.Image
			entry.Image = status.Image
			entry.Driver = a.Managed.Config.Deployment.Driver
			entry.AssetSHA256 = a.Managed.AssetSHA256
		}
		result = append(result, entry)
	}
	version := s.SourceVersion()
	services := []string{"pagehub-manager", "pagehub-runner", "pagehub-social"}
	out, serviceErr := exec.CommandContext(ctx, "systemctl", append([]string{"is-active"}, services...)...).Output()
	running := serviceErr == nil && allServicesActive(string(out), len(services))
	state := "unhealthy"
	routeEnabled := endpointHealthy(ctx, s.Legacy.Adapter.GatewayURL+"/healthz") && endpointHealthy(ctx, s.Legacy.Adapter.GatewayURL+"/")
	if running && routeEnabled {
		state = "running"
	}
	releaseVersion, _ := os.ReadFile(s.Legacy.Store.Path("current", "VERSION"))
	result = append(result, ComponentStatus{ID: "self", Commit: version.Commit, Dirty: version.Dirty, Version: strings.TrimSpace(string(releaseVersion)), Driver: "platform", State: state, Running: running, RouteEnabled: routeEnabled})
	return result, nil
}

func allServicesActive(output string, count int) bool {
	states := strings.Fields(output)
	if len(states) != count {
		return false
	}
	for _, state := range states {
		if state != "active" {
			return false
		}
	}
	return true
}

func endpointHealthy(ctx context.Context, address string) bool {
	request, err := http.NewRequestWithContext(ctx, "GET", address, nil)
	if err != nil {
		return false
	}
	client := http.Client{Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	response, err := client.Do(request)
	if err != nil {
		return false
	}
	defer response.Body.Close()
	return response.StatusCode == http.StatusOK
}

func (s Service) Doctor(ctx context.Context) error {
	c, err := s.Config()
	if err != nil {
		return err
	}
	if err = s.checkPlatformConfig(c); err != nil {
		return err
	}
	if err = s.Legacy.Doctor(ctx); err != nil {
		return err
	}
	if !endpointHealthy(ctx, s.Legacy.Adapter.GatewayURL+"/healthz") || !endpointHealthy(ctx, s.Legacy.Adapter.GatewayURL+"/") {
		return errors.New("共享网关或门户 HTTP 健康检查失败")
	}
	if !endpointHealthy(ctx, fmt.Sprintf("http://127.0.0.1:%d/_pagehub/api/health", c.Platform.Admin.Port)) {
		return errors.New("Manager 管理入口健康检查失败")
	}
	r, err := s.Legacy.Store.Load()
	if err != nil {
		return err
	}
	for _, a := range r.Apps {
		if a.Managed != nil && a.Manifest.Kind == "compose" {
			if err = s.Legacy.Adapter.CheckManagedVolume(ctx, a); err != nil {
				return err
			}
		}
	}
	return nil
}
