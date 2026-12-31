package managed

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/double-cloth-studio/PageHub/backend/internal/desired"
	"github.com/double-cloth-studio/PageHub/backend/internal/lifecycle"
	"github.com/double-cloth-studio/PageHub/backend/internal/manifests"
	"github.com/double-cloth-studio/PageHub/backend/internal/registry"
)

func managedExample(t *testing.T) (desired.Config, error) {
	t.Helper()
	base, err := os.ReadFile("../../../config/pagehub.yaml.example")
	if err != nil {
		return desired.Config{}, err
	}
	snippet, err := os.ReadFile("../../../config/managed-apps.yaml.example")
	if err != nil {
		return desired.Config{}, err
	}
	return desired.Decode([]byte(strings.Replace(string(base), "\napps: []", "\n"+strings.ReplaceAll(string(snippet), "enabled: false", "enabled: true"), 1)))
}

func configuration(t *testing.T) desired.Config {
	t.Helper()
	c, err := managedExample(t)
	if err != nil {
		t.Fatal(err)
	}
	c.Apps = c.Apps[1:]
	return c
}

func staticInstallation(t *testing.T) (Service, desired.Config, registry.Record) {
	t.Helper()
	c := configuration(t)
	s := Service{Legacy: lifecycle.Service{Store: registry.Store{Root: t.TempDir()}}}
	c.Platform.Root = s.Legacy.Store.Root
	// 生产配置使用 Linux 路径，Windows 仅运行与绝对目录无关的校验。
	if filepath.Separator == '\\' {
		t.Skip("部署差异测试需要 Linux 路径")
	}
	c.Platform.SourceDir = c.Platform.Root + "/sources/pagehub"
	a := c.Apps[0]
	r := registry.Record{Manifest: manifests.Manifest{ID: a.ID, Path: a.Path}, Project: project(a), Digest: strings.Repeat("a", 64), Managed: &registry.Managed{Config: a, Origin: c.Platform.PublicOrigin, Commit: strings.Repeat("b", 40), ConfigSHA256: configDigest(a, c.Platform.PublicOrigin)}}
	r.Manifest = manifests.Manifest{SchemaVersion: 1, ID: a.ID, Name: a.Name, Version: r.Managed.Commit, Kind: "static", Path: a.Path, Startup: "always", Visibility: "public", RouteMode: "strip_prefix", Source: manifests.Source{StaticDir: "dist", Fallback: "index.html"}, Health: manifests.Health{Path: "/", TimeoutSeconds: 5, IntervalSeconds: 15}}
	r.Manifest.Backup.Mode = "external"
	r.Directory = s.Legacy.Store.Path("apps", a.ID, "releases", r.Digest)
	content := []byte("<!doctype html><title>Test</title>")
	sum := sha256.Sum256(content)
	r.Managed.AssetSHA256 = hex.EncodeToString(sum[:])
	if err := registry.AtomicWrite(filepath.Join(r.Directory, "dist", "index.html"), content, 0644); err != nil {
		t.Fatal(err)
	}
	if err := registry.WriteJSON(filepath.Join(r.Directory, "app.yaml"), r.Manifest, 0644); err != nil {
		t.Fatal(err)
	}
	if err := s.Legacy.Store.Save(registry.Registry{SchemaVersion: 1, Apps: []registry.Record{r}}); err != nil {
		t.Fatal(err)
	}
	return s, c, r
}

func TestManagedLockRejectsInvalidIDs(t *testing.T) {
	s := Service{Legacy: lifecycle.Service{Store: registry.Store{Root: t.TempDir()}}}
	for _, id := range []string{"", "../other", "app/child"} {
		if _, unlock, err := s.lockManaged(id); err == nil {
			unlock()
			t.Fatal("接受了非法应用 ID", id)
		} else if !strings.Contains(err.Error(), "ID 无效") {
			t.Fatal("未在创建锁之前校验应用 ID", err)
		}
	}
	if _, err := os.Stat(s.Legacy.Store.Path("state")); !os.IsNotExist(err) {
		t.Fatal("无效 ID 造成了文件写入", err)
	}
}

func TestStaticPlanChecksGeneratedProject(t *testing.T) {
	s, c, r := staticInstallation(t)
	other := registry.Record{Manifest: manifests.Manifest{ID: "other", Path: "/other/"}, Project: r.Project}
	if err := s.Legacy.Store.Save(registry.Registry{SchemaVersion: 1, Apps: []registry.Record{r, other}}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Plan(context.Background(), c, false, false); err == nil || !strings.Contains(err.Error(), "项目冲突") {
		t.Fatal("静态应用未在计划阶段检查自动生成的项目名", err)
	}
}

func TestManagedUninstallLocksAndVerifiesRegistration(t *testing.T) {
	s, c, r := staticInstallation(t)
	s.ConfigPath = s.Legacy.Store.Path("config", "pagehub.yaml")
	s.Legacy.Gateway.Store = s.Legacy.Store
	if err := s.SaveConfig(c); err != nil {
		t.Fatal(err)
	}
	cmd := filepath.Join(t.TempDir(), "docker")
	if err := os.WriteFile(cmd, []byte("#!/bin/sh\nexit 0\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", filepath.Dir(cmd))
	ctx, id := context.Background(), r.Manifest.ID
	unlock, err := registry.Lock(s.Legacy.Store.Path("state", "locks", id+".lock"))
	if err != nil {
		t.Fatal(err)
	}
	err = s.Uninstall(ctx, id)
	unlock()
	if err == nil || !strings.Contains(err.Error(), "已有任务") {
		t.Fatal("已有导入任务时仍卸载了应用", err)
	}
	s.ExpectedFingerprint = registry.Fingerprint(r)
	legacy := r
	legacy.Managed = nil
	if err = s.Legacy.Store.Save(registry.Registry{SchemaVersion: 1, Apps: []registry.Record{legacy}}); err != nil {
		t.Fatal(err)
	}
	if err = s.Uninstall(ctx, id); err == nil || !strings.Contains(err.Error(), "已过期") {
		t.Fatal("未校验登记指纹", err)
	}
	s.ExpectedFingerprint = ""
	if err = s.Uninstall(ctx, id); err == nil || !strings.Contains(err.Error(), "已不再托管") {
		t.Fatal("托管卸载移除了同名旧包", err)
	}
	if err = s.Legacy.Store.Save(registry.Registry{SchemaVersion: 1, Apps: []registry.Record{r}}); err != nil {
		t.Fatal(err)
	}
	if err = s.Legacy.Remove(ctx, id); err == nil {
		t.Fatal("旧包移除绕过了托管卸载")
	}
	if err = s.Uninstall(ctx, id); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Legacy.Store.Get(id); !os.IsNotExist(err) {
		t.Fatal("登记未移除", err)
	}
	if _, err = os.Stat(r.Directory); !os.IsNotExist(err) {
		t.Fatal("静态发行文件未清理", err)
	}
	config, err := s.Config()
	if err != nil || len(config.Apps) != 1 || config.Apps[0].Enabled {
		t.Fatal("卸载未禁用原配置", err)
	}
}

func TestPlanIdempotenceAndRouteDiff(t *testing.T) {
	s, c, r := staticInstallation(t)
	before, err := os.ReadFile(s.Legacy.Store.Path("config", "apps.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	p, err := s.Plan(context.Background(), c, false, false)
	if err != nil {
		t.Fatal(err)
	}
	if p.Changes[0].Action != "noop" || p.Changes[0].TargetCommit != r.Managed.Commit {
		t.Fatal(p)
	}
	second, err := s.Plan(context.Background(), c, false, false)
	if err != nil || second.SHA256 != p.SHA256 {
		t.Fatal("计划摘要不稳定", err)
	}
	p.Config.Apps = append([]desired.App(nil), p.Config.Apps...)
	c.Apps[0].Path = "/calculator/"
	changed, err := s.Plan(context.Background(), c, false, false)
	if err != nil {
		t.Fatal(err)
	}
	if changed.Changes[0].Action != "configure" || changed.SHA256 == p.SHA256 {
		t.Fatal("未识别配置差异")
	}
	after, err := os.ReadFile(s.Legacy.Store.Path("config", "apps.yaml"))
	if err != nil || string(before) != string(after) {
		t.Fatal("plan 修改了注册表")
	}
	if _, err := os.Stat(s.Legacy.Store.Path("sources")); !os.IsNotExist(err) {
		t.Fatal("plan 写入了源码目录")
	}
	if err = s.Apply(context.Background(), p, "wrong"); err == nil {
		t.Fatal("错误审批摘要被接受")
	}
	s.ConfigPath = s.Legacy.Store.Path("config", "pagehub.yaml")
	if err = s.SaveConfig(c); err != nil {
		t.Fatal(err)
	}
	if err = s.Apply(context.Background(), p, p.SHA256); err == nil || !strings.Contains(err.Error(), "配置已变更") {
		t.Fatal("审批后配置变更未被拒绝", err)
	}
	t.Run("禁用声明不影响同名旧包", func(t *testing.T) {
		r.Managed = nil
		if err := s.Legacy.Store.Save(registry.Registry{SchemaVersion: 1, Apps: []registry.Record{r}}); err != nil {
			t.Fatal(err)
		}
		c.Apps[0].Enabled = false
		for _, adopt := range []bool{false, true} {
			plan, err := s.Plan(context.Background(), c, adopt, true)
			if err != nil || len(plan.Changes) != 1 || plan.Changes[0].Action != "noop" || plan.Changes[0].Fingerprint != "" {
				t.Fatal("同名旧包被纳入禁用计划", plan.Changes, err)
			}
		}
	})
}

func TestCLIRejectsUnknownOptions(t *testing.T) {
	for _, args := range [][]string{{"--unknown"}, {"--config"}, {"--config", "--check"}, {"one", "two"}} {
		if _, err := parse(args); err == nil {
			t.Fatal(args)
		}
	}
}

func TestCommandOptionsCannotSilentlyChangeScope(t *testing.T) {
	for _, args := range [][]string{
		{"uninstall", "board", "--check"}, {"rollback", "board", "--check"},
		{"uninstall", "board", "--purge-data"}, {"update", "self", "--all"},
		{"apply", "board"}, {"plan", "--all"}, {"update", "--purge-data"},
		{"restore", "board"}, {"uninstall", "board", "--backup", "/backup"},
	} {
		opts, err := parse(args[1:])
		if err == nil && opts.validate(args[0]) == nil {
			t.Errorf("误接受了 %v", args)
		}
	}
	for _, args := range [][]string{
		{"plan", "--adopt"}, {"apply", "--approved-plan", "digest"},
		{"update", "board", "--check"}, {"update", "--all"}, {"update", "--check"},
		{"restore", "board", "--backup", "/backup"}, {"uninstall", "board", "--purge-data", "--backup", "/backup"},
	} {
		opts, err := parse(args[1:])
		if err != nil || opts.validate(args[0]) != nil {
			t.Errorf("误拒绝了 %v", args)
		}
	}
}

func TestPlanOnlyResolvesSelectedRepositories(t *testing.T) {
	if filepath.Separator == '\\' {
		t.Skip("使用 Linux 路径和 Git、Docker 命令夹具")
	}
	c, err := managedExample(t)
	if err != nil {
		t.Fatal(err)
	}
	s := Service{Legacy: lifecycle.Service{Store: registry.Store{Root: t.TempDir()}}}
	c.Platform.Root = s.Legacy.Store.Root
	c.Platform.SourceDir = c.Platform.Root + "/sources/pagehub"
	commands := t.TempDir()
	for name, script := range map[string]string{
		"docker": "#!/bin/sh\nexit 1\n",
		"git":    "#!/bin/sh\necho \"$3 $4\" >> \"$0.log\"\nprintf '" + strings.Repeat("a", 40) + "\\t%s\\n' \"$4\"\n",
	} {
		if err := os.WriteFile(filepath.Join(commands, name), []byte(script), 0700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", commands)
	ctx := context.Background()
	plan, err := s.TargetPlan(ctx, c, c.Apps[1].ID)
	if err != nil {
		t.Fatal(err)
	}
	if plan.Changes[0].Action != "install" || plan.Changes[1].Action != "noop" || plan.Changes[1].TargetCommit != "" {
		t.Fatalf("单应用计划错误 %+v", plan.Changes)
	}
	apps, err := s.verifyChanges(ctx, plan)
	if err != nil || apps[0].ID != c.Apps[1].ID {
		t.Fatal("执行前复核顺序错误或访问了无关容器", err)
	}
	plan.Changes[0].Fingerprint = "stale"
	if _, err = s.verifyChanges(ctx, plan); err == nil {
		t.Fatal("接受了过期的应用指纹")
	}
	c.Apps[0].Enabled = false
	other := c.Apps[1]
	other.ID, other.Path = "another-calc", "/another-calc/"
	c.Apps = append(c.Apps, other)
	if _, err = s.Plan(ctx, c, false, true); err != nil {
		t.Fatal(err)
	}
	log, err := os.ReadFile(filepath.Join(commands, "git.log"))
	if err != nil || string(log) != strings.Repeat(c.Apps[1].Source.Repository+" refs/heads/main\n", 2) {
		t.Fatalf("两个计划各应只解析一次相同分支，实际记录 %q，错误 %v", log, err)
	}
}

func TestMissingAdoptionCannotFallBackToInstall(t *testing.T) {
	if filepath.Separator == '\\' {
		t.Skip("使用 Linux Docker 命令夹具")
	}
	c, err := managedExample(t)
	if err != nil {
		t.Fatal(err)
	}
	commands := t.TempDir()
	if err = os.WriteFile(filepath.Join(commands, "docker"), []byte("#!/bin/sh\nexit 0\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", commands)
	s := Service{}
	approved := Change{Action: "adopt", AdoptionSHA256: strings.Repeat("a", 64)}
	if _, err = s.approvedAdoption(context.Background(), c.Apps[0], approved, true); err == nil {
		t.Fatal("接管目标消失后降级为新装")
	}
	if _, err = s.approvedAdoption(context.Background(), c.Apps[0], Change{Action: "install"}, true); err != nil {
		t.Fatal("拒绝了正常新装", err)
	}
}

func TestPlanSkipsDisabledUnmanagedCompose(t *testing.T) {
	if filepath.Separator == '\\' {
		t.Skip("部署计划使用 Linux 路径和命令")
	}
	c, err := managedExample(t)
	if err != nil {
		t.Fatal(err)
	}
	s := Service{Legacy: lifecycle.Service{Store: registry.Store{Root: t.TempDir()}}}
	c.Platform.Root = s.Legacy.Store.Root
	c.Platform.SourceDir = c.Platform.Root + "/sources/pagehub"
	c.Apps[0].Enabled = false
	commands := t.TempDir()
	for name, script := range map[string]string{
		"docker": "#!/bin/sh\nprintf 'standalone-app\\nstandalone-caddy\\n'\n",
		"git":    "#!/bin/sh\nprintf '" + strings.Repeat("a", 40) + "\\trefs/heads/main\\n'\n",
	} {
		if err := os.WriteFile(filepath.Join(commands, name), []byte(script), 0700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", commands)
	for _, adopt := range []bool{false, true} {
		plan, err := s.Plan(context.Background(), c, adopt, true)
		if err != nil {
			t.Fatal(err)
		}
		if len(plan.Changes) != 2 || plan.Changes[0].Action != "install" ||
			plan.Changes[1].ID != c.Apps[0].ID || plan.Changes[1].Action != "noop" || plan.Changes[1].TargetCommit != "" {
			t.Fatalf("禁用的容器应用影响了静态应用的安装计划：%+v", plan.Changes)
		}
	}
	c.Apps[0].Enabled = true
	if _, err := s.Plan(context.Background(), c, false, false); err == nil || !strings.Contains(err.Error(), "原工程只有一个服务容器") {
		t.Fatal("启用容器应用时应检查原工程的接管条件", err)
	}
}

func TestAdminManagedCandidate(t *testing.T) {
	s, c, old := staticInstallation(t)
	if err := s.SaveConfig(c); err != nil {
		t.Fatal(err)
	}
	app := c.Apps[0]
	input := AppEdit{ID: app.ID, Driver: app.Deployment.Driver, Path: app.Path, Startup: app.Startup, Name: "候选名称"}
	candidate, err := s.PreviewApp(t.Context(), input)
	if err != nil {
		t.Fatal(err)
	}
	if len(candidate.Plan.Changes) != 1 || candidate.Plan.Changes[0].TargetCommit != old.Managed.Commit || candidate.Plan.Changes[0].Action != "configure" {
		t.Fatal("只改资料时不应拉取新版本")
	}
	current, err := s.Config()
	if err != nil || current.Apps[0].Name != app.Name {
		t.Fatal("预览写入配置")
	}
	current.Apps[0].Name = "其他修改"
	if err = s.SaveConfig(current); err != nil {
		t.Fatal(err)
	}
	if err = s.ApplyApp(t.Context(), candidate, candidate.Plan.SHA256, nil); err == nil || !strings.Contains(err.Error(), "配置已变更") {
		t.Fatalf("未拒绝过期计划 %v", err)
	}
}

func TestWebRequiresConfiguredSource(t *testing.T) {
	s, c, _ := staticInstallation(t)
	if err := s.SaveConfig(c); err != nil {
		t.Fatal(err)
	}
	for _, driver := range []string{"managed-static", "managed-compose"} {
		_, err := s.PreviewApp(t.Context(), AppEdit{ID: "unlisted", Driver: driver, Name: "未审核", Path: "/unlisted/", Startup: "always"})
		if err == nil || !strings.Contains(err.Error(), "主机配置") {
			t.Fatal("网页绕过主机来源审核", err)
		}
	}
}
