package rulediff

import (
	"bytes"
	"encoding/json"
	"slices"
	"testing"

	"github.com/SteerSpec/strspc-manager/src/entity"
	"github.com/SteerSpec/strspc-manager/src/result"
)

// nestedTree returns TOP > MID > LEAF, with a sibling SIB in TOP, each at
// version 1.0.0.
func nestedTree() *entity.File {
	ent := func(id string) entity.File {
		return entity.File{
			Entity:  entity.Entity{ID: id, Title: id},
			RuleSet: entity.RuleSet{Version: "1.0.0", Timestamp: "2026-01-01T00:00:00Z"},
			Rules:   []entity.Rule{{ID: id + "-001", State: "D", Body: "b", Revision: 1, AddedBy: "github:a", AddedAt: "2026-01-01"}},
			Notes:   []entity.Note{},
		}
	}
	mid := ent("MID")
	mid.SubEntities = []entity.File{ent("LEAF")}
	top := ent("TOP")
	top.SubEntities = []entity.File{mid, ent("SIB")}
	return &top
}

// bump raises the version of f and sets a later timestamp.
func bump(f *entity.File) {
	f.RuleSet.Version, f.RuleSet.Timestamp = "1.1.0", "2026-02-01T00:00:00Z"
}

// editLeaf edits LEAF's Draft rule, as a change to LEAF's Rule Set Hash.
func editLeaf(top *entity.File) *entity.File {
	leaf := &top.SubEntities[0].SubEntities[0]
	leaf.Rules[0].Body, leaf.Rules[0].Revision = "edited", 2
	return leaf
}

// cloneTree deep-copies f through JSON.
func cloneTree(t *testing.T, f *entity.File) *entity.File {
	t.Helper()
	data, err := json.Marshal(f)
	if err != nil {
		t.Fatal(err)
	}
	var out entity.File
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatal(err)
	}
	return &out
}

// versionDiags returns the RD007 and RD009 diagnostics of res as "code path".
func versionDiags(res *result.Result) []string {
	var out []string
	for _, d := range res.Diagnostics {
		if d.Code == "RD007" || d.Code == "RD009" {
			if d.Severity != result.Error {
				out = append(out, d.Code+" not an Error")
			}
			out = append(out, d.Code+" "+d.Path)
		}
	}
	return out
}

// A change that changes the Rule Set Hash of an Entity raises its Rule Set
// Version (RSTVRS-005), a contained Entity too, matched by its ID. The hash
// covers the Entities it contains, so an edit to LEAF raises MID and TOP, and
// leaves SIB alone (RSTVRS-005/02).
func TestDiff_ContainedEntityVersion(t *testing.T) {
	const (
		leafV, leafT = "TOP > MID > LEAF/rule_set.version", "TOP > MID > LEAF/rule_set.timestamp"
		midV, midT   = "TOP > MID/rule_set.version", "TOP > MID/rule_set.timestamp"
	)
	for _, tc := range []struct {
		name string
		edit func(head *entity.File)
		want []string
	}{
		{"every changed Entity raised", func(h *entity.File) {
			bump(editLeaf(h))
			bump(&h.SubEntities[0])
		}, nil},
		{"contained Entity not raised", func(h *entity.File) {
			editLeaf(h)
			bump(&h.SubEntities[0])
		}, []string{"RD007 " + leafV, "RD009 " + leafT}},
		{"contained Entity lowered", func(h *entity.File) {
			leaf := editLeaf(h)
			leaf.RuleSet.Version, leaf.RuleSet.Timestamp = "0.9.0", "2026-02-01T00:00:00Z"
			bump(&h.SubEntities[0])
		}, []string{"RD007 " + leafV}},
		{"containing Entity not raised", func(h *entity.File) {
			bump(editLeaf(h))
		}, []string{"RD007 " + midV, "RD009 " + midT}},
		{"only the version raised", func(h *entity.File) {
			h.SubEntities[0].RuleSet.Version = "1.0.1"
		}, []string{"RD009 " + midT}},
		{"only the top Entity changed", func(h *entity.File) {
			h.Rules[0].Body, h.Rules[0].Revision = "edited", 2
		}, nil},
		{"new contained Entity", func(h *entity.File) {
			h.SubEntities[0].SubEntities = append(h.SubEntities[0].SubEntities, entity.File{
				Entity:  entity.Entity{ID: "NEW", Title: "NEW"},
				RuleSet: entity.RuleSet{Version: "0.1.0", Timestamp: "2026-02-01T00:00:00Z"},
			})
			bump(&h.SubEntities[0])
		}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			base := nestedTree()
			head := cloneTree(t, base)
			bump(head)
			tc.edit(head)
			baseData, err := json.Marshal(base)
			if err != nil {
				t.Fatal(err)
			}
			headData, err := json.Marshal(head)
			if err != nil {
				t.Fatal(err)
			}
			for name, res := range map[string]*result.Result{
				"Diff":      New().Diff(base, head),
				"DiffBytes": New().DiffBytes(baseData, headData),
			} {
				if got := versionDiags(res); !slices.Equal(got, tc.want) {
					t.Errorf("%s: got %v, want %v", name, got, tc.want)
				}
			}
		})
	}
}

// A file reformatted with no other change still draws RD007 and RD009 for its
// own Entity, and none for a contained Entity, whose hash is unchanged.
func TestCompare_WhitespaceOnlyChange(t *testing.T) {
	baseData, err := json.Marshal(nestedTree())
	if err != nil {
		t.Fatal(err)
	}
	var headData bytes.Buffer
	if err := json.Indent(&headData, baseData, "", "  "); err != nil {
		t.Fatal(err)
	}
	got := versionDiags(Compare(baseData, headData.Bytes()))
	want := []string{"RD007 TOP/rule_set.version", "RD009 TOP/rule_set.timestamp"}
	if !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

// The version checks of contained Entities come after those of the file's own
// Entity and before RD008, in file order.
func TestDiffBytes_ContainedVersionOrder(t *testing.T) {
	base := nestedTree()
	head := cloneTree(t, base)
	editLeaf(head)
	head.SubEntities[1].Rules[0].Body, head.SubEntities[1].Rules[0].Revision = "edited", 2
	head.RuleSet.Hash = ptr("blake3:stale")
	baseData, err := json.Marshal(base)
	if err != nil {
		t.Fatal(err)
	}
	headData, err := json.Marshal(head)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, d := range New().DiffBytes(baseData, headData).Diagnostics {
		got = append(got, d.Code+" "+d.Path)
	}
	want := []string{
		"RD007 TOP/rule_set.version", "RD009 TOP/rule_set.timestamp",
		"RD007 TOP > MID/rule_set.version", "RD009 TOP > MID/rule_set.timestamp",
		"RD007 TOP > MID > LEAF/rule_set.version", "RD009 TOP > MID > LEAF/rule_set.timestamp",
		"RD007 TOP > SIB/rule_set.version", "RD009 TOP > SIB/rule_set.timestamp",
		"RD008 TOP/rule_set.hash",
	}
	if !slices.Equal(got, want) {
		t.Errorf("got %v\nwant %v", got, want)
	}
}
