package rulediff

import (
	"os"
	"path/filepath"
	"testing"
)

// TestStandardRealmFile checks the exported decision against the one
// CompareRealms makes for WithStandardRealm, on the same trees.
func TestStandardRealmFile(t *testing.T) {
	ent := `{"entity":{"id":"STD"},"rules":[]}`
	stray := `{"realm":{"id":"x","kind":"standard"}}`
	for _, tc := range []struct {
		name       string
		base, head tree // base nil: no base tree
		rel        string
		want       bool
	}{
		{"Standard Realm", tree{"realm.json": stdRealm, "STD.json": ent}, tree{"realm.json": stdRealm, "STD.json": ent}, "STD.json", true},
		{"standard sub-realm", tree{"realm.json": codeParent, childManifest: stdChild, "app/STD.json": ent}, tree{"realm.json": codeParent, childManifest: stdChild, "app/STD.json": ent}, "app/STD.json", true},
		{"code Realm", tree{"realm.json": codeRealm, "STD.json": ent}, tree{"realm.json": codeRealm, "STD.json": ent}, "STD.json", false},
		{"standard for one root only", tree{"realm.json": codeRealm, "x/realm.json": stray, "x/STD.json": ent}, tree{"realm.json": codeRealm, "x/realm.json": stray, "x/STD.json": ent}, "x/STD.json", false},
		{"below its Realm's directory", tree{"realm.json": stdRealm, "x/STD.json": ent}, tree{"realm.json": stdRealm, "x/STD.json": ent}, "x/STD.json", false},
		{"standard in head only", tree{"realm.json": codeRealm, "STD.json": ent}, tree{"realm.json": stdRealm, "STD.json": ent}, "STD.json", false},
		{"new file: head decides", tree{"realm.json": stdRealm}, tree{"realm.json": stdRealm, "STD.json": ent}, "STD.json", true},
		{"no base tree", nil, tree{"realm.json": stdRealm, "STD.json": ent}, "STD.json", true},
		{"head manifest unparseable", tree{"realm.json": stdRealm, "STD.json": ent}, tree{"realm.json": `{"realm":`, "STD.json": ent}, "STD.json", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			baseDir := ""
			if tc.base != nil {
				baseDir = tc.base.write(t)
			}
			headDir := tc.head.write(t)
			if got := StandardRealmFile(baseDir, headDir, tc.rel); got != tc.want {
				t.Errorf("StandardRealmFile = %v, want %v", got, tc.want)
			}
			if inner := runRealms(baseDir, headDir).standardFile(tc.rel); inner != tc.want {
				t.Errorf("CompareRealms decides %v, want %v", inner, tc.want)
			}
		})
	}
}

// A link in base, or a missing head, fails closed: not standard.
func TestStandardRealmFile_FailsClosed(t *testing.T) {
	ent := `{"entity":{"id":"STD"},"rules":[]}`
	head := tree{"realm.json": stdRealm, "STD.json": ent}.write(t)
	base := tree{"realm.json": stdRealm, "real.json": ent}.write(t)
	if err := os.Symlink(filepath.Join(base, "real.json"), filepath.Join(base, "STD.json")); err != nil {
		t.Skip("no symlinks:", err)
	}
	if StandardRealmFile(base, head, "STD.json") {
		t.Error("a link in base counts as standard")
	}
	if StandardRealmFile("", filepath.Join(head, "missing"), "STD.json") {
		t.Error("a missing head counts as standard")
	}
	if StandardRealmFile("", head, "../STD.json") {
		t.Error("a path outside head counts as standard")
	}
}

// A link in base where a directory on the way would be, dangling or not, is
// something the comparison won't read: not standard. A regular file there
// means base can't hold the file, so it is new and head decides, as in
// CompareRealms.
func TestStandardRealmFile_BasePathObstructed(t *testing.T) {
	ent := `{"entity":{"id":"STD"},"rules":[]}`
	headDir := tree{"realm.json": codeParent, childManifest: stdChild, "app/STD.json": ent}.write(t)
	if !StandardRealmFile("", headDir, "app/STD.json") {
		t.Fatal("head alone is not standard: the cases would prove nothing")
	}
	for _, tc := range []struct {
		name     string
		obstruct func(t *testing.T, base string) error
		want     bool
	}{
		{"dangling link", func(_ *testing.T, base string) error {
			return os.Symlink(filepath.Join(base, "nowhere"), filepath.Join(base, "app"))
		}, false},
		{"link to a directory", func(t *testing.T, base string) error {
			real := filepath.Join(base, "real")
			if err := os.MkdirAll(real, 0o750); err != nil {
				t.Fatal(err)
			}
			return os.Symlink(real, filepath.Join(base, "app"))
		}, false},
		{"regular file", func(_ *testing.T, base string) error {
			return os.WriteFile(filepath.Join(base, "app"), []byte("x"), 0o600)
		}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			base := tree{"realm.json": codeParent}.write(t)
			if err := tc.obstruct(t, base); err != nil {
				t.Skip("can't build the base:", err)
			}
			if got := StandardRealmFile(base, headDir, "app/STD.json"); got != tc.want {
				t.Errorf("StandardRealmFile = %v, want %v", got, tc.want)
			}
		})
	}
}

// A path that isn't canonical is refused, as it could step past the base
// file, and a directory where base would hold the file is not the file: it is
// new and head decides, as in CompareRealms.
func TestStandardRealmFile_PathForms(t *testing.T) {
	ent := `{"entity":{"id":"STD"},"rules":[]}`
	head := tree{"realm.json": stdRealm, "STD.json": ent, "missing/keep": "x", "x/keep": "x"}.write(t)
	base := tree{"realm.json": codeRealm, "STD.json": ent}.write(t)
	for _, rel := range []string{"missing/../STD.json", "./STD.json", "x//STD.json"} {
		if StandardRealmFile(base, head, rel) {
			t.Errorf("%q counts as standard", rel)
		}
	}
	dirBase := tree{"realm.json": stdRealm, "STD.json/keep": "x"}.write(t)
	if !StandardRealmFile(dirBase, head, "STD.json") {
		t.Error("a directory in base where the file would be is not read as no file")
	}
	if inner := runRealms(dirBase, head).standardFile("STD.json"); !inner {
		t.Error("CompareRealms decides otherwise")
	}
}
