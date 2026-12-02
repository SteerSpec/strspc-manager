package rulelint

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/SteerSpec/strspc-manager/src/entity"
	"github.com/SteerSpec/strspc-manager/src/result"
)

// nestedHashedFile returns TOP > MID > LEAF with every hash set as
// `strspc entity rehash --all` sets it (each Entity hashed over its own JSON),
// after edit has changed the tree.
func nestedHashedFile(t *testing.T, edit func(top *entity.File)) []byte {
	t.Helper()
	ent := func(id string) entity.File {
		return entity.File{
			Entity:  entity.Entity{ID: id, Title: id},
			RuleSet: entity.RuleSet{Version: "1.0.0", Timestamp: "2026-01-01T00:00:00Z"},
			Rules:   []entity.Rule{{ID: id + "-001", State: "D", Body: "b", Revision: 1}},
			Notes:   []entity.Note{},
		}
	}
	var rehash func(f *entity.File)
	rehash = func(f *entity.File) {
		for i := range f.SubEntities {
			rehash(&f.SubEntities[i])
		}
		data, err := json.Marshal(f)
		if err != nil {
			t.Fatal(err)
		}
		h, err := entity.ComputeHash(data)
		if err != nil {
			t.Fatal(err)
		}
		f.RuleSet.Hash = &h
	}
	mid := ent("MID")
	mid.SubEntities = []entity.File{ent("LEAF")}
	top := ent("TOP")
	top.SubEntities = []entity.File{mid}
	rehash(&top)
	if edit != nil {
		edit(&top)
	}
	data, err := json.Marshal(top)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func rl011Paths(res *result.Result) []string {
	var paths []string
	for _, d := range res.Diagnostics {
		if d.Code == "RL011" {
			paths = append(paths, d.Path)
		}
	}
	return paths
}

func TestRL011_ContainedEntities(t *testing.T) {
	wrong := "blake3:" + strings.Repeat("0", 64)
	tests := []struct {
		name string
		edit func(top *entity.File)
		want []string
	}{
		{"all hashes right", nil, nil},
		{"wrong hash one level down", func(top *entity.File) {
			top.SubEntities[0].RuleSet.Hash = &wrong
		}, []string{"TOP > MID/rule_set.hash"}},
		{"wrong hash two levels down", func(top *entity.File) {
			top.SubEntities[0].SubEntities[0].RuleSet.Hash = &wrong
		}, []string{"TOP > MID > LEAF/rule_set.hash"}},
		{"stale hash after an edit two levels down", func(top *entity.File) {
			top.SubEntities[0].SubEntities[0].Rules[0].Body = "changed"
		}, []string{"TOP/rule_set.hash", "TOP > MID/rule_set.hash", "TOP > MID > LEAF/rule_set.hash"}},
		{"malformed hash", func(top *entity.File) {
			bad := "sha256:abc"
			top.SubEntities[0].RuleSet.Hash = &bad
		}, []string{"TOP > MID/rule_set.hash"}},
		// LEAF's hash is nulled in MID's and TOP's hashes either way, so
		// nulling it changes no other hash; a null hash itself is not
		// reported (RSTHSH-007 is Draft, #453).
		{"null hash is not reported", func(top *entity.File) {
			top.SubEntities[0].SubEntities[0].RuleSet.Hash = nil
		}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res := New().LintBytes(context.Background(), nestedHashedFile(t, tt.edit))
			got := rl011Paths(res)
			if strings.Join(got, "|") != strings.Join(tt.want, "|") {
				t.Fatalf("RL011 paths:\n got %q\nwant %q\n%v", got, tt.want, res.Diagnostics)
			}
		})
	}
}
