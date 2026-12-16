package rulediff

import (
	"strings"
	"testing"

	"github.com/SteerSpec/strspc-manager/src/entity"
)

// long is a note content of n code points.
func long(n int) string { return strings.Repeat("a", n) }

// rationaleNote is a rationale of TSTENT-001 at revision rev.
func rationaleNote(content string, rev int) entity.Note {
	return entity.Note{
		ID: "TSTENT-001/02", RuleRef: "TSTENT-001", Type: entity.NoteTypeRationale, Content: content,
		AddedBy: "test@example.com", AddedAt: "2026-01-01", Revision: rev,
	}
}

// RD038 (NTE-050): a note other than `structured` holds at most 800 code
// points after a change that adds it or changes its content or type.
func TestRD038_NewNote(t *testing.T) {
	for _, tc := range []struct {
		name string
		note entity.Note
		want bool
	}{
		{"800 code points", rationaleNote(long(800), 0), false},
		{"801 code points", rationaleNote(long(801), 0), true},
		{"800 two-byte code points", rationaleNote(strings.Repeat("é", 800), 0), false},
		{"801 two-byte code points", rationaleNote(strings.Repeat("é", 801), 0), true},
		{"structured", entity.Note{ID: "TSTENT-001/02", RuleRef: "TSTENT-001", Type: entity.NoteTypeStructured, Content: long(950), AddedBy: "test@example.com", AddedAt: "2026-01-01"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			base := makeBase()
			head := makeHead(base)
			head.Notes = append(head.Notes, tc.note)
			if got := hasDiag(New().Diff(base, head), "RD038"); got != tc.want {
				t.Errorf("RD038 = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestRD038_ChangedNote(t *testing.T) {
	for _, tc := range []struct {
		name   string
		base   entity.Note
		mutate func(n *entity.Note)
		want   bool
	}{
		// NTE-050/02: a word corrected in a long note, left long.
		{"content edited, left long", rationaleNote(long(950), 0), func(n *entity.Note) { n.Content = long(949) + "b"; n.Revision = 1 }, true},
		// NTE-050/02: retyped, content as it was.
		{"retyped, left long", rationaleNote(long(950), 0), func(n *entity.Note) { n.Type = entity.NoteTypeClarification; n.Revision = 1 }, true},
		{"retyped from structured, left long", entity.Note{ID: "TSTENT-001/02", RuleRef: "TSTENT-001", Type: entity.NoteTypeStructured, Content: long(950), AddedBy: "test@example.com", AddedAt: "2026-01-01"}, func(n *entity.Note) { n.Type = entity.NoteTypeRationale; n.Revision = 1 }, true},
		{"retyped to structured", rationaleNote(long(950), 0), func(n *entity.Note) { n.Type = entity.NoteTypeStructured; n.Revision = 1 }, false},
		// NTE-050/03: shortened.
		{"shortened to 780", rationaleNote(long(950), 0), func(n *entity.Note) { n.Content = long(780); n.Revision = 1 }, false},
		{"grown past 800", rationaleNote(long(10), 0), func(n *entity.Note) { n.Content = long(801); n.Revision = 1 }, true},
		// NTE-050/03: a long note the change leaves as it is.
		{"untouched", rationaleNote(long(950), 0), func(*entity.Note) {}, false},
		{"only moved to another rule", rationaleNote(long(950), 0), func(n *entity.Note) { n.RuleRef = "TSTENT-002" }, false},
		{"only added_by changed", rationaleNote(long(950), 0), func(n *entity.Note) { n.AddedBy = "TEST@example.com" }, false},
		// Append-only notes never reach the revision check (RD012, RD016),
		// and are held to the limit all the same.
		{"append-only edited, left long", entity.Note{ID: "TSTENT-001/02", RuleRef: "TSTENT-001", Type: "changelog", Content: long(950), AddedBy: "test@example.com", AddedAt: "2026-01-01"}, func(n *entity.Note) { n.Content = long(951) }, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			base := makeBase()
			base.Notes = append(base.Notes, tc.base)
			head := makeHead(base)
			tc.mutate(&head.Notes[len(head.Notes)-1])
			if got := hasDiag(New().Diff(base, head), "RD038"); got != tc.want {
				t.Errorf("RD038 = %v, want %v", got, tc.want)
			}
		})
	}
}

// A standard note withdrawn to reference keeps its content (NTE-019, RD022),
// so one longer than 800 code points can't be withdrawn without RD038: the
// limit is applied as NTE-050/02 words it, to any retype.
func TestRD038_StandardWithdrawalLeftLong(t *testing.T) {
	base := makeBase()
	base.Notes = append(base.Notes, entity.Note{ID: "TSTENT-001/02", RuleRef: "TSTENT-001", Type: entity.NoteTypeStandard, Content: long(950), AddedBy: "test@example.com", AddedAt: "2026-01-01"})
	head := makeHead(base)
	head.Notes[1].Type = entity.NoteTypeReference
	head.Notes[1].Revision = 1
	res := New().Diff(base, head)
	if !hasDiag(res, "RD038") {
		t.Errorf("RD038 missing: %v", res.Diagnostics)
	}
	if hasDiag(res, "RD022") {
		t.Errorf("RD022 for a withdrawal that keeps its content: %v", res.Diagnostics)
	}
}

func TestRD038_NewEntity(t *testing.T) {
	head := makeBase()
	head.Notes = append(head.Notes, rationaleNote(long(801), 0))
	if !hasDiag(New().DiffNew(head), "RD038") {
		t.Error("RD038 missing for a long note of a new entity")
	}
	sub := makeBase()
	sub.Entity.ID = "SUBENT"
	sub.Notes[0].Content = long(801)
	parent := makeBase()
	parent.SubEntities = []entity.File{*sub}
	if !hasDiag(New().DiffNew(parent), "RD038") {
		t.Error("RD038 missing for a long note of a new sub-entity")
	}
}

func TestRD038_RealmNote(t *testing.T) {
	note := func(typ, content string, rev int) entity.RealmNote {
		return entity.RealmNote{ID: "REALM/001", Type: typ, Content: content, AddedBy: "github:alice", Revision: rev}
	}
	for _, tc := range []struct {
		name       string
		base, head []entity.RealmNote
		want       bool
	}{
		{"added, 800", nil, []entity.RealmNote{note("rationale", long(800), 0)}, false},
		{"added, 801", nil, []entity.RealmNote{note("rationale", long(801), 0)}, true},
		{"edited, left long", []entity.RealmNote{note("rationale", long(950), 0)}, []entity.RealmNote{note("rationale", long(951), 1)}, true},
		{"retyped, left long", []entity.RealmNote{note("rationale", long(950), 0)}, []entity.RealmNote{note("clarification", long(950), 1)}, true},
		{"shortened", []entity.RealmNote{note("rationale", long(950), 0)}, []entity.RealmNote{note("rationale", long(780), 1)}, false},
		{"untouched", []entity.RealmNote{note("rationale", long(950), 0)}, []entity.RealmNote{note("rationale", long(950), 0)}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			base := tree{"realm.json": manifestWith(t, tc.base...)}
			head := tree{"realm.json": manifestWith(t, tc.head...)}
			if got := hasDiag(compareTrees(t, base, head), "RD038"); got != tc.want {
				t.Errorf("RD038 = %v, want %v", got, tc.want)
			}
		})
	}
}
