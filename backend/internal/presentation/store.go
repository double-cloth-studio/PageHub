package presentation

import (
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/double-cloth-studio/PageHub/backend/internal/registry"
)

type Profile struct {
	Name            string   `json:"name"`
	Signature       string   `json:"signature"`
	AvatarPath      string   `json:"avatarPath"`
	BackgroundPaths []string `json:"backgroundPaths"`
	GithubURL       string   `json:"githubUrl"`
}
type Project struct {
	ID                  string   `json:"id"`
	AppID               string   `json:"appId"`
	SourceType          string   `json:"sourceType,omitempty"`
	DescriptionOverride string   `json:"descriptionOverride,omitempty"`
	IconPath            string   `json:"iconPath,omitempty"`
	DisplayOrder        int      `json:"displayOrder"`
	DisplayEnabled      bool     `json:"displayEnabled"`
	TitleOverride       string   `json:"titleOverride"`
	Keywords            []string `json:"keywords"`
}
type Settings struct {
	SchemaVersion int       `json:"schemaVersion"`
	Revision      int       `json:"revision"`
	Profile       Profile   `json:"profile"`
	Projects      []Project `json:"projects"`
}
type OfflineRecord struct {
	AppID       string    `json:"appId"`
	Fingerprint string    `json:"fingerprint"`
	Target      string    `json:"target"`
	Evidence    string    `json:"evidence"`
	Passed      bool      `json:"passed"`
	VerifiedAt  time.Time `json:"verifiedAt"`
}

var ErrConflict = errors.New("展示配置已被修改，请重新加载最新版本")

func (record OfflineRecord) Matches(app registry.Record) bool {
	return record.Passed && record.AppID == app.Manifest.ID && record.Fingerprint == registry.Fingerprint(app) &&
		record.Target != "" && record.Evidence != "" && !record.VerifiedAt.IsZero()
}

func OfflineReady(store registry.Store, app registry.Record) bool {
	var record OfflineRecord
	data, err := os.ReadFile(store.Path("state", "offline", app.Manifest.ID+".json"))
	return err == nil && json.Unmarshal(data, &record) == nil && record.Matches(app)
}
func DisplayReady(store registry.Store, app registry.Record) bool {
	return app.Public() && (app.Managed != nil || OfflineReady(store, app))
}

func readSettings(store registry.Store) (Settings, error) {
	var settings Settings
	data, err := os.ReadFile(store.Path("state", "portal", "ui-settings.json"))
	if err != nil {
		return settings, err
	}
	if err = json.Unmarshal(data, &settings); err != nil {
		return settings, err
	}
	if settings.SchemaVersion != 1 {
		return settings, errors.New("展示配置版本不支持")
	}
	if settings.Profile.BackgroundPaths == nil {
		settings.Profile.BackgroundPaths = []string{}
	}
	if settings.Projects == nil {
		settings.Projects = []Project{}
	}
	return settings, nil
}

func Load(store registry.Store) (Settings, error) {
	settings, err := readSettings(store)
	if errors.Is(err, os.ErrNotExist) {
		return defaults(store)
	}
	return settings, err
}

func defaults(store registry.Store) (Settings, error) {
	settings := Settings{SchemaVersion: 1, Projects: []Project{}, Profile: Profile{
		Name: "Double Cloth", Signature: "Explore. Build. Create.", AvatarPath: "/assets/avatar.webp",
		BackgroundPaths: []string{}, GithubURL: "https://github.com/double-cloth-studio",
	}}
	apps, loadErr := store.Load()
	if loadErr != nil {
		return settings, loadErr
	}
	for _, app := range apps.Apps {
		if DisplayReady(store, app) {
			settings.Projects = append(settings.Projects, Project{ID: app.Manifest.ID, AppID: app.Manifest.ID, DisplayOrder: len(settings.Projects), DisplayEnabled: true, Keywords: []string{}})
		}
	}
	return settings, nil
}

func Public(store registry.Store) (Settings, error) {
	settings, err := readSettings(store)
	// 无自定义配置时，默认项目已在同一份注册表上完成准入判断。
	if errors.Is(err, os.ErrNotExist) {
		return defaults(store)
	}
	if err != nil {
		return settings, err
	}
	apps, err := store.Load()
	if err != nil {
		return settings, err
	}
	// 只对准备展示的项目读取审核文件，仍按当前登记逐项核对指纹。
	byID := indexApps(apps)
	settings.Projects = slices.DeleteFunc(settings.Projects, func(project Project) bool {
		app := byID[project.AppID]
		return !project.DisplayEnabled || app == nil || !DisplayReady(store, *app)
	})
	return settings, nil
}

func indexApps(r registry.Registry) map[string]*registry.Record {
	byID := make(map[string]*registry.Record, len(r.Apps))
	for i := range r.Apps {
		byID[r.Apps[i].Manifest.ID] = &r.Apps[i]
	}
	return byID
}

func Save(store registry.Store, next Settings) (Settings, error) {
	unlock, err := registry.Lock(store.Path("state", "portal", "settings.lock"))
	if err != nil {
		return next, err
	}
	defer unlock()
	current, err := Load(store)
	if err != nil {
		return next, err
	}
	if current.Revision != next.Revision {
		return next, ErrConflict
	}
	// 旧管理端不会提交图集。显式提交空数组才恢复内置山水。
	if next.Profile.BackgroundPaths == nil {
		next.Profile.BackgroundPaths = current.Profile.BackgroundPaths
	}
	if err = validate(store, next); err != nil {
		return next, err
	}
	sort.Slice(next.Projects, func(i, j int) bool { return next.Projects[i].DisplayOrder < next.Projects[j].DisplayOrder })
	if sameProfile(current.Profile, next.Profile) && slices.EqualFunc(current.Projects, next.Projects, sameProject) {
		return current, nil
	}
	next.Revision++
	if err = registry.WriteJSON(store.Path("state", "portal", "ui-settings.previous.json"), current, 0600); err != nil {
		return next, err
	}
	err = registry.WriteJSON(store.Path("state", "portal", "ui-settings.json"), next, 0600)
	if err == nil {
		cleanImages(store, next, current)
	}
	return next, err
}

func sameProfile(a, b Profile) bool {
	return a.Name == b.Name && a.Signature == b.Signature && a.AvatarPath == b.AvatarPath &&
		a.GithubURL == b.GithubURL && slices.Equal(a.BackgroundPaths, b.BackgroundPaths)
}

// 旧配置省略 sourceType 时也表示应用。可选关键词的空数组与 nil 等价。
func sameProject(a, b Project) bool {
	return a.ID == b.ID && a.AppID == b.AppID && a.DisplayOrder == b.DisplayOrder &&
		a.TitleOverride == b.TitleOverride && a.DescriptionOverride == b.DescriptionOverride &&
		a.DisplayEnabled == b.DisplayEnabled && a.IconPath == b.IconPath && slices.Equal(a.Keywords, b.Keywords)
}

func localAsset(value string) bool {
	parsed, err := url.Parse(value)
	return err == nil && parsed.Scheme == "" && parsed.Host == "" && strings.HasPrefix(parsed.Path, "/assets/") && !strings.Contains(parsed.Path, "..") && !strings.Contains(parsed.Path, "\\") && strings.HasPrefix(value, "/assets/") && filepath.Ext(parsed.Path) != ""
}
func validate(store registry.Store, settings Settings) error {
	if settings.Projects == nil || len(settings.Projects) > 500 {
		return errors.New("请提供完整的展示项目列表，最多 500 项")
	}
	if settings.SchemaVersion != 1 || utf8.RuneCountInString(strings.TrimSpace(settings.Profile.Name)) < 1 || utf8.RuneCountInString(settings.Profile.Name) > 60 || utf8.RuneCountInString(settings.Profile.Signature) > 140 {
		return errors.New("资料无效，请检查显示名称和签名")
	}
	if !validImage(store, settings.Profile.AvatarPath, "avatar") {
		return errors.New("头像无效或已过期，请重新上传")
	}
	paths := settings.Profile.BackgroundPaths
	if len(paths) > 8 {
		return errors.New("背景图集最多 8 张")
	}
	for i, path := range paths {
		if len(path) > 300 || slices.Contains(paths[:i], path) || !validImage(store, path, "background") {
			return errors.New("背景图重复、无效或已过期，请重新选择")
		}
	}
	github, err := url.Parse(settings.Profile.GithubURL)
	if err != nil || github.Scheme != "https" || github.Host != "github.com" || github.User != nil {
		return errors.New("GitHub 地址无效")
	}
	// 每次保存只加载一次，避免逐项目重复解析及混用不同登记版本。
	r, err := store.Load()
	if err != nil {
		return errors.New("读取应用登记失败")
	}
	byID := indexApps(r)
	ids, appIDs, orders := map[string]bool{}, map[string]bool{}, map[int]bool{}
	for _, project := range settings.Projects {
		if (project.SourceType != "" && project.SourceType != "app") || utf8.RuneCountInString(project.DescriptionOverride) > 200 {
			return errors.New("项目来源或描述无效")
		}
		if project.IconPath != "" && !validImage(store, project.IconPath, "project-"+project.AppID) {
			return errors.New("项目图标无效或已过期，请重新上传")
		}
		if !validID(project.ID) {
			return errors.New("项目标识无效")
		}
		if ids[project.ID] || appIDs[project.AppID] || orders[project.DisplayOrder] || project.DisplayOrder < 0 || project.DisplayOrder >= len(settings.Projects) || utf8.RuneCountInString(project.TitleOverride) > 80 || len(project.Keywords) > 20 {
			return errors.New("项目排序、标题或标识无效")
		}
		for _, keyword := range project.Keywords {
			if utf8.RuneCountInString(keyword) > 60 {
				return errors.New("关键词过长")
			}
		}
		app := byID[project.AppID]
		if app == nil || !DisplayReady(store, *app) {
			return errors.New("项目未登记、入口已禁用或当前版本尚未通过准入审核")
		}
		ids[project.ID], appIDs[project.AppID], orders[project.DisplayOrder] = true, true, true
	}
	return nil
}
func validID(id string) bool {
	if len(id) < 1 || len(id) > 80 {
		return false
	}
	for _, char := range id {
		if !(char >= 'a' && char <= 'z' || char >= '0' && char <= '9' || char == '-' || char == '_') {
			return false
		}
	}
	return true
}
