package importer

import (
	"archive/zip"
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/double-cloth-studio/PageHub/backend/internal/adapters"
	"github.com/double-cloth-studio/PageHub/backend/internal/manifests"
	"gopkg.in/yaml.v3"
)

func TestNodePackage(t *testing.T) {
	for _, locked := range []bool{true, false} {
		dir := t.TempDir()
		put := func(name, value string) {
			t.Helper()
			if err := os.WriteFile(filepath.Join(dir, name), []byte(value), 0644); err != nil {
				t.Fatal(err)
			}
		}
		put("server.js", "throw Error('打包时不得执行应用代码')")
		put(".env", "secret")
		put(".npmrc", "secret")
		put("private.pem", "secret")
		put("client.P12", "secret")
		if locked {
			put("package.json", `{"version":"1.0.0","description":"服务","scripts":{"start":"node main.js"}}`)
			put("package-lock.json", "{}")
		} else {
			put("package.json", "{}")
		}
		if err := os.Mkdir(filepath.Join(dir, "node_modules"), 0755); err != nil {
			t.Fatal(err)
		}
		put("node_modules/skip", "secret")
		opts := NodeOptions{ID: "node-demo", Name: "Node 示例", Path: "/node/", Port: 3201, Health: "/health"}
		out := t.TempDir()
		var previous []byte
		for _, name := range []string{"one.zip", "two.zip"} {
			output := filepath.Join(out, name)
			if err := PackNode(t.Context(), dir, output, opts); err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(output)
			if err != nil || bytes.Contains(data, []byte("secret")) || (previous != nil && !bytes.Equal(data, previous)) {
				t.Fatal("归档不稳定或包含敏感文件", err)
			}
			previous = data
			if err = PackNode(t.Context(), dir, output, opts); err == nil {
				t.Fatal("不应覆盖现有文件")
			}
		}
		dest := t.TempDir()
		if _, err := Extract(t.Context(), filepath.Join(out, "one.zip"), dest); err != nil {
			t.Fatal(err)
		}
		get := func(name string) []byte {
			data, err := os.ReadFile(filepath.Join(dest, name))
			if err != nil {
				t.Fatal(err)
			}
			return data
		}
		m, err := manifests.Decode(get("app.yaml"), false)
		if err != nil || nodeScript(dest, m) != "start" || m.Kind != "compose" || m.Source.ContainerPort != 3201 || m.Health.Path != "/health" || m.Path != "/node/" {
			t.Fatal(m, err)
		}
		var raw map[string]any
		if err = yaml.Unmarshal(get("compose.yaml"), &raw); err != nil {
			t.Fatal(err)
		}
		if err = adapters.CheckRaw(raw); err != nil {
			t.Fatal(err)
		}
		web := raw["services"].(map[string]any)["web"].(map[string]any)
		if web["environment"].(map[string]any)["PORT"] != "3201" {
			t.Fatal(web)
		}
		web["build"].(map[string]any)["context"] = dest
		if err = adapters.CheckResolved(raw, dest, "pagehub-node-demo", false); err != nil {
			t.Fatal(err)
		}
		dockerfile := string(get("Dockerfile"))
		if !strings.Contains(dockerfile, `CMD ["npm", "start"]`) || strings.Contains(dockerfile, "RUN npm ci ") != locked || !strings.Contains(dockerfile, "USER node") {
			t.Fatal(dockerfile)
		}
	}
}

func TestNodeRefuseMissingStartAndInvalidOptions(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(t.TempDir(), "output.zip")
	opts := NodeOptions{ID: "node-demo", Name: "测试", Path: "/node/", Port: 3000, Health: "/"}
	for _, data := range []string{`{}`, `{"scripts":{"start":" "}}`, `{"scripts":{"start":"node app.js"}}`} {
		if err := os.WriteFile(filepath.Join(dir, "package.json"), []byte(data), 0644); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(data, "app.js") {
			opts.Path = "/admin/"
		}
		if err := PackNode(t.Context(), dir, out, opts); err == nil {
			t.Fatal("无效选项被接受")
		}
		if _, err := os.Stat(out); !os.IsNotExist(err) {
			t.Fatal("失败时不应留下输出")
		}
	}
}

func TestNodeScriptSelection(t *testing.T) {
	dir := t.TempDir()
	data := []byte(`{"scripts":{"serve":"node app.js","start:prod":"node app.js","empty":" ","--help":"node app.js"}}`)
	if err := os.WriteFile(filepath.Join(dir, "package.json"), data, 0600); err != nil {
		t.Fatal(err)
	}
	opts := NodeOptions{ID: "node-demo", Name: "测试", Path: "/node/", Port: 3000, Health: "/"}
	output := filepath.Join(t.TempDir(), "app.zip")
	for _, invalid := range []string{"", "missing", "empty", "--help", "serve --watch"} {
		opts.Script = invalid
		if PackNode(t.Context(), dir, output, opts) == nil {
			t.Fatal("接受无效脚本", invalid)
		}
	}
	opts.Script = "start:prod"
	if err := PackNode(t.Context(), dir, output, opts); err != nil {
		t.Fatal(err)
	}
	dest := t.TempDir()
	if _, err := Extract(t.Context(), output, dest); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(dest, "Dockerfile"))
	if err != nil || !bytes.Contains(b, []byte(`CMD ["npm","run","start:prod"]`)) {
		t.Fatal(string(b), err)
	}
	m, err := os.ReadFile(filepath.Join(dest, "app.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	manifest, err := manifests.Decode(m, false)
	if err != nil || nodeScript(dest, manifest) != "start:prod" {
		t.Fatal("未识别使用 npm run 的 Compose 包", err)
	}
	archive := filepath.Join(t.TempDir(), "src.zip")
	f, err := os.Create(archive)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	entry, err := zw.Create("package.json")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = entry.Write(data); err != nil {
		t.Fatal(err)
	}
	if err = zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err = f.Close(); err != nil {
		t.Fatal(err)
	}
	names, err := NodeScripts(t.Context(), archive)
	if err != nil || strings.Join(names, ",") != "serve,start:prod" {
		t.Fatal(names, err)
	}
}
