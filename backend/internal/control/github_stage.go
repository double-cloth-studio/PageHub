package control

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/double-cloth-studio/PageHub/backend/internal/httpapi"
	"github.com/double-cloth-studio/PageHub/backend/internal/importer"
	"github.com/double-cloth-studio/PageHub/backend/internal/registry"
)

func (m *Manager) resolveGitHub(w http.ResponseWriter, r *http.Request) {
	if !m.authorized(w, r) {
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	var input githubInput
	if httpapi.Decode(w, r, 4096, &input) != nil || !input.valid() {
		httpapi.Fail(w, 400, "请核对 GitHub 来源、类型和相对目录")
		return
	}
	// 源码拉取允许比普通请求更长的等待时间，仍受独立的请求超时约束。
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(2 * time.Minute))
	ctx, cancel := context.WithTimeout(r.Context(), 110*time.Second)
	defer cancel()
	body, _ := json.Marshal(input)
	var receipt uploadReceipt
	if err := m.Runner.Call(ctx, "POST", "/github/resolve", bytes.NewReader(body), &receipt); err != nil {
		httpapi.Fail(w, 409, "读取 GitHub 失败，请检查 Runner 网络或稍后重试")
		return
	}
	if receipt.Problem != "" {
		httpapi.Fail(w, 409, receipt.Problem)
		return
	}
	if receipt.GitHub == nil || !receipt.GitHub.Valid(input.Type) || receipt.Token == "" || receipt.SHA256 != receipt.GitHub.SHA256 {
		httpapi.Fail(w, 409, "来源校验失败，请重新获取")
		return
	}
	httpapi.JSON(w, 200, receipt)
}

func (s *archiveStore) resolveGitHub(w http.ResponseWriter, r *http.Request) {
	var input githubInput
	if httpapi.Decode(w, r, 4096, &input) != nil || !input.valid() {
		httpapi.Fail(w, 400, "GitHub 来源无效")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 105*time.Second)
	defer cancel()
	result, err := s.stageGitHub(ctx, &http.Client{CheckRedirect: githubRedirect}, input)
	if err != nil {
		result = uploadReceipt{Problem: err.Error()}
	}
	httpapi.JSON(w, 200, result)
}

func (s *archiveStore) stageGitHub(ctx context.Context, client *http.Client, in githubInput) (uploadReceipt, error) {
	var result uploadReceipt
	if !in.valid() {
		return result, errors.New("GitHub 来源无效")
	}
	select {
	case s.slots <- struct{}{}:
	default:
		return result, errors.New("暂存数量已达上限，请先关闭其他配置窗口")
	}
	saved := false
	defer func() {
		if !saved {
			<-s.slots
		}
	}()
	g := &in.Source
	var filename string
	if g.Kind == "ghcr" {
		if err := resolveImage(ctx, client, g); err != nil {
			return result, err
		}
		result.Image = "ghcr.io/" + g.Repository + "@" + g.Revision
	} else {
		dir, err := os.MkdirTemp("", "pagehub-github-")
		if err != nil {
			return result, errors.New("无法创建 GitHub 暂存区")
		}
		defer os.RemoveAll(dir)
		filename, result.Bytes, err = githubArchive(ctx, client, &in, dir)
		if err != nil {
			return result, err
		}
		if g.Package {
			m, e := inspectManifest(ctx, filename)
			if e != nil || m.Kind != in.Type {
				return result, errors.New("请核对安装包根目录的 app.yaml 和应用类型")
			}
			result.ID, result.Kind = m.ID, m.Kind
		}
		if in.Type == "node" {
			result.Scripts, err = importer.NodeScripts(ctx, filename)
			if err != nil || len(result.Scripts) == 0 {
				return result, errors.New("未找到 npm 脚本，请核对 package.json 所在的源码目录")
			}
		}
	}
	if !g.Valid(in.Type) || ctx.Err() != nil {
		return result, errors.New("读取超时或版本无效，请检查来源")
	}
	if filename != "" {
		target := filepath.Join(os.TempDir(), "pagehub-github-"+rand.Text()+"-"+filepath.Base(filename))
		if os.Rename(filename, target) != nil {
			return result, errors.New("暂存 GitHub 文件失败")
		}
		filename = target
	}
	token := rand.Text()
	s.files.Store(token, stagedArchive{path: filename, kind: in.Type, source: g})
	time.AfterFunc(20*time.Minute, func() { s.discard(token) })
	saved = true
	result.GitHub, result.SHA256, result.Token = g, g.SHA256, token
	return result, nil
}

// 来源始终取自 Runner 保管的暂存项。前端无法把普通上传标记为可从 GitHub 更新。
func (s *archiveStore) bindSource(c *registration, old registry.Record) (*registry.GitHub, error) {
	if c.Mode == "remove" {
		return nil, nil
	}
	var source *registry.GitHub
	if entry, ok := s.files.Load(c.Archive); ok {
		f := entry.(stagedArchive)
		if f.source != nil {
			if f.kind != c.Type || c.StaticDir != "" {
				return nil, errors.New("来源与部署配置不匹配")
			}
			source = f.source
		}
	}
	if c.Refresh {
		if c.Mode != "replace" {
			return nil, errors.New("只能更新已登记的应用")
		}
		m := old.Manifest
		if old.Managed != nil || source == nil || old.GitHub == nil || !sameGitHub(*source, *old.GitHub) {
			return nil, errors.New("来源已变更或暂存已过期，请刷新后重试")
		}
		if source.SHA256 == old.GitHub.SHA256 {
			return nil, errors.New("该版本已经登记，无需重复提交")
		}
		// 一键更新只切换产物，从锁定的现有登记恢复所有路由和部署参数。
		*c = registration{ID: m.ID, Type: c.Type, Mode: "replace", Refresh: true, Archive: c.Archive, Name: m.Name, Description: m.Description, Path: m.Path, Startup: m.Startup, Visibility: m.Visibility, Health: m.Health.Path, Port: m.Source.ContainerPort, Version: m.Version, RouteMode: m.RouteMode, Fallback: m.Source.Fallback, ComposeFile: m.Source.ComposeFile, WebService: m.Source.WebService, Script: old.NpmScript}
	}
	if source != nil {
		c.Files = !source.Package && (c.Type == "static" || c.Type == "compose")
		if source.Kind == "ghcr" {
			c.Image = "ghcr.io/" + source.Repository + "@" + source.Revision
			c.Archive = ""
		}
		if c.Type == "compose" && (strings.HasSuffix(strings.ToLower(source.Filename), ".yml") || strings.HasSuffix(strings.ToLower(source.Filename), ".yaml")) {
			c.ComposeFile = "compose.yaml"
		}
	}
	return source, nil
}

func sameGitHub(a, b registry.GitHub) bool {
	return a.Kind == b.Kind && a.Repository == b.Repository && a.Ref == b.Ref && a.Directory == b.Directory && a.Asset == b.Asset && a.Package == b.Package
}
