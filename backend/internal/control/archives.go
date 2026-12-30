package control

import (
	"archive/zip"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/double-cloth-studio/PageHub/backend/internal/httpapi"
	"github.com/double-cloth-studio/PageHub/backend/internal/importer"
	"github.com/double-cloth-studio/PageHub/backend/internal/manifests"
	"github.com/double-cloth-studio/PageHub/backend/internal/registry"
)

type archiveCancellation struct {
	Token string `json:"token"`
}

type stagedArchive struct {
	path   string
	kind   string
	source *registry.GitHub
}

type uploadReceipt struct {
	GitHub  *registry.GitHub `json:"github,omitempty"`
	Bytes   int64            `json:"bytes,omitempty"`
	Image   string           `json:"image,omitempty"`
	Token   string           `json:"token"`
	ID      string           `json:"id,omitempty"`
	Kind    string           `json:"kind,omitempty"`
	Scripts []string         `json:"scripts,omitempty"`
	Problem string           `json:"problem,omitempty"`
	SHA256  string           `json:"sha256"`
}

// 只向管理端发放临时凭据，上传目录和实际文件名完全由 Runner 选择。
type archiveStore struct {
	slots chan struct{}
	files sync.Map
}

func archiveFormat(format string) bool {
	return format == "zip" || format == "tar.gz" || format == "html" || format == "yaml"
}

func (s *archiveStore) discard(token string) {
	if file, ok := s.files.LoadAndDelete(token); ok {
		if path := file.(stagedArchive).path; path != "" {
			os.Remove(path)
		}
		<-s.slots
	}
}

func (s *archiveStore) upload(w http.ResponseWriter, r *http.Request) {
	format := r.PathValue("format")
	if !archiveFormat(format) {
		httpapi.Fail(w, 400, "归档格式无效")
		return
	}
	select {
	case s.slots <- struct{}{}:
	default:
		httpapi.Fail(w, 429, "暂存数量已达上限")
		return
	}
	saved := false
	defer func() {
		if !saved {
			<-s.slots
		}
	}()
	f, err := os.CreateTemp("", "pagehub-upload-*."+format)
	if err != nil {
		httpapi.Fail(w, 500, "暂存失败")
		return
	}
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(f, h), io.LimitReader(r.Body, importer.MaxArchive+1))
	closeErr := f.Close()
	if err != nil || closeErr != nil || n == 0 || n > importer.MaxArchive {
		os.Remove(f.Name())
		httpapi.Fail(w, 400, "上传失败或超过大小限制")
		return
	}
	var scripts []string
	receipt := uploadReceipt{}
	if r.URL.Query().Get("manifest") == "1" {
		m, e := inspectManifest(r.Context(), f.Name())
		if e != nil {
			os.Remove(f.Name())
			httpapi.JSON(w, 200, uploadReceipt{Problem: "无法读取安装包，请核对根目录 app.yaml 和归档结构"})
			return
		}
		receipt.ID, receipt.Kind = m.ID, m.Kind
	}
	if r.URL.Query().Get("node") == "1" {
		scripts, err = importer.NodeScripts(r.Context(), f.Name())
		if err != nil || len(scripts) == 0 {
			os.Remove(f.Name())
			httpapi.JSON(w, 200, uploadReceipt{Problem: "源码根目录需有 package.json 并定义可用的 npm 脚本，或提供 server.js"})
			return
		}
	}
	token := rand.Text()
	s.files.Store(token, stagedArchive{path: f.Name()})
	saved = true
	time.AfterFunc(20*time.Minute, func() { s.discard(token) })
	receipt.Token, receipt.Scripts, receipt.SHA256 = token, scripts, hex.EncodeToString(h.Sum(nil))
	httpapi.JSON(w, 200, receipt)
}

func (m *Manager) uploadArchive(w http.ResponseWriter, r *http.Request) {
	if !m.authorized(w, r) {
		return
	}
	format := r.PathValue("format")
	if !archiveFormat(format) || r.Header.Get("Content-Type") != "application/octet-stream" || r.ContentLength == 0 || r.ContentLength > importer.MaxArchive {
		httpapi.Fail(w, 400, "请上传支持的文件，最大 64 MiB")
		return
	}
	if r.URL.Query().Get("node") == "1" {
		format += "?node=1"
	} else if r.URL.Query().Get("manifest") == "1" {
		format += "?manifest=1"
	}
	var receipt uploadReceipt
	if err := m.Runner.Call(r.Context(), "POST", "/archives/"+format, http.MaxBytesReader(w, r.Body, importer.MaxArchive), &receipt); err != nil || (receipt.Token == "" && receipt.Problem == "") {
		httpapi.Fail(w, 409, "暂存失败，请检查文件大小或等待已上传的文件过期")
		return
	}
	if receipt.Problem != "" {
		httpapi.Fail(w, 400, receipt.Problem)
		return
	}
	httpapi.JSON(w, 200, receipt)
}

func (s *archiveStore) prepare(ctx context.Context, c registration, dir string, previous manifests.Manifest) (string, error) {
	if c.Mode == "replace" {
		if c.Port == 0 {
			c.Port = previous.Source.ContainerPort
		}
		if c.Health == "" {
			c.Health = previous.Health.Path
		}
	}
	out := filepath.Join(dir, "app.zip")
	if c.Archive != "" {
		value, ok := s.files.Load(c.Archive)
		if !ok {
			return "", errors.New("上传已过期，请重新选择文件")
		}
		path := value.(stagedArchive).path
		if c.Files {
			return sourcePackage(ctx, c, path, out, previous)
		}
		if c.Type != "node" {
			return path, nil
		}
		source := filepath.Join(dir, "source")
		if os.Mkdir(source, 0700) != nil {
			return "", errors.New("无法准备 Node 源码")
		}
		if _, err := importer.ExtractSource(ctx, path, source); err != nil {
			return "", errors.New("无法解压 Node 源码，请检查归档结构")
		}
		if err := importer.PackNode(ctx, source, out, importer.NodeOptions{ID: c.ID, Name: c.Name, Path: c.Path, Health: c.Health, Port: c.Port, Script: c.Script}); err != nil {
			return "", errors.New("请检查根目录的 package.json、所选脚本、端口和路径")
		}
		return out, nil
	}
	if c.Mode == "replace" {
		// 表单更新只覆盖明确修改的字段，原备份、健康策略、可见性和生命周期保持不变。
		m := previous
		m.Name, m.Description, m.Path, m.Startup = c.Name, c.Description, c.Path, c.Startup
		m.Health.Path = c.Health
		if c.Version != "" {
			m.Version = c.Version
		}
		if c.Visibility != "" {
			m.Visibility = c.Visibility
		}
		if c.RouteMode != "" {
			m.RouteMode = c.RouteMode
		}
		switch c.Type {
		case "image":
			if c.Image != "" {
				m.Source.Image = c.Image
			}
			m.Source.ContainerPort = c.Port
		case "external":
			if c.Upstream != "" {
				m.Source.Upstream = c.Upstream
			}
		default:
			return "", errors.New("请上传所选类型的应用包")
		}
		return inlinePackage(out, m)
	}
	m := manifests.Manifest{SchemaVersion: 1, ID: c.ID, Name: c.Name, Description: c.Description, Kind: c.Type, Version: "1.0.0", Path: c.Path, Startup: c.Startup, Visibility: c.Visibility, RouteMode: c.RouteMode, Health: manifests.Health{Path: c.Health, IntervalSeconds: 15, TimeoutSeconds: 5}}
	if c.Version != "" {
		m.Version = c.Version
	}
	switch c.Type {
	case "external":
		m.Backup.Mode = "external"
		m.Source.Upstream = c.Upstream
		m.Lifecycle.Allow = []string{}
	case "image":
		m.Backup.Mode = "none"
		m.Source.Image = c.Image
		m.Source.ContainerPort = c.Port
		m.Lifecycle.Allow = []string{"start", "stop", "restart"}
	default:
		return "", errors.New("请上传所选类型的应用包")
	}
	return inlinePackage(out, m)
}

func inlinePackage(out string, m manifests.Manifest) (string, error) {
	if err := m.Validate(false); err != nil {
		return "", err
	}
	if err := manifestArchive(out, m); err != nil {
		return "", errors.New("无法生成应用包")
	}
	return out, nil
}

// 不写入构建时间，同样的清单在预览和执行时得到相同的归档摘要。
func manifestArchive(path string, m manifests.Manifest) error {
	return buildArchive(path, m, nil)
}

func buildArchive(path string, m manifests.Manifest, add func(*zip.Writer) error) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	zw := zip.NewWriter(f)
	entry, err := zw.Create("app.yaml")
	if err == nil {
		err = json.NewEncoder(entry).Encode(m)
	}
	if err == nil && add != nil {
		err = add(zw)
	}
	return errors.Join(err, zw.Close(), f.Close())
}
