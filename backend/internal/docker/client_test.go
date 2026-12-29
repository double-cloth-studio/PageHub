package docker

import "testing"

func TestDecodeComposePS(t *testing.T) {
	for _, data := range []string{`[{"State":"running"}]`, `{"State":"running"}`} {
		items, err := DecodeObjects([]byte(data))
		if err != nil || len(items) != 1 || items[0]["State"] != "running" {
			t.Fatalf("%#v %v", items, err)
		}
	}
}

func TestDecodeComposePSRejectsIncompleteState(t *testing.T) {
	for _, data := range []string{`]`, `{"State":"exited"}}`, `null`, `[null]`, `{"State":"running"} null`} {
		if _, err := DecodeObjects([]byte(data)); err == nil {
			t.Errorf("无效容器清单被当成有效结果 %q", data)
		}
	}
	for _, data := range []string{"", "[]", "{\"State\":\"running\"}\n{\"State\":\"exited\"}"} {
		items, err := DecodeObjects([]byte(data))
		if err != nil || (len(data) > 2 && len(items) != 2) {
			t.Fatalf("容器清单解析失败 %q %v", data, err)
		}
	}
}
