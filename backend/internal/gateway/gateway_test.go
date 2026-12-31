package gateway

import (
	"context"
	"os"

	"github.com/double-cloth-studio/PageHub/backend/internal/manifests"
	"github.com/double-cloth-studio/PageHub/backend/internal/presentation"
	"github.com/double-cloth-studio/PageHub/backend/internal/registry"
	"strings"
	"testing"
)

func TestRoutesAndPrivacy(t *testing.T) {
	r := registry.Registry{Apps: []registry.Record{
		{Manifest: manifests.Manifest{ID: "demo", Path: "/demo/", Kind: "image", Visibility: "public", RouteMode: "strip_prefix", Source: manifests.Source{ContainerPort: 80}}},
		{Manifest: manifests.Manifest{ID: "secret", Path: "/secret/", Kind: "image", Visibility: "private", RouteMode: "preserve_prefix"}},
	}}
	s := Render(r)
	for _, expected := range []string{"handle_path /demo/*", "handle /secret/*", "Private application", "503", "/admin /admin/*", "reverse_proxy unix//run/pagehub-public/admin.sock", "header_up X-PageHub-Client {remote_host}"} {
		if !strings.Contains(s, expected) {
			t.Fatalf("路由缺少 %s", expected)
		}
	}
	if apps := presentation.Catalog(registry.Store{Root: t.TempDir()}, r); len(apps) != 1 || apps[0].ID != "demo" {
		t.Fatal("私有应用泄漏到公开清单")
	}
}

func TestCommitRestoresBothFilesWhenDockerFails(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	store := registry.Store{Root: t.TempDir()}
	gateway := Gateway{Store: store}
	paths := []string{store.Path("gateway", "Caddyfile"), store.Path("gateway", "public", "catalog.json")}
	for _, existing := range []bool{false, true} {
		if existing {
			for _, name := range paths {
				if err := registry.AtomicWrite(name, []byte("原内容"), 0644); err != nil {
					t.Fatal(err)
				}
			}
		}
		if err := gateway.Commit(context.Background(), registry.Registry{}); err == nil {
			t.Fatal("未报告网关失败")
		}
		for _, name := range paths {
			data, err := os.ReadFile(name)
			if (existing && (err != nil || string(data) != "原内容")) || (!existing && !os.IsNotExist(err)) {
				t.Fatalf("回退失败 %s %q %v", name, data, err)
			}
		}
	}
}
