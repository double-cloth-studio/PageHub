package registry

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/double-cloth-studio/PageHub/backend/internal/manifests"
)

func TestLoadPreservesRegistryRecords(t *testing.T) {
	store := Store{Root: t.TempDir()}
	file := store.Path("config", "apps.yaml")
	for _, raw := range []string{
		`{"schema_version":1,"apps":[]}`,
		`{"schema_version":1,"apps":null}`,
		`{"schema_version":1,"apps":[{"manifest":{"id":"one"},"previous":{"manifest":{"id":"one"}}},{"manifest" : {"id":"two"}}]}`,
	} {
		var want Registry
		if err := json.Unmarshal([]byte(raw), &want); err != nil {
			t.Fatal(err)
		}
		if err := AtomicWrite(file, []byte(raw), 0600); err != nil {
			t.Fatal(err)
		}
		got, err := store.Load()
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("登记读取与完整解码不一致 %s %v", raw, err)
		}
	}
}

func TestRollbackCannotReclaimOccupiedRoute(t *testing.T) {
	old := Record{Project: "pagehub-demo", Manifest: manifests.Manifest{ID: "demo", Path: "/new/"}}
	previous := old
	previous.Manifest.Path = "/old/app/"
	for _, path := range []string{"/old/", "/old/app/", "/old/app/sub/", "/old/other/"} {
		r := Registry{Apps: []Record{old, {Project: "pagehub-other", Manifest: manifests.Manifest{ID: "other", Path: path}}}}
		if err := r.CheckRegistration(previous, &old); (err == nil) != (path == "/old/other/") {
			t.Fatalf("历史路径与 %s 判定不符 %v", path, err)
		}
	}
}
