package qa_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/SteerSpec/strspc-manager/src/entity"
	"github.com/SteerSpec/strspc-manager/src/evalcache"
	"github.com/SteerSpec/strspc-manager/src/inherit"
	"github.com/SteerSpec/strspc-manager/src/realmlint"
	"github.com/SteerSpec/strspc-manager/src/realmresolve"
	"github.com/SteerSpec/strspc-manager/src/remote"
	"github.com/SteerSpec/strspc-manager/src/result"
	"github.com/SteerSpec/strspc-manager/src/rulediff"
	"github.com/SteerSpec/strspc-manager/src/ruleeval"
	"github.com/SteerSpec/strspc-manager/src/rulelint"
	"github.com/SteerSpec/strspc-manager/src/rulerefs"
	"github.com/SteerSpec/strspc-manager/src/ruleresolve"
	"github.com/SteerSpec/strspc-manager/src/schema"
)

// asvsRef is a sound Standard Reference.
var asvsRef = entity.StandardRef{ID: "owasp.asvs", Relation: entity.RelationImplements, Version: "4.0.3"}

// standardsFile is a sound entity declaring ref, with a `standard` note on its
// rule for each content.
func standardsFile(ref entity.StandardRef, contents ...string) *entity.File {
	f := &entity.File{
		Schema:  "./_schema/entity.v1.schema.json",
		Entity:  entity.Entity{ID: "STDNOTE", Title: "Standards", Standards: []entity.StandardRef{ref}},
		RuleSet: entity.RuleSet{Version: "0.1.0", Timestamp: "2026-01-01T00:00:00Z"},
		Rules: []entity.Rule{{
			ID: "STDNOTE-001", State: entity.StatePublished, Body: "The system MUST work.",
			AddedBy: "github:qa", AddedAt: "2026-01-01",
		}},
	}
	for i, c := range contents {
		f.Notes = append(f.Notes, entity.Note{
			ID: fmt.Sprintf("STDNOTE-001/%02d", i+1), RuleRef: "STDNOTE-001", Type: entity.NoteTypeStandard,
			Content: c, AddedBy: "github:qa", AddedAt: "2026-01-01",
		})
	}
	return f
}

// structuredFile is standardsFile's counterpart for `structured` notes: one
// Published rule holding a note per content.
func structuredFile(contents ...string) *entity.File {
	f := standardsFile(entity.StandardRef{ID: "x", Relation: entity.RelationImplements})
	f.Entity.Standards = nil
	for i, c := range contents {
		f.Notes = append(f.Notes, entity.Note{
			ID: fmt.Sprintf("STDNOTE-001/%02d", i+1), RuleRef: "STDNOTE-001", Type: entity.NoteTypeStructured,
			Content: c, AddedBy: "github:qa", AddedAt: "2026-01-01",
		})
	}
	return f
}

// writeQAJSON writes v to path.
func writeQAJSON(t *testing.T, path string, v any) {
	t.Helper()
	// An Entity file holds its Rule Set Hash (RSTHSH-007), so a case reports
	// only what it is about.
	switch f := v.(type) {
	case entity.File:
		if f.RuleSet.Hash == nil {
			v = hashedQAFile(t, f)
		}
	case *entity.File:
		if f.RuleSet.Hash == nil {
			v = hashedQAFile(t, *f)
		}
	}
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

// hashedQAFile returns f with its Rule Set Hash set.
func hashedQAFile(t *testing.T, f entity.File) entity.File {
	t.Helper()
	data, err := json.Marshal(f)
	if err != nil {
		t.Fatal(err)
	}
	h, err := entity.ComputeHash(data)
	if err != nil {
		t.Fatal(err)
	}
	f.RuleSet.Hash = &h
	return f
}

// sound is an entity file every module accepts.
const sound = "testdata/broken/rule-sources/realm/SOURCED.json"

// soundRealm is a Realm with one entity and nothing wrong with it.
const soundRealm = "testdata/broken/rule-sources/realm"

// cleanRealm reaches every cancellation point: it has a dependency, a sub-realm,
// inheritance and notes.
const cleanRealm = "testdata/clean/realm"

// goCase is a diagnostic no file on disk can provoke: a nil input, a cancelled
// context, a failed provider, a file the test makes unreadable. want is the
// exact list of `code severity` pairs, sorted.
type goCase struct {
	name string
	want []string
	run  func(t *testing.T) *result.Result
}

// goCases covers what the scenarios under testdata/broken cannot. The
// completeness test reads the codes from want.
var goCases = []goCase{
	{
		name: "rule-lint reports a bad standards entry",
		want: []string{"RL028 error"},
		run: func(*testing.T) *result.Result {
			f := standardsFile(entity.StandardRef{ID: "owasp", Relation: entity.RelationImplements})
			return rulelint.New().LintFile(f)
		},
	},
	{
		name: "rule-lint reports an implements reference without a version (STDREF-032)",
		want: []string{"RL028 error"},
		run: func(*testing.T) *result.Result {
			f := standardsFile(entity.StandardRef{ID: "owasp.asvs", Relation: entity.RelationImplements})
			return rulelint.New().LintFile(f)
		},
	},
	{
		name: "rule-lint reports a malformed standard note",
		want: []string{"RL029 error"},
		run: func(*testing.T) *result.Result {
			return rulelint.New().LintFile(standardsFile(asvsRef, "no mapping"))
		},
	},
	{
		name: "rule-lint reports a duplicate standard note",
		want: []string{"RL030 error"},
		run: func(*testing.T) *result.Result {
			return rulelint.New().LintFile(standardsFile(asvsRef, "owasp.asvs:1", "owasp.asvs:1"))
		},
	},
	{
		name: "rule-lint reports a malformed structured note",
		want: []string{"RL042 error"},
		run: func(*testing.T) *result.Result {
			return rulelint.New().LintFile(structuredFile("no format"))
		},
	},
	{
		name: "rule-lint reports a second structured note",
		want: []string{"RL043 error"},
		run: func(*testing.T) *result.Result {
			return rulelint.New().LintFile(structuredFile(`qa/1:{"a":1}`, `qa/1:{"a":2}`))
		},
	},
	{
		name: "rule-lint reports an undeclared standard",
		want: []string{"RL002 info", "RL031 error"},
		run: func(t *testing.T) *result.Result {
			dir := t.TempDir()
			f := standardsFile(entity.StandardRef{}, "owasp.asvs:1")
			f.Entity.Standards = nil
			writeQAJSON(t, filepath.Join(dir, "STDNOTE.json"), f)
			writeQAJSON(t, filepath.Join(dir, "realm.json"), entity.RealmFile{Realm: entity.RealmMeta{ID: "dev.qa.std", Title: "S", Version: "1.0.0"}})
			return rulelint.New().LintRealm(t.Context(), dir)
		},
	},
	{
		name: "rule-lint reports a Published rule citing a Draft rule",
		want: []string{"RL002 info", "RL046 error"},
		run: func(t *testing.T) *result.Result {
			dir := t.TempDir()
			writeQAJSON(t, filepath.Join(dir, "realm.json"), entity.RealmFile{Realm: entity.RealmMeta{ID: "dev.qa.r", Title: "R", Version: "1.0.0"}})
			writeQAJSON(t, filepath.Join(dir, "CIT.json"), entity.File{
				Entity:  entity.Entity{ID: "CIT", Title: "C"},
				RuleSet: entity.RuleSet{Version: "0.1.0", Timestamp: "2026-01-01T00:00:00Z"},
				Rules: []entity.Rule{
					{ID: "CIT-001", Revision: 0, State: "P", Body: "The system MUST apply dev.qa.r:CIT-002.", AddedBy: "github:a", AddedAt: "2026-01-01"},
					{ID: "CIT-002", Revision: 0, State: "D", Body: "The system MUST log.", AddedBy: "github:a", AddedAt: "2026-01-01"},
				},
				Notes: []entity.Note{},
			})
			return rulelint.New().LintRealm(t.Context(), dir)
		},
	},
	{
		name: "rule-lint reports a note on a Published rule citing a Draft rule",
		want: []string{"RL002 info", "RL048 info"},
		run: func(t *testing.T) *result.Result {
			dir := t.TempDir()
			writeQAJSON(t, filepath.Join(dir, "realm.json"), entity.RealmFile{Realm: entity.RealmMeta{ID: "dev.qa.r", Title: "R", Version: "1.0.0"}})
			writeQAJSON(t, filepath.Join(dir, "CIT.json"), entity.File{
				Entity:  entity.Entity{ID: "CIT", Title: "C"},
				RuleSet: entity.RuleSet{Version: "0.1.0", Timestamp: "2026-01-01T00:00:00Z"},
				Rules: []entity.Rule{
					{ID: "CIT-001", Revision: 0, State: "P", Body: "The system MUST log.", AddedBy: "github:a", AddedAt: "2026-01-01"},
					{ID: "CIT-002", Revision: 0, State: "D", Body: "The system MUST trace.", AddedBy: "github:a", AddedAt: "2026-01-01"},
				},
				Notes: []entity.Note{
					{ID: "CIT-001/01", RuleRef: "CIT-001", Type: "rationale", Content: "Logs feed the traces of dev.qa.r:CIT-002.", AddedBy: "github:a", AddedAt: "2026-01-01"},
				},
			})
			return rulelint.New(rulelint.WithStrict(true)).LintRealm(t.Context(), dir)
		},
	},
	{
		name: "rule-lint reports a number written with a sign",
		want: []string{"RL002 info", "RL050 error"},
		run: func(t *testing.T) *result.Result {
			data := readFixture(t, sound)
			signed := bytes.Replace(data, []byte(`"revision": 0`), []byte(`"revision": -0`), 1)
			if bytes.Equal(signed, data) {
				t.Fatal("fixture has no revision 0 to sign")
			}
			// -0 hashes as 0 (RSTHSH-005), so RL011 stays quiet.
			return rulelint.New().LintBytes(t.Context(), signed)
		},
	},
	{
		name: "rule-lint reports an Implemented rule with no live successor",
		want: []string{"RL002 info", "RL051 error"},
		run: func(t *testing.T) *result.Result {
			dir := t.TempDir()
			old := "SUP-001"
			writeQAJSON(t, filepath.Join(dir, "realm.json"), entity.RealmFile{Realm: entity.RealmMeta{ID: "dev.qa.r", Title: "R", Version: "1.0.0"}})
			writeQAJSON(t, filepath.Join(dir, "SUP.json"), entity.File{
				Entity:  entity.Entity{ID: "SUP", Title: "S"},
				RuleSet: entity.RuleSet{Version: "0.1.0", Timestamp: "2026-01-01T00:00:00Z"},
				Rules: []entity.Rule{
					{ID: "SUP-001", Revision: 0, State: "I", Body: "The system MUST log.", AddedBy: "github:a", AddedAt: "2026-01-01"},
					{ID: "SUP-002", Revision: 0, State: "I", Body: "The system MUST log in JSON.", Supersedes: &old, AddedBy: "github:a", AddedAt: "2026-01-01"},
				},
			})
			return rulelint.New().LintRealm(t.Context(), dir)
		},
	},
	{
		name: "rule-lint reports a rule with two applies_to notes",
		want: []string{"RL002 info", "RL052 error"},
		run: func(t *testing.T) *result.Result {
			dir := t.TempDir()
			writeQAJSON(t, filepath.Join(dir, "realm.json"), entity.RealmFile{Realm: entity.RealmMeta{ID: "dev.qa.r", Title: "R", Version: "1.0.0"}})
			writeQAJSON(t, filepath.Join(dir, "APP.json"), entity.File{
				Entity:  entity.Entity{ID: "APP", Title: "A"},
				RuleSet: entity.RuleSet{Version: "0.1.0", Timestamp: "2026-01-01T00:00:00Z"},
				Rules: []entity.Rule{
					{ID: "APP-001", Revision: 0, State: "P", Body: "The system MUST log.", AddedBy: "github:a", AddedAt: "2026-01-01"},
				},
				Notes: []entity.Note{
					{ID: "APP-001/01", RuleRef: "APP-001", Type: "applies_to", Content: "The API.", AddedBy: "github:a", AddedAt: "2026-01-01"},
					{ID: "APP-001/02", RuleRef: "APP-001", Type: "applies_to", Content: "The CLI.", AddedBy: "github:a", AddedAt: "2026-01-01"},
				},
			})
			return rulelint.New().LintRealm(t.Context(), dir)
		},
	},
	{
		name: "rule-lint reports a rule set timestamp with an offset",
		want: []string{"RL002 info", "RL053 error"},
		run: func(t *testing.T) *result.Result {
			dir := t.TempDir()
			writeQAJSON(t, filepath.Join(dir, "realm.json"), entity.RealmFile{Realm: entity.RealmMeta{ID: "dev.qa.r", Title: "R", Version: "1.0.0"}})
			writeQAJSON(t, filepath.Join(dir, "TSP.json"), entity.File{
				Entity:  entity.Entity{ID: "TSP", Title: "T"},
				RuleSet: entity.RuleSet{Version: "0.1.0", Timestamp: "2026-01-01T05:00:00+05:00"},
				Rules: []entity.Rule{
					{ID: "TSP-001", Revision: 0, State: "D", Body: "The system MUST log.", AddedBy: "github:a", AddedAt: "2026-01-01"},
				},
			})
			return rulelint.New().LintRealm(t.Context(), dir)
		},
	},
	{
		name: "rule-lint reports a supersedes that names a Draft rule",
		want: []string{"RL002 info", "RL054 error"},
		run: func(t *testing.T) *result.Result {
			dir := t.TempDir()
			writeQAJSON(t, filepath.Join(dir, "realm.json"), entity.RealmFile{Realm: entity.RealmMeta{ID: "dev.qa.r", Title: "R", Version: "1.0.0"}})
			writeQAJSON(t, filepath.Join(dir, "EBB.json"), entity.File{
				Entity:  entity.Entity{ID: "EBB", Title: "E"},
				RuleSet: entity.RuleSet{Version: "0.1.0", Timestamp: "2026-01-01T00:00:00Z"},
				Rules: []entity.Rule{
					{ID: "EBB-001", Revision: 0, State: "D", Body: "The system MUST log.", AddedBy: "github:a", AddedAt: "2026-01-01"},
					{ID: "EBB-002", Revision: 0, State: "D", Body: "The system MUST log in JSON.", Supersedes: new("EBB-001"), AddedBy: "github:a", AddedAt: "2026-01-01"},
				},
			})
			return rulelint.New().LintRealm(t.Context(), dir)
		},
	},
	{
		name: "rule-lint reports a rule that supersedes itself",
		want: []string{"RL002 info", "RL055 error"},
		run: func(t *testing.T) *result.Result {
			dir := t.TempDir()
			writeQAJSON(t, filepath.Join(dir, "realm.json"), entity.RealmFile{Realm: entity.RealmMeta{ID: "dev.qa.r", Title: "R", Version: "1.0.0"}})
			writeQAJSON(t, filepath.Join(dir, "ECC.json"), entity.File{
				Entity:  entity.Entity{ID: "ECC", Title: "E"},
				RuleSet: entity.RuleSet{Version: "0.1.0", Timestamp: "2026-01-01T00:00:00Z"},
				Rules: []entity.Rule{
					{ID: "ECC-001", Revision: 0, State: "D", Body: "The system MUST log.", Supersedes: new("ECC-001"), AddedBy: "github:a", AddedAt: "2026-01-01"},
				},
			})
			return rulelint.New().LintRealm(t.Context(), dir)
		},
	},
	{
		name: "rule-lint reports a superseded rule still Published",
		want: []string{"RL002 info", "RL056 error"},
		run: func(t *testing.T) *result.Result {
			dir := t.TempDir()
			writeQAJSON(t, filepath.Join(dir, "realm.json"), entity.RealmFile{Realm: entity.RealmMeta{ID: "dev.qa.r", Title: "R", Version: "1.0.0"}})
			writeQAJSON(t, filepath.Join(dir, "EAA.json"), entity.File{
				Entity:  entity.Entity{ID: "EAA", Title: "E"},
				RuleSet: entity.RuleSet{Version: "0.1.0", Timestamp: "2026-01-01T00:00:00Z"},
				Rules: []entity.Rule{
					{ID: "EAA-001", Revision: 0, State: "P", Body: "The system MUST log.", AddedBy: "github:a", AddedAt: "2026-01-01"},
					{ID: "EAA-002", Revision: 0, State: "P", Body: "The system MUST log in JSON.", Supersedes: new("EAA-001"), AddedBy: "github:a", AddedAt: "2026-01-01"},
				},
			})
			return rulelint.New().LintRealm(t.Context(), dir)
		},
	},
	{
		name: "rule-lint reports an override of a rule that declares overrides",
		want: []string{"RL002 info", "RL002 info", "RL002 info", "RL057 error"},
		run: func(t *testing.T) *result.Result {
			dir := t.TempDir()
			writeQAJSON(t, filepath.Join(dir, "realm.json"), entity.RealmFile{Realm: entity.RealmMeta{ID: "dev.qa.r", Title: "R", Version: "1.0.0"}})
			chain := []struct{ euid, inherits, overrides string }{{"EDD", "", ""}, {"EEE", "EDD", "EDD-001"}, {"EFF", "EEE", "dev.qa.r:EEE-001"}}
			for _, e := range chain {
				r := entity.Rule{ID: e.euid + "-001", Revision: 0, State: "I", Body: "The system MUST log.", AddedBy: "github:a", AddedAt: "2026-01-01"}
				if e.overrides != "" {
					r.Overrides = new(e.overrides)
				}
				writeQAJSON(t, filepath.Join(dir, e.euid+".json"), entity.File{
					Entity:  entity.Entity{ID: e.euid, Title: "E", Inherits: e.inherits},
					RuleSet: entity.RuleSet{Version: "0.1.0", Timestamp: "2026-01-01T00:00:00Z"},
					Rules:   []entity.Rule{r},
				})
			}
			return rulelint.New().LintRealm(t.Context(), dir)
		},
	},
	{
		name: "realm-lint reports a manifest number written with a sign",
		want: []string{"RM002 info", "RM003 error", "RM005 info", "RM033 error", "RM034 error", "RM037 info"},
		run: func(t *testing.T) *result.Result {
			dir := t.TempDir()
			manifest := `{"realm":{"id":"dev.qa.num","title":"N","version":"1.0.0"},"notes":[{"id":"1","type":"reference","content":"x","revision":-0,"added_by":"github:a","added_at":"2026-01-01"}]}`
			if err := os.WriteFile(filepath.Join(dir, "realm.json"), []byte(manifest), 0o644); err != nil {
				t.Fatal(err)
			}
			return realmlint.New().Lint(t.Context(), dir)
		},
	},
	{
		name: "realm-lint reports a bad realm standards entry",
		want: []string{"RM002 info", "RM003 error", "RM005 info", "RM018 error", "RM034 error", "RM037 info"},
		run: func(t *testing.T) *result.Result {
			dir := t.TempDir()
			writeQAJSON(t, filepath.Join(dir, "realm.json"), entity.RealmFile{Realm: entity.RealmMeta{
				ID: "dev.qa.std", Title: "S", Version: "1.0.0",
				Standards: []entity.StandardRef{{ID: "owasp", Relation: entity.RelationImplements}},
			}})
			return realmlint.New().Lint(t.Context(), dir)
		},
	},
	{
		name: "realm-lint reports a license that is not an identifier",
		// RM002, RM003 and RM005 fire because the Realm has no _schema/.
		want: []string{"RM002 info", "RM003 error", "RM005 info", "RM031 error", "RM034 error", "RM037 info"},
		run: func(t *testing.T) *result.Result {
			dir := t.TempDir()
			writeQAJSON(t, filepath.Join(dir, "realm.json"), entity.RealmFile{Realm: entity.RealmMeta{
				ID: "dev.qa.lic", Title: "L", Version: "1.0.0", License: "All rights reserved",
			}})
			return realmlint.New().Lint(t.Context(), dir)
		},
	},
	{
		name: "realm-lint reports a Realm without a core dependency (RLM-031)",
		// RM002, RM003 and RM005 fire because the Realm has no _schema/. The
		// sub-realm inherits its parent's dependencies, so only the parent is
		// reported.
		want: []string{"RM002 info", "RM002 info", "RM003 error", "RM003 error", "RM005 info", "RM005 info", "RM034 error", "RM037 info", "RM037 info"},
		run: func(t *testing.T) *result.Result {
			dir := t.TempDir()
			if err := os.Mkdir(filepath.Join(dir, "team"), 0o755); err != nil {
				t.Fatal(err)
			}
			writeQAJSON(t, filepath.Join(dir, "realm.json"), entity.RealmFile{
				Realm:        entity.RealmMeta{ID: "dev.qa.nocore", Title: "N", Version: "1.0.0"},
				Dependencies: []entity.RealmDep{{RealmID: "dev.qa.other", Version: "1.0.0", Source: "../other/"}},
				SubRealms:    []string{"team"},
			})
			writeQAJSON(t, filepath.Join(dir, "team", "realm.json"), entity.RealmFile{Realm: entity.RealmMeta{
				ID: "dev.qa.nocore.team", Title: "T", Version: "1.0.0",
			}})
			return realmlint.New().Lint(t.Context(), dir)
		},
	},
	{
		name: "realm-lint reports a bad contributor and a sub-realm declaring contributors",
		// RM002, RM003 and RM005 fire for the parent and the sub-realm, which
		// have no _schema/.
		want: []string{"RM002 info", "RM002 info", "RM003 error", "RM003 error", "RM005 info", "RM005 info", "RM019 error", "RM020 error", "RM034 error", "RM037 info", "RM037 info"},
		run: func(t *testing.T) *result.Result {
			dir := t.TempDir()
			if err := os.Mkdir(filepath.Join(dir, "team"), 0o755); err != nil {
				t.Fatal(err)
			}
			writeQAJSON(t, filepath.Join(dir, "realm.json"), entity.RealmFile{
				Realm: entity.RealmMeta{
					ID: "dev.qa.ctrb", Title: "C", Version: "1.0.0",
					Contributors: []entity.Contributor{{ID: "github:qa"}, {ID: "github:QA"}},
				},
				SubRealms: []string{"team"},
			})
			writeQAJSON(t, filepath.Join(dir, "team", "realm.json"), entity.RealmFile{Realm: entity.RealmMeta{
				ID: "dev.qa.ctrb.team", Title: "T", Version: "1.0.0",
				Contributors: []entity.Contributor{{ID: "github:qa"}},
			}})
			return realmlint.New().Lint(t.Context(), dir)
		},
	},
	{
		name: "realm-lint notes two contributor entries sharing a github_id",
		// RM002, RM003 and RM005 fire because the Realm has no _schema/.
		want: []string{"RM002 info", "RM003 error", "RM005 info", "RM034 error", "RM036 info", "RM037 info"},
		run: func(t *testing.T) *result.Result {
			dir := t.TempDir()
			writeQAJSON(t, filepath.Join(dir, "realm.json"), entity.RealmFile{Realm: entity.RealmMeta{
				ID: "dev.qa.ren", Title: "R", Version: "1.0.0",
				Contributors: []entity.Contributor{{ID: "github:qa", GitHubID: 7}, {ID: "github:qa-renamed", GitHubID: 7}},
			}})
			return realmlint.New().Lint(t.Context(), dir)
		},
	},
	{
		name: "rule-lint reports an added_by that is not a contributor identifier",
		want: []string{"RL032 error"},
		run: func(*testing.T) *result.Result {
			f := standardsFile(asvsRef)
			f.Rules[0].AddedBy = "@qa"
			return rulelint.New(rulelint.WithStrict(true)).LintFile(f)
		},
	},
	{
		name: "rule-diff reports a new rule by a contributor the Realm does not list",
		want: []string{"RD023 error"},
		run: func(*testing.T) *result.Result {
			base := standardsFile(asvsRef)
			head := standardsFile(asvsRef)
			head.RuleSet.Version, head.RuleSet.Timestamp = "0.2.0", "2026-02-01T00:00:00Z"
			head.Rules = append(head.Rules, entity.Rule{
				ID: "STDNOTE-002", State: entity.StateDraft, Body: "The system MUST also work.",
				AddedBy: "github:someone", AddedAt: "2026-02-01",
			})
			return rulediff.New(rulediff.WithStrict(true), rulediff.WithContributors([]entity.Contributor{{ID: "github:qa"}})).Diff(base, head)
		},
	},
	{
		name: "rule-diff reports a revision moved without a body change",
		want: []string{"RD021 error"},
		run: func(*testing.T) *result.Result {
			base := standardsFile(asvsRef)
			head := standardsFile(asvsRef)
			head.RuleSet.Version, head.RuleSet.Timestamp = "0.2.0", "2026-02-01T00:00:00Z"
			head.Rules[0].Revision = 1
			return rulediff.New().Diff(base, head)
		},
	},
	{
		name: "rule-diff reports supersedes changed on a Published rule",
		want: []string{"RD024 error"},
		run: func(*testing.T) *result.Result {
			base := standardsFile(asvsRef)
			head := standardsFile(asvsRef)
			head.RuleSet.Version, head.RuleSet.Timestamp = "0.2.0", "2026-02-01T00:00:00Z"
			target := "STDNOTE-099"
			head.Rules[0].Supersedes = &target
			return rulediff.New().Diff(base, head)
		},
	},
	{
		name: "rule-diff reports a standard note retyped past reference",
		want: []string{"RD013 error", "RD022 error"},
		run: func(*testing.T) *result.Result {
			base := standardsFile(asvsRef, "owasp.asvs:1")
			head := standardsFile(asvsRef, "owasp.asvs:1")
			head.RuleSet.Version, head.RuleSet.Timestamp = "0.2.0", "2026-02-01T00:00:00Z"
			head.Notes[0].Type = "rationale"
			return rulediff.New().Diff(base, head)
		},
	},
	{
		name: "rule-diff reports an applies_to note added to a Published rule",
		want: []string{"RD036 error"},
		run: func(*testing.T) *result.Result {
			base := structuredFile()
			head := structuredFile()
			head.RuleSet.Version, head.RuleSet.Timestamp = "0.2.0", "2026-02-01T00:00:00Z"
			head.Notes = append(head.Notes, entity.Note{
				ID: "STDNOTE-001/01", RuleRef: "STDNOTE-001", Type: entity.NoteTypeAppliesTo,
				Content: "The public API.", AddedBy: "github:qa", AddedAt: "2026-01-01",
			})
			return rulediff.New().Diff(base, head)
		},
	},
	{
		name: "rule-diff reports an added_by changed to another contributor",
		want: []string{"RD037 error"},
		run: func(*testing.T) *result.Result {
			base := structuredFile()
			head := structuredFile()
			head.RuleSet.Version, head.RuleSet.Timestamp = "0.2.0", "2026-02-01T00:00:00Z"
			head.Rules[0].AddedBy = "github:someone" // base has github:qa
			return rulediff.New().Diff(base, head)
		},
	},
	{
		name: "rule-diff reports a note added with more than 800 code points",
		want: []string{"RD038 error"},
		run: func(*testing.T) *result.Result {
			base := structuredFile()
			head := structuredFile()
			head.RuleSet.Version, head.RuleSet.Timestamp = "0.2.0", "2026-02-01T00:00:00Z"
			head.Notes = append(head.Notes, entity.Note{
				ID: "STDNOTE-001/01", RuleRef: "STDNOTE-001", Type: entity.NoteTypeRationale,
				Content: strings.Repeat("é", 801), AddedBy: "github:qa", AddedAt: "2026-01-01",
			})
			return rulediff.New().Diff(base, head)
		},
	},
	{
		name: "rule-diff reports a structured note added to a Published rule",
		want: []string{"RD025 error"},
		run: func(*testing.T) *result.Result {
			base := structuredFile()
			head := structuredFile(`qa/1:{"a":1}`)
			head.RuleSet.Version, head.RuleSet.Timestamp = "0.2.0", "2026-02-01T00:00:00Z"
			return rulediff.New().Diff(base, head)
		},
	},
	{
		name: "rule-diff reports clause and profiles changed on a Published rule",
		want: []string{"RD026 error", "RD027 error"},
		run: func(*testing.T) *result.Result {
			base := standardsFile(asvsRef)
			head := standardsFile(asvsRef)
			head.RuleSet.Version, head.RuleSet.Timestamp = "0.2.0", "2026-02-01T00:00:00Z"
			head.Rules[0].Clause, head.Rules[0].Profiles = "1.1", []string{"L1"}
			return rulediff.New().Diff(base, head)
		},
	},
	{
		name: "rule-diff reports a Realm relabeled as a standard",
		want: []string{"RD028 error"},
		run: func(t *testing.T) *result.Result {
			return compareRealms(t,
				map[string]string{"realm.json": `{"realm":{"id":"dev.qa.r"}}`},
				map[string]string{"realm.json": `{"realm":{"id":"dev.qa.r","kind":"standard"}}`})
		},
	},
	{
		name: "rule-diff reports a Realm Note given the ref of a withdrawn exclusion",
		want: []string{"RD029 error"},
		run: func(t *testing.T) *result.Result {
			return compareRealms(t,
				map[string]string{"realm.json": `{"realm":{"id":"dev.qa.r"}}`},
				map[string]string{"realm.json": `{"realm":{"id":"dev.qa.r"},"notes":[{"id":"REALM/001","type":"reference","ref":"x.y:1","content":"See x.","added_by":"github:qa","revision":0}]}`})
		},
	},
	{
		name: "rule-diff reports a dependency fetched from another repository",
		want: []string{"RD031 error"},
		run: func(t *testing.T) *result.Result {
			const manifest = `{"realm":{"id":"dev.qa.r"},"dependencies":[{"realm_id":"dev.qa.core","version":"1.0.0","source":"github://%s/core@v1/rules"}]}`
			return compareRealms(t,
				map[string]string{"realm.json": fmt.Sprintf(manifest, "qa")},
				map[string]string{"realm.json": fmt.Sprintf(manifest, "fork")})
		},
	},
	{
		name: "rule-diff reports a Realm version lowered",
		want: []string{"RD035 error"},
		run: func(t *testing.T) *result.Result {
			return compareRealms(t,
				map[string]string{"realm.json": `{"realm":{"id":"dev.qa.r","version":"1.28.0"}}`},
				map[string]string{"realm.json": `{"realm":{"id":"dev.qa.r","version":"0.0.1"}}`})
		},
	},
	{
		name: "rule-diff reports a Draft fix of an Implemented rule (STDRLM-017 r2)",
		want: []string{"RD030 error"},
		run: func(t *testing.T) *result.Result {
			const manifest = `{"realm":{"id":"dev.qa.r","kind":"standard"}}`
			return compareRealms(t,
				map[string]string{"realm.json": manifest, "STD.json": `{"entity":{"id":"STD"},"rules":[{"id":"STD-001","state":"I"}]}`},
				map[string]string{"realm.json": manifest, "STD.json": `{"entity":{"id":"STD"},"rules":[{"id":"STD-001","state":"I"},{"id":"STD-002","state":"D","supersedes":"STD-001"}]}`})
		},
	},
	{
		name: "rule-diff reports a fix of a rule that was not Published",
		want: []string{"RD030 error"},
		run: func(t *testing.T) *result.Result {
			const manifest = `{"realm":{"id":"dev.qa.r","kind":"standard"}}`
			return compareRealms(t,
				map[string]string{"realm.json": manifest, "STD.json": `{"entity":{"id":"STD"},"rules":[{"id":"STD-001","state":"T"}]}`},
				map[string]string{"realm.json": manifest, "STD.json": `{"entity":{"id":"STD"},"rules":[{"id":"STD-001","state":"T"},{"id":"STD-002","state":"D","supersedes":"STD-001"}]}`})
		},
	},
	{
		name: "rule-diff lists an unchanged note citing a rule whose body changed",
		want: []string{"RD034 info"},
		run: func(t *testing.T) *result.Result {
			const manifest = `{"realm":{"id":"dev.qa.r"}}`
			const citer = `{"entity":{"id":"NTE"},"rules":[{"id":"NTE-001","state":"P","body":"x"}],"notes":[{"id":"NTE-001/01","rule_ref":"NTE-001","type":"rationale","content":"See RUL-001."}]}`
			return compareRealms(t,
				map[string]string{"realm.json": manifest, "NTE.json": citer, "RUL.json": `{"entity":{"id":"RUL"},"rules":[{"id":"RUL-001","state":"D","revision":0,"body":"Old."}]}`},
				map[string]string{"realm.json": manifest, "NTE.json": citer, "RUL.json": `{"entity":{"id":"RUL"},"rules":[{"id":"RUL-001","state":"D","revision":1,"body":"New."}]}`})
		},
	},

	{
		name: "rule-lint reports a nil file",
		want: []string{"RL000 error"},
		run: func(*testing.T) *result.Result {
			return rulelint.New().LintFile(nil)
		},
	},
	{
		name: "rule-lint reports a missing realm directory",
		want: []string{"RL000 error"},
		run: func(t *testing.T) *result.Result {
			return rulelint.New().LintRealm(t.Context(), filepath.Join(t.TempDir(), "absent"))
		},
	},
	{
		name: "rule-lint reports an unreadable file",
		want: []string{"RL000 error"},
		run: func(t *testing.T) *result.Result {
			return rulelint.New().LintRealm(t.Context(), unreadableEntity(t))
		},
	},
	{
		name: "rule-lint without a schema fetcher skips RL002",
		want: []string{"RL002 info"},
		run: func(t *testing.T) *result.Result {
			return rulelint.New().LintBytes(t.Context(), readFixture(t, sound))
		},
	},
	{
		name: "rule-lint reports a schema it cannot fetch",
		want: []string{"RL002 error"},
		run: func(t *testing.T) *result.Result {
			l := rulelint.New(rulelint.WithSchemaFetcher(deadSchemaFetcher(t)))
			return l.LintBytes(t.Context(), readFixture(t, sound))
		},
	},
	{
		name: "realm-lint without fetcher or linter skips RM002 and RM005",
		want: []string{"RM002 info", "RM005 info", "RM034 error", "RM037 info"},
		run: func(t *testing.T) *result.Result {
			return realmlint.New().Lint(t.Context(), soundRealm)
		},
	},
	{
		name: "realm-lint reports a schema it cannot fetch",
		want: []string{"RM002 error", "RM005 info", "RM034 error", "RM037 info"},
		run: func(t *testing.T) *result.Result {
			return realmlint.New(realmlint.WithSchemaFetcher(deadSchemaFetcher(t))).Lint(t.Context(), soundRealm)
		},
	},
	{
		name: "realm-lint delegates entity files to its rule linter",
		want: []string{"RL001 error", "RL001 error", "RL002 error", "RL003 error", "RM034 error", "RM037 info"},
		run: func(t *testing.T) *result.Result {
			fetcher := schemaFetcher(t)
			l := realmlint.New(
				realmlint.WithSchemaFetcher(fetcher),
				realmlint.WithRuleLinter(rulelint.New(rulelint.WithSchemaFetcher(fetcher))),
			)
			return l.Lint(t.Context(), "testdata/broken/parse-errors/realm")
		},
	},
	{
		name: "realm-lint reports an unreadable file",
		want: []string{"RM002 info", "RM005 error", "RM005 info", "RM034 error", "RM037 info"},
		run: func(t *testing.T) *result.Result {
			return realmlint.New().Lint(t.Context(), unreadableEntity(t))
		},
	},
	{
		name: "realm-resolve stops on a cancelled context",
		want: []string{"RR000 error"},
		run: func(t *testing.T) *result.Result {
			_, res := realmresolve.New().Resolve(cancelled(t), &entity.RealmFile{}, soundRealm)
			return res
		},
	},
	{
		name: "realm-resolve stops at every cancellation point",
		want: []string{"RR000 error"},
		run: func(t *testing.T) *result.Result {
			rf, err := entity.LoadRealm(filepath.Join(cleanRealm, "realm.json"))
			if err != nil {
				t.Fatal(err)
			}
			return sweepCancellation(t, "RR000", func(ctx context.Context) *result.Result {
				_, res := realmresolve.New().Resolve(ctx, rf, cleanRealm)
				return res
			})
		},
	},
	{
		name: "realm-resolve reports a missing realm directory",
		want: []string{"RR002 error"},
		run: func(t *testing.T) *result.Result {
			_, res := realmresolve.New().Resolve(t.Context(), &entity.RealmFile{}, filepath.Join(t.TempDir(), "absent"))
			return res
		},
	},
	{
		name: "realm-resolve reports a source that leaves the origin repository",
		want: []string{"RR001 error"},
		run: func(t *testing.T) *result.Result {
			origin := remote.Ref{Owner: "acme", Repo: "rules", Ref: "v1.0.0", Path: "rules/cli"}
			rf := manifestWith(entity.RealmDep{RealmID: "dev.steerspec.qa.far", Version: "1.0.0", Source: "../../../outside"})
			_, res := realmresolve.New(realmresolve.WithOrigin(origin)).Resolve(t.Context(), rf, soundRealm)
			return res
		},
	},
	{
		name: "realm-resolve reports a local source not inside its root",
		want: []string{"RR030 error"},
		run: func(t *testing.T) *result.Result {
			rf := manifestWith(entity.RealmDep{RealmID: "dev.steerspec.qa.far", Version: "1.0.0", Source: "../"})
			_, res := realmresolve.New(realmresolve.WithSourceRoot(soundRealm)).Resolve(t.Context(), rf, soundRealm)
			return res
		},
	},
	{
		name: "realm-resolve reports an unreadable entity file",
		want: []string{"RR002 error"},
		run: func(t *testing.T) *result.Result {
			_, res := realmresolve.New().Resolve(t.Context(), &entity.RealmFile{}, unreadableEntity(t))
			return res
		},
	},
	{
		name: "realm-resolve needs a fetcher for a remote source",
		want: []string{"RR012 error"},
		run: func(t *testing.T) *result.Result {
			rf := manifestWith(entity.RealmDep{RealmID: "dev.steerspec.qa.far", Version: "1.0.0", Source: "github://acme/rules@v1.0.0/core"})
			_, res := realmresolve.New().Resolve(t.Context(), rf, soundRealm)
			return res
		},
	},
	{
		name: "rule-resolve stops on a cancelled context",
		want: []string{"RSV000 error"},
		run: func(t *testing.T) *result.Result {
			r, err := ruleresolve.New([]ruleresolve.SourceEntry{{Source: soundRealm}})
			if err != nil {
				t.Fatal(err)
			}
			_, res := r.Resolve(cancelled(t))
			return res
		},
	},
	{
		name: "rule-resolve stops at every cancellation point",
		want: []string{"RSV000 error"},
		run: func(t *testing.T) *result.Result {
			r, err := ruleresolve.New([]ruleresolve.SourceEntry{{Source: cleanRealm}, {Source: "testdata/clean/deps/shared"}})
			if err != nil {
				t.Fatal(err)
			}
			return sweepCancellation(t, "RSV000", func(ctx context.Context) *result.Result {
				_, res := r.Resolve(ctx)
				return res
			})
		},
	},
	{
		name: "rule-resolve stops walking a source on a cancelled context",
		want: []string{"RSV000 error"},
		run: func(t *testing.T) *result.Result {
			_, res := (&ruleresolve.LocalSource{}).Fetch(cancelled(t), soundRealm)
			return res
		},
	},
	{
		name: "rule-resolve reports an unreadable file",
		want: []string{"RSV002 error"},
		run: func(t *testing.T) *result.Result {
			_, res := (&ruleresolve.LocalSource{}).Fetch(t.Context(), unreadableEntity(t))
			return res
		},
	},
	{
		name: "rule-resolve reports a github source that does not parse",
		want: []string{"RSV007 error"},
		run: func(t *testing.T) *result.Result {
			_, res := (&ruleresolve.GitHubSource{}).Fetch(t.Context(), "github://not-a-reference")
			return res
		},
	},
	{
		name: "rule-resolve reports a github source without a fetcher",
		want: []string{"RSV007 error"},
		run: func(t *testing.T) *result.Result {
			_, res := (&ruleresolve.GitHubSource{}).Fetch(t.Context(), "github://acme/rules@v1.0.0/core")
			return res
		},
	},
	{
		name: "rule-resolve reports a failed download",
		want: []string{"RSV007 error"},
		run: func(t *testing.T) *result.Result {
			r, err := ruleresolve.New(
				[]ruleresolve.SourceEntry{{Source: "github://acme/rules@v1.0.0/core"}},
				ruleresolve.WithRemoteFetcher(remoteFetcher(t)),
			)
			if err != nil {
				t.Fatal(err)
			}
			_, res := r.Resolve(t.Context())
			return res
		},
	},
	{
		name: "rule-diff reports nil files",
		want: []string{"RD000 error"},
		run: func(*testing.T) *result.Result {
			return rulediff.New().Diff(nil, nil)
		},
	},
	{
		name: "rule-diff reports a nil new file",
		want: []string{"RD000 error"},
		run: func(*testing.T) *result.Result {
			return rulediff.New().DiffNew(nil)
		},
	},
	{
		name: "rule-diff reports an unreadable file",
		want: []string{"RD000 error"},
		run: func(t *testing.T) *result.Result {
			return rulediff.CompareDir(t.TempDir(), unreadableEntity(t))
		},
	},
	{
		// realm.json is a manifest, not an entity file, so its absence from head
		// draws no RD005.
		name: "rule-diff reports an unreadable base file",
		want: []string{"RD000 error"},
		run: func(t *testing.T) *result.Result {
			head := t.TempDir()
			if err := os.WriteFile(filepath.Join(head, "SOURCED.json"), readFixture(t, sound), 0o644); err != nil {
				t.Fatal(err)
			}
			return rulediff.CompareDir(unreadableEntity(t), head)
		},
	},
	{
		name: "rule-diff reports an entity file deleted from a sub-realm",
		want: []string{"RD005 error"},
		run: func(t *testing.T) *result.Result {
			base := t.TempDir()
			if err := os.MkdirAll(filepath.Join(base, "app"), 0o750); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(base, "app", "SOURCED.json"), readFixture(t, sound), 0o644); err != nil {
				t.Fatal(err)
			}
			return rulediff.CompareDir(base, t.TempDir())
		},
	},
	{
		name: "rule-eval reports a failing provider",
		want: []string{"RE002 warning"},
		run: func(t *testing.T) *result.Result {
			return evaluate(t, providerFunc(func() (*ruleeval.EvalResponse, error) {
				return nil, errors.New("provider down")
			}))
		},
	},
	{
		name: "rule-eval reports a Draft override that conflicts with the rule it overrides",
		want: []string{"RE007 warning"},
		run: func(t *testing.T) *result.Result {
			e, err := ruleeval.New(conflictFunc(true))
			if err != nil {
				t.Fatal(err)
			}
			inputs := []ruleeval.RuleInput{{
				Rule: entity.Rule{ID: "QA-001", State: entity.StateDraft}, EntityID: "QA",
				Overridden: &inherit.Extended{ID: "dev.qa:BASE-001", Body: "The subject MUST hold."},
			}}
			return e.Evaluate(t.Context(), inputs, defaultDiff)
		},
	},
	{
		name: "rule-eval reports a provider that returns nothing",
		want: []string{"RE002 warning"},
		run: func(t *testing.T) *result.Result {
			return evaluate(t, providerFunc(func() (*ruleeval.EvalResponse, error) {
				return nil, nil // the failure under test
			}))
		},
	},
	{
		name: "rule-eval reports an unrecognized verdict",
		want: []string{"RE002 warning"},
		run: func(t *testing.T) *result.Result {
			return evaluate(t, providerFunc(func() (*ruleeval.EvalResponse, error) {
				return &ruleeval.EvalResponse{Verdict: "maybe"}, nil
			}))
		},
	},
	{
		name: "rule-eval reports a batch without the rule's verdict",
		want: []string{"RE002 warning"},
		run: func(t *testing.T) *result.Result {
			return evaluate(t, batchFunc(func() (*ruleeval.BatchResponse, error) {
				return &ruleeval.BatchResponse{}, nil
			}))
		},
	},
	{
		name: "rule-eval reports a partly failed batch",
		want: []string{"RE002 warning"},
		run: func(t *testing.T) *result.Result {
			return evaluate(t, batchFunc(func() (*ruleeval.BatchResponse, error) {
				return &ruleeval.BatchResponse{
					Verdicts: map[string]*ruleeval.EvalResponse{"QA-001": {Verdict: ruleeval.Compliant}},
					Errors:   []error{errors.New("hunk too large to send")},
				}, nil
			}))
		},
	},
	{
		name: "rule-eval reports a fail_on rule left unjudged by a cancelled run",
		want: []string{"RE008 error"},
		run: func(t *testing.T) *result.Result {
			e, err := ruleeval.New(providerFunc(func() (*ruleeval.EvalResponse, error) {
				return nil, errors.New("the cancelled run must send nothing")
			}), ruleeval.WithFailOn([]string{entity.StateImplemented}))
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			inputs := []ruleeval.RuleInput{{Rule: entity.Rule{ID: "QA-001", State: entity.StateImplemented}, EntityID: "QA"}}
			return e.Evaluate(ctx, inputs, defaultDiff)
		},
	},
	{
		name: "eval-cache recreates a corrupt file",
		want: []string{"EC001 info"},
		run: func(t *testing.T) *result.Result {
			path := filepath.Join(t.TempDir(), "cache.db")
			if err := os.WriteFile(path, []byte(strings.Repeat("not a database ", 1024)), 0o600); err != nil {
				t.Fatal(err)
			}
			store, err := evalcache.Open(t.Context(), path)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = store.Close() })
			return store.Diagnostics()
		},
	},
	{
		name: "rule-refs reports a rule no text of the coverage set cites",
		want: []string{"RF008 error"},
		run: func(t *testing.T) *result.Result {
			c, err := rulerefs.New([]rulerefs.Source{{
				RealmID: "dev.steerspec.qa",
				Local:   true,
				Entities: []*entity.File{{
					Entity: entity.Entity{ID: "QAC"},
					Rules: []entity.Rule{
						{ID: "QAC-001", State: entity.StateImplemented},
						{ID: "QAC-002", State: entity.StateImplemented},
					},
				}},
			}})
			if err != nil {
				t.Fatal(err)
			}
			c.CheckText("agent.md", []byte("Apply QAC-001."))
			res, err := c.Coverage([]string{"QAC"}, nil)
			if err != nil {
				t.Fatal(err)
			}
			return res
		},
	},
}

func TestGoCases(t *testing.T) {
	for _, tt := range goCases {
		t.Run(tt.name, func(t *testing.T) {
			var got []string
			for _, d := range tt.run(t).Diagnostics {
				got = append(got, d.Code+" "+d.Severity.String())
			}
			slices.Sort(got)
			if !slices.Equal(got, tt.want) {
				t.Errorf("got %v, want %v", got, tt.want)
			}
		})
	}
}

// cancelled returns a context that is already cancelled.
func cancelled(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	return ctx
}

// countdownContext is cancelled once Err has been called budget times, which
// lands a cancellation on each ctx.Err() check of a run in turn, without timing.
type countdownContext struct {
	context.Context
	budget *atomic.Int64
}

func (c countdownContext) Err() error {
	if c.budget.Add(-1) < 0 {
		return context.Canceled
	}
	return nil
}

// sweepCancellation runs fn with ever more budget until it finishes without a
// diagnostic, and requires code alone from each run it cut short. It returns
// code as one diagnostic, for goCase.want.
func sweepCancellation(t *testing.T, code string, fn func(context.Context) *result.Result) *result.Result {
	t.Helper()
	const maxChecks = 10000
	for n := range int64(maxChecks) {
		var budget atomic.Int64
		budget.Store(n)
		res := fn(countdownContext{Context: t.Context(), budget: &budget})
		if len(res.Diagnostics) == 0 {
			if n == 0 {
				t.Fatal("no cancellation reached: the run never checked its context")
			}
			return &result.Result{Diagnostics: []result.Diagnostic{{Code: code, Severity: result.Error}}}
		}
		for _, d := range res.Diagnostics {
			if d.Code != code {
				t.Errorf("cancelled after %d checks: %s", n, d)
			}
		}
	}
	t.Fatalf("the run still reports after %d checks", maxChecks)
	return nil
}

func readFixture(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// manifestWith returns a manifest of soundRealm that declares dep.
func manifestWith(dep entity.RealmDep) *entity.RealmFile {
	rf := &entity.RealmFile{Dependencies: []entity.RealmDep{dep}}
	rf.Realm.ID = "dev.steerspec.qa.sources"
	rf.Realm.Version = "1.0.0"
	return rf
}

// deadSchemaFetcher has no local schemas, so each fetch ends at offlineClient.
func deadSchemaFetcher(t *testing.T) *schema.Fetcher {
	t.Helper()
	return schema.New(schema.WithCacheDir(t.TempDir()), schema.WithBaseURL(deadBaseURL), schema.WithClient(offlineClient()))
}

// unreadableEntity returns a directory holding a Realm whose one entity file
// cannot be read. It skips the test when permissions don't bind, as for root.
func unreadableEntity(t *testing.T) string {
	t.Helper()
	if os.Geteuid() == 0 {
		t.Skip("permission bits do not bind root")
	}
	dir := t.TempDir()
	for _, name := range []string{"realm.json", "_schema/entity.v1.schema.json"} {
		target := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(target, readFixture(t, filepath.Join(soundRealm, name)), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	target := filepath.Join(dir, "SOURCED.json")
	if err := os.WriteFile(target, readFixture(t, sound), 0o000); err != nil {
		t.Fatal(err)
	}
	return dir
}

// evaluate runs one Draft rule of entity QA through p.
func evaluate(t *testing.T, p ruleeval.Provider) *result.Result {
	t.Helper()
	e, err := ruleeval.New(p)
	if err != nil {
		t.Fatal(err)
	}
	inputs := []ruleeval.RuleInput{{Rule: entity.Rule{ID: "QA-001", State: entity.StateDraft}, EntityID: "QA"}}
	return e.Evaluate(t.Context(), inputs, defaultDiff)
}

// conflictFunc is a Provider that finds every rule compliant and answers every
// conflict check with conflicts.
type conflictFunc bool

// Evaluate finds every rule compliant.
func (conflictFunc) Evaluate(context.Context, ruleeval.EvalRequest) (*ruleeval.EvalResponse, error) {
	return &ruleeval.EvalResponse{Verdict: ruleeval.Compliant}, nil
}

// ConflictPromptVersion returns a fixed version, so conflicts are checked.
func (conflictFunc) ConflictPromptVersion() string { return "qa" }

// CheckConflict answers every check with f.
func (f conflictFunc) CheckConflict(context.Context, ruleeval.ConflictRequest) (*ruleeval.ConflictResponse, error) {
	return &ruleeval.ConflictResponse{Conflicts: bool(f), Explanation: "it allows what the rule forbids"}, nil
}

// providerFunc is a Provider that answers every rule the same way.
type providerFunc func() (*ruleeval.EvalResponse, error)

func (f providerFunc) Evaluate(context.Context, ruleeval.EvalRequest) (*ruleeval.EvalResponse, error) {
	return f()
}

// batchFunc is a BatchProvider that answers every entity the same way.
type batchFunc func() (*ruleeval.BatchResponse, error)

func (f batchFunc) Evaluate(context.Context, ruleeval.EvalRequest) (*ruleeval.EvalResponse, error) {
	return nil, errors.New("the evaluator must batch")
}

func (f batchFunc) EvaluateBatch(context.Context, ruleeval.BatchRequest) (*ruleeval.BatchResponse, error) {
	return f()
}

// compareRealms writes both trees, file names to contents, and compares them.
func compareRealms(t *testing.T, base, head map[string]string) *result.Result {
	t.Helper()
	write := func(files map[string]string) string {
		dir := t.TempDir()
		for name, data := range files {
			if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		return dir
	}
	return rulediff.CompareRealms(write(base), write(head))
}
