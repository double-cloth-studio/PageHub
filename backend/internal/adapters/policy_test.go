package adapters

import (
	"testing"
)

func TestDangerousCompose(t *testing.T) {
	for _, field := range []string{"privileged", "network_mode", "pid", "ipc", "devices", "cap_add", "ports", "entrypoint", "extends", "env_file", "post_start", "pre_stop", "profiles"} {
		t.Run(field, func(t *testing.T) {
			config := map[string]any{"services": map[string]any{"web": map[string]any{"image": "test:1", field: true}}}
			if err := CheckRaw(config); err == nil {
				t.Fatal("危险字段未被拒绝")
			}
		})
	}
}

func TestMountPolicy(t *testing.T) {
	for _, mount := range []map[string]any{
		{"type": "bind", "source": "/var/run/docker.sock", "target": "/var/run/docker.sock", "read_only": true},
		{"type": "bind", "source": "/", "target": "/host", "read_only": true},
		{"type": "bind", "source": "/app/file", "target": "/config", "read_only": false},
		{"type": "volume", "target": "/data"},
	} {
		config := map[string]any{"services": map[string]any{"web": map[string]any{"image": "test:1", "volumes": []any{mount}}}}
		if err := CheckResolved(config, "/app", "pagehub-demo", true); err == nil {
			t.Fatal("危险挂载未被拒绝")
		}
	}
}

func TestNormalizedEntrypointDefault(t *testing.T) {
	config := map[string]any{"services": map[string]any{"web": map[string]any{"image": "test:1", "entrypoint": nil}}}
	if err := CheckRaw(config); err != nil {
		t.Fatal(err)
	}
}

func TestComposeValidatesEveryDocument(t *testing.T) {
	const first = "services:\n  web:\n    image: demo\n---\n"
	for _, doc := range []string{"services:\n  web:\n    read_only: true", "networks:\n  local: {}"} {
		if err := validateComposeYAML([]byte(first + doc)); err != nil {
			t.Fatal(err)
		}
	}
	for _, doc := range []string{"include: []", "services:\n  web:\n    privileged: true", "services: ["} {
		if err := validateComposeYAML([]byte(first + doc)); err == nil {
			t.Fatal("未检查第二份 Compose 文档")
		}
	}
}

func TestExternalSecurityApproval(t *testing.T) {
	service := map[string]any{"image": "demo", "security_opt": []any{"no-new-privileges:true"}}
	config := map[string]any{"services": map[string]any{"web": service}}
	if err := checkExternalApprovals(config, nil); err != nil {
		t.Fatal(err)
	}
	service["security_opt"] = []any{"nonstandard"}
	for _, approval := range []map[string]any{nil, {"web.security_opt": []any{"different"}}} {
		if err := checkExternalApprovals(config, approval); err == nil {
			t.Fatal("应拒绝未逐项授权的安全配置")
		}
	}
	if err := checkExternalApprovals(config, map[string]any{"web.security_opt": []any{"nonstandard"}}); err != nil {
		t.Fatal(err)
	}
}
