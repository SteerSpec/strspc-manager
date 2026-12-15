package rulediff

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/SteerSpec/strspc-manager/src/entity"
	"github.com/SteerSpec/strspc-manager/src/result"
)

func rd037(res *result.Result) []result.Diagnostic {
	var out []result.Diagnostic
	for _, d := range res.Diagnostics {
		if d.Code == "RD037" {
			out = append(out, d)
		}
	}
	return out
}

// renamedContributors lists alice under her old and her new login, both
// entries holding her numeric GitHub user ID, as a rename leaves them.
var renamedContributors = []entity.Contributor{
	{ID: "github:alice", GitHubID: 1},
	{ID: "github:alice-b", GitHubID: 1},
	{ID: "github:bob", GitHubID: 2},
	{ID: "github:carol"},
	{ID: "github:carol-b"},
}

// The added_by of a rule or note changes only to another identifier of the
// same contributor (CTRB-011): an entry of the Realm's contributors with the
// same github_id (CTRB-008), or the same GitHub login in another case.
func TestRD037_AddedByChanged(t *testing.T) {
	for _, tc := range []struct {
		name, from, to string
		list           []entity.Contributor
		want           bool
	}{
		{"unchanged", "github:alice", "github:alice", nil, false},
		{"same login in another case", "github:alice", "github:Alice", nil, false},
		{"renamed, entries share the numeric ID", "github:alice", "github:alice-b", renamedContributors, false},
		{"legacy value repaired", "@alice", "github:alice", nil, false},
		{"legacy email repaired", "alice@example.com", "github:bob", renamedContributors, false},
		{"another person", "github:alice", "github:bob", renamedContributors, true},
		{"no contributors declared", "github:alice", "github:alice-b", nil, true},
		{"entries without a numeric ID", "github:carol", "github:carol-b", renamedContributors, true},
		{"new identifier not listed", "github:alice", "github:mallory", renamedContributors, true},
		{"emptied", "github:alice", "", renamedContributors, true},
		{"made invalid", "github:alice", "@alice", renamedContributors, true},
		{"legacy value emptied", "@alice", "", renamedContributors, true},
		{"legacy value to another legacy value", "@alice", "@bob", nil, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			base := makeBase()
			base.Rules[1].AddedBy = tc.from
			base.Notes = append(base.Notes, entity.Note{
				ID: "TSTENT-002/01", RuleRef: "TSTENT-002", Type: "rationale", Content: "Why", AddedBy: tc.from, AddedAt: "2026-01-01",
			})
			head := makeHead(base)
			head.Rules[1].AddedBy = tc.to
			head.Notes[1].AddedBy = tc.to
			got := rd037(New(WithContributors(tc.list)).Diff(base, head))
			if !tc.want {
				if len(got) != 0 {
					t.Fatalf("RD037: %v", got)
				}
				return
			}
			if len(got) != 2 {
				t.Fatalf("RD037 = %v, want one for the rule and one for the note", got)
			}
			for i, path := range []string{"TSTENT/TSTENT-002", "TSTENT/notes/TSTENT-002/01"} {
				d := got[i]
				if d.Severity != result.Error || d.Path != path || !strings.Contains(d.Message, "CTRB-011") {
					t.Errorf("RD037[%d] = %+v", i, d)
				}
			}
		})
	}
}

// An override_ack note never changes (NTE-044): RD033 reports an added_by
// change there, and RD037 does not report it again.
func TestRD037_LeavesOverrideAcksToRD033(t *testing.T) {
	base := makeBase()
	base.Notes = append(base.Notes, entity.Note{
		ID: "TSTENT-002/01", RuleRef: "TSTENT-002", Type: entity.NoteTypeOverrideAck, Content: "0", AddedBy: "github:alice", AddedAt: "2026-01-01",
	})
	head := makeHead(base)
	head.Notes[1].AddedBy = "github:bob"
	res := New().Diff(base, head)
	assertHasCode(t, res, "RD033")
	assertNoCode(t, res, "RD037")
}

// The rules and notes of a contained entity are held to it too, and DiffBytes
// runs it as Diff does.
func TestRD037_ContainedEntity(t *testing.T) {
	sub := entity.File{
		Entity:  entity.Entity{ID: "SUB", Title: "Sub"},
		RuleSet: entity.RuleSet{Version: "0.1.0", Timestamp: "2026-01-01T00:00:00Z"},
		Rules:   []entity.Rule{{ID: "SUB-001", State: "P", Body: "Sub rule", AddedBy: "github:alice", AddedAt: "2026-01-01"}},
	}
	base := makeBase()
	base.SubEntities = []entity.File{sub}
	head := makeHead(base)
	headSub := sub
	headSub.Rules = []entity.Rule{sub.Rules[0]}
	headSub.Rules[0].AddedBy = "github:bob"
	head.SubEntities = []entity.File{headSub}
	got := rd037(New().Diff(base, head))
	if len(got) != 1 || got[0].Path != "TSTENT > SUB/SUB-001" {
		t.Fatalf("RD037 = %v, want one at TSTENT > SUB/SUB-001", got)
	}
	baseData, err := json.Marshal(base)
	if err != nil {
		t.Fatal(err)
	}
	headData, err := json.Marshal(head)
	if err != nil {
		t.Fatal(err)
	}
	if got := rd037(New().DiffBytes(baseData, headData)); len(got) != 1 {
		t.Fatalf("DiffBytes RD037 = %v, want one", got)
	}
}

// A Realm Note's added_by is held to it as well, against the contributors
// its Realm declares in base. Where that Realm declares none, the
// WithContributors list doesn't stand in for them: only a change of case
// passes.
func TestRD037_RealmNote(t *testing.T) {
	note := func(by string) entity.RealmNote {
		return entity.RealmNote{ID: "REALM/001", Type: "rationale", Content: "Because.", AddedBy: by}
	}
	for _, tc := range []struct {
		name, to string
		declared []entity.Contributor
		want     bool
	}{
		{"renamed", "github:alice-b", renamedContributors, false},
		{"another person", "github:bob", renamedContributors, true},
		{"case only, Realm declares none", "github:Alice", nil, false},
		{"renamed, Realm declares none", "github:alice-b", nil, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			base := tree{"realm.json": rd037Manifest(t, "a.b", tc.declared, nil, note("github:alice"))}
			head := tree{"realm.json": rd037Manifest(t, "a.b", tc.declared, nil, note(tc.to))}
			res := compareTrees(t, base, head, WithContributors(renamedContributors))
			if got := hasDiag(res, "RD037"); got != tc.want {
				t.Errorf("RD037 = %v, want %v: %v", got, tc.want, res.Diagnostics)
			}
		})
	}
}

// An entity file whose Realm declares no contributors in base is held to a
// change of case too, whatever the WithContributors list holds; one that no
// Realm holds in base is checked against that list.
func TestRD037_CallerListOnlyWhereNoBaseRealm(t *testing.T) {
	for _, tc := range []struct {
		name string
		base tree
		want bool
	}{
		{"Realm declares none", tree{"realm.json": rd037Manifest(t, "a.b", nil, nil), "TSTENT.json": rd037File(t, "github:alice")}, true},
		{"no Realm holds the file", tree{"TSTENT.json": rd037File(t, "github:alice")}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			head := tree{"TSTENT.json": rd037File(t, "github:alice-b")}
			if _, ok := tc.base["realm.json"]; ok {
				head["realm.json"] = tc.base["realm.json"]
			}
			res := CompareDir(tc.base.write(t), head.write(t), WithContributors(renamedContributors))
			if got := hasDiag(res, "RD037"); got != tc.want {
				t.Errorf("RD037 = %v, want %v: %v", got, tc.want, res.Diagnostics)
			}
		})
	}
}

// CompareDir reads the contributors from the base manifest, as RD023 does:
// a rename passes when base lists both logins with one github_id, and an entry
// added or a github_id changed in the same change doesn't count.
func TestRD037_CompareDirReadsBaseContributors(t *testing.T) {
	manifest := func(entries ...entity.Contributor) string {
		data, err := json.Marshal(map[string]any{"realm": map[string]any{"id": "a.b", "contributors": entries}})
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	file := func(by string) string {
		f := makeBase()
		f.Rules[1].AddedBy = by
		if by != "github:alice" {
			f.RuleSet.Version, f.RuleSet.Timestamp = "0.2.0", "2026-02-01T00:00:00Z"
		}
		data, err := json.Marshal(f)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	old := entity.Contributor{ID: "github:alice", GitHubID: 1}
	renamed := entity.Contributor{ID: "github:alice-b", GitHubID: 1}
	other := entity.Contributor{ID: "github:alice-b", GitHubID: 2}
	otherWithOldID := entity.Contributor{ID: "github:alice-b", GitHubID: 1}
	for _, tc := range []struct {
		name       string
		base, head string
		want       bool
	}{
		{"base lists both logins", manifest(old, renamed), manifest(old, renamed), false},
		{"second login added with the rewrite", manifest(old), manifest(old, renamed), true},
		{"github_id of the second entry changed with the rewrite", manifest(old, other), manifest(old, otherWithOldID), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			base := tree{"realm.json": tc.base, "TSTENT.json": file("github:alice")}
			head := tree{"realm.json": tc.head, "TSTENT.json": file("github:alice-b")}
			res := CompareDir(base.write(t), head.write(t))
			if got := hasDiag(res, "RD037"); got != tc.want {
				t.Errorf("RD037 = %v, want %v: %v", got, tc.want, res.Diagnostics)
			}
		})
	}
}

// rd037Manifest returns a manifest for the Realm id with the contributors
// entries, the sub-realms subs and the Realm Notes notes.
func rd037Manifest(t *testing.T, id string, entries []entity.Contributor, subs []string, notes ...entity.RealmNote) string {
	t.Helper()
	realm := map[string]any{"id": id, "version": "1.0.0"}
	if len(entries) > 0 {
		realm["contributors"] = entries
	}
	doc := map[string]any{"realm": realm}
	if len(subs) > 0 {
		doc["sub_realms"] = subs
	}
	if len(notes) > 0 {
		doc["notes"] = notes
	}
	data, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// rd037File returns an entity file whose second rule was added by by.
func rd037File(t *testing.T, by string) string {
	t.Helper()
	f := makeBase()
	f.Rules[1].AddedBy = by
	if by != "github:alice" {
		f.RuleSet.Version, f.RuleSet.Timestamp = "0.2.0", "2026-02-01T00:00:00Z"
	}
	data, err := json.Marshal(f)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// RD037 takes the contributor list from the base Realm that holds the file:
// a manifest head adds beside the file, or a realm ID head sets at the path
// of the file's manifest, doesn't change which list it reads, and a base
// Realm that declares none keeps only a change of case.
func TestRD037_ListFromBaseRealmOfFile(t *testing.T) {
	declared := []entity.Contributor{{ID: "github:alice", GitHubID: 1}, {ID: "github:mallory", GitHubID: 2}}
	shared := []entity.Contributor{{ID: "github:alice", GitHubID: 9}, {ID: "github:mallory", GitHubID: 9}}
	for _, list := range []struct {
		name    string
		entries []entity.Contributor
	}{{"base Realm declares contributors", declared}, {"base Realm declares none", nil}} {
		t.Run(list.name, func(t *testing.T) {
			for _, tc := range []struct {
				name string
				head tree
			}{
				{"unchanged manifests", tree{
					"realm.json":       rd037Manifest(t, "a.b", list.entries, nil),
					"other/realm.json": rd037Manifest(t, "c.d", shared, nil),
					"x/TSTENT.json":    rd037File(t, "github:mallory"),
				}},
				{"manifest added beside the file", tree{
					"realm.json":       rd037Manifest(t, "a.b", list.entries, nil),
					"other/realm.json": rd037Manifest(t, "c.d", shared, nil),
					"x/realm.json":     rd037Manifest(t, "c.d.x", nil, nil),
					"x/TSTENT.json":    rd037File(t, "github:mallory"),
				}},
				{"manifest with its own contributors added beside the file", tree{
					"realm.json":       rd037Manifest(t, "a.b", list.entries, nil),
					"other/realm.json": rd037Manifest(t, "c.d", shared, nil),
					"x/realm.json":     rd037Manifest(t, "a.b.x", shared, nil),
					"x/TSTENT.json":    rd037File(t, "github:mallory"),
				}},
				{"realm ID changed at the same path", tree{
					"realm.json":       rd037Manifest(t, "c.d.x", list.entries, nil),
					"other/realm.json": rd037Manifest(t, "c.d", shared, nil),
					"x/TSTENT.json":    rd037File(t, "github:mallory"),
				}},
			} {
				t.Run(tc.name, func(t *testing.T) {
					base := tree{
						"realm.json":       rd037Manifest(t, "a.b", list.entries, nil),
						"other/realm.json": rd037Manifest(t, "c.d", shared, nil),
						"x/TSTENT.json":    rd037File(t, "github:alice"),
					}
					res := CompareDir(base.write(t), tc.head.write(t))
					if got := rd037(res); len(got) != 1 || got[0].Path != "TSTENT/TSTENT-002" {
						t.Errorf("RD037 = %v, want one at TSTENT/TSTENT-002: %v", got, res.Diagnostics)
					}
				})
			}
		})
	}
}

// A Realm Note's added_by is held to the list of the Realm whose manifest
// holds it in base: a realm ID head sets at that path doesn't change it.
func TestRD037_RealmNoteListFromBase(t *testing.T) {
	shared := []entity.Contributor{{ID: "github:alice", GitHubID: 9}, {ID: "github:mallory", GitHubID: 9}}
	note := func(by string) entity.RealmNote {
		return entity.RealmNote{ID: "REALM/001", Type: "rationale", Content: "Because.", AddedBy: by}
	}
	base := tree{
		"realm.json":       rd037Manifest(t, "a.b", nil, nil, note("github:alice")),
		"other/realm.json": rd037Manifest(t, "c.d", shared, nil),
	}
	for _, id := range []string{"a.b", "c.d.x", "c.d"} {
		t.Run(id, func(t *testing.T) {
			head := tree{
				"realm.json":       rd037Manifest(t, id, nil, nil, note("github:mallory")),
				"other/realm.json": rd037Manifest(t, "c.d", shared, nil),
			}
			if got := rd037(compareTrees(t, base, head)); len(got) != 1 || got[0].Path != "realm.json/notes/REALM/001" {
				t.Errorf("RD037 = %v, want one at realm.json/notes/REALM/001", got)
			}
		})
	}
}

// A sub-realm its parent lists in base uses the parent's contributors
// (CTRB-006), for its entity files and its Realm Notes alike. A manifest whose
// ID names a sub-realm the parent lists, but which is not in the directory
// below the parent's, is no sub-realm of it (RLM-011) and keeps its own list.
func TestRD037_SubRealmUsesBaseParentList(t *testing.T) {
	note := func(by string) entity.RealmNote {
		return entity.RealmNote{ID: "REALM/001", Type: "rationale", Content: "Because.", AddedBy: by}
	}
	for _, tc := range []struct {
		name, to string
		want     bool
	}{
		{"renamed", "github:alice-b", false},
		{"another person", "github:bob", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			base := tree{
				"realm.json":         rd037Manifest(t, "a.b", renamedContributors, []string{"app", "lone"}),
				"app/realm.json":     rd037Manifest(t, "a.b.app", nil, nil, note("github:alice")),
				"app/x/TSTENT.json":  rd037File(t, "github:alice"),
				"d/lone/realm.json":  rd037Manifest(t, "a.b.lone", nil, nil),
				"d/lone/TSTENT.json": rd037File(t, "github:alice"),
			}
			head := tree{
				"realm.json":         rd037Manifest(t, "a.b", renamedContributors, []string{"app", "lone"}),
				"app/realm.json":     rd037Manifest(t, "a.b.app", nil, nil, note(tc.to)),
				"app/x/TSTENT.json":  rd037File(t, tc.to),
				"d/lone/realm.json":  rd037Manifest(t, "a.b.lone", nil, nil),
				"d/lone/TSTENT.json": rd037File(t, tc.to),
			}
			// d/lone is no sub-realm of a.b, and declares none: only a
			// change of case passes there.
			got := rd037(CompareDir(base.write(t), head.write(t)))
			if want := map[bool]int{false: 1, true: 3}[tc.want]; len(got) != want {
				t.Errorf("RD037 = %v, want %d", got, want)
			}
		})
	}
}

// A manifest head removes from above the file doesn't change the list either:
// the Realm that holds the file in base declares none, so only a change of
// case passes, whatever the Realm above declares.
func TestRD037_ManifestRemovedInHead(t *testing.T) {
	shared := []entity.Contributor{{ID: "github:alice", GitHubID: 9}, {ID: "github:mallory", GitHubID: 9}}
	base := tree{
		"realm.json":    rd037Manifest(t, "a.b", shared, nil),
		"x/realm.json":  rd037Manifest(t, "a.b.x", nil, nil),
		"x/TSTENT.json": rd037File(t, "github:alice"),
	}
	head := tree{
		"realm.json":    rd037Manifest(t, "a.b", shared, nil),
		"x/TSTENT.json": rd037File(t, "github:mallory"),
	}
	res := CompareDir(base.write(t), head.write(t))
	if got := rd037(res); len(got) != 1 || got[0].Path != "TSTENT/TSTENT-002" {
		t.Errorf("RD037 = %v, want one at TSTENT/TSTENT-002: %v", got, res.Diagnostics)
	}
}

// Compare, DiffBytes and Diff read the WithAddedByContributors list for RD037
// when it is given, in place of the WithContributors one, which they read
// otherwise. An empty list given that way passes only a change of case.
func TestRD037_WithAddedByContributors(t *testing.T) {
	declaresNone := []entity.Contributor{}
	for _, tc := range []struct {
		name string
		opts []Option
		want bool
	}{
		{"WithContributors only", []Option{WithContributors(renamedContributors)}, false},
		{"neither", nil, true},
		{"base list wins over WithContributors", []Option{WithContributors(renamedContributors), WithAddedByContributors(declaresNone)}, true},
		{"base list given alone", []Option{WithAddedByContributors(renamedContributors)}, false},
		{"base list with WithContributors naming none", []Option{WithContributors(nil), WithAddedByContributors(renamedContributors)}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			base := []byte(rd037File(t, "github:alice"))
			head := []byte(rd037File(t, "github:alice-b"))
			if got := hasDiag(Compare(base, head, tc.opts...), "RD037"); got != tc.want {
				t.Errorf("Compare RD037 = %v, want %v", got, tc.want)
			}
			if got := hasDiag(New(tc.opts...).DiffBytes(base, head), "RD037"); got != tc.want {
				t.Errorf("DiffBytes RD037 = %v, want %v", got, tc.want)
			}
			b, h := makeBase(), makeBase()
			b.Rules[1].AddedBy, h.Rules[1].AddedBy = "github:alice", "github:alice-b"
			h.RuleSet.Version, h.RuleSet.Timestamp = "0.2.0", "2026-02-01T00:00:00Z"
			if got := hasDiag(New(tc.opts...).Diff(b, h), "RD037"); got != tc.want {
				t.Errorf("Diff RD037 = %v, want %v", got, tc.want)
			}
		})
	}
}

// CompareDir sets RD037's list from the base Realm that holds the file, over
// a WithAddedByContributors list the caller gives, and uses the caller's list
// where no Realm holds the file in base.
func TestRD037_CompareDirSetsAddedByList(t *testing.T) {
	for _, tc := range []struct {
		name string
		base tree
		want bool
	}{
		{"Realm declares none", tree{"realm.json": rd037Manifest(t, "a.b", nil, nil), "TSTENT.json": rd037File(t, "github:alice")}, true},
		{"no Realm holds the file", tree{"TSTENT.json": rd037File(t, "github:alice")}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			head := tree{"TSTENT.json": rd037File(t, "github:alice-b")}
			if m, ok := tc.base["realm.json"]; ok {
				head["realm.json"] = m
			}
			res := CompareDir(tc.base.write(t), head.write(t), WithAddedByContributors(renamedContributors))
			if got := hasDiag(res, "RD037"); got != tc.want {
				t.Errorf("RD037 = %v, want %v: %v", got, tc.want, res.Diagnostics)
			}
		})
	}
}
