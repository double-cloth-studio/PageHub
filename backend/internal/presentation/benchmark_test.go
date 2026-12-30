package presentation

import (
	"fmt"
	"testing"
	"time"

	"github.com/double-cloth-studio/PageHub/backend/internal/manifests"
	"github.com/double-cloth-studio/PageHub/backend/internal/registry"
)

func BenchmarkPresentationPublicConfigured(b *testing.B) {
	store := registry.Store{Root: b.TempDir()}
	r := registry.Registry{SchemaVersion: 1}
	for i := range 100 {
		id := fmt.Sprintf("app-%03d", i)
		app := registry.Record{Manifest: manifests.Manifest{ID: id, Visibility: "public"}}
		r.Apps = append(r.Apps, app)
		record := OfflineRecord{AppID: id, Fingerprint: registry.Fingerprint(app), Target: "linux",
			Evidence: "test", Passed: true, VerifiedAt: time.Unix(1, 0).UTC()}
		if err := registry.WriteJSON(store.Path("state", "offline", id+".json"), record, 0600); err != nil {
			b.Fatal(err)
		}
	}
	if err := store.Save(r); err != nil {
		b.Fatal(err)
	}
	settings, err := Load(store)
	if err != nil || len(settings.Projects) != len(r.Apps) {
		b.Fatal("构造已审核项目失败", err)
	}
	for _, visible := range []int{10, 100} {
		b.Run(fmt.Sprintf("Visible/%d", visible), func(b *testing.B) {
			for i := range settings.Projects {
				settings.Projects[i].DisplayEnabled = i < visible
			}
			if err := registry.WriteJSON(store.Path("state", "portal", "ui-settings.json"), settings, 0600); err != nil {
				b.Fatal(err)
			}
			for b.Loop() {
				result, err := Public(store)
				if err != nil || len(result.Projects) != visible {
					b.Fatalf("期望展示 %d 项，得到 %d 项 %v", visible, len(result.Projects), err)
				}
			}
		})
	}
}

func BenchmarkPresentation(b *testing.B) {
	for _, size := range []int{10, 100} {
		store := registry.Store{Root: b.TempDir()}
		r := registry.Registry{SchemaVersion: 1}
		for i := 0; i < size; i++ {
			id := fmt.Sprintf("app-%03d", i)
			r.Apps = append(r.Apps, registry.Record{
				Manifest: manifests.Manifest{ID: id, Visibility: "public"},
				Managed:  &registry.Managed{},
			})
		}
		if err := store.Save(r); err != nil {
			b.Fatal(err)
		}
		settings, err := Load(store)
		if err != nil || len(settings.Projects) != size {
			b.Fatalf("构造展示数据失败 %v", err)
		}
		b.Run(fmt.Sprintf("Validate/%d", size), func(b *testing.B) {
			for b.Loop() {
				if err := validate(store, settings); err != nil {
					b.Fatal(err)
				}
			}
		})
		b.Run(fmt.Sprintf("PublicDefault/%d", size), func(b *testing.B) {
			for b.Loop() {
				if _, err := Public(store); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
