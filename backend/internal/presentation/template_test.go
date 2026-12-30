package presentation

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/double-cloth-studio/PageHub/backend/internal/manifests"
	"github.com/double-cloth-studio/PageHub/backend/internal/registry"
)

func TestTemplateVisibility(t *testing.T) {
	store := registry.Store{Root: t.TempDir()}
	app := registry.Record{Manifest: manifests.Manifest{ID: "demo", Kind: "compose", Visibility: "public", Version: "2.0", Health: manifests.Health{Path: "/app-health"},
		Source: manifests.Source{ContainerPort: 3030, WebService: "web", ComposeFile: "private-file.yml", Upstream: "http://private-server:99", ComposeDirectory: "/private-path", Project: "private-project"}}}
	r := registry.Registry{SchemaVersion: 1, Apps: []registry.Record{app}}
	admin := AdminCatalog(store, r)
	safe := admin[0].Template
	if safe == nil || safe.Port != "3030" || safe.WebService != "web" || safe.Health != "/app-health" || safe.Version != "2.0" {
		t.Fatal("管理模板不完整")
	}
	raw, err := json.Marshal(admin)
	if err != nil || strings.Contains(string(raw), "private-") {
		t.Fatal("输出了私有部署字段")
	}
	public, err := json.Marshal(Catalog(store, r))
	if err != nil || strings.Contains(string(public), "template") || strings.Contains(string(public), "app-health") {
		t.Fatal("公开目录不得携带模板")
	}
}
