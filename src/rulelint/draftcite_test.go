package rulelint

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/SteerSpec/strspc-manager/src/entity"
	"github.com/SteerSpec/strspc-manager/src/result"
)

// RULST-013: a rule doesn't enter Published while its body cites a Draft rule
// of its own Realm tree. A rule never returns to Draft and a Published body
// never changes (RUL-007), so a Published or Implemented rule whose body cites
// a Draft rule entered Published citing it.
func TestRL046_PublishedBodyCitesDraft(t *testing.T) {
	tests := []struct {
		name  string
		state string
		body  string
		want  int
	}{
		{"Published cites a Draft", "P", "MUST apply TST-002.", 1},
		{"Implemented cites a Draft", "I", "MUST apply TST-002.", 1},
		{"Draft cites a Draft", "D", "MUST apply TST-002.", 0},
		{"Retired cites a Draft", "R", "MUST apply TST-002.", 0},
		{"Published cites a Published", "P", "MUST apply TST-003.", 0},
		{"cited twice, reported once", "P", "MUST apply TST-002, then TST-002 again.", 1},
		{"backticked", "P", "MUST apply `TST-002`.", 0},
		{"prose label", "P", "MUST apply see:TST-002.", 1},
		{"qualified with a Realm outside the tree", "P", "MUST apply dev.other.realm:TST-002.", 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res := lintRulesDir(t, false, []entity.Rule{
				{ID: "TST-001", State: tt.state, Body: tt.body},
				{ID: "TST-002", State: "D", Body: "MUST hold."},
				{ID: "TST-003", State: "P", Body: "MUST hold."},
			}, nil)
			got := diagsWithCode(res, "RL046")
			if len(got) != tt.want {
				t.Fatalf("RL046 = %d, want %d: %v", len(got), tt.want, res.Diagnostics)
			}
			for _, d := range got {
				if d.Severity != result.Error {
					t.Errorf("severity %s, want error", d.Severity)
				}
			}
		})
	}
}

// In a Realm tree, a citation qualified with the root or a sub-realm resolves
// in the tree; one qualified with a dependency, even a dotless one, doesn't.
func TestRL046_RealmTree(t *testing.T) {
	tests := []struct {
		name string
		body string
		want int
	}{
		{"bare, into a sub-realm", "MUST apply SUB-001.", 1},
		{"qualified with the sub-realm", "MUST apply dev.test.root.sub:SUB-001.", 1},
		{"qualified with the root", "MUST apply dev.test.root:TOP-002.", 1},
		{"qualified with a dependency", "MUST apply dev.test.dep:SUB-001.", 0},
		{"qualified with a dotless dependency", "MUST apply core:SUB-001.", 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			writeJSON(t, filepath.Join(dir, "realm.json"), &entity.RealmFile{
				Schema:       "./_schema/realm.v1.schema.json",
				Realm:        entity.RealmMeta{ID: "dev.test.root", Title: "R", Version: "1.0.0"},
				SubRealms:    []string{"sub"},
				Dependencies: []entity.RealmDep{{RealmID: "dev.test.dep", Version: "1.0.0"}},
			})
			writeJSON(t, filepath.Join(dir, "sub", "realm.json"), &entity.RealmFile{
				Schema:       "./_schema/realm.v1.schema.json",
				Realm:        entity.RealmMeta{ID: "dev.test.root.sub", Title: "S", Version: "1.0.0"},
				Dependencies: []entity.RealmDep{{RealmID: "core", Version: "1.0.0"}},
			})
			writeJSON(t, filepath.Join(dir, "TOP.json"), entityWith("TOP", []entity.Rule{
				{ID: "TOP-001", State: "P", Body: tt.body, AddedBy: "github:a", AddedAt: "2026-01-01"},
				{ID: "TOP-002", State: "D", Body: "MUST hold.", AddedBy: "github:a", AddedAt: "2026-01-01"},
			}))
			writeJSON(t, filepath.Join(dir, "sub", "SUB.json"), entityWith("SUB", []entity.Rule{
				{ID: "SUB-001", State: "D", Body: "MUST hold.", AddedBy: "github:a", AddedAt: "2026-01-01"},
			}))
			res := New().LintRealm(context.Background(), dir)
			if got := diagsWithCode(res, "RL046"); len(got) != tt.want {
				t.Errorf("RL046 = %d, want %d: %v", len(got), tt.want, res.Diagnostics)
			}
		})
	}
}
