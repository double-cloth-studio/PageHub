package presentation

import (
	"encoding/json"
	"errors"
	"os"
	"runtime"
	"testing"
	"time"

	"github.com/double-cloth-studio/PageHub/backend/internal/manifests"
	"github.com/double-cloth-studio/PageHub/backend/internal/registry"
)

func TestDefaultProfileMatchesExample(t *testing.T) {
	data, err := os.ReadFile("../../../config/settings.example.json")
	if err != nil {
		t.Fatal(err)
	}
	var example struct{ Profile Profile }
	if err := json.Unmarshal(data, &example); err != nil {
		t.Fatal(err)
	}
	settings, err := Public(registry.Store{Root: t.TempDir()})
	if err != nil || !sameProfile(settings.Profile, example.Profile) {
		t.Fatalf("默认公开资料与配置示例不一致 %v %v", settings.Profile, err)
	}
}

func TestOfflineApprovalBoundToCurrentVersion(t *testing.T) {
	store := registry.Store{Root: t.TempDir()}
	app := registry.Record{Manifest: manifests.Manifest{ID: "demo", Visibility: "public"}, Digest: "first"}
	if OfflineReady(store, app) {
		t.Fatal("未审核项目被公开")
	}
	record := OfflineRecord{AppID: "demo", Fingerprint: registry.Fingerprint(app), Target: "Ubuntu 24.04 amd64", Evidence: "出口阻断与核心功能验收报告", Passed: true, VerifiedAt: time.Now()}
	if err := registry.WriteJSON(store.Path("state", "offline", "demo.json"), record, 0640); err != nil {
		t.Fatal(err)
	}
	if !OfflineReady(store, app) {
		t.Fatal("审核记录未被接受")
	}
	app.Digest = "new-version"
	if OfflineReady(store, app) {
		t.Fatal("更新版本继承了旧审核")
	}
}

func TestManagedDisplayAdmission(t *testing.T) {
	store := registry.Store{Root: t.TempDir()}
	app := registry.Record{Manifest: manifests.Manifest{ID: "managed", Visibility: "public"}, Managed: &registry.Managed{}}
	if !DisplayReady(store, app) || OfflineReady(store, app) {
		t.Fatal("托管公开登记的展示准入状态无效")
	}
	app.Disabled = true
	if DisplayReady(store, app) {
		t.Fatal("已停用路由仍进入展示目录")
	}
	app.Disabled = false
	app.Manifest.Visibility = "private"
	if DisplayReady(store, app) {
		t.Fatal("私有托管应用被公开展示")
	}
}
func TestSettingsRevisionConflict(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("沿用平台 Linux flock 互斥")
	}
	store := registry.Store{Root: t.TempDir()}
	first, err := Load(store)
	if err != nil {
		t.Fatal(err)
	}
	if unchanged, err := Save(store, first); err != nil || unchanged.Revision != 0 {
		t.Fatalf("相同配置不应创建版本 %v %v", unchanged, err)
	}
	first.Profile.Signature = "已修改"
	saved, err := Save(store, first)
	if err != nil {
		t.Fatal(err)
	}
	if saved.Revision != 1 {
		t.Fatal("版本号未增加")
	}
	if _, err = Save(store, first); !errors.Is(err, ErrConflict) {
		t.Fatalf("未拒绝并发覆盖 %v", err)
	}
	if unchanged, err := Save(store, saved); err != nil || unchanged.Revision != saved.Revision {
		t.Fatalf("重复提交不应创建版本 %v %v", unchanged, err)
	}
	saved.Profile.AvatarPath = "https://remote/avatar.webp"
	if _, err = Save(store, saved); err == nil {
		t.Fatal("接受了外部必要资源")
	}
}

func TestSettingsRequireProjectList(t *testing.T) {
	store := registry.Store{Root: t.TempDir()}
	settings, err := Load(store)
	if err != nil || settings.Projects == nil || validate(store, settings) != nil {
		t.Fatalf("空展示列表应有效 %v %v", settings, err)
	}
	settings.Projects = nil
	if validate(store, settings) == nil {
		t.Error("缺失项目列表时不应允许覆盖展示配置")
	}
	if err := registry.WriteJSON(store.Path("state", "portal", "ui-settings.json"), settings, 0600); err != nil {
		t.Fatal(err)
	}
	loaded, err := Load(store)
	if err != nil || loaded.Projects == nil || len(loaded.Projects) != 0 {
		t.Fatalf("读取缺少列表的配置时应返回空数组 %v %v", loaded.Projects, err)
	}
}

func TestDisplayAndCatalogStayConsistent(t *testing.T) {
	store := registry.Store{Root: t.TempDir()}
	r := registry.Registry{SchemaVersion: 1}
	for _, id := range []string{"open", "private", "disabled"} {
		app := registry.Record{Manifest: manifests.Manifest{ID: id, Visibility: "public"}, Managed: &registry.Managed{Commit: "仅管理端可见"}, Disabled: id == "disabled"}
		if id == "private" {
			app.Manifest.Visibility = "private"
		}
		r.Apps = append(r.Apps, app)
	}
	if err := store.Save(r); err != nil {
		t.Fatal(err)
	}
	admin, public := AdminCatalog(store, r), Catalog(store, r)
	if len(admin) != 3 || len(public) != 1 || public[0].ID != "open" || public[0].Managed || public[0].Commit != "" || !public[0].DisplayReady {
		t.Fatalf("目录字段错误 %#v", public)
	}
	settings, err := Public(store)
	if err != nil || len(settings.Projects) != 1 || validate(store, settings) != nil {
		t.Fatalf("默认公开配置无效 %v", err)
	}
	for _, id := range []string{"private", "disabled", "missing"} {
		settings.Projects[0].AppID = id
		if validate(store, settings) == nil {
			t.Fatalf("允许了 %s", id)
		}
	}
	if localAsset("/assets/%2e%2e/test.png") || localAsset("/assets/%5ctest.png") {
		t.Fatal("未拒绝编码路径越界")
	}
}

func TestPublicConfiguredFiltersCurrentRegistration(t *testing.T) {
	store := registry.Store{Root: t.TempDir()}
	r := registry.Registry{SchemaVersion: 1}
	settings := Settings{SchemaVersion: 1}
	for _, id := range []string{"second", "hidden", "private", "disabled", "unapproved", "missing", "first"} {
		settings.Projects = append(settings.Projects, Project{AppID: id, DisplayEnabled: id != "hidden"})
		if id == "missing" {
			continue
		}
		app := registry.Record{Manifest: manifests.Manifest{ID: id, Visibility: "public"}, Managed: &registry.Managed{}}
		switch id {
		case "private":
			app.Manifest.Visibility = "private"
		case "disabled":
			app.Disabled = true
		case "unapproved":
			app.Managed = nil
		}
		r.Apps = append(r.Apps, app)
	}
	if err := store.Save(r); err != nil {
		t.Fatal(err)
	}
	if err := registry.WriteJSON(store.Path("state", "portal", "ui-settings.json"), settings, 0600); err != nil {
		t.Fatal(err)
	}
	public, err := Public(store)
	if err != nil || len(public.Projects) != 2 || public.Projects[0].AppID != "second" || public.Projects[1].AppID != "first" {
		t.Fatalf("公开项目准入或顺序错误 %v %v", public.Projects, err)
	}
	if err := store.Save(registry.Registry{SchemaVersion: 1}); err != nil {
		t.Fatal(err)
	}
	if empty, err := Public(store); err != nil || empty.Projects == nil || len(empty.Projects) != 0 {
		t.Fatalf("移除登记后应返回空数组 %v %v", empty.Projects, err)
	}
}
