package control

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/double-cloth-studio/PageHub/backend/internal/importer"
	"github.com/double-cloth-studio/PageHub/backend/internal/managed"
	"github.com/double-cloth-studio/PageHub/backend/internal/registry"
)

type githubInput struct {
	Type   string          `json:"type"`
	Source registry.GitHub `json:"source"`
}

func (in githubInput) valid() bool {
	g := in.Source
	return g.ValidSource(in.Type) && g.Revision == "" && g.Filename == "" && g.SHA256 == ""
}

func githubRedirect(req *http.Request, via []*http.Request) error {
	if len(via) > 0 && len(via) < 4 && via[0].URL.Host == "api.github.com" && strings.Contains(via[0].URL.Path, "/releases/assets/") && req.URL.Scheme == "https" && req.URL.User == nil {
		switch req.URL.Host {
		case "release-assets.githubusercontent.com", "objects.githubusercontent.com", "github-releases.githubusercontent.com":
			return nil
		}
	}
	return errors.New("下载地址不在允许的 GitHub 域名内")
}

func githubGet(ctx context.Context, client *http.Client, endpoint, accept, token string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", endpoint, nil)
	if err != nil {
		return nil, errors.New("GitHub 请求地址无效")
	}
	req.Header.Set("Accept", accept)
	req.Header.Set("User-Agent", "PageHub")
	req.Header.Set("Accept-Encoding", "identity")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	res, err := client.Do(req)
	if err != nil {
		return nil, errors.New("无法连接 GitHub，请检查网络和仓库地址")
	}
	if res.StatusCode != http.StatusOK {
		res.Body.Close()
		if res.StatusCode == 429 || res.Header.Get("X-RateLimit-Remaining") == "0" {
			return nil, errors.New("GitHub 访问频率已达上限，请稍后重试")
		}
		return nil, fmt.Errorf("GitHub 返回 %d，请核对公开仓库、版本和访问权限", res.StatusCode)
	}
	return res, nil
}

func githubRead(res *http.Response, limit int64) ([]byte, error) {
	defer res.Body.Close()
	data, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil || len(data) == 0 || int64(len(data)) > limit {
		return nil, errors.New("GitHub 返回内容为空、过大或读取失败")
	}
	return data, nil
}

// 仅向固定的 GHCR 端点申请匿名只读令牌。部署使用经过摘要核对的不可变引用。
func resolveImage(ctx context.Context, client *http.Client, g *registry.GitHub) error {
	query := url.Values{"service": {"ghcr.io"}, "scope": {"repository:" + g.Repository + ":pull"}}
	response, err := githubGet(ctx, client, "https://ghcr.io/token?"+query.Encode(), "application/json", "")
	if err != nil {
		return err
	}
	data, err := githubRead(response, 64<<10)
	var auth struct{ Token string }
	if err != nil || json.Unmarshal(data, &auth) != nil || auth.Token == "" {
		return errors.New("无法读取该公开镜像的拉取授权")
	}
	const accept = "application/vnd.oci.image.index.v1+json, application/vnd.oci.image.manifest.v1+json, application/vnd.docker.distribution.manifest.list.v2+json, application/vnd.docker.distribution.manifest.v2+json"
	res, err := githubGet(ctx, client, "https://ghcr.io/v2/"+g.Repository+"/manifests/"+g.Ref, accept, auth.Token)
	if err != nil {
		return err
	}
	data, err = githubRead(res, 4<<20)
	var meta struct{ SchemaVersion int }
	if err != nil || json.Unmarshal(data, &meta) != nil || meta.SchemaVersion != 2 {
		return errors.New("无法识别容器镜像清单")
	}
	g.SHA256 = fmt.Sprintf("%x", sha256.Sum256(data))
	g.Revision = "sha256:" + g.SHA256
	if res.Header.Get("Docker-Content-Digest") != g.Revision {
		return errors.New("GHCR 清单摘要校验失败")
	}
	return nil
}

type releaseAsset struct {
	ID                  int64
	Name, Digest, State string
	Size                int64
}

func releaseFile(ctx context.Context, client *http.Client, g *registry.GitHub) (releaseAsset, error) {
	var release struct {
		Tag    string `json:"tag_name"`
		Assets []releaseAsset
	}
	var asset releaseAsset
	endpoint := "https://api.github.com/repos/" + g.Repository + "/releases/"
	if g.Ref == "" {
		endpoint += "latest"
	} else {
		endpoint += "tags/" + url.PathEscape(g.Ref)
	}
	res, err := githubGet(ctx, client, endpoint, "application/vnd.github+json", "")
	if err != nil {
		return asset, err
	}
	data, err := githubRead(res, 2<<20)
	if err != nil || json.Unmarshal(data, &release) != nil || !registry.ValidRef(release.Tag) || g.Ref != "" && g.Ref != release.Tag {
		return asset, errors.New("Release 信息无效，请核对版本标签")
	}
	for _, a := range release.Assets {
		if match, _ := path.Match(g.Asset, a.Name); !match || a.State != "uploaded" {
			continue
		}
		if asset.ID != 0 {
			return asset, errors.New("匹配到多个 Release 文件，请补充平台、架构或完整文件名")
		}
		asset = a
	}
	if asset.ID <= 0 {
		return asset, errors.New("没有匹配的 Release 附件，请核对文件名或通配符")
	}
	if asset.Size <= 0 || asset.Size > importer.MaxArchive {
		return asset, errors.New("Release 附件不能为空，最大 64 MiB")
	}
	g.Revision, g.Filename = release.Tag, asset.Name
	return asset, nil
}

type boundedArchive struct {
	w    io.Writer
	size int64
}

func (a *boundedArchive) Write(p []byte) (int, error) {
	if int64(len(p)) > importer.MaxArchive-a.size {
		return 0, errors.New("归档超过 64 MiB")
	}
	n, err := a.w.Write(p)
	a.size += int64(n)
	return n, err
}

// 不使用上游响应提供的任意下载 URL。附件编号、大小和可用的发布摘要均需一致。
func githubArchive(ctx context.Context, client *http.Client, in *githubInput, dir string) (string, int64, error) {
	g := &in.Source
	suffix := ".zip"
	var asset releaseAsset
	var err error
	if g.Kind == "release" {
		asset, err = releaseFile(ctx, client, g)
		if err != nil {
			return "", 0, err
		}
		name := strings.ToLower(asset.Name)
		switch {
		case strings.HasSuffix(name, ".zip"):
		case strings.HasSuffix(name, ".tar.gz") || strings.HasSuffix(name, ".tgz"):
			suffix = ".tar.gz"
		case !g.Package && g.Directory == "" && in.Type == "static" && (strings.HasSuffix(name, ".html") || strings.HasSuffix(name, ".htm")):
			suffix = ".html"
		case !g.Package && g.Directory == "" && in.Type == "compose" && (strings.HasSuffix(name, ".yml") || strings.HasSuffix(name, ".yaml")):
			suffix = ".yaml"
		default:
			return "", 0, errors.New("请匹配 ZIP、TAR.GZ、TGZ 或所选类型支持的单文件")
		}
	}
	filename := filepath.Join(dir, "download"+suffix)
	f, err := os.OpenFile(filename, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return "", 0, errors.New("无法创建暂存文件")
	}
	hash := sha256.New()
	out := &boundedArchive{w: io.MultiWriter(f, hash)}
	if g.Kind == "git" {
		g.Revision, err = managed.CloneGitHub(ctx, *g, in.Type, dir, out)
	} else {
		var res *http.Response
		res, err = githubGet(ctx, client, "https://api.github.com/repos/"+g.Repository+"/releases/assets/"+strconv.FormatInt(asset.ID, 10), "application/octet-stream", "")
		if err == nil {
			_, err = io.Copy(out, io.LimitReader(res.Body, asset.Size+1))
			res.Body.Close()
			if err != nil || out.size != asset.Size {
				err = errors.New("Release 附件下载不完整")
			}
		}
	}
	closeErr := f.Close()
	if err != nil {
		return "", 0, err
	}
	g.SHA256 = hex.EncodeToString(hash.Sum(nil))
	if closeErr != nil || out.size == 0 || asset.Digest != "" && asset.Digest != "sha256:"+g.SHA256 {
		return "", 0, errors.New("GitHub 文件大小或摘要校验失败")
	}
	if g.Directory == "" {
		return filename, out.size, nil
	}

	// 仅在受限解包完成后选择子目录，避免子项目获取同仓库中的其他文件。
	tree := filepath.Join(dir, "tree")
	if os.Mkdir(tree, 0700) != nil {
		return "", 0, errors.New("无法准备子目录")
	}
	if _, err = importer.ExtractSource(ctx, filename, tree); err != nil {
		return "", 0, errors.New("无法展开源码，请检查大小、软链接和保留文件")
	}
	selected := filepath.Join(tree, g.Directory)
	if st, e := os.Stat(selected); e != nil || !st.IsDir() {
		return "", 0, errors.New("未找到指定的源码子目录")
	}
	filename = filepath.Join(dir, "selected.zip")
	f, err = os.OpenFile(filename, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return "", 0, errors.New("无法准备子目录归档")
	}
	zw := zip.NewWriter(&boundedArchive{w: f})
	err = errors.Join(zw.AddFS(os.DirFS(selected)), zw.Close(), f.Close())
	if err != nil {
		return "", 0, errors.New("子目录打包失败或超过 64 MiB")
	}
	return filename, out.size, nil
}
