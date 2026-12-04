package rulediff

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/SteerSpec/strspc-manager/src/entity"
)

func alignRealm(id string, contributors, subRealms []string, notes ...entity.RealmNote) string {
	r := map[string]any{"id": id}
	if contributors != nil {
		var list []map[string]string
		for _, c := range contributors {
			list = append(list, map[string]string{"id": c})
		}
		r["contributors"] = list
	}
	data, _ := json.Marshal(map[string]any{"realm": r, "sub_realms": subRealms, "notes": notes})
	return string(data)
}

func alignEntity(id, addedBy string) string {
	data, _ := json.Marshal(entity.File{
		Entity:  entity.Entity{ID: id, Title: id},
		RuleSet: entity.RuleSet{Version: "0.1.0", Timestamp: "2026-01-01T00:00:00Z"},
		Rules:   []entity.Rule{{ID: id + "-001", State: "D", Body: "x", AddedBy: addedBy, AddedAt: "2026-01-01"}},
		Notes:   []entity.Note{},
	})
	return string(data)
}

// A new sub-realm takes the base list of its nearest ancestor the base holds,
// however many new Realms lie between them (CTRB-006), for its Realm Notes as
// for its entity files.
func TestRD023_NewSubRealmTwoDeep(t *testing.T) {
	base := tree{"realm.json": alignRealm("org", []string{"github:alice"}, nil)}
	for _, tc := range []struct {
		name, by string
		want     bool
	}{{"listed", "github:alice", false}, {"not listed", "github:mallory", true}} {
		t.Run(tc.name, func(t *testing.T) {
			note := entity.RealmNote{ID: "REALM/001", Type: "rationale", Content: "x", AddedBy: tc.by}
			head := tree{
				"realm.json":     alignRealm("org", []string{"github:alice"}, []string{"a"}),
				"a/realm.json":   alignRealm("org.a", nil, []string{"b"}),
				"a/b/realm.json": alignRealm("org.a.b", nil, nil, note),
				"a/b/NEW.json":   alignEntity("NEW", tc.by),
			}
			var paths []string
			for _, d := range rd023(CompareDir(base.write(t), head.write(t))) {
				paths = append(paths, d.Path)
			}
			want := []string(nil)
			if tc.want {
				want = []string{"a/b/realm.json/notes/REALM/001", "NEW/NEW-001"}
			}
			if !slices.Equal(sortedCopy(paths), sortedCopy(want)) {
				t.Errorf("RD023 paths = %q, want %q", paths, want)
			}
		})
	}
}

func sortedCopy(s []string) []string { return slices.Sorted(slices.Values(s)) }

// A file moved into another Realm is new where it lands and deleted where it
// was, so CompareDir refuses the move (RD005) whatever the lists say.
func TestCompareDir_MoveIntoUnlistedRealm(t *testing.T) {
	base := tree{"realm.json": alignRealm("org", []string{"github:alice"}, nil), "X.json": alignEntity("XXX", "github:alice")}
	head := tree{"realm.json": alignRealm("org", []string{"github:alice"}, nil), "other/realm.json": alignRealm("other", nil, nil), "other/X.json": alignEntity("XXX", "github:alice")}
	assertHasCode(t, CompareDir(base.write(t), head.write(t)), "RD005")
}

// A base manifest that is a link fails the comparison (RD000), so a new note
// under it can't pass unchecked.
func TestCompareDir_SymlinkBaseManifest(t *testing.T) {
	baseDir := tree{"real.json": alignRealm("org", []string{"github:alice"}, nil), "X.json": alignEntity("XXX", "github:alice")}.write(t)
	if err := os.Symlink("real.json", filepath.Join(baseDir, "realm.json")); err != nil {
		t.Skip("symlinks unsupported:", err)
	}
	note := entity.RealmNote{ID: "REALM/001", Type: "rationale", Content: "x", AddedBy: "github:mallory"}
	head := tree{"realm.json": alignRealm("org", []string{"github:alice"}, nil, note), "X.json": alignEntity("XXX", "github:alice")}
	res := CompareDir(baseDir, head.write(t))
	if res.OK() {
		t.Fatalf("a linked base manifest passed: %v", res.Diagnostics)
	}
	assertHasCode(t, res, "RD000")
}
