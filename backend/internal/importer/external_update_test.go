//go:build !windows

package importer

import (
	"archive/zip"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/double-cloth-studio/PageHub/backend/internal/gateway"
	"github.com/double-cloth-studio/PageHub/backend/internal/registry"
)

func TestExternalComposeUpdateOnlyChangesRegistration(t *testing.T) {
	root := t.TempDir()
	const config = `{"services":{"web":{"image":"demo"}}}`
	// 仅允许配置与状态查询、网关验证。任何操作原工程容器的命令都会失败。
	script := `#!/bin/sh
case "$*" in
  "compose "*" config --format json") echo '` + config + `';;
  "compose "*" ps --all --format json") echo '[{"State":"running"}]';;
  "network inspect pagehub-ingress"|"ps --filter "*|"run "*" caddy validate "*) exit 0;;
  *) echo "$*" >> "$(dirname "$0")/unexpected"; exit 1;;
esac
`
	if err := os.WriteFile(filepath.Join(root, "docker"), []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", root+string(os.PathListSeparator)+os.Getenv("PATH"))
	store := registry.Store{Root: root}
	i := Importer{Store: store, Gateway: gateway.Gateway{Store: store, Image: "test"}}
	for _, version := range []string{"v1", "v2"} {
		manifest := fmt.Sprintf(`schema_version: 1
id: existing
name: 既有部署
version: %s
kind: external-compose
path: /existing/
startup: manual
visibility: public
route_mode: strip_prefix
source:
  upstream: http://existing-web:8080
  compose_directory: %q
  compose_file: compose.yaml
  project: existing
  config_sha256: %x
lifecycle:
  allow: []
backup:
  mode: external
`, version, root, sha256.Sum256([]byte(config)))
		archive := filepath.Join(root, version+".zip")
		file, err := os.Create(archive)
		if err != nil {
			t.Fatal(err)
		}
		writer := zip.NewWriter(file)
		entry, err := writer.Create("app.yaml")
		if err != nil {
			t.Fatal(err)
		}
		_, err = entry.Write([]byte(manifest))
		if err = errors.Join(err, writer.Close(), file.Close()); err != nil {
			t.Fatal(err)
		}
		digest, err := FileDigest(t.Context(), archive)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = i.Import(t.Context(), archive, Options{ApprovedSHA256: digest, Update: version == "v2"}); err != nil {
			t.Fatal(err)
		}
	}
	current, err := store.Get("existing")
	if err != nil || current.Manifest.Version != "v2" || current.Previous == nil || current.Previous.Manifest.Version != "v1" {
		t.Fatalf("登记版本未更新 %v %v", current, err)
	}
	if out, err := os.ReadFile(filepath.Join(root, "unexpected")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("外部容器不应被修改 %s %v", out, err)
	}
}
