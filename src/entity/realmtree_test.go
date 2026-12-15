package entity

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestIsSubRealmName(t *testing.T) {
	for name, want := range map[string]bool{
		"api": true, "": false, ".": false, "..": false, "../x": false, "a/b": false, `a\b`: false, "/abs": false,
	} {
		if got := IsSubRealmName(name); got != want {
			t.Errorf("IsSubRealmName(%q) = %v, want %v", name, got, want)
		}
	}
}

// dirs returns the directories of tree, in order.
func dirs(tree []TreeRealm) []string {
	var out []string
	for _, r := range tree {
		out = append(out, r.Dir)
	}
	return out
}

func TestRealmTree(t *testing.T) {
	tmp := t.TempDir()
	root := filepath.Join(tmp, "root")
	// gone has no manifest (RM009) and ../x names no directory inside the
	// Realm (RM008): both are left out.
	writeRealm(t, root, "dev.test", `["api","gone","../x","web"]`, "")
	api, web := filepath.Join(root, "api"), filepath.Join(root, "web")
	writeRealm(t, api, "dev.test.api", "null", "")
	writeRealm(t, web, "dev.test.web", "null", "")

	t.Run("root", func(t *testing.T) {
		rf, err := LoadRealm(filepath.Join(root, "realm.json"))
		if err != nil {
			t.Fatal(err)
		}
		tree, self := RealmTree(root, rf)
		if want := []string{root, api, web}; !slices.Equal(dirs(tree), want) || self != 0 || tree[0].Manifest != rf {
			t.Errorf("tree %v, self %d: want %v, 0, rf first", dirs(tree), self, want)
		}
	})
	t.Run("sub-realm", func(t *testing.T) {
		rf, err := LoadRealm(filepath.Join(web, "realm.json"))
		if err != nil {
			t.Fatal(err)
		}
		rf.Realm.Title = "changed in memory"
		tree, self := RealmTree(web, rf)
		if want := []string{root, api, web}; !slices.Equal(dirs(tree), want) || self != 2 || tree[2].Manifest != rf {
			t.Errorf("tree %v, self %d: want %v, 2, rf at 2", dirs(tree), self, want)
		}
		if tree[0].Manifest.Realm.ID != "dev.test" {
			t.Errorf("root %q, want dev.test", tree[0].Manifest.Realm.ID)
		}
	})
	t.Run("lone Realm", func(t *testing.T) {
		rf := &RealmFile{Realm: RealmMeta{ID: "dev.lone"}}
		tree, self := RealmTree(t.TempDir(), rf)
		if len(tree) != 1 || self != 0 || tree[0].Manifest != rf {
			t.Errorf("tree %v, self %d: want rf alone", dirs(tree), self)
		}
	})
}

func TestDependencyScope(t *testing.T) {
	tree := []TreeRealm{{Dir: "root"}, {Dir: "a"}, {Dir: "b"}, {Dir: "c"}}
	for self, want := range map[int][]string{
		0: {"root", "a", "b", "c"},
		1: {"root", "a", "b", "c"},
		2: {"root", "b", "a", "c"},
		3: {"root", "c", "a", "b"},
	} {
		if got := dirs(DependencyScope(tree, self)); !slices.Equal(got, want) {
			t.Errorf("self %d: %v, want %v", self, got, want)
		}
	}
}

func TestNearestDeclaration(t *testing.T) {
	pin := func(v string) *RealmFile {
		return &RealmFile{Dependencies: []RealmDep{{RealmID: "dev.other", Version: "9.0.0"}, {RealmID: "dev.std", Version: v}}}
	}
	scope := []TreeRealm{{Dir: "root", Manifest: &RealmFile{}}, {Dir: "a", Manifest: pin("1.0.0")}, {Dir: "b", Manifest: pin("2.0.0")}}
	r, dep, ok := NearestDeclaration(scope, "dev.std")
	if !ok || r.Dir != "a" || dep.Version != "1.0.0" {
		t.Errorf("got %s %+v %v, want a's pin 1.0.0", r.Dir, dep, ok)
	}
	if _, _, ok := NearestDeclaration(scope, "dev.none"); ok {
		t.Error("found a dependency no Realm declares")
	}
}

func TestIsSubRealmDir(t *testing.T) {
	tmp := t.TempDir()
	dir := filepath.Join(tmp, "dir")
	file := filepath.Join(tmp, "file")
	link := filepath.Join(tmp, "link")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(dir, link); err != nil {
		t.Skipf("symlink: %v", err)
	}
	for path, want := range map[string]bool{dir: true, file: false, link: false, filepath.Join(tmp, "none"): false} {
		if got := IsSubRealmDir(path); got != want {
			t.Errorf("IsSubRealmDir(%s) = %v, want %v", path, got, want)
		}
	}
}
