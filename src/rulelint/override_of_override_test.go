package rulelint

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/SteerSpec/strspc-manager/src/entity"
	"github.com/SteerSpec/strspc-manager/src/result"
)

// overridingBase is baseEntity whose BASE-002, in state, overrides
// ROOT-001 of entity ROOT, which BASE inherits.
func overridingBase(state string) *entity.File {
	ef := baseEntity()
	ef.Entity.Inherits = "ROOT"
	target := "ROOT-001"
	ef.Rules[1].Overrides = &target
	ef.Rules[1].State = state
	return ef
}

// rootEntity is entity ROOT with rule ROOT-001.
func rootEntity() *entity.File {
	return &entity.File{
		Entity:  entity.Entity{ID: "ROOT", Title: "Root"},
		RuleSet: entity.RuleSet{Version: "1.0.0", Timestamp: "2026-10-29"},
		Rules:   []entity.Rule{{ID: "ROOT-001", State: entity.StateImplemented, Body: "b", AddedBy: "t", AddedAt: "2026-10-29"}},
	}
}

// kidIn returns overrideKid(target) with its rule in state.
func kidIn(state, target string) *entity.File {
	ef := overrideKid(target)
	ef.Rules[0].State = state
	return ef
}

// checkRL057 checks that res reports RL057, as an Error citing RUL-026, for
// the rules of want, in order.
func checkRL057(t *testing.T, entry string, res *result.Result, want ...string) {
	t.Helper()
	var got []string
	for _, d := range diagsWithCode(res, "RL057") {
		if d.Severity != result.Error || !strings.Contains(d.Message, "RUL-026") {
			t.Errorf("%s: RL057 = %v, want an Error citing RUL-026", entry, d)
		}
		id, _, _ := strings.Cut(strings.TrimPrefix(d.Message, "rule "), " ")
		got = append(got, id)
	}
	if !slices.Equal(got, want) {
		t.Errorf("%s: RL057 on %v, want %v", entry, got, want)
	}
}

// TestRL057_LintRealm checks RUL-026 across a Realm's files: an override
// that is not Abandoned, Retired or Terminated names no rule that declares
// `overrides`, written bare or qualified with a Realm of the tree.
func TestRL057_LintRealm(t *testing.T) {
	tests := []struct {
		name   string
		base   string // state of BASE-002, the rule that overrides ROOT-001
		state  string // state of KID-001
		target string // what KID-001 overrides
		want   []string
	}{
		{"bare target that overrides", entity.StateImplemented, entity.StateDraft, "BASE-002", []string{"KID-001"}},
		{"own realm qualified target", entity.StateImplemented, entity.StateDraft, "dev.app:BASE-002", []string{"KID-001"}},
		{"Published override", entity.StateImplemented, entity.StatePublished, "BASE-002", []string{"KID-001"}},
		{"Implemented override", entity.StateImplemented, entity.StateImplemented, "BASE-002", []string{"KID-001"}},
		{"target in any state", entity.StateAbandoned, entity.StateDraft, "BASE-002", []string{"KID-001"}},
		{"target with no overrides", entity.StateImplemented, entity.StateDraft, "BASE-001", nil},
		{"Abandoned override", entity.StateImplemented, entity.StateAbandoned, "BASE-002", nil},
		{"Retired override", entity.StateImplemented, entity.StateRetired, "BASE-002", nil},
		{"Terminated override", entity.StateImplemented, entity.StateTerminated, "BASE-002", nil},
		{"target in a dependency", entity.StateImplemented, entity.StateDraft, "dev.lib:BASE-002", nil},
		{"unresolvable target", entity.StateImplemented, entity.StateDraft, "BASE-009", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			writeRealm(t, dir, "dev.app", nil, rootEntity(), overridingBase(tt.base), kidIn(tt.state, tt.target))
			checkRL057(t, "LintDir", New().LintDir(context.Background(), dir), tt.want...)
			checkRL057(t, "LintRealm", New().LintRealm(context.Background(), dir), tt.want...)
		})
	}
}

// TestRL057_LintRealmSubRealm checks a target qualified with a sub-realm of
// the tree, in another directory than the override.
func TestRL057_LintRealmSubRealm(t *testing.T) {
	dir := t.TempDir()
	writeRealm(t, dir, "dev.app", []string{"auth"}, rootEntity(), overridingBase(entity.StateImplemented))
	writeRealm(t, filepath.Join(dir, "auth"), "dev.app.auth", nil, overrideKid("dev.app:BASE-002", "dev.app.auth:BASE-001"))
	checkRL057(t, "LintRealm", New().LintRealm(context.Background(), dir), "KID-001")
}

// TestRL057_LintRealmNoManifest checks that a directory without a manifest
// reads a qualified target against WithRealmIDs.
func TestRL057_LintRealmNoManifest(t *testing.T) {
	dir := t.TempDir()
	writeRealm(t, dir, "dev.app", nil, rootEntity(), overridingBase(entity.StateImplemented), overrideKid("dev.app:BASE-002"))
	if err := os.Remove(filepath.Join(dir, "realm.json")); err != nil {
		t.Fatal(err)
	}
	checkRL057(t, "no realm IDs", New().LintRealm(context.Background(), dir))
	checkRL057(t, "WithRealmIDs", New(WithRealmIDs("dev.app")).LintRealm(context.Background(), dir), "KID-001")
}

// oneFile returns entity TOP holding ROOT, BASE and KID, which overrides
// target, as sub-entities.
func oneFile(target string) *entity.File {
	top := &entity.File{
		Entity:  entity.Entity{ID: "TOP", Title: "Top"},
		RuleSet: entity.RuleSet{Version: "1.0.0", Timestamp: "2026-10-29"},
	}
	for _, sub := range []*entity.File{rootEntity(), overridingBase(entity.StateImplemented), overrideKid(target)} {
		sub.Entity.Parent = "TOP"
		top.SubEntities = append(top.SubEntities, *sub)
	}
	return top
}

// TestRL057_SingleFile checks the entry points that lint files one by one:
// the target must be in the file, or, for LintFiles, in the set.
func TestRL057_SingleFile(t *testing.T) {
	tests := []struct {
		name   string
		realms []string
		target string
		want   []string
	}{
		{"bare target", nil, "BASE-002", []string{"KID-001"}},
		{"own realm qualified target", []string{"dev.app"}, "dev.app:BASE-002", []string{"KID-001"}},
		{"qualified target with no realm known", nil, "dev.app:BASE-002", nil},
		{"target in a dependency", []string{"dev.app"}, "dev.lib:BASE-002", nil},
		{"target with no overrides", []string{"dev.app"}, "dev.app:BASE-001", nil},
		{"unresolvable target", nil, "BASE-009", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ef := oneFile(tt.target)
			data, err := json.Marshal(ef)
			if err != nil {
				t.Fatal(err)
			}
			l := New(WithRealmIDs(tt.realms...))
			checkRL057(t, "LintFile", l.LintFile(ef), tt.want...)
			checkRL057(t, "LintBytes", l.LintBytes(t.Context(), data), tt.want...)
			in := []FileInput{{Data: data, File: ef}}
			checkRL057(t, "LintFiles", l.LintFiles(t.Context(), in)[0], tt.want...)
			checkRL057(t, "LintRealmFilesIn", New().LintRealmFilesIn(t.Context(), "", tt.realms, in)[0], tt.want...)
		})
	}
}

// TestRL057_LintFilesAcrossFiles checks that LintFiles finds a target in
// another file of the set, as LintFile, seeing one file, can't.
func TestRL057_LintFilesAcrossFiles(t *testing.T) {
	var in []FileInput
	for _, ef := range []*entity.File{rootEntity(), overridingBase(entity.StateImplemented), overrideKid("dev.app:BASE-002")} {
		data, err := json.Marshal(ef)
		if err != nil {
			t.Fatal(err)
		}
		in = append(in, FileInput{Data: data, File: ef})
	}
	l := New(WithRealmIDs("dev.app"))
	checkRL057(t, "LintFile", l.LintFile(in[2].File))
	out := l.LintFiles(t.Context(), in)
	checkRL057(t, "LintFiles kid", out[2], "KID-001")
	checkRL057(t, "LintFiles base", out[1])
}
