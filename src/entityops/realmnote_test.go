package entityops

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/SteerSpec/strspc-manager/src/entity"
)

// noteRealm returns a Realm manifest that links one standard to its Standard
// Realm and cites another without one.
func noteRealm() *entity.RealmFile {
	return &entity.RealmFile{
		Realm: entity.RealmMeta{
			ID: "dev.test", Title: "T", Version: "1.0.0",
			Standards: []entity.StandardRef{
				{ID: "owasp.asvs", Relation: entity.RelationImplements, Realm: "dev.steerspec.std.owasp.asvs.v5"},
				{ID: "ietf.rfc2119", Relation: entity.RelationDerivedFrom},
			},
		},
	}
}

func TestAddRealmNote(t *testing.T) {
	rf := noteRealm()
	id, err := AddRealmNote(rf, "exclusion", "No UI.", "owasp.asvs:V1.1.1", "github:alice", nil)
	if err != nil {
		t.Fatal(err)
	}
	if id != "REALM/001" {
		t.Errorf("first id = %q, want REALM/001", id)
	}
	want := entity.RealmNote{ID: "REALM/001", Type: "exclusion", Ref: "owasp.asvs:V1.1.1", Content: "No UI.", AddedBy: "github:alice", AddedAt: "2026-03-23", Revision: 0}
	if len(rf.Notes) != 1 || rf.Notes[0] != want {
		t.Fatalf("notes = %+v, want [%+v]", rf.Notes, want)
	}
	if id, err = AddRealmNote(rf, "rationale", "Why.", "", "github:alice", nil); err != nil || id != "REALM/002" {
		t.Errorf("second note = %q, %v, want REALM/002", id, err)
	}
	if rf.Realm.Version != "1.0.0" || rf.Hash != "" {
		t.Errorf("version %q, hash %q: AddRealmNote changed them", rf.Realm.Version, rf.Hash)
	}
}

// The next number is one past the highest, whatever the order or gaps, and an
// identifier of another form doesn't count.
func TestAddRealmNote_NextNumber(t *testing.T) {
	rf := noteRealm()
	rf.Notes = []entity.RealmNote{{ID: "REALM/007"}, {ID: "REALM/002"}, {ID: "REALM/9999"}, {ID: "OTHER/050"}}
	if id, err := AddRealmNote(rf, "clarification", "x", "", "github:alice", nil); err != nil || id != "REALM/008" {
		t.Errorf("got %q, %v, want REALM/008", id, err)
	}
}

func TestAddRealmNote_Full(t *testing.T) {
	rf := noteRealm()
	rf.Notes = []entity.RealmNote{{ID: "REALM/999"}}
	if _, err := AddRealmNote(rf, "rationale", "x", "", "github:alice", nil); err == nil || !strings.Contains(err.Error(), "999") {
		t.Errorf("err = %v, want the 999 limit", err)
	}
	if len(rf.Notes) != 1 {
		t.Errorf("a refused note was added")
	}
}

func TestAddRealmNote_Refused(t *testing.T) {
	tests := []struct {
		name, noteType, content, ref, addedBy string
	}{
		{"unknown type", "standard", "x", "", "github:alice"},
		{"empty type", "", "x", "", "github:alice"},
		{"empty content", "rationale", "", "", "github:alice"},
		{"exclusion without ref", "exclusion", "x", "", "github:alice"},
		{"exclusion ref not <id>:<clause>", "exclusion", "x", "owasp.asvs", "github:alice"},
		{"exclusion of an undeclared standard", "exclusion", "x", "iso.27001:A.5.1", "github:alice"},
		{"exclusion of a standard with no realm", "exclusion", "x", "ietf.rfc2119:2", "github:alice"},
		{"ref on a rationale", "rationale", "x", "owasp.asvs:V1.1.1", "github:alice"},
		{"ref on a clarification", "clarification", "x", "owasp.asvs:V1.1.1", "github:alice"},
		{"ref on a new reference", "reference", "x", "owasp.asvs:V1.1.1", "github:alice"},
		{"empty added_by", "rationale", "x", "", ""},
		{"handle as added_by", "rationale", "x", "", "@alice"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rf := noteRealm()
			if _, err := AddRealmNote(rf, tt.noteType, tt.content, tt.ref, tt.addedBy, nil); err == nil {
				t.Error("err = nil, want an error")
			}
			if len(rf.Notes) != 0 {
				t.Errorf("a refused note was added: %+v", rf.Notes)
			}
		})
	}
	if _, err := AddRealmNote(nil, "rationale", "x", "", "github:alice", nil); err == nil {
		t.Error("nil realm file: err = nil")
	}
}

// added_by names one of the contributors passed (CTRB-005), which for a
// sub-realm are its parent's, not those of rf.
func TestAddRealmNote_Contributors(t *testing.T) {
	contributors := []entity.Contributor{{ID: "github:alice"}}
	rf := noteRealm()
	if _, err := AddRealmNote(rf, "rationale", "x", "", "github:bob", contributors); err == nil {
		t.Error("github:bob: err = nil, want CTRB-005")
	}
	if _, err := AddRealmNote(rf, "rationale", "x", "", "github:alice", contributors); err != nil {
		t.Errorf("github:alice: %v", err)
	}
	// rf's own list is not the one checked.
	rf.Realm.Contributors = []entity.Contributor{{ID: "github:bob"}}
	if _, err := AddRealmNote(rf, "rationale", "x", "", "github:bob", contributors); err == nil {
		t.Error("github:bob listed in rf only: err = nil, want CTRB-005")
	}
}

// realmWithNotes returns noteRealm with an exclusion REALM/001 and a rationale
// REALM/002.
func realmWithNotes(t *testing.T) *entity.RealmFile {
	t.Helper()
	rf := noteRealm()
	for _, n := range []struct{ typ, content, ref string }{
		{"exclusion", "No UI.", "owasp.asvs:V1.1.1"},
		{"rationale", "Why.", ""},
	} {
		if _, err := AddRealmNote(rf, n.typ, n.content, n.ref, "github:alice", nil); err != nil {
			t.Fatal(err)
		}
	}
	return rf
}

func TestUpdateRealmNote(t *testing.T) {
	tests := []struct {
		name, id, content, noteType string
		wantType, wantContent       string
	}{
		{"content of an exclusion", "REALM/001", "No UI at all.", "", "exclusion", "No UI at all."},
		{"content of a rationale", "REALM/002", "Because.", "", "rationale", "Because."},
		{"withdraw an exclusion", "REALM/001", "", "reference", "reference", "No UI."},
		{"withdraw with the same content given", "REALM/001", "No UI.", "reference", "reference", "No UI."},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rf := realmWithNotes(t)
			before := *findNoteForTest(t, rf, tt.id)
			if err := UpdateRealmNote(rf, tt.id, tt.content, tt.noteType); err != nil {
				t.Fatal(err)
			}
			n := findNoteForTest(t, rf, tt.id)
			if n.Type != tt.wantType || n.Content != tt.wantContent || n.Revision != 1 {
				t.Errorf("got type %q, content %q, revision %d; want %q, %q, 1", n.Type, n.Content, n.Revision, tt.wantType, tt.wantContent)
			}
			if n.Ref != before.Ref || n.AddedBy != before.AddedBy || n.AddedAt != before.AddedAt {
				t.Errorf("ref, added_by or added_at changed: %+v, was %+v", *n, before)
			}
		})
	}
}

func TestUpdateRealmNote_Refused(t *testing.T) {
	tests := []struct {
		name, id, content, noteType string
	}{
		{"unknown id", "REALM/009", "x", ""},
		{"nothing changes", "REALM/002", "", ""},
		{"same content and type", "REALM/002", "Why.", "rationale"},
		{"unknown type", "REALM/002", "", "standard"},
		{"rationale to clarification", "REALM/002", "", "clarification"},
		{"rationale to exclusion", "REALM/002", "", "exclusion"},
		{"exclusion to rationale", "REALM/001", "", "rationale"},
		{"withdraw and change the content", "REALM/001", "Other.", "reference"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rf := realmWithNotes(t)
			before := fmt.Sprintf("%+v", rf.Notes)
			if err := UpdateRealmNote(rf, tt.id, tt.content, tt.noteType); err == nil {
				t.Error("err = nil, want an error")
			}
			if after := fmt.Sprintf("%+v", rf.Notes); after != before {
				t.Errorf("a refused update changed the notes:\n%s\nwas\n%s", after, before)
			}
		})
	}
	if err := UpdateRealmNote(nil, "REALM/001", "x", ""); err == nil {
		t.Error("nil realm file: err = nil")
	}
}

// A withdrawn exclusion is a reference for good: it can't be retyped back.
func TestUpdateRealmNote_WithdrawnStays(t *testing.T) {
	rf := realmWithNotes(t)
	if err := UpdateRealmNote(rf, "REALM/001", "", "reference"); err != nil {
		t.Fatal(err)
	}
	if err := UpdateRealmNote(rf, "REALM/001", "", "exclusion"); err == nil {
		t.Error("reference to exclusion: err = nil, want an error")
	}
}

// A note whose type is outside the enum can still have its content changed;
// RM002 reports the type.
func TestUpdateRealmNote_KeepsUnknownType(t *testing.T) {
	rf := noteRealm()
	rf.Notes = []entity.RealmNote{{ID: "REALM/001", Type: "other", Content: "x"}}
	if err := UpdateRealmNote(rf, "REALM/001", "y", ""); err != nil {
		t.Fatal(err)
	}
	if n := rf.Notes[0]; n.Type != "other" || n.Content != "y" || n.Revision != 1 {
		t.Errorf("got %+v", n)
	}
}

func findNoteForTest(t *testing.T, rf *entity.RealmFile, id string) *entity.RealmNote {
	t.Helper()
	n, err := findRealmNote(rf, id)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// An exclusion names a clause of the whole clause list of the Realm its
// Standard Reference links (STDREF-031), when the caller could read that list.
func TestAddRealmNote_ExclusionClause(t *testing.T) {
	asvs := &entity.StandardRealm{
		ID:      "dev.steerspec.std.owasp.asvs.v5",
		Clauses: map[string][]string{"V1.1.1": {"L1"}, "V2.1.1": {"L2"}},
	}
	other := &entity.StandardRealm{ID: "dev.other", Clauses: map[string][]string{"V9.9.9": nil}}
	unread := &entity.StandardRealm{ID: asvs.ID}
	tests := []struct {
		name    string
		ref     string
		linked  []*entity.StandardRealm
		wantErr bool
	}{
		{"clause in the list", "owasp.asvs:V1.1.1", []*entity.StandardRealm{asvs}, false},
		{"clause of another profile", "owasp.asvs:V2.1.1", []*entity.StandardRealm{asvs}, false},
		{"unknown clause", "owasp.asvs:V9.9.9", []*entity.StandardRealm{other, asvs}, true},
		{"clause matched exactly", "owasp.asvs:v1.1.1", []*entity.StandardRealm{asvs}, true},
		{"no linked realm given", "owasp.asvs:V9.9.9", nil, false},
		{"linked realm is not the one named", "owasp.asvs:V1.2.3", []*entity.StandardRealm{other, nil}, false},
		{"clause list not read", "owasp.asvs:V9.9.9", []*entity.StandardRealm{unread}, false},
		// Two pins of one Standard Realm: the first, the one RM035 resolves
		// in the Realm's dependency scope, decides, even when its clause
		// list wasn't read.
		{"first pin decides", "owasp.asvs:V1.1.1", []*entity.StandardRealm{asvs, {ID: asvs.ID, Clauses: map[string][]string{}}}, false},
		{"first pin lacks the clause", "owasp.asvs:V1.1.1", []*entity.StandardRealm{{ID: asvs.ID, Clauses: map[string][]string{}}, asvs}, true},
		{"first pin unread", "owasp.asvs:V9.9.9", []*entity.StandardRealm{unread, asvs}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rf := noteRealm()
			_, err := AddRealmNote(rf, "exclusion", "No UI.", tt.ref, "github:alice", nil, tt.linked...)
			if tt.wantErr {
				if err == nil || !strings.Contains(err.Error(), "STDREF-031") || len(rf.Notes) != 0 {
					t.Errorf("err = %v, notes %v: want STDREF-031 and nothing added", err, rf.Notes)
				}
				return
			}
			if err != nil || len(rf.Notes) != 1 {
				t.Errorf("err = %v, notes %v: want the exclusion added", err, rf.Notes)
			}
		})
	}
	// A note of another type is never checked against a clause list.
	if _, err := AddRealmNote(noteRealm(), "rationale", "Why.", "", "github:alice", nil, asvs); err != nil {
		t.Errorf("rationale: %v", err)
	}
}

// pinnedRealm is a Standard Realm that one Realm of a tree pins.
type pinnedRealm struct {
	dir string
	sr  *entity.StandardRealm
}

// writeManifest writes rf as the realm.json of dir.
func writeManifest(t *testing.T, dir string, rf *entity.RealmFile) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(rf)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "realm.json"), data, 0o644); err != nil {
		t.Fatal(err)
	}
}

// AddRealmNoteAt reads the pin of the Standard Realm that RM035 resolves for
// the manifest: a sub-realm's parent's (RLM-014), else its own, else another
// Realm's of the tree. Which pins the loader holds, and in what order, doesn't
// change it. A sub-realm that repeats its parent's pin is
// TestAddRealmNoteAt_SubRealmRepeatsParentPin's.
func TestAddRealmNoteAt_ResolvesPinAsRM035(t *testing.T) {
	const asvsID = "dev.steerspec.std.owasp.asvs.v5"
	pin := func(version string) []entity.RealmDep {
		return []entity.RealmDep{{RealmID: asvsID, Version: version, Source: "../asvs-" + version}}
	}
	link := []entity.StandardRef{{ID: "owasp.asvs", Relation: entity.RelationImplements, Realm: asvsID}}
	// The tree: the root pins 1.0.0, its sub-realm api repeats the pin at
	// 2.0.0 (RM032), and web, linking without a pin of its own, finds the
	// root's. lone pins nothing and has a sub-realm, ui, that pins 2.0.0.
	tmp := t.TempDir()
	root := filepath.Join(tmp, "root")
	writeManifest(t, root, &entity.RealmFile{Realm: entity.RealmMeta{ID: "dev.test", Version: "1.0.0", Standards: link}, Dependencies: pin("1.0.0"), SubRealms: []string{"api", "web", "../bad"}})
	writeManifest(t, filepath.Join(root, "api"), &entity.RealmFile{Realm: entity.RealmMeta{ID: "dev.test.api", Version: "1.0.0", Standards: link}, Dependencies: pin("2.0.0")})
	writeManifest(t, filepath.Join(root, "web"), &entity.RealmFile{Realm: entity.RealmMeta{ID: "dev.test.web", Version: "1.0.0", Standards: link}})
	lone := filepath.Join(tmp, "lone")
	writeManifest(t, lone, &entity.RealmFile{Realm: entity.RealmMeta{ID: "dev.lone", Version: "1.0.0", Standards: link}, SubRealms: []string{"ui", "gone"}})
	writeManifest(t, filepath.Join(lone, "ui"), &entity.RealmFile{Realm: entity.RealmMeta{ID: "dev.lone.ui", Version: "1.0.0"}, Dependencies: pin("2.0.0")})

	// Each pin's clause list holds a clause the other lacks.
	v1 := &entity.StandardRealm{ID: asvsID, Clauses: map[string][]string{"V1.1.1": nil}}
	v2 := &entity.StandardRealm{ID: asvsID, Clauses: map[string][]string{"V2.2.2": nil}}
	pins := []pinnedRealm{{root, v1}, {filepath.Join(root, "api"), v2}, {filepath.Join(lone, "ui"), v2}}

	tests := []struct {
		name, dir string
		// accepted is the clause of the pin RM035 resolves; refused that
		// of the other.
		accepted, refused string
	}{
		{"root reads its own pin", root, "V1.1.1", "V2.2.2"},
		{"sub-realm without a pin reads its parent's", filepath.Join(root, "web"), "V1.1.1", "V2.2.2"},
		{"Realm without a pin reads its sub-realm's", lone, "V2.2.2", "V1.1.1"},
	}
	for _, tt := range tests {
		for _, order := range []string{"forward", "reversed"} {
			t.Run(tt.name+"/"+order, func(t *testing.T) {
				held := slices.Clone(pins)
				if order == "reversed" {
					slices.Reverse(held)
				}
				calls := 0
				load := func(r entity.TreeRealm, dep entity.RealmDep) *entity.StandardRealm {
					calls++
					if dep.RealmID != asvsID {
						t.Errorf("load asked for %q", dep.RealmID)
					}
					for _, p := range held {
						if p.dir == r.Dir {
							return p.sr
						}
					}
					t.Errorf("load asked for a pin of %s, which pins nothing", r.Dir)
					return nil
				}
				rf, err := entity.LoadRealm(filepath.Join(tt.dir, "realm.json"))
				if err != nil {
					t.Fatal(err)
				}
				if _, err := AddRealmNoteAt(tt.dir, rf, "exclusion", "No UI.", "owasp.asvs:"+tt.accepted, "github:alice", nil, load); err != nil {
					t.Errorf("%s: %v", tt.accepted, err)
				}
				if _, err := AddRealmNoteAt(tt.dir, rf, "exclusion", "No UI.", "owasp.asvs:"+tt.refused, "github:alice", nil, load); err == nil || !strings.Contains(err.Error(), "STDREF-031") {
					t.Errorf("%s: err = %v, want STDREF-031", tt.refused, err)
				}
				if calls != 2 {
					t.Errorf("load called %d times, want once per exclusion", calls)
				}
			})
		}
	}
}

// AddRealmNoteAt reads no pin when there is none to read, and adds what
// AddRealmNote adds.
func TestAddRealmNoteAt_NothingToRead(t *testing.T) {
	dir := t.TempDir()
	never := func(entity.TreeRealm, entity.RealmDep) *entity.StandardRealm {
		t.Error("load called")
		return nil
	}
	unread := func(entity.TreeRealm, entity.RealmDep) *entity.StandardRealm { return nil }
	withPin := noteRealm()
	withPin.Dependencies = []entity.RealmDep{{RealmID: "dev.steerspec.std.owasp.asvs.v5", Version: "1.0.0"}}
	tests := []struct {
		name     string
		rf       *entity.RealmFile
		typ, ref string
		load     StandardRealmLoader
		wantErr  bool
	}{
		{"not an exclusion", withPin, "rationale", "", never, false},
		{"ref refused", withPin, "exclusion", "nope", never, true},
		{"no Realm of the tree pins it", noteRealm(), "exclusion", "owasp.asvs:V9.9.9", never, false},
		{"no loader", withPin, "exclusion", "owasp.asvs:V9.9.9", nil, false},
		{"pin not read", withPin, "exclusion", "owasp.asvs:V9.9.9", unread, false},
		{"nil realm file", nil, "rationale", "", never, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var rf *entity.RealmFile
			if tt.rf != nil {
				c := *tt.rf
				rf = &c
			}
			_, err := AddRealmNoteAt(dir, rf, tt.typ, "x", tt.ref, "github:alice", nil, tt.load)
			if (err != nil) != tt.wantErr {
				t.Errorf("err = %v, want error %v", err, tt.wantErr)
			}
		})
	}
}

// A sub-realm that is a link is RM008's: realm-lint fetches none of its
// pins, so RM035 checks no exclusion against them, and AddRealmNoteAt doesn't
// read them either.
func TestAddRealmNoteAt_LinkedSubRealmPinNotRead(t *testing.T) {
	const asvsID = "dev.steerspec.std.owasp.asvs.v5"
	link := []entity.StandardRef{{ID: "owasp.asvs", Relation: entity.RelationImplements, Realm: asvsID}}
	tmp := t.TempDir()
	root := filepath.Join(tmp, "root")
	writeManifest(t, root, &entity.RealmFile{Realm: entity.RealmMeta{ID: "dev.test", Version: "1.0.0", Standards: link}, SubRealms: []string{"ui"}})
	target := filepath.Join(tmp, "elsewhere")
	writeManifest(t, target, &entity.RealmFile{Realm: entity.RealmMeta{ID: "dev.test.ui", Version: "1.0.0"}, Dependencies: []entity.RealmDep{{RealmID: asvsID, Version: "2.0.0"}}})
	if err := os.Symlink(target, filepath.Join(root, "ui")); err != nil {
		t.Skipf("symlink: %v", err)
	}
	rf, err := entity.LoadRealm(filepath.Join(root, "realm.json"))
	if err != nil {
		t.Fatal(err)
	}
	load := func(entity.TreeRealm, entity.RealmDep) *entity.StandardRealm {
		t.Error("load called for the pin of a linked sub-realm")
		return nil
	}
	if _, err := AddRealmNoteAt(root, rf, "exclusion", "No UI.", "owasp.asvs:V9.9.9", "github:alice", nil, load); err != nil {
		t.Errorf("err = %v, want the exclusion added unchecked", err)
	}

	// Linted on its own, the linked sub-realm's pins are fetched, so its own
	// exclusion is checked against them.
	ui := filepath.Join(root, "ui")
	uiRF, err := entity.LoadRealm(filepath.Join(ui, "realm.json"))
	if err != nil {
		t.Fatal(err)
	}
	uiRF.Realm.Standards = link
	own := &entity.StandardRealm{ID: asvsID, Clauses: map[string][]string{"V1.1.1": nil}}
	loadOwn := func(r entity.TreeRealm, _ entity.RealmDep) *entity.StandardRealm {
		if r.Dir != ui {
			t.Errorf("load asked for a pin of %s", r.Dir)
		}
		return own
	}
	if _, err := AddRealmNoteAt(ui, uiRF, "exclusion", "No UI.", "owasp.asvs:V9.9.9", "github:alice", nil, loadOwn); err == nil || !strings.Contains(err.Error(), "STDREF-031") {
		t.Errorf("linked sub-realm's own exclusion: err = %v, want STDREF-031", err)
	}
	if _, err := AddRealmNoteAt(ui, uiRF, "exclusion", "No UI.", "owasp.asvs:V1.1.1", "github:alice", nil, loadOwn); err != nil {
		t.Errorf("linked sub-realm's own exclusion in its list: %v", err)
	}
}

// A sub-realm that repeats its parent's pin (RLM-027, RM032) is judged against
// the parent's pin when realm-lint runs on the tree's root, and against its
// own when realm-lint runs on the sub-realm alone, as the parent isn't
// fetched. AddRealmNoteAt refuses a clause that either list lacks, so that
// neither run reports the exclusion (RM035).
func TestAddRealmNoteAt_SubRealmRepeatsParentPin(t *testing.T) {
	const asvsID = "dev.steerspec.std.owasp.asvs.v5"
	pin := func(version string) []entity.RealmDep {
		return []entity.RealmDep{{RealmID: asvsID, Version: version, Source: "../asvs-" + version}}
	}
	link := []entity.StandardRef{{ID: "owasp.asvs", Relation: entity.RelationImplements, Realm: asvsID}}
	root := filepath.Join(t.TempDir(), "root")
	writeManifest(t, root, &entity.RealmFile{Realm: entity.RealmMeta{ID: "dev.test", Version: "1.0.0", Standards: link}, Dependencies: pin("1.0.0"), SubRealms: []string{"api"}})
	api := filepath.Join(root, "api")
	writeManifest(t, api, &entity.RealmFile{Realm: entity.RealmMeta{ID: "dev.test.api", Version: "1.0.0", Standards: link}, Dependencies: pin("2.0.0")})
	rf, err := entity.LoadRealm(filepath.Join(api, "realm.json"))
	if err != nil {
		t.Fatal(err)
	}
	// V3.3.3 is in both lists; each of the others is in one only.
	v1 := &entity.StandardRealm{ID: asvsID, Clauses: map[string][]string{"V1.1.1": nil, "V3.3.3": nil}}
	v2 := &entity.StandardRealm{ID: asvsID, Clauses: map[string][]string{"V2.2.2": nil, "V3.3.3": nil}}

	tests := []struct {
		name string
		// ownRead is whether the sub-realm's own pin can be read.
		ownRead bool
		clause  string
		wantErr bool
	}{
		{"in both lists", true, "V3.3.3", false},
		{"in the parent's list only", true, "V1.1.1", true},
		{"in the sub-realm's list only", true, "V2.2.2", true},
		{"own pin unread, in the parent's list", false, "V1.1.1", false},
		{"own pin unread, not in the parent's list", false, "V2.2.2", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			read := map[string]bool{}
			load := func(r entity.TreeRealm, dep entity.RealmDep) *entity.StandardRealm {
				read[r.Dir] = true
				switch {
				case r.Dir == root && dep.Version == "1.0.0":
					return v1
				case r.Dir == api && dep.Version == "2.0.0" && tt.ownRead:
					return v2
				case r.Dir == api && dep.Version == "2.0.0":
					return nil
				}
				t.Errorf("load asked for %s at %s", dep.Version, r.Dir)
				return nil
			}
			c := *rf
			_, err := AddRealmNoteAt(api, &c, "exclusion", "No API.", "owasp.asvs:"+tt.clause, "github:alice", nil, load)
			if tt.wantErr != (err != nil && strings.Contains(err.Error(), "STDREF-031")) {
				t.Errorf("err = %v, want STDREF-031 %v", err, tt.wantErr)
			}
			if !read[root] || !read[api] {
				t.Errorf("pins read %v, want the parent's and the sub-realm's", read)
			}
		})
	}
}
