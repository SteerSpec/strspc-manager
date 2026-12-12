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
