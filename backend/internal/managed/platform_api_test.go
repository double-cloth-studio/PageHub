package managed

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/double-cloth-studio/PageHub/backend/internal/desired"
	"github.com/double-cloth-studio/PageHub/backend/internal/lifecycle"
	"github.com/double-cloth-studio/PageHub/backend/internal/registry"
)

func TestSelfResultProbeFailureIsNotTerminal(t *testing.T) {
	s := Service{Legacy: lifecycle.Service{Store: registry.Store{Root: t.TempDir()}}}
	request := SelfRequest{ID: "123", RequestedAt: time.Now().Add(-time.Minute)}
	if err := registry.WriteJSON(s.Legacy.Store.Path("state", "self-request.json"), request, 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", t.TempDir())
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if result, err := s.SelfResult(ctx, request.ID); !errors.Is(err, context.Canceled) || result != nil {
		t.Errorf("查询取消不应产生更新终态 %v %v", result, err)
	}
	if result, err := s.SelfResult(t.Context(), request.ID); err == nil || result != nil {
		t.Errorf("服务状态不可读不应产生更新终态 %v %v", result, err)
	}
}

func preparedRequest(t *testing.T, s Service, c desired.Config) SelfRequest {
	t.Helper()
	commit := strings.Repeat("a", 40)
	stage := s.Legacy.Store.Path("state", "self-staging", commit+"-123")
	if err := registry.WriteJSON(filepath.Join(stage, "source-version.json"), SourceVersion{Commit: commit}, 0600); err != nil {
		t.Fatal(err)
	}
	return SelfRequest{Commit: commit, Stage: stage, ConfigSHA256: desired.Digest(c), CurrentSHA256: desired.Digest(s.SourceVersion())}
}

func TestVerifySelfRejectsPlatformDrift(t *testing.T) {
	s := Service{Legacy: lifecycle.Service{Store: registry.Store{Root: t.TempDir()}}}
	c := configuration(t)
	current := SourceVersion{Commit: strings.Repeat("b", 40)}
	file := s.Legacy.Store.Path("current", "source-version.json")
	if err := registry.WriteJSON(file, current, 0600); err != nil {
		t.Fatal(err)
	}
	request := preparedRequest(t, s, c)
	if err := s.Legacy.Store.Save(registry.Registry{SchemaVersion: 1, Apps: []registry.Record{{Digest: "changed"}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.verifySelf(c, request); err != nil {
		t.Fatal("独立应用变更使平台审批失效", err)
	}
	for _, changed := range []SourceVersion{{Commit: current.Commit, Dirty: true}, {Commit: request.Commit}} {
		if err := registry.WriteJSON(file, changed, 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := s.verifySelf(c, request); err == nil || !strings.Contains(err.Error(), "平台当前版本已变化") {
			t.Fatal("审批后忽略了平台版本变更", err)
		}
	}
}

func TestServiceStatesRequireExactMatches(t *testing.T) {
	for _, output := range []string{"active\ninactive\nactive\n", "active\nactive\n", "active\nfailed\nactive\n"} {
		if allServicesActive(output, 3) {
			t.Fatalf("误判所有服务正常 %q", output)
		}
	}
	if !allServicesActive("active\nactive\nactive\n", 3) {
		t.Fatal("误判正常服务")
	}
}

func TestSelfResultUsesMatchingReceipt(t *testing.T) {
	s := Service{Legacy: lifecycle.Service{Store: registry.Store{Root: t.TempDir()}}}
	request := SelfRequest{ID: "123", RequestedAt: time.Now()}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	latest := s.Legacy.Store.Path("state", "self-result.json")
	if err := registry.WriteJSON(latest, selfReceipt{ID: "456", State: "error"}, 0600); err != nil {
		t.Fatal(err)
	}
	file := s.Legacy.Store.Path("state", "self-results", request.ID+".json")
	if err := registry.WriteJSON(file, selfReceipt{ID: request.ID, State: "succeeded"}, 0600); err != nil {
		t.Fatal(err)
	}
	if err := s.WaitSelf(ctx, request); err != nil {
		t.Fatal("后续任务覆盖全局收据影响了原任务", err)
	}
	if err := registry.WriteJSON(file, selfReceipt{ID: request.ID, State: "succeeded", Commit: "other"}, 0600); err != nil {
		t.Fatal(err)
	}
	if err := s.WaitSelf(ctx, SelfRequest{ID: request.ID, Commit: "target"}); err == nil {
		t.Fatal("错误版本被确认为更新成功")
	}
	for _, invalid := range []selfReceipt{{ID: "456", State: "succeeded"}, {ID: request.ID, State: "unexpected"}} {
		if err := registry.WriteJSON(file, invalid, 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := s.SelfResult(ctx, request.ID); err == nil {
			t.Fatalf("接受了不匹配或状态无效的收据 %+v", invalid)
		}
	}
	if err := registry.WriteJSON(latest, selfReceipt{ID: "789", State: "succeeded"}, 0600); err != nil {
		t.Fatal(err)
	}
	if err := s.WaitSelf(ctx, SelfRequest{ID: "789"}); err != nil {
		t.Fatal("旧版收据兼容失败", err)
	}
}
