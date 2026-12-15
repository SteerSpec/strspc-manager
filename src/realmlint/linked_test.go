package realmlint

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SteerSpec/strspc-manager/src/entity"
	"github.com/SteerSpec/strspc-manager/src/result"
)

// linkedCodes are the codes checkLinkedStandards emits.
var linkedCodes = []string{"RM026", "RM027", "RM028", "RM029", "RM035"}

// localFetcher resolves a relative source against the declaring Realm.
func localFetcher(_ context.Context, realmDir string, dep entity.RealmDep) (string, error) {
	if dep.Source == "" || strings.Contains(dep.Source, "://") {
		return "", fmt.Errorf("no local directory for %q", dep.Source)
	}
	return filepath.Join(realmDir, dep.Source), nil
}

// linkedFixture is a Realm APP that links the Standard Realm STD through
// realm.standards, with a rule whose notes map its clauses. Each test edits
// it, then writes it.
type linkedFixture struct {
	realm *entity.RealmFile
	app   *entity.File
	std   *entity.RealmFile
	stdV  *entity.File
}

const stdID = "dev.test.std"

func newLinkedFixture() *linkedFixture {
	note := func(n int, content string) entity.Note {
		return entity.Note{ID: fmt.Sprintf("APP-001/%02d", n), RuleRef: "APP-001", Type: entity.NoteTypeStandard, Content: content, AddedBy: "github:a", AddedAt: "2026-01-01"}
	}
	rule := func(id, state, clause string, profiles ...string) entity.Rule {
		return entity.Rule{ID: id, State: state, Body: "The application MUST " + id + ".", AddedBy: "github:a", AddedAt: "2026-01-01", Clause: clause, Profiles: profiles}
	}
	return &linkedFixture{
		realm: &entity.RealmFile{
			Schema: "./_schema/realm.v1.schema.json",
			Realm: entity.RealmMeta{
				ID: "dev.test.app", Title: "A", Version: "1.0.0",
				Standards: []entity.StandardRef{{ID: "owasp.asvs", Relation: entity.RelationImplements, Version: "5.0.0", Realm: stdID, Profile: "L1"}},
			},
			Dependencies: []entity.RealmDep{{RealmID: stdID, Version: "2.0.0", Source: "../std/"}},
		},
		app: &entity.File{
			Schema:  "./_schema/entity.v1.schema.json",
			Entity:  entity.Entity{ID: "APP", Title: "A"},
			RuleSet: entity.RuleSet{Version: "0.1.0", Timestamp: "2026-01-01T00:00:00Z"},
			Rules:   []entity.Rule{{ID: "APP-001", State: entity.StateDraft, Body: "The app MUST work.", AddedBy: "github:a", AddedAt: "2026-01-01"}},
			// V2.1.1 is above the claimed profile L1: the mapping is still
			// valid (STDREF-021).
			Notes: []entity.Note{note(1, "owasp.asvs:V1.1.1"), note(2, "owasp.asvs:V2.1.1")},
		},
		std: &entity.RealmFile{
			Schema: "./_schema/realm.v1.schema.json",
			Realm: entity.RealmMeta{
				ID: stdID, Title: "S", Version: "2.0.0", Kind: entity.KindStandard, Edition: "5.0.0",
				License: "CC-BY-SA-4.0", Attribution: &entity.Attribution{Text: "OWASP", URL: "https://owasp.org"},
				Profiles: []string{"L1", "L2"},
			},
		},
		stdV: &entity.File{
			Schema:  "./_schema/entity.v1.schema.json",
			Entity:  entity.Entity{ID: "V", Title: "V"},
			RuleSet: entity.RuleSet{Version: "0.1.0", Timestamp: "2026-01-01T00:00:00Z"},
			Rules: []entity.Rule{
				rule("V-001", entity.StatePublished, "V1.1.1", "L1", "L2"),
				rule("V-002", entity.StatePublished, "V2.1.1", "L2"),
				rule("V-003", entity.StateTerminated, "V3.1.1", "L1"),
			},
		},
	}
}

// write writes the fixture under a new directory and returns the Realm's.
func (f *linkedFixture) write(t *testing.T) string {
	t.Helper()
	base := t.TempDir()
	root, std := filepath.Join(base, "app"), filepath.Join(base, "std")
	writeManifest(t, root, f.realm, false)
	writeEntityFile(t, root, "APP.json", f.app)
	writeManifest(t, std, f.std, false)
	writeEntityFile(t, std, "V.json", f.stdV)
	return root
}

func writeEntityFile(t *testing.T, dir, name string, ef *entity.File) {
	t.Helper()
	data, err := json.Marshal(ef)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name), data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func lintLinked(t *testing.T, dir string, opts ...Option) *result.Result {
	t.Helper()
	return New(opts...).Lint(t.Context(), dir)
}

func TestLinked_Clean(t *testing.T) {
	dir := newLinkedFixture().write(t)
	for name, opts := range map[string][]Option{"with a fetcher": {WithDependencyFetcher(localFetcher)}, "without": nil} {
		if got := countCodes(lintLinked(t, dir, opts...), append(linkedCodes, "RM014", "RM016")...); len(got) != 0 {
			t.Errorf("%s: got %v, want none", name, got)
		}
	}
}

func TestLinked_EachCode(t *testing.T) {
	tests := []struct {
		name   string
		change func(f *linkedFixture)
		want   map[string]int
	}{
		{"realm that is no dependency", func(f *linkedFixture) {
			f.realm.Realm.Standards[0].Realm = "dev.test.other"
		}, map[string]int{"RM026": 1}},
		{"dependency that is not a Standard Realm", func(f *linkedFixture) {
			f.std.Realm.Kind = ""
		}, map[string]int{"RM026": 1}},
		{"no version", func(f *linkedFixture) {
			f.realm.Realm.Standards[0].Version = ""
		}, map[string]int{"RM027": 1}},
		{"version that is the dependency's, not the edition", func(f *linkedFixture) {
			f.realm.Realm.Standards[0].Version = "2.0.0"
		}, map[string]int{"RM027": 1}},
		{"undeclared profile", func(f *linkedFixture) {
			f.realm.Realm.Standards[0].Profile = "L3"
		}, map[string]int{"RM028": 1}},
		{"unknown clause", func(f *linkedFixture) {
			f.app.Notes[1].Content = "owasp.asvs:V9.9.9"
		}, map[string]int{"RM029": 1}},
		{"clause whose rules are all Terminated", func(f *linkedFixture) {
			f.app.Notes[1].Content = "owasp.asvs:V3.1.1"
		}, map[string]int{"RM029": 1}},
		{"clause matched exactly", func(f *linkedFixture) {
			f.app.Notes[1].Content = "owasp.asvs:v1.1.1"
		}, map[string]int{"RM029": 1}},
		{"entity reference is checked too", func(f *linkedFixture) {
			f.app.Entity.Standards = []entity.StandardRef{{ID: "owasp.asvs", Relation: entity.RelationImplements, Version: "4.0.3", Realm: stdID, Profile: "L9"}}
		}, map[string]int{"RM027": 1, "RM028": 1}},
		{"note resolves to the nearest reference, here without a realm", func(f *linkedFixture) {
			f.app.Entity.Standards = []entity.StandardRef{{ID: "owasp.asvs", Relation: entity.RelationImplements, Version: "5.0.0"}}
			f.app.Notes[1].Content = "owasp.asvs:V9.9.9"
		}, map[string]int{}},
		{"standard without a realm is not checked", func(f *linkedFixture) {
			f.realm.Realm.Standards = append(f.realm.Realm.Standards, entity.StandardRef{ID: "ietf.rfc2119", Relation: entity.RelationDerivedFrom})
		}, map[string]int{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newLinkedFixture()
			tt.change(f)
			got := countCodes(lintLinked(t, f.write(t), WithDependencyFetcher(localFetcher)), linkedCodes...)
			if !maps.Equal(got, tt.want) {
				t.Errorf("got %v, want %v", got, tt.want)
			}
		})
	}
}

// Without a fetcher only what the tree's manifests say is checked.
func TestLinked_NoFetcher(t *testing.T) {
	f := newLinkedFixture()
	f.realm.Realm.Standards = append(f.realm.Realm.Standards,
		entity.StandardRef{ID: "iso.27001", Relation: entity.RelationImplements, Realm: "dev.test.missing"}) // RM026, RM027.
	f.realm.Realm.Standards[0].Version = "4.0.3" // Needs the edition.
	f.realm.Realm.Standards[0].Profile = "L9"    // Needs the profiles.
	f.app.Notes[1].Content = "owasp.asvs:V9.9.9" // Needs the clause list.
	got := countCodes(lintLinked(t, f.write(t)), linkedCodes...)
	if want := map[string]int{"RM026": 1, "RM027": 1}; !maps.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

// A dependency that isn't what was pinned is RM014's, and only the static
// checks run on references to it.
func TestLinked_Mispinned(t *testing.T) {
	f := newLinkedFixture()
	f.std.Realm.Version = "2.0.1"
	f.realm.Realm.Standards[0].Version = "4.0.3"
	got := countCodes(lintLinked(t, f.write(t), WithDependencyFetcher(localFetcher)), append(linkedCodes, "RM014")...)
	if want := map[string]int{"RM014": 1}; !maps.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

// A Standard Realm whose entity files can't all be read gets a warning, and
// RM029 doesn't run against a clause list that would be short.
func TestLinked_UnreadableStandardRealm(t *testing.T) {
	f := newLinkedFixture()
	f.app.Notes[1].Content = "owasp.asvs:V9.9.9"
	dir := f.write(t)
	if err := os.WriteFile(filepath.Join(dir, "..", "std", "BAD.json"), []byte("{"), 0o644); err != nil {
		t.Fatal(err)
	}
	res := lintLinked(t, dir, WithDependencyFetcher(localFetcher))
	if got, want := countCodes(res, append(linkedCodes, "RM016")...), map[string]int{"RM016": 1}; !maps.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	for _, d := range res.Diagnostics {
		if d.Code == "RM016" && (d.Severity != result.Warning || d.Path != filepath.Join(dir, "realm.json")) {
			t.Errorf("RM016 = %+v, want a warning at the declaring manifest", d)
		}
	}
}

// A sub-realm's dependencies are the tree's, its references and entities are
// checked, and a sub-realm linted on its own counts its parent's.
func TestLinked_SubRealm(t *testing.T) {
	f := newLinkedFixture()
	f.app.Notes[1].Content = "owasp.asvs:V9.9.9"
	f.realm.SubRealms = []string{"team", "../escape"}
	// The parent links nothing itself; the sub-realm declares the
	// dependency and the reference.
	deps, refs := f.realm.Dependencies, f.realm.Realm.Standards
	f.realm.Dependencies, f.realm.Realm.Standards = nil, nil
	root := f.write(t)
	if err := os.Remove(filepath.Join(root, "APP.json")); err != nil {
		t.Fatal(err)
	}
	team := filepath.Join(root, "team")
	deps[0].Source = "../../std/"
	writeManifest(t, team, &entity.RealmFile{
		Schema:       "./_schema/realm.v1.schema.json",
		Realm:        entity.RealmMeta{ID: "dev.test.app.team", Title: "T", Version: "1.0.0", Standards: refs},
		Dependencies: deps,
	}, false)
	writeEntityFile(t, team, "APP.json", f.app)
	if got, want := countCodes(lintLinked(t, root, WithDependencyFetcher(localFetcher)), linkedCodes...), map[string]int{"RM029": 1}; !maps.Equal(got, want) {
		t.Errorf("tree: got %v, want %v", got, want)
	}

	// The parent declares the dependency, the sub-realm only the reference.
	parent := f.realm
	parent.SubRealms = []string{"team"}
	parent.Dependencies = []entity.RealmDep{{RealmID: stdID, Version: "2.0.0", Source: "../std/"}}
	writeManifest(t, root, parent, false)
	writeManifest(t, team, &entity.RealmFile{
		Schema: "./_schema/realm.v1.schema.json",
		Realm:  entity.RealmMeta{ID: "dev.test.app.team", Title: "T", Version: "1.0.0", Standards: refs},
	}, false)
	if got := countCodes(lintLinked(t, team), linkedCodes...); len(got) != 0 {
		t.Errorf("sub-realm alone: got %v, want none", got)
	}
}

// A dependency whose source tag differs from its pin is RM014's even when its
// manifest matches, and only the static checks run on references to it.
func TestLinked_SourceTagMismatch(t *testing.T) {
	f := newLinkedFixture()
	f.realm.Dependencies[0].Source = "github://acme/std@v9.9.9/std"
	f.realm.Realm.Standards[0].Version = "4.0.3" // Needs the edition.
	dir := f.write(t)
	std := filepath.Join(dir, "..", "std")
	fetch := func(_ context.Context, _ string, _ entity.RealmDep) (string, error) { return std, nil }
	got := countCodes(lintLinked(t, dir, WithDependencyFetcher(fetch)), append(linkedCodes, "RM014")...)
	if want := map[string]int{"RM014": 1}; !maps.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

// A sub-realm MUST NOT declare a dependency its parent declares (RLM-027,
// RM032, which this test doesn't count), so when it does its references are
// judged against the parent's pin.
func TestLinked_SubRealmRepeatsParentPin(t *testing.T) {
	f := newLinkedFixture()
	f.realm.SubRealms = []string{"team"}
	root := f.write(t)
	// A later transcription of the same Standard Realm, of another edition.
	std3 := filepath.Join(root, "..", "std3")
	next := *f.std
	next.Realm.Version, next.Realm.Edition = "3.0.0", "6.0.0"
	writeManifest(t, std3, &next, false)
	writeEntityFile(t, std3, "V.json", f.stdV)
	team := filepath.Join(root, "team")
	ref := f.realm.Realm.Standards[0]
	for _, tt := range []struct {
		version string
		want    map[string]int
	}{
		{"6.0.0", map[string]int{"RM027": 1}}, // The sub-realm's own edition.
		{"5.0.0", map[string]int{}},           // The parent's edition.
	} {
		ref.Version = tt.version
		writeManifest(t, team, &entity.RealmFile{
			Schema:       "./_schema/realm.v1.schema.json",
			Realm:        entity.RealmMeta{ID: "dev.test.app.team", Title: "T", Version: "1.0.0", Standards: []entity.StandardRef{ref}},
			Dependencies: []entity.RealmDep{{RealmID: stdID, Version: "3.0.0", Source: "../../std3/"}},
		}, false)
		got := countCodes(lintLinked(t, root, WithDependencyFetcher(localFetcher)), append(linkedCodes, "RM014")...)
		if !maps.Equal(got, tt.want) {
			t.Errorf("sub-realm version %s: got %v, want %v", tt.version, got, tt.want)
		}
	}

	// Linted on its own, the sub-realm is judged as written: its parent isn't
	// fetched, and resolve and coverage read its own pin there too.
	for version, want := range map[string]map[string]int{"6.0.0": {}, "5.0.0": {"RM027": 1}} {
		ref.Version = version
		writeManifest(t, team, &entity.RealmFile{
			Schema:       "./_schema/realm.v1.schema.json",
			Realm:        entity.RealmMeta{ID: "dev.test.app.team", Title: "T", Version: "1.0.0", Standards: []entity.StandardRef{ref}},
			Dependencies: []entity.RealmDep{{RealmID: stdID, Version: "3.0.0", Source: "../../std3/"}},
		}, false)
		got := countCodes(lintLinked(t, team, WithDependencyFetcher(localFetcher)), append(linkedCodes, "RM014")...)
		if !maps.Equal(got, want) {
			t.Errorf("sub-realm linted on its own, version %s: got %v, want %v", version, got, want)
		}
	}
}

// A dependency one sub-realm declares is a dependency of the Realm tree for
// the references of another (STDREF-017), judged against that fetch.
func TestLinked_SiblingDependency(t *testing.T) {
	f := newLinkedFixture()
	f.realm.SubRealms = []string{"a", "b"}
	deps, refs := f.realm.Dependencies, f.realm.Realm.Standards
	f.realm.Dependencies, f.realm.Realm.Standards = nil, nil
	root := f.write(t)
	deps[0].Source = "../../std/"
	writeManifest(t, filepath.Join(root, "a"), &entity.RealmFile{
		Schema:       "./_schema/realm.v1.schema.json",
		Realm:        entity.RealmMeta{ID: "dev.test.app.a", Title: "A", Version: "1.0.0"},
		Dependencies: deps,
	}, false)
	refs[0].Version = "4.0.3" // Not the edition the sibling's fetch declares.
	writeManifest(t, filepath.Join(root, "b"), &entity.RealmFile{
		Schema: "./_schema/realm.v1.schema.json",
		Realm:  entity.RealmMeta{ID: "dev.test.app.b", Title: "B", Version: "1.0.0", Standards: refs},
	}, false)
	got := countCodes(lintLinked(t, root, WithDependencyFetcher(localFetcher)), linkedCodes...)
	if want := map[string]int{"RM027": 1}; !maps.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

// A note of a sub-realm's entity resolves the `realm` of its Standard
// Reference against the dependencies of the Realm whose manifest declares the
// reference, as coverage does, so RM029 and the coverage figure read one
// clause list: the parent's pin, even when the sub-realm pins another
// transcription of the Standard Realm, which it MUST NOT (RLM-027), both for a
// reference the parent declares and for one the sub-realm declares itself.
func TestLinked_NoteResolvesInDeclaringRealm(t *testing.T) {
	f := newLinkedFixture()
	f.realm.SubRealms = []string{"team"}
	root := f.write(t)
	// Another transcription of the same Standard Realm: V2.1.1 is gone and
	// V4.1.1 is new.
	std3 := filepath.Join(root, "..", "std3")
	next := *f.std
	next.Realm.Version, next.Realm.Edition = "3.0.0", "6.0.0"
	writeManifest(t, std3, &next, false)
	v3 := *f.stdV
	v3.Rules = []entity.Rule{f.stdV.Rules[0], f.stdV.Rules[1]}
	v3.Rules[1].Clause = "V4.1.1"
	writeEntityFile(t, std3, "V.json", &v3)
	team := filepath.Join(root, "team")
	teamRef := f.realm.Realm.Standards[0]
	for _, tt := range []struct {
		name   string
		refs   []entity.StandardRef // The sub-realm's own references.
		clause string
		want   map[string]int
	}{
		{"parent's reference, in the parent's pin only", nil, "V2.1.1", map[string]int{}},
		{"parent's reference, in the sub-realm's pin only", nil, "V4.1.1", map[string]int{"RM029": 1}},
		{"sub-realm's reference, in the parent's pin only", []entity.StandardRef{teamRef}, "V2.1.1", map[string]int{}},
		{"sub-realm's reference, in the sub-realm's pin only", []entity.StandardRef{teamRef}, "V4.1.1", map[string]int{"RM029": 1}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			writeManifest(t, team, &entity.RealmFile{
				Schema:       "./_schema/realm.v1.schema.json",
				Realm:        entity.RealmMeta{ID: "dev.test.app.team", Title: "T", Version: "1.0.0", Standards: tt.refs},
				Dependencies: []entity.RealmDep{{RealmID: stdID, Version: "3.0.0", Source: "../../std3/"}},
			}, false)
			writeEntityFile(t, team, "TEAM.json", &entity.File{
				Schema:  "./_schema/entity.v1.schema.json",
				Entity:  entity.Entity{ID: "TEAM", Title: "T"},
				RuleSet: entity.RuleSet{Version: "0.1.0", Timestamp: "2026-01-01T00:00:00Z"},
				Rules:   []entity.Rule{{ID: "TEAM-001", State: entity.StateDraft, Body: "The team MUST work.", AddedBy: "github:a", AddedAt: "2026-01-01"}},
				Notes:   []entity.Note{{ID: "TEAM-001/01", RuleRef: "TEAM-001", Type: entity.NoteTypeStandard, Content: "owasp.asvs:" + tt.clause, AddedBy: "github:a", AddedAt: "2026-01-01"}},
			})
			got := countCodes(lintLinked(t, root, WithDependencyFetcher(localFetcher)), append(linkedCodes, "RM014", "RM016")...)
			if !maps.Equal(got, tt.want) {
				t.Errorf("got %v, want %v", got, tt.want)
			}
		})
	}
}

// exclusion is a Realm Note of type exclusion with the ref ref.
func exclusion(n int, ref string) entity.RealmNote {
	return entity.RealmNote{ID: fmt.Sprintf("REALM/%03d", n), Type: entity.NoteTypeExclusion, Ref: ref, Content: "Not applicable.", AddedBy: "github:a", AddedAt: "2026-01-01"}
}

// RM035: the clause of an exclusion is in the whole clause list of the Realm
// its Standard Reference names, matched exactly (STDREF-031).
func TestRM035_ExclusionClause(t *testing.T) {
	withdrawn := exclusion(1, "owasp.asvs:V9.9.9")
	withdrawn.Type = entity.NoteTypeReference
	tests := []struct {
		name  string
		notes []entity.RealmNote
		want  int
	}{
		{"clause in the list", []entity.RealmNote{exclusion(1, "owasp.asvs:V1.1.1")}, 0},
		{"clause above the claimed profile", []entity.RealmNote{exclusion(1, "owasp.asvs:V2.1.1")}, 0},
		{"unknown clause", []entity.RealmNote{exclusion(1, "owasp.asvs:V9.9.9")}, 1},
		{"clause whose rules are all Terminated", []entity.RealmNote{exclusion(1, "owasp.asvs:V3.1.1")}, 1},
		{"clause matched exactly", []entity.RealmNote{exclusion(1, "owasp.asvs:v1.1.1")}, 1},
		{"each exclusion", []entity.RealmNote{exclusion(1, "owasp.asvs:V9.9.9"), exclusion(2, "owasp.asvs:V1.1.1"), exclusion(3, "owasp.asvs:V3.21")}, 2},
		{"withdrawn to reference", []entity.RealmNote{withdrawn}, 0},
		{"ref of another form is RM023's", []entity.RealmNote{exclusion(1, "V9.9.9")}, 0},
		{"standard the manifest doesn't declare is RM023's", []entity.RealmNote{exclusion(1, "nist.ssdf:PO.1")}, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newLinkedFixture()
			f.realm.Notes = tt.notes
			dir := f.write(t)
			got := codeDiags(lintLinked(t, dir, WithDependencyFetcher(localFetcher)), "RM035")
			if len(got) != tt.want {
				t.Fatalf("RM035 = %v, want %d", got, tt.want)
			}
			for _, d := range got {
				if d.Severity != result.Error || d.Path != filepath.Join(dir, "realm.json") {
					t.Errorf("RM035 = %+v, want an error at the manifest", d)
				}
				if !strings.Contains(d.Message, "reference") || !strings.Contains(d.Message, "STDREF-031") {
					t.Errorf("message %q: want it to say to retype the note to reference and cite STDREF-031", d.Message)
				}
			}
		})
	}
}

// Without a fetcher the clause list isn't read, and one that can't be read
// gets RM016's warning: RM035 doesn't run against a list that would be short.
func TestRM035_ClauseListNotRead(t *testing.T) {
	f := newLinkedFixture()
	f.realm.Notes = []entity.RealmNote{exclusion(1, "owasp.asvs:V9.9.9")}
	dir := f.write(t)
	if got := codeDiags(lintLinked(t, dir), "RM035"); len(got) != 0 {
		t.Errorf("without a fetcher: RM035 %v, want none", got)
	}
	if err := os.WriteFile(filepath.Join(dir, "..", "std", "BAD.json"), []byte("{"), 0o644); err != nil {
		t.Fatal(err)
	}
	res := lintLinked(t, dir, WithDependencyFetcher(localFetcher))
	if got := codeDiags(res, "RM035"); len(got) != 0 {
		t.Errorf("unreadable clause list: RM035 %v, want none", got)
	}
	warned := codeDiags(res, "RM016")
	if len(warned) != 1 || warned[0].Severity != result.Warning || !strings.Contains(warned[0].Message, "nor RM035") {
		t.Errorf("RM016 = %v, want one warning that RM035 doesn't run", warned)
	}
}

// An exclusion of a sub-realm is judged against the dependency its own
// reference's realm resolves to, and reported at its manifest.
func TestRM035_SubRealm(t *testing.T) {
	f := newLinkedFixture()
	f.realm.SubRealms = []string{"team"}
	root := f.write(t)
	team := filepath.Join(root, "team")
	writeManifest(t, team, &entity.RealmFile{
		Schema: "./_schema/realm.v1.schema.json",
		Realm:  entity.RealmMeta{ID: "dev.test.app.team", Title: "T", Version: "1.0.0", Standards: f.realm.Realm.Standards},
		Notes:  []entity.RealmNote{exclusion(1, "owasp.asvs:V1.1.1"), exclusion(2, "owasp.asvs:V9.9.9")},
	}, false)
	got := codeDiags(lintLinked(t, root, WithDependencyFetcher(localFetcher)), "RM035")
	if len(got) != 1 || got[0].Path != filepath.Join(team, "realm.json") || !strings.Contains(got[0].Message, "REALM/002") {
		t.Errorf("RM035 = %v, want one on REALM/002 at the sub-realm's manifest", got)
	}
}
