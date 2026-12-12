package presentation

import (
	"fmt"
	"testing"

	"github.com/double-cloth-studio/PageHub/backend/internal/manifests"
	"github.com/double-cloth-studio/PageHub/backend/internal/registry"
)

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
