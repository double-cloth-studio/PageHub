package desired

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/double-cloth-studio/PageHub/backend/internal/manifests"
	"gopkg.in/yaml.v3"
)

type Config struct {
	SchemaVersion        int      `yaml:"schema_version" json:"schema_version"`
	Platform             Platform `yaml:"platform" json:"platform"`
	Update               Update   `yaml:"update" json:"update"`
	ApprovedRepositories []string `yaml:"approved_repositories,omitempty" json:"approved_repositories,omitempty"`
	Apps                 []App    `yaml:"apps" json:"apps"`
}

type Platform struct {
	Name         string   `yaml:"name" json:"name"`
	Repository   string   `yaml:"repository" json:"repository"`
	Branch       string   `yaml:"branch" json:"branch"`
	Root         string   `yaml:"root" json:"root"`
	SourceDir    string   `yaml:"source_dir" json:"source_dir"`
	PublicOrigin string   `yaml:"public_origin" json:"public_origin"`
	Gateway      Endpoint `yaml:"gateway" json:"gateway"`
	Admin        Endpoint `yaml:"admin" json:"admin"`
	Tunnel       Tunnel   `yaml:"tunnel,omitempty" json:"tunnel,omitzero"`
}

type Endpoint struct {
	Bind string `yaml:"bind" json:"bind"`
	Port int    `yaml:"port" json:"port"`
}

type Tunnel struct {
	Provider    string `yaml:"provider" json:"provider"`
	Mode        string `yaml:"mode" json:"mode"`
	LocalTarget string `yaml:"local_target" json:"local_target"`
}

type Update struct {
	DefaultBranch      string `yaml:"default_branch" json:"default_branch"`
	Mode               string `yaml:"mode" json:"mode"`
	VerifyHealth       bool   `yaml:"verify_health" json:"verify_health"`
	RetainReleases     int    `yaml:"retain_releases" json:"retain_releases"`
	BackupBeforeUpdate bool   `yaml:"backup_before_update" json:"backup_before_update"`
}

type App struct {
	ID          string            `yaml:"id" json:"id"`
	Name        string            `yaml:"name" json:"name"`
	Description string            `yaml:"description,omitempty" json:"description,omitempty"`
	IconPath    string            `yaml:"icon_path,omitempty" json:"icon_path,omitempty"`
	Enabled     bool              `yaml:"enabled" json:"enabled"`
	Path        string            `yaml:"path" json:"path"`
	Source      Source            `yaml:"source" json:"source"`
	Deployment  Deployment        `yaml:"deployment" json:"deployment"`
	Settings    map[string]string `yaml:"settings" json:"settings,omitempty"`
	Persistence Persistence       `yaml:"persistence" json:"persistence"`
	Startup     string            `yaml:"startup" json:"startup"`
}

type Source struct {
	Type        string   `yaml:"type" json:"type"`
	Repository  string   `yaml:"repository" json:"repository"`
	Branch      string   `yaml:"branch" json:"branch"`
	SparsePaths []string `yaml:"sparse_paths" json:"sparse_paths,omitempty"`
}

type Deployment struct {
	Driver       string   `yaml:"driver" json:"driver"`
	Project      string   `yaml:"project" json:"project,omitempty"`
	ComposeFiles []string `yaml:"compose_files" json:"compose_files,omitempty"`
	Service      string   `yaml:"service" json:"service,omitempty"`
	HealthPath   string   `yaml:"health_path,omitempty" json:"health_path,omitempty"`
	UpstreamPort int      `yaml:"upstream_port" json:"upstream_port,omitempty"`
	IngressAlias string   `yaml:"ingress_alias" json:"ingress_alias,omitempty"`
	RouteMode    string   `yaml:"route_mode" json:"route_mode"`
	Publish      Publish  `yaml:"publish" json:"publish,omitempty"`
}

type Publish struct {
	SourceFile string `yaml:"source_file" json:"source_file,omitempty"`
	TargetFile string `yaml:"target_file" json:"target_file,omitempty"`
}

type Persistence struct {
	Kind              string `yaml:"kind" json:"kind"`
	Volume            string `yaml:"volume" json:"volume,omitempty"`
	Mount             string `yaml:"mount,omitempty" json:"mount,omitempty"`
	BackupDriver      string `yaml:"backup_driver" json:"backup_driver,omitempty"`
	RetainOnUninstall bool   `yaml:"retain_on_uninstall" json:"retain_on_uninstall"`
}

const PlatformRepository = "https://github.com/double-cloth-studio/PageHub.git"

var repositoryPattern = regexp.MustCompile(`^https://github\.com/[a-zA-Z0-9][a-zA-Z0-9-]{0,38}/[a-zA-Z0-9_][a-zA-Z0-9_.-]{0,99}\.git$`)

var branchPattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._/-]{0,127}$`)
var rootPattern = regexp.MustCompile(`^/[a-zA-Z0-9/_-]+$`)

func Load(file string) (Config, error) {
	b, err := os.ReadFile(file)
	if err != nil {
		return Config{}, err
	}
	return Decode(b)
}

func Decode(data []byte) (Config, error) {
	return decode(data, &yaml.Node{})
}

func field(node *yaml.Node, key string) *yaml.Node {
	for i := 0; i+1 < len(node.Content); i += 2 {
		if node.Content[i].Value == key {
			return node.Content[i+1]
		}
	}
	return nil
}

func decode(data []byte, document *yaml.Node) (Config, error) {
	if err := yaml.Unmarshal(data, document); err != nil {
		return Config{}, errors.New("配置 YAML 格式无效（内容已隐藏）")
	}
	if len(document.Content) != 1 || document.Content[0].Kind != yaml.MappingNode {
		return Config{}, errors.New("配置缺少根对象")
	}
	if platform := field(document.Content[0], "platform"); platform != nil {
		if tunnel := field(platform, "tunnel"); tunnel != nil && (tunnel.Kind != yaml.MappingNode || field(tunnel, "provider") == nil || field(tunnel, "mode") == nil || field(tunnel, "local_target") == nil || field(tunnel, "provider").Value == "") {
			return Config{}, errors.New("请省略 tunnel 或填写完整外部隧道")
		}
	}
	apps := field(document.Content[0], "apps")
	if apps == nil || (apps.Kind != yaml.SequenceNode && apps.Tag != "!!null") {
		return Config{}, errors.New("apps 必须为数组，没有应用时请使用 []")
	}
	for _, app := range apps.Content {
		if enabled := field(app, "enabled"); enabled == nil || enabled.Tag != "!!bool" {
			return Config{}, errors.New("每个应用须显式声明布尔 enabled")
		}
		settings := field(app, "settings")
		if settings == nil {
			continue
		}
		if settings.Kind == yaml.AliasNode {
			settings = settings.Alias
		}
		if settings.Tag == "!!null" {
			continue
		}
		if settings.Kind != yaml.MappingNode {
			return Config{}, errors.New("settings 必须为对象")
		}
		for k := 1; k < len(settings.Content); k += 2 {
			if settings.Content[k].Tag != "!!str" {
				return Config{}, errors.New("settings 的值须显式使用字符串")
			}
		}
	}
	c := Config{Update: Update{DefaultBranch: "main", Mode: "manual", VerifyHealth: true, RetainReleases: 3, BackupBeforeUpdate: true}}
	d := yaml.NewDecoder(bytes.NewReader(data))
	d.KnownFields(true)
	if err := d.Decode(&c); err != nil {
		return c, errors.New("pagehub.yaml 解析失败，请核对字段和类型（配置内容已隐藏）")
	}
	var extra any
	if d.Decode(&extra) != io.EOF {
		return c, errors.New("配置只允许一个 YAML 文档")
	}
	if c.Platform.Branch == "" {
		c.Platform.Branch = c.Update.DefaultBranch
	}
	// 将快照中的 apps: null 规范化为空数组，保证保存与计划摘要使用相同表示。
	if c.Apps == nil {
		c.Apps = []App{}
	}
	for i := range c.Apps {
		if c.Apps[i].Source.Branch == "" {
			c.Apps[i].Source.Branch = c.Update.DefaultBranch
		}
		if c.Apps[i].Startup == "" {
			c.Apps[i].Startup = "always"
		}
	}
	return c, c.Validate()
}

// DisableApp 返回用于回退的原配置和保留注释的候选 YAML。应用已从配置移除时保留输入。
func DisableApp(data []byte, id string) (Config, []byte, error) {
	var document yaml.Node
	original, err := decode(data, &document)
	if err != nil {
		return Config{}, nil, err
	}
	for i, app := range original.Apps {
		if app.ID == id && app.Enabled {
			node := field(document.Content[0], "apps").Content[i]
			field(node, "enabled").Value = "false"
			updated, err := yaml.Marshal(&document)
			return original, updated, err
		}
	}
	return original, data, nil
}

func validBranch(branch string) bool {
	for _, part := range strings.Split(branch, "/") {
		if strings.HasPrefix(part, ".") || strings.HasSuffix(part, ".") || strings.HasSuffix(part, ".lock") {
			return false
		}
	}
	return branchPattern.MatchString(branch) && !strings.Contains(branch, "..") && !strings.Contains(branch, "//") && !strings.HasSuffix(branch, "/") && !strings.HasSuffix(branch, ".lock")
}

func (c Config) Validate() error {
	p := c.Platform
	if c.SchemaVersion != 1 || strings.TrimSpace(p.Name) == "" {
		return errors.New("schema_version 或平台名称无效")
	}
	if p.Repository != PlatformRepository || !validBranch(p.Branch) || !validBranch(c.Update.DefaultBranch) {
		return errors.New("平台仓库须为审核过的 PageHub HTTPS 仓库，分支须合法")
	}
	if !rootPattern.MatchString(p.Root) || path.Clean(p.Root) != p.Root || p.Root == "/" || p.SourceDir != p.Root+"/sources/pagehub" {
		return errors.New("平台 root 或 source_dir 无效")
	}
	if strings.Contains(p.PublicOrigin, "_") || !manifests.ValidHTTPOrigin(p.PublicOrigin) {
		return errors.New("public_origin 必须为完整 HTTP(S) Origin，端口范围为 1..65535，不允许路径和凭据")
	}
	for _, endpoint := range []Endpoint{p.Gateway, p.Admin} {
		if endpoint.Bind != "127.0.0.1" || endpoint.Port < 1024 || endpoint.Port > 65535 {
			return errors.New("网关和管理端须绑定 127.0.0.1，端口范围为 1024..65535")
		}
	}
	// 入口由宿主机选择。旧配置声明外部隧道时，仍然只能指向本机公开网关。
	if p.Gateway.Port == p.Admin.Port || (p.Tunnel != (Tunnel{}) && (p.Tunnel.Mode != "external" || p.Tunnel.Provider != "sakurafrp" || p.Tunnel.LocalTarget != fmt.Sprintf("127.0.0.1:%d", p.Gateway.Port))) {
		return errors.New("端口冲突或外部隧道目标不匹配")
	}
	if c.Update.Mode != "manual" || !c.Update.VerifyHealth || !c.Update.BackupBeforeUpdate || c.Update.RetainReleases < 2 || c.Update.RetainReleases > 100 {
		return errors.New("更新必须为 manual、验证健康且更新前备份，保留版本数为 2..100")
	}
	approved := make(map[string]bool, len(c.ApprovedRepositories))
	for _, repo := range c.ApprovedRepositories {
		if !validRepository(repo) || approved[repo] {
			return errors.New("已审核仓库列表含重复或无效的 GitHub HTTPS 地址")
		}
		approved[repo] = true
	}
	projects := map[string]bool{}
	aliases := map[string]bool{}
	ids := make(map[string]bool, len(c.Apps))
	paths := make([]string, len(c.Apps))
	for i, a := range c.Apps {
		if err := a.Validate(p.PublicOrigin); err != nil {
			return fmt.Errorf("应用 %d: %w", i+1, err)
		}
		if !approved[a.Source.Repository] {
			return fmt.Errorf("应用 %s 的仓库未列入 approved_repositories", a.ID)
		}
		if ids[a.ID] {
			return errors.New("应用 ID 重复")
		}
		ids[a.ID] = true
		paths[i] = a.Path
		if a.Deployment.Driver == "managed-compose" {
			if projects[a.Deployment.Project] || aliases[a.Deployment.IngressAlias] {
				return errors.New("Compose 项目名或网络别名重复")
			}
			projects[a.Deployment.Project], aliases[a.Deployment.IngressAlias] = true, true
		}
	}
	// 所有路径均以斜杠结尾。排序后，重叠路径必然出现在父路径之后的相邻位置。
	slices.Sort(paths)
	for i := 1; i < len(paths); i++ {
		if strings.HasPrefix(paths[i], paths[i-1]) {
			return errors.New("应用路径重复、重叠")
		}
	}
	return nil
}

func validRepository(repository string) bool {
	return repositoryPattern.MatchString(repository) && !strings.Contains(repository, "..")
}

func (a App) VolumeName() string {
	return a.Deployment.Project + "_" + a.Persistence.Volume
}

func (a App) HealthPath() string {
	if a.Deployment.HealthPath == "" {
		return "/"
	}
	return a.Deployment.HealthPath
}

func (a App) Validate(origin string) error {
	m := manifests.Manifest{SchemaVersion: 1, ID: a.ID, Name: a.Name, Description: a.Description, IconPath: a.IconPath, Version: "config", Kind: "static", Path: a.Path, Startup: "always", Visibility: "public", RouteMode: a.Deployment.RouteMode, Source: manifests.Source{StaticDir: "dist"}, Health: manifests.Health{Path: "/", TimeoutSeconds: 5, IntervalSeconds: 15}}
	m.Backup.Mode = "none"
	if a.Deployment.Driver == "managed-compose" {
		m.Kind = "compose"
		m.Source = manifests.Source{ComposeFile: "pagehub.runtime.json", WebService: a.Deployment.Service, ContainerPort: a.Deployment.UpstreamPort}
		m.Health.Path = a.HealthPath()
	}
	if err := m.Validate(false); err != nil {
		return err
	}
	if a.ID == "self" || a.ID == "pagehub" || a.Source.Type != "git" || !validRepository(a.Source.Repository) || !validBranch(a.Source.Branch) || (a.Startup != "always" && a.Startup != "manual") {
		return errors.New("应用 ID、Git 来源、分支或 startup 无效")
	}
	for _, file := range a.Source.SparsePaths {
		if !manifests.RelativeFile(file) {
			return errors.New("sparse_paths 必须为仓库内路径")
		}
	}
	d := a.Deployment
	switch d.Driver {
	case "managed-static":
		if a.Startup != "always" {
			return errors.New("静态应用 startup 须为 always，启停通过公开路由控制")
		}
		if d.HealthPath != "" || a.Persistence.Mount != "" || !manifests.RelativeFile(d.Publish.SourceFile) || !manifests.RelativeFile(d.Publish.TargetFile) || d.Project != "" || len(d.ComposeFiles) > 0 || d.Service != "" || d.UpstreamPort != 0 || d.IngressAlias != "" || len(a.Settings) > 0 || a.Persistence.Kind != "none" || a.Persistence.Volume != "" || a.Persistence.BackupDriver != "" {
			return errors.New("managed-static 来源或发布字段无效")
		}
		if len(a.Source.SparsePaths) > 0 && (len(a.Source.SparsePaths) != 1 || a.Source.SparsePaths[0] != d.Publish.SourceFile) {
			return errors.New("静态稀疏获取须精确匹配 source_file")
		}
	case "managed-compose":
		if strings.HasPrefix(d.IngressAlias, "pagehub-") {
			return errors.New("ingress_alias 不能占用 pagehub- 平台保留前缀")
		}
		if !strings.HasPrefix(origin, "https://") || !manifests.ValidHTTPOrigin(origin) {
			return errors.New("托管 Compose 要求 HTTPS public_origin")
		}
		if len(strings.TrimSuffix(a.Path, "/")) > 256 {
			return errors.New("托管应用的公开基路径最长为 256 个字符")
		}
		if !manifests.ValidProject(d.Project) || strings.HasPrefix(d.Project, "pagehub-") || !manifests.IDPattern.MatchString(d.IngressAlias) || len(a.Source.SparsePaths) > 0 || d.Publish.SourceFile != "" || d.Publish.TargetFile != "" {
			return errors.New("managed-compose 项目、别名或来源字段无效")
		}
		if len(d.ComposeFiles) == 0 {
			return errors.New("托管 Compose 需要源码中的配置文件")
		}
		for i, file := range d.ComposeFiles {
			if !manifests.RelativeFile(file) || slices.Contains(d.ComposeFiles[:i], file) {
				return errors.New("compose_files 必须是不重复的仓库内路径")
			}
		}
		p := a.Persistence
		if p.Kind != "compose-volume" || !manifests.ValidProject(p.Volume) || !strings.HasPrefix(p.Mount, "/") || !manifests.RelativeFile(strings.TrimPrefix(p.Mount, "/")) || strings.Contains(p.Mount, "docker.sock") || p.BackupDriver != "volume" || !p.RetainOnUninstall {
			return errors.New("托管 Compose 须声明稳定的具名卷、容器内绝对挂载路径、卷备份和卸载保留")
		}
		allowed := a.Environment(origin)
		for key, value := range a.Settings {
			if derived, ok := allowed[key]; !ok || value != derived {
				return errors.New("settings 只允许与平台派生值一致的公开设置")
			}
		}
	default:
		return errors.New("deployment.driver 无效")
	}
	return nil
}

func Digest(value any) string {
	b, _ := json.Marshal(value)
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func (a App) Environment(origin string) map[string]string {
	u, _ := url.Parse(origin)
	return map[string]string{
		"COMPOSE_PROJECT_NAME":    a.Deployment.Project,
		"SITE_DOMAIN":             u.Hostname(),
		"SITE_SCHEME":             u.Scheme,
		"PAGEHUB_PUBLIC_ORIGIN":   origin,
		"PAGEHUB_BASE_PATH":       strings.TrimSuffix(a.Path, "/"),
		"PAGEHUB_INGRESS_NETWORK": "pagehub-ingress",
		"PAGEHUB_INGRESS_ALIAS":   a.Deployment.IngressAlias,
	}
}
