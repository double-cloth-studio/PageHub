package main

import (
	"os"
	"strings"
	"testing"
)

func TestRejectMisplacedOptions(t *testing.T) {
	t.Setenv("PAGEHUB_ROOT", t.TempDir())
	t.Setenv("PAGEHUB_GATEWAY_PORT", "18080")
	original := os.Args
	t.Cleanup(func() { os.Args = original })
	for _, args := range [][]string{
		{"recover", "extra", "--check"},
		{"recover", "--force", "--check"},
		{"rollback", "demo", "extra", "--dry-run"},
		{"add-app", "demo.zip", "extra", "--dry-run"},
		{"update", "demo", "demo.zip", "extra", "--dry-run"},
	} {
		os.Args = append([]string{"runner"}, args...)
		if err := run(); err == nil || !strings.Contains(err.Error(), "参数") {
			t.Fatalf("未在执行前拒绝 %v，得到 %v", args, err)
		}
	}
}
