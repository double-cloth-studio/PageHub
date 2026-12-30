package control

import (
	"strings"
	"testing"
)

func TestInitialInputScope(t *testing.T) {
	req := registrationRequest{Change: registration{Mode: "create", Type: "node"}, InitialInput: []string{"user", "test-only", ""}}
	if req.validApproval() {
		t.Fatal("预览不能接收启动回答")
	}
	req.Approved = "test"
	for _, kind := range []string{"node", "image", "compose", "managed-compose", "managed-static", "static", "external", "external-compose"} {
		req.Change.Type = kind
		if req.validApproval() != (kind == "image" || kind == "compose" || kind == "node") {
			t.Fatal(kind)
		}
	}
	req.Change.Type = "image"
	for _, mode := range []string{"replace", "remove"} {
		req.Change.Mode = mode
		if req.validApproval() {
			t.Fatal("现有应用不能接收输入")
		}
	}
	req.Change.Mode = "create"
	for _, lines := range [][]string{{}, make([]string, 17), {"a\rb"}, {"line\nnext"}, {"a\x00b"}, {strings.Repeat("a", 4096)}} {
		req.InitialInput = lines
		if req.validApproval() {
			t.Fatal("无效行数、长度或控制字符未被拒绝")
		}
	}
}
