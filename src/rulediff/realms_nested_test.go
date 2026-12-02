package rulediff

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SteerSpec/strspc-manager/src/internal/realmkind"
	"github.com/SteerSpec/strspc-manager/src/result"
)

// oracleRD028Root is the original algorithm, trying every root prefix of rel
// with a Finder of its own: the root of the first RD028 for the file, or ""
// when there is none.
func oracleRD028Root(baseDir, headDir, rel string) string {
	file := filepath.FromSlash(rel)
	root, rest := ".", rel
	for {
		base := realmkind.New(filepath.Join(baseDir, filepath.FromSlash(root)))
		head := realmkind.New(filepath.Join(headDir, filepath.FromSlash(root)))
		if base.KindOf(filepath.Join(baseDir, file)) != head.KindOf(filepath.Join(headDir, file)) {
			return root
		}
		dir, below, ok := strings.Cut(rest, "/")
		if !ok {
			return ""
		}
		if root == "." {
			root = dir
		} else {
			root += "/" + dir
		}
		rest = below
	}
}

// RD028 for a manifest on a nested directory, or in the file's own, names the
// same root as trying every root prefix does: skipping the roots between two
// manifests misses none where the kind changes.
func TestCompareRealms_NestedManifestRD028MatchesEveryRoot(t *testing.T) {
	const (
		file   = "d1/d2/d3/APP.json"
		nested = "d1/d2/realm.json"
		own    = "d1/d2/d3/realm.json"
	)
	ent := tree{file: someEntity}
	for _, tc := range []struct {
		name       string
		base, head tree
		want       string // the root RD028 names; "" for none
	}{
		{"nested added standard", ent, ent.with(tree{nested: stdRealm}), "."},
		{"nested code to standard", ent.with(tree{nested: codeRealm}), ent.with(tree{nested: stdRealm}), "."},
		{"nested standard removed", ent.with(tree{nested: stdRealm}), ent, "."},
		{"nested added under a code root", ent.with(tree{"realm.json": codeRealm}), ent.with(tree{"realm.json": codeRealm, nested: stdRealm}), "d1"},
		{"nested code to standard under a code root", ent.with(tree{"realm.json": codeRealm, nested: codeRealm}), ent.with(tree{"realm.json": codeRealm, nested: stdRealm}), "d1"},
		{"own added standard", ent, ent.with(tree{own: stdRealm}), "."},
		{"own code to standard", ent.with(tree{own: codeRealm}), ent.with(tree{own: stdRealm}), "."},
		{"own added under a nested code manifest", ent.with(tree{nested: codeRealm}), ent.with(tree{nested: codeRealm, own: stdRealm}), "d1/d2/d3"},
		{"own standard removed under a nested code manifest", ent.with(tree{nested: codeRealm, own: stdRealm}), ent.with(tree{nested: codeRealm}), "d1/d2/d3"},
		{"own code removed under a nested standard manifest", ent.with(tree{nested: stdRealm, own: codeRealm}), ent.with(tree{nested: stdRealm}), "."},
		{"unchanged", ent.with(tree{nested: stdRealm}), ent.with(tree{nested: stdRealm}), ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			baseDir, headDir := tc.base.write(t), tc.head.write(t)
			if got := oracleRD028Root(baseDir, headDir, file); got != tc.want {
				t.Fatalf("every root tried: RD028 at %q, want %q", got, tc.want)
			}
			var got []result.Diagnostic
			for _, d := range CompareRealms(baseDir, headDir).Diagnostics {
				if d.Code == "RD028" && d.Path == file {
					got = append(got, d)
				}
			}
			switch {
			case tc.want == "" && len(got) != 0:
				t.Errorf("want no RD028 for %s, got %v", file, got)
			case tc.want != "" && (len(got) != 1 || !strings.Contains(got[0].Message, fmt.Sprintf("for a source rooted at %q", tc.want))):
				t.Errorf("want one RD028 for a source rooted at %q, got %v", tc.want, got)
			}
		})
	}
}
