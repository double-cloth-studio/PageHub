package registry

import (
	"testing"

	"github.com/double-cloth-studio/PageHub/backend/internal/manifests"
)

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
