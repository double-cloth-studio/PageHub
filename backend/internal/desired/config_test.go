package desired

import (
	"fmt"
	"os"
	"strings"
	"testing"
)

func example(t testing.TB) []byte {
	t.Helper()
	data, err := os.ReadFile("../../../config/pagehub.yaml.example")
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func BenchmarkConfigValidate(b *testing.B) {
	c, err := Decode(example(b))
	if err != nil {
		b.Fatal(err)
	}
	// 显式填写门户派生设置，固定各组校验的字段数量。
	for key, value := range c.Apps[0].portalSettings() {
		c.Apps[0].Settings[key] = value
	}
	static := c.Apps[1]
	for _, count := range []int{2, 128, 512} {
		b.Run(fmt.Sprintf("%d-apps", count), func(b *testing.B) {
			config := c
			config.Apps = make([]App, count)
			config.Apps[0] = c.Apps[0]
			for i := 1; i < count; i++ {
				app := static
				app.ID = fmt.Sprintf("calc-%d", i)
				app.Path = "/" + app.ID + "/"
				config.Apps[i] = app
			}
			b.ReportAllocs()
			for b.Loop() {
				if err := config.Validate(); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func TestExampleAndDerivedEnvironment(t *testing.T) {
	c, err := Decode(example(t))
	if err != nil {
		t.Fatal(err)
	}
	for _, app := range c.Apps {
		if app.Description == "" || app.IconPath == "" {
			t.Errorf("缺少项目描述或图标: %s", app.ID)
		}
	}
	env := c.Apps[0].Environment("https://example.com:63445")
	for key, wanted := range map[string]string{"TRAVEL_PUBLIC_ORIGIN": "https://example.com:63445", "SITE_DOMAIN": "example.com", "SITE_SCHEME": "https", "TRAVEL_BASE_PATH": "/diary", "COMPOSE_PROJECT_NAME": "travel-diary", "TRAVEL_WRITE_MODE": "local"} {
		if env[key] != wanted {
			t.Errorf("%s = %q", key, env[key])
		}
	}
}

func TestRejectInvalidConfiguration(t *testing.T) {
	base := strings.ReplaceAll(string(example(t)), "\r\n", "\n")
	platform, _, _ := strings.Cut(base, "\napps:")
	tests := map[string]string{
		"unknown":              strings.Replace(base, "schema_version: 1", "schema_version: 1\nunknown: true", 1),
		"nested unknown":       strings.Replace(base, "    service: app", "    service: app\n    privileged: true", 1),
		"duplicate key":        strings.Replace(base, "schema_version: 1", "schema_version: 1\nschema_version: 1", 1),
		"documents":            base + "\n---\nschema_version: 1\n",
		"missing enabled":      strings.Replace(base, "    enabled: true\n", "", 1),
		"missing apps":         platform,
		"non-array apps":       platform + "\napps: {}\n",
		"non-map settings":     strings.Replace(base, "    persistence:\n      kind: none", "    settings: []\n    persistence:\n      kind: none", 1),
		"joined compose files": strings.Replace(base, "- compose.yaml\n        - compose.build.yaml\n        - compose.portal.yaml", "- compose.yaml,compose.build.yaml,compose.portal.yaml", 1),
		"untrusted repository": strings.Replace(base, "double-cloth-studio/travel-diary.git", "attacker/travel-diary.git", 1),
		"origin path":          strings.Replace(base, "https://example.com:63445", "https://example.com:63445/diary", 1),
		"origin credentials":   strings.Replace(base, "https://example.com:63445", "https://user:password@example.com", 1),
		"empty port":           strings.Replace(base, "https://example.com:63445", "https://example.com:", 1),
		"double port":          strings.Replace(base, "https://example.com:63445", "https://example.com:8080:443", 1),
		"malformed ipv6":       strings.Replace(base, "https://example.com:63445", "https://[a::b::c]", 1),
		"zero port":            strings.Replace(base, "https://example.com:63445", "https://example.com:00", 1),
		"oversized port":       strings.Replace(base, "https://example.com:63445", "https://example.com:65536", 1),
		"container alias":      strings.Replace(base, "https://example.com:63445", "https://web_service", 1),
		"port collision":       strings.Replace(base, "port: 8091", "port: 8080", 1),
		"admin exposure":       strings.Replace(base, "bind: 127.0.0.1", "bind: 0.0.0.0", 1),
		"duplicate id":         strings.Replace(base, "id: whalgebra", "id: travel-diary", 1),
		"remote icon":          strings.Replace(base, "/assets/projects/whalgebra.svg", "//example.com/icon.ico", 1),
		"overlapping route":    strings.Replace(base, "path: /calc/", "path: /diary/calc/", 1),
		"traversal":            strings.Replace(base, "source_file: dist/Whalgebra.html", "source_file: ../outside.html", 1),
		"secret":               strings.Replace(base, "      TRAVEL_WRITE_MODE: local", "      ADMIN_PASSWORD: secret", 1),
		"unquoted setting":     strings.Replace(base, "'true'", "true", 1),
		"remote without TLS":   strings.ReplaceAll(strings.Replace(base, "TRAVEL_WRITE_MODE: local", "TRAVEL_WRITE_MODE: remote", 1), "https://example.com:63445", "http://example.com:63445"),
		"volume retention":     strings.Replace(base, "retain_on_uninstall: true", "retain_on_uninstall: false", 1),
	}
	for name, input := range tests {
		t.Run(name, func(t *testing.T) {
			if _, err := Decode([]byte(input)); err == nil {
				t.Fatal("无效配置被接受")
			}
		})
	}
}

func TestEmptyAppsAndIPv6(t *testing.T) {
	platform, _, _ := strings.Cut(string(example(t)), "\napps:")
	input := strings.Replace(platform, "https://example.com:63445", "https://[::1]:63445", 1)
	if _, err := Decode([]byte(input + "\napps: []\n")); err != nil {
		t.Fatal(err)
	}
}

func TestLegacyNullSnapshots(t *testing.T) {
	base := strings.ReplaceAll(string(example(t)), "\r\n", "\n")
	platform, _, _ := strings.Cut(base, "\napps:")
	c, err := Decode([]byte(platform + "\napps: null\n"))
	if err != nil || c.Apps == nil || len(c.Apps) != 0 {
		t.Fatal("旧版空应用快照未正规化", err)
	}
	withNull := strings.Replace(base, "    persistence:\n      kind: none", "    settings: null\n    persistence:\n      kind: none", 1)
	original, err := Decode([]byte(base))
	if err != nil {
		t.Fatal(err)
	}
	c, err = Decode([]byte(withNull))
	if err != nil || Digest(c) != Digest(original) {
		t.Fatal("旧版空 settings 未与省略 settings 保持一致", err)
	}
}

func TestDisableAppPreservesCommentsAndOtherEntries(t *testing.T) {
	data := append([]byte("# 需保留的维护说明\n"), example(t)...)
	original, updated, err := DisableApp(data, "whalgebra")
	if err != nil {
		t.Fatal(err)
	}
	after, err := Decode(updated)
	if err != nil {
		t.Fatal(err)
	}
	if !original.Apps[1].Enabled || after.Apps[1].Enabled || !strings.Contains(string(updated), "需保留的维护说明") {
		t.Fatal("未正确停用目标应用或丢失注释")
	}
	original.Apps[1].Enabled = false
	if Digest(original) != Digest(after) {
		t.Fatal("停用应用时改动了无关配置")
	}
	_, again, err := DisableApp(updated, "whalgebra")
	if err != nil || string(again) != string(updated) {
		t.Fatal("重复停用改变了已停用的配置", err)
	}
	if _, _, err = DisableApp(nil, "whalgebra"); err == nil {
		t.Fatal("空配置被接受")
	}
}

func TestPathConflictsIndependentOfOrder(t *testing.T) {
	c, err := Decode(example(t))
	if err != nil {
		t.Fatal(err)
	}
	a := c.Apps[1]
	a.ID, a.Path = "another-calc", "/calc/history/"
	c.Apps = append([]App{a}, c.Apps...)
	if err = c.Validate(); err == nil {
		t.Fatal("父路径排在子路径后面时未识别重叠")
	}
	c.Apps[0].Path = "/calculator/"
	if err = c.Validate(); err != nil || c.Apps[0].ID != a.ID {
		t.Fatal("误判相似路径或改变配置顺序", err)
	}
}

func TestDiaryBasePathLength(t *testing.T) {
	c, err := Decode(example(t))
	if err != nil {
		t.Fatal(err)
	}
	a := c.Apps[0]
	delete(a.Settings, "TRAVEL_BASE_PATH")
	a.Path = "/" + strings.Repeat("a", 255) + "/"
	if err := a.Validate(c.Platform.PublicOrigin); err != nil {
		t.Fatalf("日记应接受 256 字符的基路径: %v", err)
	}
	a.Path = "/b" + a.Path[1:]
	if err := a.Validate(c.Platform.PublicOrigin); err == nil {
		t.Fatal("接受了超过日记运行时上限的基路径")
	}
}

func TestExplicitPortalSettingsRemainCompatible(t *testing.T) {
	c, err := Decode(example(t))
	if err != nil {
		t.Fatal(err)
	}
	app := c.Apps[0]
	derived := app.Environment(c.Platform.PublicOrigin)
	for key, value := range map[string]string{
		"TRAVEL_DEPLOYMENT_MODE": "portal", "TRAVEL_BASE_PATH": "/diary",
		"TRAVEL_PORTAL_NETWORK": "pagehub-ingress", "TRAVEL_PORTAL_ALIAS": "travel-diary",
	} {
		if derived[key] != value {
			t.Errorf("派生值错误 %s = %q", key, derived[key])
		}
		app.Settings[key] = value
	}
	if err = app.Validate(c.Platform.PublicOrigin); err != nil {
		t.Fatal("与派生值一致的旧配置应继续生效", err)
	}
	app.Settings["TRAVEL_BASE_PATH"] = "/different"
	if err = app.Validate(c.Platform.PublicOrigin); err == nil {
		t.Fatal("接受了与公开路径冲突的基路径")
	}
}

func TestHostIndependentIngress(t *testing.T) {
	cfg := string(example(t))
	for _, tt := range []struct {
		tunnel string
		valid  bool
	}{
		{"", true}, {"  tunnel: {}", false}, {"  tunnel: null", false},
		{"  tunnel: {provider: sakurafrp, mode: external, local_target: '127.0.0.1:8080'}", true},
		{"  tunnel: {provider: sakurafrp, mode: external, local_target: '127.0.0.1:8091'}", false},
	} {
		_, err := Decode([]byte(strings.Replace(cfg, "update:", tt.tunnel+"\nupdate:", 1)))
		if (err == nil) != tt.valid {
			t.Fatalf("%q: %v", tt.tunnel, err)
		}
	}
}

func TestEditApp(t *testing.T) {
	data := example(t)
	c, err := Decode(data)
	if err != nil {
		t.Fatal(err)
	}
	app := c.Apps[1]
	app.Name = "新标题"
	next, updated, err := EditApp(data, app)
	if err != nil || next.Apps[1].Name != app.Name || Digest(next.Apps[0]) != Digest(c.Apps[0]) || Digest(next.Platform) != Digest(c.Platform) {
		t.Fatalf("修改超出目标或无效 %v", err)
	}
	app.ID, app.Path = "demo-site", "/demo/"
	added, _, err := EditApp(updated, app)
	if err != nil || len(added.Apps) != 3 {
		t.Fatal("新增失败", err)
	}
	app.Path = c.Apps[0].Path
	if _, _, err = EditApp(updated, app); err == nil {
		t.Fatal("接受重叠路径")
	}
	app = c.Apps[0]
	app.Deployment.Project = "different"
	if _, _, err = EditApp(updated, app); err == nil {
		t.Fatal("改变稳定工程名")
	}
}
