package registry

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"time"

	"github.com/double-cloth-studio/PageHub/backend/internal/desired"
	"github.com/double-cloth-studio/PageHub/backend/internal/manifests"
)

type Record struct {
	GitHub        *GitHub            `json:"github,omitempty"`
	Manifest      manifests.Manifest `json:"manifest"`
	Digest        string             `json:"digest"`
	Directory     string             `json:"directory"`
	Project       string             `json:"project"`
	UpdatedAt     time.Time          `json:"updated_at"`
	Previous      *Record            `json:"previous,omitempty"`
	Node          bool               `json:"node,omitempty"`
	NpmScript     string             `json:"npm_script,omitempty"`
	Adopted       bool               `json:"adopted,omitempty"`
	StaticRestore string             `json:"static_restore,omitempty"`
	Managed       *Managed           `json:"managed,omitempty"`
	Disabled      bool               `json:"disabled,omitempty"`
	BackupReceipt string             `json:"backup_receipt,omitempty"`
}

type Managed struct {
	AssetSHA256   string      `json:"asset_sha256,omitempty"`
	SourceUnknown bool        `json:"source_unknown,omitempty"`
	Config        desired.App `json:"config"`
	Origin        string      `json:"origin"`
	Commit        string      `json:"commit"`
	Image         string      `json:"image,omitempty"`
	RuntimeSHA256 string      `json:"runtime_sha256,omitempty"`
	ConfigSHA256  string      `json:"config_sha256"`
}

// FrozenConfig 只从摘要匹配的发行文件补齐缺失挂载点。冻结产物沿用原环境，不把其中的应用设置带入新构建。
func (a Record) FrozenConfig() (desired.App, error) {
	if a.Managed == nil {
		return desired.App{}, errors.New("应用未托管")
	}
	cfg := a.Managed.Config
	if cfg.Deployment.Driver != "managed-compose" || cfg.Persistence.Mount != "" {
		return cfg, nil
	}
	data, err := os.ReadFile(filepath.Join(a.Directory, "pagehub.runtime.json"))
	if err != nil {
		return cfg, err
	}
	var spec struct {
		Services map[string]struct {
			Image   string
			Volumes []struct {
				Source, Target, Type string
				ReadOnly             bool `json:"read_only"`
			}
		}
		Volumes map[string]struct{ Name string }
	}
	if desired.Digest(json.RawMessage(data)) != a.Managed.RuntimeSHA256 || json.Unmarshal(data, &spec) != nil {
		return cfg, errors.New("冻结 Compose 配置摘要不匹配")
	}
	service := spec.Services[cfg.Deployment.Service]
	if len(spec.Services) != 1 || service.Image != a.Managed.Image || len(service.Volumes) != 1 || len(spec.Volumes) != 1 || spec.Volumes[cfg.Persistence.Volume].Name != cfg.VolumeName() {
		return cfg, errors.New("冻结服务、镜像或卷与登记不一致")
	}
	v := service.Volumes[0]
	if v.Type != "volume" || v.Source != cfg.Persistence.Volume || v.ReadOnly {
		return cfg, errors.New("冻结卷挂载不匹配")
	}
	cfg.Persistence.Mount = v.Target
	cfg.Persistence.BackupDriver = "volume"
	cfg.Deployment.HealthPath = a.Manifest.Health.Path
	cfg.Settings = nil
	return cfg, nil
}

func (a Record) ApplicationType() string {
	if a.Managed != nil {
		return a.Managed.Config.Deployment.Driver
	}
	if a.Node && a.Manifest.Kind == "compose" {
		return "node"
	}
	return a.Manifest.Kind
}

func (a Record) Public() bool {
	return a.Manifest.Visibility == "public" && !a.Disabled
}

func (a Record) Allows(action string) bool {
	if a.Managed != nil && (action == "start" || action == "stop" || action == "restart") {
		return true
	}
	return a.Manifest.Allows(action)
}

// ContentDirectory 返回当前静态内容目录，旧登记继续使用原版本产物。
func (a Record) ContentDirectory() string {
	if a.StaticRestore != "" {
		return filepath.Join(filepath.Dir(filepath.Dir(a.Directory)), "restores", a.StaticRestore)
	}
	return a.Directory
}

type Registry struct {
	SchemaVersion int      `json:"schema_version"`
	Apps          []Record `json:"apps"`
}

type Store struct{ Root string }

func (s Store) Path(parts ...string) string {
	return filepath.Join(append([]string{s.Root}, parts...)...)
}

func (s Store) Load() (Registry, error) {
	var r Registry
	b, err := os.ReadFile(s.Path("config", "apps.yaml"))
	if errors.Is(err, os.ErrNotExist) {
		return Registry{SchemaVersion: 1, Apps: []Record{}}, nil
	}
	if err != nil {
		return r, err
	}
	// Record 较大，按清单键出现次数预留有限容量。历史版本和不同排版只影响估算。
	if n := bytes.Count(b, []byte(`"manifest":`)); n > 1 {
		r.Apps = make([]Record, 0, min(n, 500))
	}
	err = json.Unmarshal(b, &r)
	if err == nil && r.SchemaVersion != 1 {
		err = errors.New("注册表版本无效")
	}
	return r, err
}

func (s Store) Save(r Registry) error {
	sort.Slice(r.Apps, func(i, j int) bool { return r.Apps[i].Manifest.ID < r.Apps[j].Manifest.ID })
	return WriteJSON(s.Path("config", "apps.yaml"), r, 0640)
}

func (s Store) Get(id string) (Record, error) {
	r, err := s.Load()
	if err != nil {
		return Record{}, err
	}
	for _, a := range r.Apps {
		if a.Manifest.ID == id {
			return a, nil
		}
	}
	return Record{}, os.ErrNotExist
}

var (
	commitPattern  = regexp.MustCompile(`^[a-f0-9]{40}$`)
	digestPattern  = regexp.MustCompile(`^[a-f0-9]{64}$`)
	imageIDPattern = regexp.MustCompile(`^sha256:[a-f0-9]{64}$`)
	restorePattern = regexp.MustCompile(`^restore-[0-9]+$`)
)

func (s Store) Validate(a Record) error {
	if a.GitHub != nil && (a.Managed != nil || a.Adopted || !a.GitHub.Valid(a.ApplicationType())) {
		return errors.New("GitHub 来源登记无效")
	}
	if err := a.Manifest.Validate(os.Getenv("PAGEHUB_DEV_IMAGES") == "true"); err != nil {
		return err
	}
	validProject := a.Project == "pagehub-"+a.Manifest.ID
	if a.Adopted {
		validProject = manifests.ValidProject(a.Project)
	}
	if !validProject || (a.Manifest.OwnsContainers() && !manifests.ValidProject(a.Project)) || !digestPattern.MatchString(a.Digest) {
		return errors.New("注册目标或摘要无效")
	}
	expected := s.Path("apps", a.Manifest.ID, "releases", a.Digest)
	if filepath.Clean(a.Directory) != expected {
		return errors.New("应用目录超出登记边界")
	}
	real, err := filepath.EvalSymlinks(a.Directory)
	if err != nil || real != expected {
		return errors.New("应用目录含软链接或不存在")
	}
	if a.Managed != nil {
		m := a.Managed
		cfg, err := a.FrozenConfig()
		if err != nil {
			return err
		}
		if err := cfg.Validate(m.Origin); err != nil {
			return err
		}
		if (!commitPattern.MatchString(m.Commit) && !(m.SourceUnknown && m.Commit == "")) || a.Manifest.ID != m.Config.ID || a.Manifest.Path != m.Config.Path {
			return errors.New("托管版本元数据无效")
		}
		if m.Config.Deployment.Driver == "managed-compose" {
			if !a.Adopted || a.Manifest.Source.WebService != cfg.Deployment.Service || a.Manifest.Source.ContainerPort != cfg.Deployment.UpstreamPort || a.Manifest.Health.Path != cfg.HealthPath() || a.Project != m.Config.Deployment.Project || a.Manifest.Kind != "compose" || !imageIDPattern.MatchString(m.Image) {
				return errors.New("托管 Compose 项目或镜像无效")
			}
			data, err := os.ReadFile(filepath.Join(a.Directory, "pagehub.runtime.json"))
			if err != nil {
				return err
			}
			if desired.Digest(json.RawMessage(data)) != m.RuntimeSHA256 {
				return errors.New("冻结 Compose 配置摘要不匹配")
			}
		} else {
			if a.Manifest.Kind != "static" {
				return errors.New("托管静态类型无效")
			}
			data, err := os.ReadFile(filepath.Join(a.Directory, "dist", m.Config.Deployment.Publish.TargetFile))
			if err != nil {
				return err
			}
			sum := sha256.Sum256(data)
			if hex.EncodeToString(sum[:]) != m.AssetSHA256 {
				return errors.New("托管静态资产摘要不匹配")
			}
		}
	}
	if a.StaticRestore != "" {
		if a.Manifest.Kind != "static" || !restorePattern.MatchString(a.StaticRestore) {
			return errors.New("静态恢复目录无效")
		}
		content := a.ContentDirectory()
		real, err := filepath.EvalSymlinks(content)
		if err != nil || real != content {
			return errors.New("静态恢复目录含软链接或不存在")
		}
	}
	b, err := os.ReadFile(filepath.Join(a.Directory, "app.yaml"))
	if err != nil {
		return err
	}
	m, err := manifests.Decode(b, os.Getenv("PAGEHUB_DEV_IMAGES") == "true")
	if err != nil {
		return err
	}
	left, _ := json.Marshal(m)
	right, _ := json.Marshal(a.Manifest)
	if string(left) != string(right) {
		return errors.New("应用清单与登记版本不一致")
	}
	return nil
}

func Fingerprint(a Record) string {
	a.Previous = nil
	b, _ := json.Marshal(a)
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

func AtomicWrite(name string, data []byte, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(name), 0750); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(name), ".pending-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if err = f.Chmod(mode); err != nil {
		f.Close()
		return err
	}
	if _, err = f.Write(data); err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	if err = os.Rename(tmp, name); err != nil {
		return fmt.Errorf("原子提交失败: %w", err)
	}
	d, err := os.Open(filepath.Dir(name))
	if err != nil {
		return err
	}
	defer d.Close()
	if runtime.GOOS == "windows" {
		return nil
	}
	return d.Sync()
}

func WriteJSON(name string, v any, mode os.FileMode) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return AtomicWrite(name, append(b, '\n'), mode)
}
