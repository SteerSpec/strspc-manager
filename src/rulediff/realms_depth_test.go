package rulediff

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SteerSpec/strspc-manager/src/result"
)

// deepPath returns depth directories named d, joined by slashes.
func deepPath(depth int) string {
	return strings.TrimSuffix(strings.Repeat("d/", depth), "/")
}

// deepTrees returns a base and a head holding one entity file depth
// directories down, with a code Realm at the root and, depth/2 directories
// down, a manifest that base declares code and head standard.
func deepTrees(depth int) (base, head tree) {
	mid := deepPath(depth / 2)
	file := tree{deepPath(depth) + "/APP.json": someEntity, "realm.json": codeRealm}
	return file.with(tree{mid + "/realm.json": codeRealm}), file.with(tree{mid + "/realm.json": stdRealm})
}

// A file's kind is the same for every source root between two manifests, so
// compareFile looks it up once per manifest on the way rather than once per
// directory: a file 400 directories down cost over a second (bead
// strspc-manager-64m). The Finders made are counted, as each one walks from
// its root down to the file.
func TestCompareRealms_DeepFileLooksUpEachManifestOnce(t *testing.T) {
	const depth = 400
	base, head := deepTrees(depth)
	c := runRealms(base.write(t), head.write(t))

	// The manifest depth/2 down moves the file from a code Realm to a
	// Standard Realm for the sources that don't see the root's manifest: the
	// first is rooted at d.
	var rd028 []result.Diagnostic
	for _, d := range c.res.Diagnostics {
		if d.Code == "RD028" && d.Path == deepPath(depth)+"/APP.json" {
			rd028 = append(rd028, d)
		}
	}
	if len(rd028) != 1 || !strings.Contains(rd028[0].Message, `for a source rooted at "d"`) {
		t.Fatalf(`want one RD028 for a source rooted at "d", got %v`, c.res.Diagnostics)
	}

	// The roots tried: the tree's, and the one below each directory that
	// holds a manifest on either side (the root's and the one depth/2 down).
	const want = 3
	if got := len(c.headKinds); got > want {
		t.Errorf("head Finders = %d, want at most %d", got, want)
	}
	if got := len(c.baseKinds); got > want {
		t.Errorf("base Finders = %d, want at most %d", got, want)
	}
}

// manifestEverywhere returns tr with a code Realm's manifest in each of the
// depth directories on the way to its deep file.
func manifestEverywhere(tr tree, depth int) tree {
	out := tr.with(nil)
	for d := 1; d < depth; d++ {
		if d != depth/2 {
			out[deepPath(d)+"/realm.json"] = codeRealm
		}
	}
	return out
}

// Each manifest is read by several checks, and each read checked every
// directory on its way, so a manifest in each of 400 nested directories cost
// about 2s (bead strspc-manager-m48). A directory found real is checked once
// per comparison: at most once for each directory of each tree.
func TestCompareRealms_DeepManifestsCheckEachDirectoryOnce(t *testing.T) {
	const depth = 100
	base, head := deepTrees(depth)
	c := runRealms(manifestEverywhere(base, depth).write(t), manifestEverywhere(head, depth).write(t))
	if len(c.res.Diagnostics) == 0 {
		t.Fatal("want the RD028 deepTrees makes, got nothing")
	}
	// The manifests are read through c.dirs: the directories down to the
	// deepest, in each tree.
	if got, most := c.dirs.Checked(), 2*depth; got < depth || got > most {
		t.Errorf("checked %d directories, want %d to %d", got, depth, most)
	}
}

// A manifest is read once per comparison, as several checks read it; one
// that isn't there is looked for again on each read.
func TestCompareRealms_ManifestReadOnce(t *testing.T) {
	head := tree{"realm.json": codeRealm, "APP.json": someEntity}.write(t)
	c := runRealms(t.TempDir(), head)
	if err := os.Remove(filepath.Join(head, "realm.json")); err != nil {
		t.Fatal(err)
	}
	if data, err := c.readIn(c.head, "realm.json"); err != nil || string(data) != codeRealm {
		t.Errorf("manifest read again: %q, %v", data, err)
	}
	if data, _ := c.readIn(c.head, "sub/realm.json"); data != nil {
		t.Fatalf("no manifest: got %q", data)
	}
	if err := os.MkdirAll(filepath.Join(head, "sub"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(head, "sub", "realm.json"), []byte(codeChild), 0o600); err != nil {
		t.Fatal(err)
	}
	if data, err := c.readIn(c.head, "sub/realm.json"); err != nil || string(data) != codeChild {
		t.Errorf("manifest added: %q, %v", data, err)
	}
}

func BenchmarkCompareRealms_DeepManifests(b *testing.B) {
	base, head := deepTrees(400)
	baseDir, headDir := manifestEverywhere(base, 400).write(b), manifestEverywhere(head, 400).write(b)
	b.ResetTimer()
	for range b.N {
		CompareRealms(baseDir, headDir)
	}
}

func BenchmarkCompareRealms_Deep(b *testing.B) {
	base, head := deepTrees(400)
	baseDir, headDir := base.write(b), head.write(b)
	b.ResetTimer()
	for range b.N {
		CompareRealms(baseDir, headDir)
	}
}
