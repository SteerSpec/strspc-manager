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
// base declares.
func TestRD037_RealmNote(t *testing.T) {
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
			base := tree{"realm.json": manifestWith(t, note("github:alice"))}
			head := tree{"realm.json": manifestWith(t, note(tc.to))}
			res := compareTrees(t, base, head, WithContributors(renamedContributors))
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
