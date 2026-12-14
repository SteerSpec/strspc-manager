package realmlint

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SteerSpec/strspc-manager/src/entity"
	"github.com/SteerSpec/strspc-manager/src/result"
)

// A Realm that is neither dev.steerspec.core nor a sub-realm MUST declare a
// dependency on dev.steerspec.core (RLM-031).
func TestRM034_CoreDependency(t *testing.T) {
	other := entity.RealmDep{RealmID: "dev.example.other", Version: "1.0.0", Source: "../other"}
	tests := []struct {
		name string
		id   string
		deps []entity.RealmDep
		want bool
	}{
		{"no dependencies", "dev.example.test", nil, true},
		{"other dependency only", "dev.example.test", []entity.RealmDep{other}, true},
		{"core", "dev.example.test", coreDep("9.9.9", coreSource), false},
		{"core among others", "dev.example.test", append([]entity.RealmDep{other}, coreDep("9.9.9", coreSource)...), false},
		{"the core Realm itself", coreRealmID, nil, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			writeRealm(t, dir, tt.id, "0.1.0", tt.deps, nil, nil)
			got := codeDiags(New().Lint(context.Background(), dir), "RM034")
			if !tt.want {
				if len(got) != 0 {
					t.Fatalf("unexpected RM034: %v", got)
				}
				return
			}
			if len(got) != 1 {
				t.Fatalf("RM034: %v", got)
			}
			d := got[0]
			if d.Severity != result.Error || d.Path != filepath.Join(dir, "realm.json") {
				t.Errorf("got %+v, want an Error at the manifest", d)
			}
			for _, w := range []string{tt.id, coreRealmID, "RLM-031"} {
				if !strings.Contains(d.Message, w) {
					t.Errorf("message %q lacks %q", d.Message, w)
				}
			}
		})
	}
}

// A sub-realm inherits its parent's dependencies (RLM-014), so RLM-031 asks
// only the parent for the core dependency, whether the tree is linted from the
// parent or the sub-realm on its own.
func TestRM034_SubRealm(t *testing.T) {
	for _, tt := range []struct {
		name       string
		parentDeps []entity.RealmDep
		want       int // RM034 from the parent
	}{
		{"parent pins core", coreDep("9.9.9", coreSource), 0},
		{"parent pins none", nil, 1},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			writeRealm(t, dir, "dev.example.test", "0.1.0", tt.parentDeps, []string{"app"}, nil)
			sub := filepath.Join(dir, "app")
			writeRealm(t, sub, "dev.example.test.app", "0.1.0", nil, nil, nil)

			got := codeDiags(New().Lint(context.Background(), dir), "RM034")
			if len(got) != tt.want {
				t.Fatalf("from the parent: RM034 %v, want %d", got, tt.want)
			}
			for _, d := range got {
				if d.Path != filepath.Join(dir, "realm.json") {
					t.Errorf("RM034 on %s, want the parent's manifest", d.Path)
				}
			}
			if got := codeDiags(New().Lint(context.Background(), sub), "RM034"); len(got) != 0 {
				t.Errorf("sub-realm on its own: unexpected RM034 %v", got)
			}
		})
	}
}

// A Realm whose parent directory holds a manifest that doesn't list it, or
// whose ID isn't the parent's ID plus its directory name, is no sub-realm.
func TestRM034_NotASubRealm(t *testing.T) {
	for _, tt := range []struct {
		name      string
		subRealms []string
		id        string
	}{
		{"not listed", nil, "dev.example.test.app"},
		{"other ID", []string{"app"}, "dev.example.app"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			writeRealm(t, dir, "dev.example.test", "0.1.0", coreDep("9.9.9", coreSource), tt.subRealms, nil)
			sub := filepath.Join(dir, "app")
			writeRealm(t, sub, tt.id, "0.1.0", nil, nil, nil)
			if got := codeDiags(New().Lint(context.Background(), sub), "RM034"); len(got) != 1 {
				t.Errorf("RM034: %v, want one", got)
			}
		})
	}
}
