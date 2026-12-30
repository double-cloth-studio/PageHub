package control

import (
	"bytes"
	"encoding/json"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/double-cloth-studio/PageHub/backend/internal/manifests"
	"github.com/double-cloth-studio/PageHub/backend/internal/presentation"
	"github.com/double-cloth-studio/PageHub/backend/internal/registry"
)

func TestPortalImages(t *testing.T) {
	store := registry.Store{Root: t.TempDir()}
	app := registry.Record{Manifest: manifests.Manifest{ID: "demo", Visibility: "public"}, Managed: &registry.Managed{}}
	if err := store.Save(registry.Registry{SchemaVersion: 1, Apps: []registry.Record{app}}); err != nil {
		t.Fatal(err)
	}
	m := Manager{Store: store, TokenFile: store.Path("token")}
	if err := os.WriteFile(m.TokenFile, []byte("test-token"), 0600); err != nil {
		t.Fatal(err)
	}
	admin, public := m.Admin(), m.Public()
	const endpoint = "/admin/api/portal/images"
	call := func(handler http.Handler, method, path string, body any, auth bool, status int) []byte {
		t.Helper()
		data, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest(method, "http://localhost"+path, bytes.NewReader(data))
		if auth {
			r.Header.Set("Authorization", "Bearer test-token")
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%s %s 返回 %d，预期 %d: %.180s", method, path, w.Code, status, w.Body.String())
		}
		if status == 200 && strings.HasPrefix(path, presentation.ImagePrefix) &&
			(w.Header().Get("Content-Type") != "image/png" || w.Header().Get("X-Content-Type-Options") != "nosniff") {
			t.Fatal("图片响应头不正确")
		}
		return w.Body.Bytes()
	}
	encode := func(width int) []byte {
		var buf bytes.Buffer
		if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, width, 2))); err != nil {
			t.Fatal(err)
		}
		return append(buf.Bytes(), []byte("不应保留的尾部内容")...)
	}
	input := presentation.ImageUpload{PNG: encode(48)}
	call(admin, "POST", endpoint, input, false, 401)
	call(public, "POST", endpoint, input, true, 404)
	call(admin, "GET", endpoint+"/avatar.png", nil, false, 401)
	call(admin, "POST", endpoint, map[string]string{"path": "../settings.lock"}, true, 400)
	for _, invalid := range []presentation.ImageUpload{
		{PNG: []byte("<svg></svg>")}, {PNG: input.PNG[:34]}, {PNG: make([]byte, 2<<20)},
		{PNG: encode(513)}, {AppID: "demo", PNG: encode(257)},
		{AppID: "../demo", PNG: input.PNG}, {AppID: "unknown", PNG: input.PNG},
	} {
		call(admin, "POST", endpoint, invalid, true, 400)
	}
	if runtime.GOOS == "windows" {
		t.Skip("保存需使用 Linux 文件锁")
	}
	upload := func(id string) string {
		var out struct{ Path string }
		input.AppID = id
		data := call(admin, "POST", endpoint, input, true, 201)
		if err := json.Unmarshal(data, &out); err != nil || !strings.HasPrefix(out.Path, presentation.ImagePrefix) {
			t.Fatalf("上传结果无效 %s", data)
		}
		return out.Path
	}
	avatar, icon := upload(""), upload("demo")
	if avatar == icon || avatar != upload("") {
		t.Fatal("图片未按用途和内容命名")
	}
	call(public, "GET", avatar, nil, false, 404)
	call(public, "GET", icon, nil, false, 404)
	settings, err := presentation.Load(store)
	if err != nil {
		t.Fatal(err)
	}
	save := func(status int) {
		data := call(admin, "PUT", "/admin/api/portal", settings, true, status)
		if status == 200 {
			if err := json.Unmarshal(data, &settings); err != nil {
				t.Fatal(err)
			}
		}
	}
	settings.Profile.AvatarPath = icon
	save(400)
	settings.Profile.AvatarPath = avatar
	settings.Projects[0].IconPath = avatar
	save(400)
	settings.Projects[0].IconPath = icon
	settings.Projects[0].DisplayEnabled = false
	save(200)
	raw := call(public, "GET", avatar, nil, false, 200)
	if _, err = png.Decode(bytes.NewReader(raw)); err != nil || bytes.Contains(raw, []byte("尾部内容")) {
		t.Fatal("公开图片未正确重新编码")
	}
	call(public, "GET", icon, nil, false, 404)
	call(admin, "GET", strings.Replace(icon, presentation.ImagePrefix, endpoint+"/", 1), nil, true, 200)
	settings.Projects[0].DisplayEnabled = true
	save(200)
	call(public, "GET", icon, nil, false, 200)
	for _, disabled := range []bool{true, false} {
		app.Disabled = disabled
		if err := store.Save(registry.Registry{SchemaVersion: 1, Apps: []registry.Record{app}}); err != nil {
			t.Fatal(err)
		}
		if disabled {
			call(public, "GET", icon, nil, false, 404)
			call(admin, "POST", endpoint, presentation.ImageUpload{AppID: "demo", PNG: input.PNG}, true, 400)
		}
	}
	name := store.Path("state", "portal", "images", strings.TrimPrefix(icon, presentation.ImagePrefix))
	old := time.Now().Add(-25 * time.Hour)
	if err := os.Chtimes(name, old, old); err != nil {
		t.Fatal(err)
	}
	settings.Projects[0].IconPath = ""
	save(200)
	call(public, "GET", icon, nil, false, 404)
	if _, err := os.Stat(name); err != nil {
		t.Fatal("未保留上一版本的图片")
	}
	revision := settings.Revision
	save(200)
	if _, err := os.Stat(name); err != nil || settings.Revision != revision {
		t.Fatal("无变化提交不应替换上一版本或回收其图片")
	}
	settings.Profile.Signature = "新的展示版本"
	save(200)
	if _, err := os.Stat(name); !os.IsNotExist(err) {
		t.Fatal("未清理已过期的无引用图片")
	}
	settings.Projects[0].IconPath = icon
	save(400)
	call(public, "GET", avatar, nil, false, 200)
}
