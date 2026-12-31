package managed

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/double-cloth-studio/PageHub/backend/internal/desired"
	"github.com/double-cloth-studio/PageHub/backend/internal/manifests"
	"github.com/double-cloth-studio/PageHub/backend/internal/registry"
)

func TestInitializeManagedVolume(t *testing.T) {
	if filepath.Separator == '\\' {
		t.Skip("需要 Linux 命令夹具")
	}
	root := t.TempDir()
	t.Setenv("PATH", root)
	cmd := filepath.Join(root, "docker")
	cfg := mockCompose(t, cmd, "demo")
	a := registry.Record{Directory: root, Project: "demo", Managed: &registry.Managed{Config: cfg}, Manifest: manifests.Manifest{Kind: "compose", Source: manifests.Source{WebService: "worker"}}}
	for range 2 {
		if err := (Service{}).initialize(t.Context(), a); err != nil {
			t.Fatal(err)
		}
	}
	data, err := os.ReadFile(cmd + ".log")
	if err != nil {
		t.Fatal(err)
	}
	calls := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(calls) != 4 || !strings.HasSuffix(calls[0], " create --no-build --pull never worker") || calls[1] != "volume inspect demo_files" || calls[0] != calls[2] || calls[1] != calls[3] {
		t.Fatalf("初次创建和重试不得向卷写入应用数据 %v", calls)
	}
	mockCompose(t, cmd, "another")
	if err := (Service{}).initialize(t.Context(), a); err == nil {
		t.Fatal("未拒绝归属不符的持久卷")
	}
}

func TestComposeDeploymentUsesDeclaredVolume(t *testing.T) {
	root := t.TempDir()
	cfg := desired.App{Deployment: desired.Deployment{Project: "sample", Service: "backend"}, Persistence: desired.Persistence{Volume: "files", Mount: "/app/content"}}
	mount := map[string]any{"type": "volume", "source": "files", "target": "/app/content"}
	service := map[string]any{"build": map[string]any{"context": root}, "volumes": []any{mount}}
	raw := map[string]any{"services": map[string]any{"backend": service}}
	if err := checkManagedCompose(raw, root, cfg); err != nil {
		t.Fatal(err)
	}
	for key, bad := range map[string]any{"type": "bind", "source": "other", "target": "/data", "read_only": true} {
		old := mount[key]
		mount[key] = bad
		if err := checkManagedCompose(raw, root, cfg); err == nil {
			t.Fatal("接受不符合声明的挂载", key)
		}
		mount[key] = old
	}
}

func TestFrozenConfigRetainsVerifiedMount(t *testing.T) {
	cfg, err := managedExample(t)
	if err != nil {
		t.Fatal(err)
	}
	app := cfg.Apps[0]
	app.Persistence.Mount = ""
	app.Settings = map[string]string{"APP_OPTION": "value"}
	data := []byte(`{"services":{"web":{"image":"fixed","volumes":[{"type":"volume","source":"data","target":"/app/files"}]}},"volumes":{"data":{"name":"team-board_data"}}}`)
	a := registry.Record{Directory: t.TempDir(), Managed: &registry.Managed{Image: "fixed", Config: app, RuntimeSHA256: desired.Digest(json.RawMessage(data))}}
	if err = os.WriteFile(filepath.Join(a.Directory, "pagehub.runtime.json"), data, 0600); err != nil {
		t.Fatal(err)
	}
	frozen, err := a.FrozenConfig()
	if err != nil || frozen.Persistence.Mount != "/app/files" || len(frozen.Settings) != 0 || a.Managed.Config.Persistence.Mount != "" || a.Managed.Config.Settings["APP_OPTION"] != "value" {
		t.Fatal("冻结配置被改写或未正确读取", err)
	}
	a.Managed.RuntimeSHA256 = strings.Repeat("0", 64)
	if _, err = a.FrozenConfig(); err == nil {
		t.Fatal("摘要不匹配的挂载被采用")
	}
}
