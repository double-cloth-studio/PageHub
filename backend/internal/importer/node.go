package importer

import (
	"archive/zip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode"

	"github.com/double-cloth-studio/PageHub/backend/internal/manifests"
)

type NodeOptions struct {
	ID, Name, Path, Health, Script string
	Port                           int
}

func skipNodeSource(name string) bool {
	name = strings.ToLower(name)
	switch name {
	case "node_modules", "secrets", "backups", "coverage", "id_rsa", "id_ed25519", "id_ecdsa", "id_dsa":
		return true
	}
	if strings.HasPrefix(name, ".") || strings.HasPrefix(name, "pagehub.") {
		return true
	}
	switch filepath.Ext(name) {
	case ".pem", ".key", ".pfx", ".p12", ".log":
		return true
	}
	return false
}

type nodeMeta struct {
	Version     string
	Description string
	Scripts     map[string]string
}

func (m nodeMeta) supports(name string, server bool) bool {
	if name == "" || strings.HasPrefix(name, "-") || strings.TrimSpace(name) != name || strings.IndexFunc(name, unicode.IsControl) >= 0 {
		return false
	}
	command, exists := m.Scripts[name]
	return strings.TrimSpace(command) != "" || (!exists && name == "start" && server)
}

// 只列出脚本名称，不向浏览器发送脚本内容、环境或依赖信息。
func NodeScripts(ctx context.Context, archive string) ([]string, error) {
	dir, err := os.MkdirTemp("", "pagehub-scripts-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	if _, err = ExtractSource(ctx, archive, dir); err != nil {
		return nil, err
	}
	f, err := os.Open(filepath.Join(dir, "package.json"))
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, (1<<20)+1))
	var meta nodeMeta
	if err != nil || len(b) > 1<<20 || json.Unmarshal(b, &meta) != nil {
		return nil, errors.New("package.json 无效")
	}
	var names []string
	for name := range meta.Scripts {
		if meta.supports(name, false) {
			names = append(names, name)
		}
	}
	if _, found := meta.Scripts["start"]; !found {
		if st, e := os.Stat(filepath.Join(dir, "server.js")); e == nil && st.Mode().IsRegular() {
			names = append(names, "start")
		}
	}
	sort.Strings(names)
	return names, nil
}

// 只生成普通 Compose 应用包，依赖安装和 npm 脚本均在用户审核后的容器中执行。
func PackNode(ctx context.Context, dir, output string, opts NodeOptions) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	if !strings.HasSuffix(output, ".zip") {
		return errors.New("输出文件名必须以 .zip 结尾")
	}
	base, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return err
	}
	parent, err := filepath.EvalSymlinks(filepath.Dir(output))
	if err != nil {
		return err
	}
	base, err = filepath.Abs(base)
	if err != nil {
		return err
	}
	parent, err = filepath.Abs(parent)
	if err != nil {
		return err
	}
	if rel, err := filepath.Rel(base, parent); err == nil && filepath.IsLocal(rel) {
		return errors.New("请将应用包输出到源码目录之外")
	}
	file, err := os.CreateTemp(parent, ".node-*.zip")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	defer file.Close()
	archive := zip.NewWriter(file)
	var meta nodeMeta
	var server, locked, found bool
	add := func(path string, data []byte) error {
		entry, err := archive.CreateHeader(&zip.FileHeader{Name: path, Method: zip.Store})
		if err != nil {
			return err
		}
		_, err = entry.Write(data)
		return err
	}
	count, remaining := 3, int64(MaxArchive)
	err = fs.WalkDir(root.FS(), ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if path == "." {
			return nil
		}
		if skipNodeSource(d.Name()) {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			return nil
		}
		if !d.Type().IsRegular() || strings.EqualFold(d.Name(), "app.yaml") || strings.ContainsAny(path, "\\:\r\n") || strings.Count(path, "/") >= 20 {
			return fmt.Errorf("源码含链接、特殊文件或保留路径 %q", path)
		}
		count++
		info, err := d.Info()
		if err != nil {
			return err
		}
		if count > MaxFiles || info.Size() > remaining {
			return errors.New("Node 项目超出应用包数量或大小限制")
		}
		src, err := root.Open(filepath.FromSlash(path))
		if err != nil {
			return err
		}
		defer src.Close()
		header := &zip.FileHeader{Name: "source/" + path, Method: zip.Store}
		header.SetMode(0644 | info.Mode().Perm()&0111)
		entry, err := archive.CreateHeader(header)
		if err != nil {
			return err
		}
		var target io.Writer = entry
		var pkg strings.Builder
		switch path {
		case "package.json":
			if info.Size() > 1<<20 {
				return errors.New("package.json 过大")
			}
			target = io.MultiWriter(entry, &pkg)
			found = true
		case "server.js":
			server = true
		case "npm-shrinkwrap.json", "package-lock.json":
			locked = true
		}
		if _, err = io.CopyN(target, src, info.Size()); err != nil {
			return err
		}
		remaining -= info.Size()
		if path == "package.json" && json.Unmarshal([]byte(pkg.String()), &meta) != nil {
			return errors.New("package.json 无效")
		}
		return nil
	})
	if err != nil {
		return err
	}
	if opts.Script == "" {
		opts.Script = "start"
	}
	if !found || !meta.supports(opts.Script, server) {
		return errors.New("请指定 package.json 中可用的 npm 脚本，默认 start 也支持根目录 server.js")
	}
	cmd := `["npm", "start"]`
	if opts.Script != "start" {
		args, err := json.Marshal([]string{"npm", "run", opts.Script})
		if err != nil {
			return err
		}
		cmd = string(args)
	}
	if meta.Version == "" {
		meta.Version = "1.0.0"
	}
	m := manifests.Manifest{
		SchemaVersion: 1, ID: opts.ID, Name: opts.Name, Description: meta.Description,
		Version: meta.Version, Kind: "compose", Path: opts.Path, Startup: "always",
		Visibility: "public", RouteMode: "strip_prefix",
		Source: manifests.Source{ComposeFile: "compose.yaml", WebService: "web", ContainerPort: opts.Port},
		Health: manifests.Health{Path: opts.Health, IntervalSeconds: 15, TimeoutSeconds: 5},
	}
	m.Lifecycle.Allow = []string{"start", "stop", "restart"}
	m.Backup.Mode = "none"
	if err = m.Validate(false); err != nil {
		return err
	}
	if !manifests.ValidProject("pagehub-"+opts.ID) || opts.ID == "self" {
		return errors.New("应用 ID 已被平台保留")
	}
	manifest, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	install := "npm install"
	if locked {
		install = "npm ci"
	}
	dockerfile := fmt.Sprintf(`FROM node:22-bookworm-slim
RUN mkdir /app && chown node:node /app
WORKDIR /app
COPY --chown=node:node source/ ./
USER node
RUN %s --no-audit --no-fund
ENV NODE_ENV=production
CMD %s
`, install, cmd)
	compose := fmt.Sprintf(`services:
  web:
    build:
      context: .
      dockerfile: Dockerfile
    init: true
    environment:
      HOST: "0.0.0.0"
      PORT: "%d"
      BASE_PATH: "%s"
    cap_drop: [ALL]
    security_opt: [no-new-privileges:true]
`, opts.Port, opts.Path)
	if err = add("app.yaml", manifest); err != nil {
		return err
	}
	if err = add("Dockerfile", []byte(dockerfile)); err != nil {
		return err
	}
	if err = add("compose.yaml", []byte(compose)); err != nil {
		return err
	}
	if err = archive.Close(); err != nil {
		return err
	}
	size, err := file.Seek(0, io.SeekCurrent)
	if err != nil {
		return err
	}
	if size > MaxArchive {
		return errors.New("Node 应用包超过 64 MiB")
	}
	if err = file.Sync(); err != nil {
		return err
	}
	if err = file.Close(); err != nil {
		return err
	}
	return os.Link(file.Name(), output)
}

// 只用作管理目录的来源提示，运行权限仍完全由 Compose 清单决定。
func nodeScript(dir string, m manifests.Manifest) string {
	if m.Kind != "compose" || m.Source.ComposeFile != "compose.yaml" || m.Source.WebService != "web" {
		return ""
	}
	st, err := os.Stat(filepath.Join(dir, "source", "package.json"))
	if err != nil || !st.Mode().IsRegular() {
		return ""
	}
	f, err := os.Open(filepath.Join(dir, "Dockerfile"))
	if err != nil {
		return ""
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, 4096))
	if err == nil {
		for _, line := range strings.Split(string(b), "\n") {
			raw, ok := strings.CutPrefix(line, "CMD ")
			if !ok {
				continue
			}
			var args []string
			if json.Unmarshal([]byte(raw), &args) != nil || len(args) < 2 || args[0] != "npm" {
				continue
			}
			if len(args) == 2 && args[1] == "start" {
				return "start"
			}
			if len(args) == 3 && args[1] == "run" {
				return args[2]
			}
		}
	}
	return ""
}
