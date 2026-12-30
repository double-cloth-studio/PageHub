package control

import (
	"archive/zip"
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/double-cloth-studio/PageHub/backend/internal/importer"
	"github.com/double-cloth-studio/PageHub/backend/internal/manifests"
)

func TestSourcePackage(t *testing.T) {
	var data bytes.Buffer
	zw := zip.NewWriter(&data)
	for name, body := range map[string]string{"dist/index.html": "hello", "dist/js/main.js": "source", "other.txt": "private"} {
		f, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = f.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	c := registration{ID: "web-demo", Name: "示例", Type: "static", Mode: "create", Archive: "ticket", Files: true, StaticDir: "dist", Fallback: "index.html", Startup: "always", Visibility: "public", RouteMode: "strip_prefix", Path: "/web-demo/"}
	makeBundle := func(ext string, raw []byte) (string, error) {
		src := filepath.Join(t.TempDir(), "source."+ext)
		if err := os.WriteFile(src, raw, 0600); err != nil {
			t.Fatal(err)
		}
		return sourcePackage(t.Context(), c, src, filepath.Join(t.TempDir(), "result.zip"), manifests.Manifest{})
	}
	previous := ""
	for i := 0; i < 2; i++ {
		bundle, err := makeBundle("zip", data.Bytes())
		if err != nil {
			t.Fatal(err)
		}
		dest := t.TempDir()
		digest, err := importer.Extract(t.Context(), bundle, dest)
		if err != nil || i > 0 && digest != previous {
			t.Fatal("重建摘要不一致", err)
		}
		previous = digest
		if b, err := os.ReadFile(filepath.Join(dest, "site", "js", "main.js")); err != nil || string(b) != "source" {
			t.Fatal(err)
		}
		if _, err := os.Stat(filepath.Join(dest, "site", "other.txt")); !os.IsNotExist(err) {
			t.Fatal("发布了站点之外的文件")
		}
	}
	for _, bad := range []string{"..", "../dist", "missing", "/dist", "."} {
		c.StaticDir = bad
		if _, err := makeBundle("zip", data.Bytes()); err == nil {
			t.Fatal("允许非法目录", bad)
		}
	}
	c.StaticDir = ""
	bundle, err := makeBundle("html", []byte("hello"))
	if err != nil {
		t.Fatal(err)
	}
	m, err := inspectManifest(t.Context(), bundle)
	if err != nil || m.Source.Fallback != "index.html" || m.Kind != "static" {
		t.Fatal(m, err)
	}
	c.Type, c.WebService, c.Port = "compose", "web", 8080
	bundle, err = makeBundle("yaml", []byte("services:\n  web:\n    image: example"))
	if err != nil {
		t.Fatal(err)
	}
	m, err = inspectManifest(t.Context(), bundle)
	if err != nil || m.Source.ComposeFile != "compose.yaml" || m.Source.WebService != "web" || len(m.Lifecycle.Allow) != 3 {
		t.Fatal(m, err)
	}
	c.ComposeFile = "../compose.yaml"
	if _, err = makeBundle("zip", data.Bytes()); err == nil {
		t.Fatal("允许越界读取 Compose 文件")
	}
}
