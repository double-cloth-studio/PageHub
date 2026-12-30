package registry

import (
	"regexp"
	"strings"

	"github.com/double-cloth-studio/PageHub/backend/internal/manifests"
)

// GitHub 只记录公开来源和定位版本的非敏感信息，不保留临时下载地址或凭据。
type GitHub struct {
	Kind       string `json:"kind"`
	Repository string `json:"repository"`
	Ref        string `json:"ref,omitempty"`
	Asset      string `json:"asset,omitempty"`
	Directory  string `json:"directory,omitempty"`
	Package    bool   `json:"package,omitempty"`
	Revision   string `json:"revision,omitempty"`
	Filename   string `json:"filename,omitempty"`
	SHA256     string `json:"sha256,omitempty"`
}

var (
	githubRepo  = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9-]{0,38}/[a-zA-Z0-9_.-]{1,100}$`)
	githubImage = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,38}(/[a-z0-9]+([._-]+[a-z0-9]+)*)+$`)
	githubTag   = regexp.MustCompile(`^[a-zA-Z0-9_][a-zA-Z0-9_.-]{0,127}$`)
	githubFile  = regexp.MustCompile(`^[a-zA-Z0-9_.*+-]{1,200}$`)
	githubRef   = regexp.MustCompile(`^[a-zA-Z0-9_][a-zA-Z0-9_./+-]{0,198}$`)
)

func ValidRef(s string) bool {
	return githubRef.MatchString(s) && !strings.Contains(s, "..") && !strings.Contains(s, "//") && !strings.HasSuffix(s, "/") && !strings.HasSuffix(s, ".") && !strings.HasSuffix(s, ".lock")
}

func (g GitHub) ValidSource(kind string) bool {
	if g.Kind == "ghcr" {
		return kind == "image" && !g.Package && g.Asset == "" && g.Directory == "" && len(g.Repository) <= 220 && githubImage.MatchString(g.Repository) && githubTag.MatchString(g.Ref)
	}
	if !githubRepo.MatchString(g.Repository) || strings.Contains(g.Repository, "..") || strings.HasSuffix(g.Repository, "/.") ||
		g.Ref != "" && !ValidRef(g.Ref) || g.Directory != "" && (len(g.Directory) > 250 || !manifests.RelativeFile(g.Directory)) {
		return false
	}
	switch kind {
	case "image":
		if !g.Package {
			return false
		}
	case "node":
		if g.Package {
			return false
		}
	case "static", "compose":
	default:
		return false
	}
	switch g.Kind {
	case "git":
		return g.Asset == ""
	case "release":
		return githubFile.MatchString(g.Asset) && strings.Count(g.Asset, "*") <= 1
	}
	return false
}

func (g GitHub) Valid(kind string) bool {
	if !g.ValidSource(kind) || !digestPattern.MatchString(g.SHA256) {
		return false
	}
	switch g.Kind {
	case "git":
		return commitPattern.MatchString(g.Revision) && g.Filename == ""
	case "ghcr":
		return g.Revision == "sha256:"+g.SHA256 && g.Filename == ""
	case "release":
		return ValidRef(g.Revision) && githubFile.MatchString(g.Filename) && !strings.Contains(g.Filename, "*")
	}
	return false
}
