package rulelint

import (
	"context"
	"path/filepath"
	"strings"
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
		{"qualified with a one-component Realm outside the tree", "P", "MUST apply see:TST-002.", 0},
		{"qualified with a Realm outside the tree", "P", "MUST apply dev.other.realm:TST-002.", 0},
		{"a range cites the rules between its ends", "P", "MUST apply TST-001 to TST-003.", 1},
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

// NTE-045: a note on a Published or Implemented rule doesn't cite a Draft rule
// of its own Realm tree. NTE-045 is Draft in the pinned core, so RL048 is
// information and never fails a build, also under --strict.
func TestRL048_NoteOnPublishedCitesDraft(t *testing.T) {
	tests := []struct {
		name    string
		state   string
		content string
		want    int
	}{
		{"on a Published rule, cites a Draft", "P", "See TST-002.", 1},
		{"on an Implemented rule, cites a Draft", "I", "See TST-002.", 1},
		{"on a Draft rule, cites a Draft", "D", "See TST-002.", 0},
		{"on a Retired rule, cites a Draft", "R", "See TST-002.", 0},
		{"cites a Published", "P", "See TST-003.", 0},
		{"cites an Implemented", "P", "See TST-004.", 0},
		{"cites an Abandoned", "P", "See TST-005.", 0},
		{"cites an unknown rule", "P", "See TST-099.", 0},
		{"cites a note of a Draft rule", "P", "As TST-002/01 says.", 1},
		{"cited twice, reported once", "P", "See TST-002, then TST-002 again.", 1},
		{"in backticks", "P", "See `TST-002`.", 1},
		{"qualified with a Realm outside the tree", "P", "See dev.other.realm:TST-002.", 0},
		{"qualified with a one-component Realm outside the tree", "P", "See see:TST-002.", 0},
		{"a range cites the rules between its ends", "P", "See TST-001 to TST-003.", 1},
		{"a reversed range cites only its ends", "P", "See TST-003 to TST-001.", 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for _, strict := range []bool{false, true} {
				res := lintRulesDir(t, strict, []entity.Rule{
					{ID: "TST-001", State: tt.state, Body: "MUST hold."},
					{ID: "TST-002", State: "D", Body: "MUST hold."},
					{ID: "TST-003", State: "P", Body: "MUST hold."},
					{ID: "TST-004", State: "I", Body: "MUST hold."},
					{ID: "TST-005", State: "A", Body: "MUST hold."},
				}, []entity.Note{
					{ID: "TST-001/01", RuleRef: "TST-001", Type: "rationale", Content: tt.content, AddedBy: "github:a", AddedAt: "2026-01-01"},
				})
				got := diagsWithCode(res, "RL048")
				if len(got) != tt.want {
					t.Fatalf("strict=%v: RL048 = %d, want %d: %v", strict, len(got), tt.want, res.Diagnostics)
				}
				for _, d := range got {
					if d.Severity != result.Info {
						t.Errorf("strict=%v: severity %s, want info", strict, d.Severity)
					}
					if !strings.Contains(d.Message, "TST-001/01") || !strings.Contains(d.Message, "TST-002") || !strings.Contains(d.Message, "NTE-045") {
						t.Errorf("message %q", d.Message)
					}
				}
			}
		})
	}
}

// In a Realm tree, a note's citation qualified with the root or a sub-realm
// resolves in the tree; one qualified with a dependency doesn't.
func TestRL048_RealmTree(t *testing.T) {
	tests := []struct {
		name    string
		content string
		want    int
	}{
		{"bare, into a sub-realm", "See SUB-001.", 1},
		{"qualified with the sub-realm", "See dev.test.root.sub:SUB-001.", 1},
		{"qualified with the root", "See dev.test.root:TOP-002.", 1},
		{"qualified with a dependency", "See dev.test.dep:SUB-001.", 0},
		{"qualified with a dotless dependency", "See core:SUB-001.", 0},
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
			top := entityWith("TOP", []entity.Rule{
				{ID: "TOP-001", State: "P", Body: "MUST hold.", AddedBy: "github:a", AddedAt: "2026-01-01"},
				{ID: "TOP-002", State: "D", Body: "MUST hold.", AddedBy: "github:a", AddedAt: "2026-01-01"},
			})
			top.Notes = []entity.Note{{ID: "TOP-001/01", RuleRef: "TOP-001", Type: "rationale", Content: tt.content, AddedBy: "github:a", AddedAt: "2026-01-01"}}
			writeJSON(t, filepath.Join(dir, "TOP.json"), top)
			writeJSON(t, filepath.Join(dir, "sub", "SUB.json"), entityWith("SUB", []entity.Rule{
				{ID: "SUB-001", State: "D", Body: "MUST hold.", AddedBy: "github:a", AddedAt: "2026-01-01"},
			}))
			res := New().LintRealm(context.Background(), dir)
			if got := diagsWithCode(res, "RL048"); len(got) != tt.want {
				t.Errorf("RL048 = %d, want %d: %v", len(got), tt.want, res.Diagnostics)
			}
		})
	}
}

// A note in a sub-entity is checked against the rule it is attached to.
func TestRL048_SubEntity(t *testing.T) {
	dir := t.TempDir()
	ef := entityWith("TOP", []entity.Rule{
		{ID: "TOP-001", State: "D", Body: "MUST hold.", AddedBy: "github:a", AddedAt: "2026-01-01"},
	})
	sub := entityWith("TOPSUB", []entity.Rule{
		{ID: "TOPSUB-001", State: "P", Body: "MUST hold.", AddedBy: "github:a", AddedAt: "2026-01-01"},
	})
	sub.Notes = []entity.Note{{ID: "TOPSUB-001/01", RuleRef: "TOPSUB-001", Type: "rationale", Content: "See TOP-001.", AddedBy: "github:a", AddedAt: "2026-01-01"}}
	sub.Entity.Parent = "TOP"
	ef.SubEntities = []entity.File{*sub}
	writeJSON(t, filepath.Join(dir, "TOP.json"), ef)
	res := New().LintDir(context.Background(), dir)
	if got := diagsWithCode(res, "RL048"); len(got) != 1 {
		t.Errorf("RL048 = %d, want 1: %v", len(got), res.Diagnostics)
	}
}
