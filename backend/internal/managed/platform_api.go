package managed

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"time"

	"github.com/double-cloth-studio/PageHub/backend/internal/adapters"
	"github.com/double-cloth-studio/PageHub/backend/internal/desired"
)

func (s Service) SelfPlan(ctx context.Context) (Plan, error) {
	c, err := s.Config()
	if err != nil {
		return Plan{}, err
	}
	if err = s.checkPlatformConfig(c); err != nil {
		return Plan{}, err
	}
	commit, err := remoteCommit(ctx, c.Platform.Repository, c.Platform.Branch)
	if err != nil {
		return Plan{}, err
	}
	current := s.SourceVersion()
	action := "update"
	if current.Commit == commit && !current.Dirty {
		action = "noop"
	}
	p := Plan{Config: c, Changes: []Change{{ID: "self", Action: action, CurrentCommit: current.Commit, TargetCommit: commit, ConfigSHA256: desired.Digest(c), Fingerprint: desired.Digest(current), Path: "/"}}}
	p.SHA256 = desired.Digest(p)
	return p, nil
}

func (s Service) executePlatform(ctx context.Context, p adapters.ExecutionPlan) (map[string]string, error) {
	plan, err := s.SelfPlan(ctx)
	if err != nil {
		return nil, err
	}
	if p.ApprovedPlan == "" || p.ApprovedPlan != plan.SHA256 {
		return nil, errors.New("平台计划已变化，请重新审核目标 commit")
	}
	change := plan.Changes[0]
	if change.Action == "noop" {
		return map[string]string{"state": "succeeded"}, nil
	}
	request := SelfRequest{Commit: change.TargetCommit, ConfigSHA256: change.ConfigSHA256, CurrentSHA256: change.Fingerprint}
	if err = s.preflightSelf(ctx, plan.Config, &request, s.ConfigFile()); err != nil {
		return nil, err
	}
	request, err = s.ScheduleSelf(ctx, request)
	if err != nil {
		return nil, err
	}
	return map[string]string{"state": "running", "request_id": request.ID, "commit": request.Commit}, nil
}

var requestIDPattern = regexp.MustCompile(`^[0-9]{1,32}$`)

func ValidSelfRequestID(id string) bool {
	return requestIDPattern.MatchString(id)
}

type selfReceipt struct {
	ID     string `json:"id"`
	State  string `json:"state"`
	Error  string `json:"error"`
	PID    int    `json:"pid"`
	BootID string `json:"boot_id"`
	Commit string `json:"commit"`
}

func (s Service) selfReceipt(id string) (selfReceipt, error) {
	var result selfReceipt
	b, err := os.ReadFile(s.Legacy.Store.Path("state", "self-results", id+".json"))
	// 兼容路径仅保留最后一份收据，必须核对请求 ID，避免串用其他任务的结果。
	legacy := os.IsNotExist(err)
	if legacy {
		b, err = os.ReadFile(s.Legacy.Store.Path("state", "self-result.json"))
	}
	if err != nil {
		return result, err
	}
	if err = json.Unmarshal(b, &result); err != nil {
		return result, errors.New("独立更新收据格式无效")
	}
	if legacy && result.ID != id {
		return selfReceipt{}, os.ErrNotExist
	}
	if result.ID != "" && result.ID != id {
		return result, errors.New("独立更新收据与请求 ID 不符")
	}
	switch result.State {
	case "running":
		if operationInterrupted(result.PID, result.BootID) {
			result.State = "error"
			result.Error = "独立更新进程已中断，请检查 updater 日志"
		}
	case "succeeded", "error":
	default:
		return result, errors.New("独立更新收据状态无效")
	}
	return result, nil
}

func (s Service) SelfResult(ctx context.Context, id string) (map[string]string, error) {
	if !ValidSelfRequestID(id) {
		return nil, errors.New("独立更新请求 ID 无效")
	}
	result, err := s.selfReceipt(id)
	if os.IsNotExist(err) {
		var request SelfRequest
		b, readErr := os.ReadFile(s.Legacy.Store.Path("state", "self-request.json"))
		if readErr != nil {
			return nil, readErr
		}
		if json.Unmarshal(b, &request) != nil || request.ID != id {
			return nil, errors.New("独立更新请求不存在")
		}
		if time.Since(request.RequestedAt) <= 5*time.Second {
			return map[string]string{"state": "running"}, nil
		}
		out, probeErr := exec.CommandContext(ctx, "systemctl", "show", "--property=ActiveState", "--value", "pagehub-updater.service").Output()
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if probeErr != nil {
			return nil, errors.New("无法查询独立更新服务状态，请稍后重试")
		}
		if state := strings.TrimSpace(string(out)); state != "failed" && state != "inactive" {
			return map[string]string{"state": "running"}, nil
		}
		// updater 可能在查询服务状态期间写入收据并正常退出。
		result, err = s.selfReceipt(id)
		if os.IsNotExist(err) {
			return map[string]string{"state": "error", "error": "独立更新服务异常退出，请检查 updater 日志"}, nil
		}
	}
	if err != nil {
		return nil, err
	}
	return map[string]string{"state": result.State, "error": result.Error, "commit": result.Commit}, nil
}
