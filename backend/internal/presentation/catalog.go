package presentation

import (
	"strconv"

	"github.com/double-cloth-studio/PageHub/backend/internal/manifests"
	"github.com/double-cloth-studio/PageHub/backend/internal/registry"
)

// 只提供可复用的非敏感表单项。部署主机上的目录、工程身份、环境和上游地址不属于模板。
type TemplateFields struct {
	Version     string `json:"version,omitempty"`
	Branch      string `json:"branch,omitempty"`
	Health      string `json:"health,omitempty"`
	RouteMode   string `json:"routeMode,omitempty"`
	Port        string `json:"port,omitempty"`
	WebService  string `json:"webService,omitempty"`
	ComposeFile string `json:"composeFile,omitempty"`
	Image       string `json:"image,omitempty"`
	Fallback    string `json:"fallback,omitempty"`
}

func templateFields(a registry.Record) *TemplateFields {
	m := a.Manifest
	if a.Managed != nil {
		return &TemplateFields{Branch: a.Managed.Config.Source.Branch}
	}
	t := &TemplateFields{Version: m.Version}
	if m.Kind == "static" {
		if m.Source.Fallback == "index.html" {
			t.Fallback = m.Source.Fallback
		}
		return t
	}
	t.Health = m.Health.Path
	if !a.Node {
		t.RouteMode = m.RouteMode
	}
	if m.OwnsContainers() {
		t.Port = strconv.Itoa(m.Source.ContainerPort)
		if m.Kind == "image" && manifests.ValidImage(m.Source.Image, false) {
			t.Image = m.Source.Image
		}
		if m.Kind == "compose" && !a.Node {
			t.WebService = m.Source.WebService
			if a.GitHub != nil && manifests.RelativeFile(m.Source.ComposeFile) {
				t.ComposeFile = m.Source.ComposeFile
			}
		}
	}
	return t
}

type AppEntry struct {
	GitHub       *registry.GitHub `json:"github,omitempty"`
	Template     *TemplateFields  `json:"template,omitempty"`
	Visibility   string           `json:"visibility,omitempty"`
	NpmScript    string           `json:"npmScript,omitempty"`
	DisplayReady bool             `json:"displayReady"`
	Managed      bool             `json:"managed,omitempty"`
	Commit       string           `json:"commit,omitempty"`
	Image        string           `json:"image,omitempty"`
	Driver       string           `json:"driver,omitempty"`
	ID           string           `json:"id"`
	Name         string           `json:"name"`
	Description  string           `json:"description,omitempty"`
	IconPath     string           `json:"iconPath,omitempty"`
	Path         string           `json:"path"`
	PublicURL    string           `json:"publicUrl,omitempty"`
	Kind         string           `json:"kind"`
	Startup      string           `json:"startup"`
	State        string           `json:"state"`
	Actions      []string         `json:"actions"`
	OfflineReady bool             `json:"offlineReady"`
}

func catalogEntry(store registry.Store, a registry.Record) AppEntry {
	m := a.Manifest
	offline := m.Visibility == "public" && OfflineReady(store, a)
	return AppEntry{
		ID: m.ID, Name: m.Name, Description: m.Description, IconPath: m.IconPath,
		Path: m.Path, Kind: m.Kind, Startup: m.Startup, State: "unknown",
		Actions: m.Lifecycle.Allow, OfflineReady: offline,
		DisplayReady: a.Public() && (a.Managed != nil || offline),
	}
}

// Catalog 是公开 API 和网关快照共用的字段白名单。
func Catalog(store registry.Store, r registry.Registry) []AppEntry {
	apps := make([]AppEntry, 0, len(r.Apps))
	for _, a := range r.Apps {
		if a.Public() {
			apps = append(apps, catalogEntry(store, a))
		}
	}
	return apps
}

func AdminCatalog(store registry.Store, r registry.Registry) []AppEntry {
	apps := make([]AppEntry, 0, len(r.Apps))
	for _, a := range r.Apps {
		entry := catalogEntry(store, a)
		entry.Template = templateFields(a)
		if a.GitHub != nil && a.GitHub.Valid(a.ApplicationType()) {
			entry.GitHub = a.GitHub
		}
		entry.Visibility = a.Manifest.Visibility
		if a.Node && a.Manifest.Kind == "compose" {
			entry.Driver = "node"
			entry.NpmScript = a.NpmScript
		}
		if a.Managed != nil {
			entry.Actions = []string{"start", "stop", "restart"}
			entry.Managed = true
			entry.Commit = a.Managed.Commit
			entry.Image = a.Managed.Image
			entry.Driver = a.Managed.Config.Deployment.Driver
		}
		apps = append(apps, entry)
	}
	return apps
}
