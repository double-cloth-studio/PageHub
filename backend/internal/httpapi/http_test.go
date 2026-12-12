package httpapi

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDecodeObject(t *testing.T) {
	const valid = `{"name":"页面"}`
	for _, input := range []string{valid, "", "{}", "null", "[]", `{"other":1}`, "{\"name\":\"\xff\"}", "{} {}", "{}x", valid + " "} {
		var body struct {
			Name string `json:"name"`
		}
		r := httptest.NewRequest("POST", "/", strings.NewReader(input))
		err := Decode(httptest.NewRecorder(), r, int64(len(valid)), &body)
		if (err == nil) != (input == valid || input == "{}") || input == valid && body.Name != "页面" {
			t.Fatalf("解析 %q 得到 %+v, %v", input, body, err)
		}
	}
}

func TestListenerPreservesExistingFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "manager.sock")
	if err := os.WriteFile(path, []byte("保留"), 0600); err != nil {
		t.Fatal(err)
	}
	if listener, err := UnixListener(path, 0600); err == nil {
		listener.Close()
		t.Fatal("不应替换普通文件")
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "保留" {
		t.Fatal("原文件被改动", err)
	}
}
