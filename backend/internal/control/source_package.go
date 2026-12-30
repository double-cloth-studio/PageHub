package control

import (
	"archive/zip"
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/double-cloth-studio/PageHub/backend/internal/adapters"
	"github.com/double-cloth-studio/PageHub/backend/internal/importer"
	"github.com/double-cloth-studio/PageHub/backend/internal/manifests"
)

func inspectManifest(ctx context.Context, path string) (manifests.Manifest, error) {
	var m manifests.Manifest
	dir, err := os.MkdirTemp("", "pagehub-inspect-")
	if err != nil {
		return m, err
	}
	defer os.RemoveAll(dir)
	if _, err = importer.Extract(ctx, path, dir); err != nil {
		return m, err
	}
	f, err := os.Open(filepath.Join(dir, "app.yaml"))
	if err != nil {
		return m, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, (1<<20)+1))
	if err != nil || len(data) > 1<<20 {
		return m, errors.New("清单读取失败或超过 1 MiB")
	}
	return manifests.Decode(data, false)
}

// 只重打包暂存目录内的普通文件，发布子目录之外的内容不会加入静态站点。
// 使用稳定的名称顺序、权限和时间戳，让预览与执行生成相同的审批摘要。
func sourcePackage(ctx context.Context, c registration, src, out string, old manifests.Manifest) (string, error) {
	m := manifests.Manifest{SchemaVersion: 1, ID: c.ID, Kind: c.Type, Name: c.Name, Description: c.Description, Path: c.Path, Startup: c.Startup, Visibility: c.Visibility, RouteMode: c.RouteMode, Version: c.Version, Health: manifests.Health{Path: c.Health, IntervalSeconds: 15, TimeoutSeconds: 5}}
	m.Backup.Mode = "none"
	m.Lifecycle.Allow = []string{}
	if c.Mode == "replace" {
		m.IconPath, m.Backup, m.Lifecycle = old.IconPath, old.Backup, old.Lifecycle
		m.Health.IntervalSeconds, m.Health.TimeoutSeconds = old.Health.IntervalSeconds, old.Health.TimeoutSeconds
		if m.RouteMode == "" {
			m.RouteMode = old.RouteMode
		}
		if m.Version == "" {
			m.Version = old.Version
		}
	}
	if m.Health.Path == "" {
		m.Health.Path = "/"
	}
	if m.Version == "" {
		m.Version = "1.0.0"
	}
	single := ""
	switch c.Type {
	case "static":
		m.Source.StaticDir, m.Source.Fallback = "site", c.Fallback
		if strings.HasSuffix(src, ".html") {
			single = "index.html"
		}
		if c.StaticDir != "" && (!manifests.RelativeFile(c.StaticDir) || single != "") {
			return "", errors.New("发布目录应为压缩包内的相对目录")
		}
	case "compose":
		m.Source.ComposeFile, m.Source.WebService, m.Source.ContainerPort = c.ComposeFile, c.WebService, c.Port
		if strings.HasSuffix(src, ".yaml") {
			single = "compose.yaml"
			m.Source.ComposeFile = single
		}
		if c.Mode == "create" {
			m.Lifecycle.Allow = []string{"start", "stop", "restart"}
		}
	default:
		return "", errors.New("该类型不支持直接打包")
	}
	if err := m.Validate(false); err != nil {
		return "", err
	}
	dir := filepath.Join(filepath.Dir(out), "source")
	if err := os.Mkdir(dir, 0700); err != nil {
		return "", errors.New("无法创建暂存区")
	}
	if single != "" {
		if err := copySourceFile(src, filepath.Join(dir, single)); err != nil {
			return "", errors.New("无法暂存单文件")
		}
	} else if _, err := importer.ExtractSource(ctx, src, dir); err != nil {
		return "", errors.New("解包失败，请使用 ZIP 或 TAR.GZ 并排除密钥、链接与重复路径")
	}
	prefix := ""
	if c.Type == "static" {
		prefix = "site/"
		if c.StaticDir != "" {
			dir = filepath.Join(dir, c.StaticDir)
		}
		if item, err := os.Stat(filepath.Join(dir, "index.html")); err != nil || !item.Mode().IsRegular() {
			return "", errors.New("发布目录中没有 index.html，请填写归档内的目录，例如 dist")
		}
	} else if item, err := os.Stat(filepath.Join(dir, m.Source.ComposeFile)); err != nil || !item.Mode().IsRegular() {
		return "", errors.New("未找到 Compose 文件，请核对包内相对路径")
	}
	err := buildArchive(out, m, func(zw *zip.Writer) error {
		root, err := os.OpenRoot(dir)
		if err != nil {
			return err
		}
		defer root.Close()
		return fs.WalkDir(root.FS(), ".", func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if d.IsDir() {
				return nil
			}
			info, err := d.Info()
			if err != nil || !info.Mode().IsRegular() || strings.EqualFold(d.Name(), "app.yaml") {
				return errors.New("不支持此归档条目")
			}
			header := zip.FileHeader{Name: prefix + path, Method: zip.Deflate}
			header.SetMode(info.Mode().Perm())
			// 较高压缩比的单文件改用无压缩方式，避免命中导入器的膨胀保护。
			if single != "" {
				header.Method = zip.Store
			}
			entry, err := zw.CreateHeader(&header)
			if err != nil {
				return err
			}
			f, err := root.Open(filepath.FromSlash(path))
			if err != nil {
				return err
			}
			defer f.Close()
			_, err = io.Copy(entry, f)
			return err
		})
	})
	if err != nil {
		return "", errors.New("无法生成安装包，已有 app.yaml 请改用完整应用包")
	}
	if info, err := os.Stat(out); err != nil || info.Size() > importer.MaxArchive {
		return "", errors.New("生成的安装包超过 64 MiB")
	}
	return out, nil
}

// 固定原始工程身份，表单只允许登记已有工程，不能通过编辑把权限转给另一个工程。
func externalPackage(ctx context.Context, adapter adapters.Builtin, c registration, dir string, old manifests.Manifest) (string, error) {
	m := old
	if c.Mode == "create" {
		m = manifests.Manifest{SchemaVersion: 1, ID: c.ID, Kind: c.Type, Startup: "manual", Version: "1.0.0", RouteMode: "strip_prefix", Health: manifests.Health{IntervalSeconds: 15, TimeoutSeconds: 5}}
		m.Source = manifests.Source{Project: c.Project, ComposeDirectory: c.Directory, ComposeFile: c.ComposeFile}
		m.Backup.Mode = "external"
	} else if c.Project != "" || c.Directory != "" || c.ComposeFile != "" {
		return "", errors.New("编辑时不能切换原有工程")
	}
	m.Name, m.Description, m.Path, m.Visibility = c.Name, c.Description, c.Path, c.Visibility
	m.Lifecycle.Allow = append([]string{}, c.Actions...)
	if c.Health != "" {
		m.Health.Path = c.Health
	}
	if c.Version != "" {
		m.Version = c.Version
	}
	if c.Upstream != "" {
		m.Source.Upstream = c.Upstream
	}
	if c.RouteMode != "" {
		m.RouteMode = c.RouteMode
	}
	if !manifests.ValidHTTPOrigin(m.Source.Upstream) {
		return "", errors.New("请填写不含路径或凭据的 HTTP(S) 上游地址")
	}
	source, err := adapter.ReviewExternal(ctx, m.Source)
	if err != nil {
		return "", errors.New("无法读取既有工程，请核对主机上的工程目录、Compose 文件及原工程名")
	}
	m.Source = source
	return inlinePackage(filepath.Join(dir, "app.zip"), m)
}

func copySourceFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	return errors.Join(err, out.Close())
}
