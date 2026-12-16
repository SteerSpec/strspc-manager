package realmresolve

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SteerSpec/strspc-manager/src/entity"
)

// repeatingSubRealm copies the sub-collision-dep fixture, whose parent depends
// on dev.dep.a (../dep-a/), and has its sub-realm `sync` declare deps.
func repeatingSubRealm(t *testing.T, deps string) (*entity.RealmFile, string) {
	t.Helper()
	root := gitRepo(t, t.TempDir())
	for _, d := range []string{"sub-collision-dep", "dep-a", "dep-b"} {
		if err := os.CopyFS(filepath.Join(root, d), os.DirFS(absTestdata(t, d))); err != nil {
			t.Fatal(err)
		}
	}
	dir := filepath.Join(root, "sub-collision-dep")
	manifest := `{"realm":{"id":"dev.steerspec.test.sync","title":"S","version":"0.1.0"},"dependencies":` + deps + `}`
	if err := os.WriteFile(filepath.Join(dir, "sync", "realm.json"), []byte(manifest), 0o600); err != nil {
		t.Fatal(err)
	}
	rf, err := entity.LoadRealm(filepath.Join(dir, "realm.json"))
	if err != nil {
		t.Fatal(err)
	}
	return rf, dir
}

// A sub-realm MUST NOT declare a dependency its parent declares (RLM-027), so
// when it does the parent's wins: the sub-realm reuses the parent's
// resolution, and its own entry is neither resolved nor reported here
// (realm-lint reports it, RM032).
func TestResolve_SubRealm_ParentWinsOverARepeatedDependency(t *testing.T) {
	for name, deps := range map[string]string{
		"same version":    `[{"realm_id":"dev.dep.a","version":"0.1.0","source":"../../dep-a/"}]`,
		"other version":   `[{"realm_id":"dev.dep.a","version":"9.9.9","source":"../../dep-a/"}]`,
		"broken source":   `[{"realm_id":"dev.dep.a","version":"0.1.0","source":"../../nowhere/"}]`,
		"another realm":   `[{"realm_id":"dev.dep.a","version":"0.1.0","source":"../../dep-b/"}]`,
		"empty source":    `[{"realm_id":"dev.dep.a","version":"0.1.0","source":""}]`,
		"with an own one": `[{"realm_id":"dev.dep.a","version":"0.1.0","source":"../../nowhere/"},{"realm_id":"dev.dep.b","version":"0.1.0","source":"../../dep-b/"}]`,
	} {
		t.Run(name, func(t *testing.T) {
			rf, dir := repeatingSubRealm(t, deps)
			got, res := New().Resolve(context.Background(), rf, dir)
			if len(got.Dependencies) != 1 || len(got.SubRealms) != 1 {
				t.Fatalf("got %d parent deps and %d sub-realms", len(got.Dependencies), len(got.SubRealms))
			}
			sub := got.SubRealms[0]
			if len(sub.Dependencies) == 0 || sub.Dependencies[0] != got.Dependencies[0] {
				t.Errorf("sub-realm should reuse the parent's dev.dep.a, got %+v", sub.Dependencies)
			}
			for _, d := range sub.Realm.Dependencies {
				if d.RealmID == "dev.dep.a" && d.Source != "../dep-a/" {
					t.Errorf("effective list keeps the sub-realm's entry: %+v", d)
				}
			}
			if want := 1 + strings.Count(deps, "dev.dep.b"); len(sub.Dependencies) != want {
				t.Errorf("got %d effective dependencies, want %d", len(sub.Dependencies), want)
			}
			// RR005 is left out: dep-a and dep-b both hold DEP.
			for _, code := range []string{"RR001", "RR002", "RR003", "RR004"} {
				if hasDiagCode(res, code) {
					t.Errorf("unexpected %s: %v", code, res.Diagnostics)
				}
			}
		})
	}
}
