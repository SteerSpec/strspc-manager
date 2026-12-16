package entity

import (
	"os"
	"path/filepath"
	"strings"
)

// TreeRealm is a Realm of a Realm tree: the directory of its manifest and the
// manifest.
type TreeRealm struct {
	Dir      string
	Manifest *RealmFile
}

// IsSubRealmName reports whether a sub_realms entry names a directory
// directly inside the Realm, as realm-lint requires (RM008).
func IsSubRealmName(name string) bool {
	return name != "" && name != "." && filepath.IsLocal(name) && !strings.ContainsAny(name, `/\`)
}

// IsSubRealmDir reports whether dir is a directory and not a link, as
// realm-lint requires of a sub-realm (RM008). realm-lint fetches none of the
// pins of a sub-realm that isn't one.
func IsSubRealmDir(dir string) bool {
	info, err := os.Lstat(dir)
	return err == nil && info.IsDir()
}

// RealmTree returns the Realms of the tree that the Realm rf at dir belongs
// to, its root first, and the index of rf among them. For a sub-realm that is
// its parent, then the parent's sub-realms; for any other Realm, rf, then its
// sub-realms. rf stands for the manifest at dir, which isn't read; the others
// are read from disk. A sub_realms entry whose name isn't that of a directory
// directly inside the Realm (RM008), or whose manifest can't be read (RM009),
// is left out. A sub-realm that is a link is kept, as realm-lint keeps it in
// its own tree: its declarations still come before those of the sub-realms
// listed after it, though realm-lint fetches none of its pins (IsSubRealmDir).
func RealmTree(dir string, rf *RealmFile) (tree []TreeRealm, self int) {
	if parent := ParentRealm(dir, rf.Realm.ID); parent != nil {
		abs, _ := filepath.Abs(dir) // ParentRealm found the parent from it.
		rootDir, base := filepath.Dir(abs), filepath.Base(abs)
		tree = append([]TreeRealm{{rootDir, parent}}, subRealms(rootDir, parent, base, rf)...)
		for i, r := range tree {
			if r.Manifest == rf {
				return tree, i
			}
		}
	}
	return append([]TreeRealm{{dir, rf}}, subRealms(dir, rf, "", nil)...), 0
}

// subRealms returns the sub-realms of the Realm rf at dir that can be read,
// in the order rf lists them, with self standing for the one named name.
func subRealms(dir string, rf *RealmFile, name string, self *RealmFile) []TreeRealm {
	var subs []TreeRealm
	for _, n := range rf.SubRealms {
		if !IsSubRealmName(n) {
			continue // RM008.
		}
		subDir := filepath.Join(dir, n)
		if n == name {
			subs = append(subs, TreeRealm{subDir, self})
			continue
		}
		sub, err := LoadRealm(filepath.Join(subDir, "realm.json"))
		if err != nil {
			continue // RM009.
		}
		subs = append(subs, TreeRealm{subDir, sub})
	}
	return subs
}

// DependencyScope returns the Realms of tree, root first, in the order a
// Standard Reference of tree[self] looks for the dependency its `realm` names
// (STDREF-017), nearest first: the root, then tree[self] when it is one of
// the root's sub-realms, which inherit the root's dependencies (RLM-014), then
// the other Realms of tree. A sub-realm MUST NOT repeat a dependency its parent
// declares (RLM-027), so when it does the parent's pin is the one resolved.
func DependencyScope(tree []TreeRealm, self int) []TreeRealm {
	scope := make([]TreeRealm, 0, len(tree))
	for i, r := range tree {
		if i == self && i != 0 {
			continue
		}
		scope = append(scope, r)
		if i == 0 && self != 0 {
			scope = append(scope, tree[self])
		}
	}
	return scope
}

// NearestDeclaration returns the first Realm of scope whose manifest declares
// the dependency id, and that declaration; ok is false when none does.
func NearestDeclaration(scope []TreeRealm, id string) (r TreeRealm, dep RealmDep, ok bool) {
	for _, r := range scope {
		for _, d := range r.Manifest.Dependencies {
			if d.RealmID == id {
				return r, d, true
			}
		}
	}
	return TreeRealm{}, RealmDep{}, false
}
