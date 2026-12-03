package realmlint

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SteerSpec/strspc-manager/src/result"
)

// subRealmDepsRealm copies the parent and `sync` sub-realm fixture, leaves out
// the sub-realm's language (RM017), and sets the dependencies of each
// manifest.
func subRealmDepsRealm(t *testing.T, parent, sub []map[string]any) string {
	t.Helper()
	dir := t.TempDir()
	src := filepath.Join(testdataPath(t), "invalid", "sub_realm_language")
	if err := os.CopyFS(dir, os.DirFS(src)); err != nil {
		t.Fatal(err)
	}
	set := func(path string, deps []map[string]any) {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var m map[string]any
		if err := json.Unmarshal(data, &m); err != nil {
			t.Fatal(err)
		}
		delete(m["realm"].(map[string]any), "language")
		delete(m, "dependencies")
		if deps != nil {
			m["dependencies"] = deps
		}
		if data, err = json.Marshal(m); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	set(filepath.Join(dir, "realm.json"), parent)
	set(filepath.Join(dir, "sync", "realm.json"), sub)
	return dir
}

func dep(id, version string) map[string]any {
	return map[string]any{"realm_id": id, "version": version, "source": "../" + id + "/"}
}

// A sub-realm MUST NOT declare a dependency its parent declares, at any
// version (RLM-027).
func TestRM032_SubRealmRepeatsParentDependency(t *testing.T) {
	parent := []map[string]any{dep("dev.example.a", "1.0.0"), dep("dev.example.b", "1.0.0")}
	tests := []struct {
		name string
		sub  []map[string]any
		want []string // Realm IDs reported, in order.
	}{
		{"none", nil, nil},
		{"own only", []map[string]any{dep("dev.example.c", "1.0.0")}, nil},
		{"same version", []map[string]any{dep("dev.example.a", "1.0.0")}, []string{"dev.example.a"}},
		{"other version", []map[string]any{dep("dev.example.b", "2.0.0")}, []string{"dev.example.b"}},
		{"two", []map[string]any{dep("dev.example.b", "1.0.0"), dep("dev.example.c", "1.0.0"), dep("dev.example.a", "3.0.0")}, []string{"dev.example.b", "dev.example.a"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res := New().Lint(context.Background(), subRealmDepsRealm(t, parent, tt.sub))
			got := codeDiags(res, "RM032")
			if len(got) != len(tt.want) {
				t.Fatalf("RM032: %v", got)
			}
			for i, d := range got {
				if d.Severity != result.Error || !strings.HasSuffix(d.Path, filepath.Join("sync", "realm.json")) {
					t.Errorf("RM032 %d: %+v", i, d)
				}
				for _, w := range []string{`"sync"`, `"` + tt.want[i] + `"`, "RLM-027"} {
					if !strings.Contains(d.Message, w) {
						t.Errorf("message %q lacks %s", d.Message, w)
					}
				}
			}
		})
	}
}

// A parent with no dependencies leaves the sub-realm free to declare any.
func TestRM032_ParentWithoutDependencies(t *testing.T) {
	res := New().Lint(context.Background(), subRealmDepsRealm(t, nil, []map[string]any{dep("dev.example.a", "1.0.0")}))
	if got := codeDiags(res, "RM032"); len(got) != 0 {
		t.Errorf("RM032: %v", got)
	}
}
