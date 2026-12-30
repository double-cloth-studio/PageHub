package control

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/double-cloth-studio/PageHub/backend/internal/lifecycle"
	"github.com/double-cloth-studio/PageHub/backend/internal/registry"
)

func TestNewDiarySecretScope(t *testing.T) {
	req := registrationRequest{Change: registration{Type: "managed-compose", Mode: "create"}, DiaryPassword: "005862"}
	if req.validApproval() {
		t.Fatal("预览不应接收口令")
	}
	req.Approved = "approved"
	if !req.validApproval() {
		t.Fatal("应接收首位为零的口令")
	}
	for _, mode := range []string{"replace", "remove"} {
		req.Change.Mode = mode
		if req.validApproval() {
			t.Fatal("现有应用不允许改口令")
		}
	}
	req.Change.Mode = "create"
	for _, bad := range []string{"12345", "1234567", "abcdef", "123456\n"} {
		req.DiaryPassword = bad
		if req.validApproval() {
			t.Fatal("口令格式未校验")
		}
	}
	req.DiaryPassword = "005862"
	req.Change.Type = "managed-static"
	if req.validApproval() {
		t.Fatal("其他类型不允许传入口令")
	}
}
func TestExternalComposeReview(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("使用 Linux 模拟 Compose")
	}
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	service := lifecycle.Service{Store: registry.Store{Root: t.TempDir()}}
	docker := func(port string) {
		stub := `#!/bin/sh
case "$*" in
 *"config --format json") echo '{"services":{"web":{"ports":["` + port + `"],"volumes":["/private-mount:/srv/app"],"environment":{"KEY":"secret-value"}}}}';;
 *) exit 1;;
esac
`
		if err := os.WriteFile(filepath.Join(dir, "docker"), []byte(stub), 0700); err != nil {
			t.Fatal(err)
		}
	}
	docker("7701")
	req := registrationRequest{Change: registration{Type: "external-compose", Mode: "create", ID: "journal", Name: "日记", Path: "/journal/", Health: "/", Visibility: "public", Project: "journal-legacy", Directory: dir, ComposeFile: "compose.yaml", Upstream: "http://journal-legacy:7100", Actions: []string{"stop"}}}
	s := archiveStore{}
	plan, err := s.run(t.Context(), service, req)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(plan.ReviewFields, []string{"web.ports", "web.volumes"}) || len(plan.ConfigSHA256) != 64 || !slices.Equal(plan.Actions, []string{"stop"}) {
		t.Fatal(plan)
	}
	raw, _ := json.Marshal(plan)
	for _, secret := range []string{"private-mount", "secret-value", dir, "journal-legacy", "7701"} {
		if strings.Contains(string(raw), secret) {
			t.Fatal("预检响应泄露运行配置")
		}
	}
	req.Approved = plan.SHA256
	if _, err = s.run(t.Context(), service, req); err == nil || !strings.Contains(err.Error(), "逐项") {
		t.Fatal("跳过权限审批", err)
	}
	req.Reviewed = plan.ReviewFields
	docker("7702")
	if _, err = s.run(t.Context(), service, req); err == nil || !strings.Contains(err.Error(), "重新预览") {
		t.Fatal("配置变化后审批仍然有效", err)
	}
}
