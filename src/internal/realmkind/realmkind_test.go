package realmkind

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/SteerSpec/strspc-manager/src/entity"
)

// A file is a standard's only when every manifest above it in the root says
// so: anything in doubt is a code Realm's, whose rules are evaluated.
func TestKindOf(t *testing.T) {
	const (
		code     = `{"realm":{"id":"dev.x","title":"X","version":"1.0.0"}}`
		standard = `{"realm":{"id":"dev.x","title":"X","version":"1.0.0","kind":"standard"}}`
		withSub  = `{"realm":{"id":"dev.x","title":"X","version":"1.0.0"},"sub_realms":["sub"]}`
		subMeta  = `{"realm":{"id":"dev.x.sub","title":"X","version":"1.0.0","kind":"standard"}}`
		stdMeta  = `{"realm":{"id":"dev.x","title":"X","version":"1.0.0","kind":"standard"},"sub_realms":`
	)
	tests := []struct {
		name      string
		manifests map[string]string
		file      string
		want      string
	}{
		{"none", nil, "A.json", ""},
		{"standard", map[string]string{".": standard}, "A.json", entity.KindStandard},
		{"declared standard sub-realm", map[string]string{".": withSub, "sub": subMeta}, "sub/A.json", entity.KindStandard},
		{"declared sub-realm without a manifest", map[string]string{".": withSub}, "sub/A.json", ""},
		{"code under standard", map[string]string{".": standard, "a": code}, "a/b/A.json", ""},
		{"unreadable under standard", map[string]string{".": standard, "a": "{"}, "a/A.json", ""},
		{"standard under code", map[string]string{".": code, "a": standard}, "a/A.json", ""},
		{"standard below the root", map[string]string{"a": standard}, "a/A.json", entity.KindStandard},
		{"undeclared standard under standard", map[string]string{".": standard, "a": standard}, "a/A.json", ""},
		{"sub-realm declaring one without a manifest", map[string]string{".": withSub, "sub": stdMeta + `["nested"]}`}, "sub/nested/A.json", ""},
		{"sub-realm declaring sub-realms", map[string]string{".": withSub, "sub": stdMeta + `["nested"]}`}, "sub/A.json", ""},
		{"declared path, not a name", map[string]string{".": stdMeta + `["a/b"]}`}, "a/b/A.json", ""},
		{"declared current directory", map[string]string{".": stdMeta + `["."]}`}, "A.json", ""},
		{"declared in another case", map[string]string{".": stdMeta + `["Sub"]}`}, "sub/A.json", ""},
		{"root of a standard with sub-realms", map[string]string{".": stdMeta + `["sub"]}`}, "a/A.json", entity.KindStandard},
		{"sub-realm with another Realm's ID", map[string]string{".": withSub, "sub": standard}, "sub/A.json", ""},
		{"outside the root", map[string]string{".": standard}, "../A.json", ""},
		{"three manifests", map[string]string{".": withSub, "sub": subMeta, "sub/x": subMeta}, "sub/x/A.json", ""},
		{"three manifests, the third unreadable", map[string]string{".": withSub, "sub": subMeta, "sub/x": "{"}, "sub/x/A.json", ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			parent := t.TempDir()
			t.Chdir(parent)
			for dir, content := range tc.manifests {
				if err := os.MkdirAll(filepath.Join("root", dir), 0o750); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join("root", dir, "realm.json"), []byte(content), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			// An absolute root and a relative file, as realm-resolve has them.
			f := New(filepath.Join(parent, "root"))
			if got := f.KindOf(filepath.Join("root", filepath.FromSlash(tc.file))); got != tc.want {
				t.Errorf("KindOf = %q, want %q", got, tc.want)
			}
		})
	}
}

// A manifest that is there and can't be read is in doubt, also a dangling link.
func TestKindOfDanglingManifest(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "realm.json"),
		[]byte(`{"realm":{"id":"dev.x","title":"X","version":"1.0.0","kind":"standard"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(root, "a"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(root, "gone.json"), filepath.Join(root, "a", "realm.json")); err != nil {
		t.Skipf("no symlinks here: %v", err)
	}
	if got := New(root).KindOf(filepath.Join(root, "a", "A.json")); got != "" {
		t.Errorf("KindOf = %q, want a code Realm", got)
	}
}

// A linked manifest is in doubt too: a review of the link doesn't show the kind.
func TestKindOfLinkedManifest(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(t.TempDir(), "standard.json")
	if err := os.WriteFile(target, []byte(`{"realm":{"id":"dev.x","title":"X","version":"1.0.0","kind":"standard"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(root, "realm.json")); err != nil {
		t.Skipf("no symlinks here: %v", err)
	}
	if got := New(root).KindOf(filepath.Join(root, "A.json")); got != "" {
		t.Errorf("KindOf = %q, want a code Realm", got)
	}
}

// InvalidManifest names the first manifest on the way to a file that KindOf
// rejects, and why, and nothing when every manifest is valid.
func TestInvalidManifest(t *testing.T) {
	const meta = `{"realm":{"id":"dev.x","kind":"standard"},"sub_realms":`
	tests := []struct {
		name      string
		manifests map[string]string
		file      string
		path      string
		problem   string
	}{
		{"none", nil, "A.json", "", ""},
		{"valid", map[string]string{".": meta + `["a"]}`}, "A.json", "", ""},
		{"listed twice", map[string]string{".": meta + `["a","a"]}`}, "A.json", "realm.json", `sub_realms entry "a" is listed twice`},
		{"case only", map[string]string{".": meta + `["a","A"]}`}, "A.json", "realm.json", `sub_realms entries "a" and "A" differ only in case`},
		{"not a name", map[string]string{".": meta + `["a/b"]}`}, "A.json", "realm.json", `sub_realms entry "a/b" is not a directory name`},
		{"no id", map[string]string{".": `{"realm":{}}`}, "A.json", "realm.json", "it has no realm.id"},
		{"bad kind", map[string]string{".": `{"realm":{"id":"dev.x","kind":"code"}}`}, "A.json", "realm.json", `realm.kind "code" is not a valid kind`},
		{"unreadable, below", map[string]string{".": meta + `["a"]}`, "a": "{"}, "a/A.json", "a/realm.json", "it can't be read as a manifest"},
		{"outside the root", nil, "../A.json", "", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := t.TempDir()
			for dir, content := range tt.manifests {
				if err := os.MkdirAll(filepath.Join(root, dir), 0o750); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(root, dir, "realm.json"), []byte(content), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			path, problem := New(root).InvalidManifest(filepath.Join(root, filepath.FromSlash(tt.file)))
			if path != tt.path || problem != tt.problem {
				t.Errorf("got (%q, %q), want (%q, %q)", path, problem, tt.path, tt.problem)
			}
		})
	}
}

// HasManifest counts any realm.json, unreadable ones included, as KindOf does.
func TestHasManifest(t *testing.T) {
	root := t.TempDir()
	for _, dir := range []string{"a", "b", "c"} {
		if err := os.Mkdir(filepath.Join(root, dir), 0o750); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, "a", "realm.json"), []byte(`{"realm":{"id":"dev.x"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "b", "realm.json"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	f := New(root)
	for dir, want := range map[string]bool{".": false, "a": true, "b": true, "c": false} {
		if got := f.HasManifest(filepath.Join(root, dir)); got != want {
			t.Errorf("HasManifest(%s) = %v, want %v", dir, got, want)
		}
	}
}

// A Finder made with At sees from its own root and shares the manifests read.
func TestAt(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "realm.json"), []byte(`{"realm":{"id":"dev.x"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(root, "a"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "a", "realm.json"), []byte(`{"realm":{"id":"dev.y","kind":"standard"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	f := New(root)
	g := f.At(filepath.Join(root, "a"))
	file := filepath.Join(root, "a", "A.json")
	if got := g.KindOf(file); got != entity.KindStandard {
		t.Errorf("At(a).KindOf = %q, want standard", got)
	}
	if len(f.manifests) != 1 {
		t.Errorf("the root's Finder holds %d manifests, want the one At read", len(f.manifests))
	}
	if got := f.KindOf(file); got != "" {
		t.Errorf("KindOf from the root = %q, want a code Realm", got)
	}
}

// A Finder made with NewReading reads each manifest through its reader, and
// judges the bytes the reader returns.
func TestNewReading(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "realm.json")
	if err := os.WriteFile(path, []byte(`{"realm":{"id":"dev.x","title":"X","version":"1.0.0"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	var read []string
	standard := func(p string) ([]byte, error) {
		read = append(read, p)
		return []byte(`{"realm":{"id":"dev.x","title":"X","version":"1.0.0","kind":"standard"}}`), nil
	}
	f := NewReading(root, standard)
	if got := f.KindOf(filepath.Join(root, "A.json")); got != entity.KindStandard {
		t.Errorf("KindOf = %q, want the reader's standard kind", got)
	}
	if len(read) != 1 || read[0] != path {
		t.Errorf("read %v, want [%s]", read, path)
	}
	if got := f.At(root).KindOf(filepath.Join(root, "B.json")); got != entity.KindStandard || len(read) != 1 {
		t.Errorf("At: KindOf = %q after %d reads, want the shared manifest read once", got, len(read))
	}
	if got := NewReading(root, nil).KindOf(filepath.Join(root, "A.json")); got != "" {
		t.Errorf("nil reader: KindOf = %q, want the code kind on disk", got)
	}
}

// A manifest made known with Know is used instead of the one on disk, which
// is then not read.
func TestKnow(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "realm.json"), []byte(`{"realm":{"id":"dev.x"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	reads := 0
	f := NewReading(root, func(p string) ([]byte, error) {
		reads++
		return entity.ReadFile(p)
	})
	f.Know(root, &entity.RealmFile{Realm: entity.RealmMeta{ID: "dev.x", Kind: entity.KindStandard}})
	if got := f.KindOf(filepath.Join(root, "A.json")); got != entity.KindStandard || reads != 0 {
		t.Errorf("KindOf = %q after %d reads, want the known standard manifest, nothing read", got, reads)
	}
	// A directory with no manifest on disk has one once it is known.
	sub := filepath.Join(root, "sub")
	f = New(sub)
	f.Know(sub, &entity.RealmFile{Realm: entity.RealmMeta{ID: "dev.y", Kind: entity.KindStandard}})
	if !f.HasManifest(sub) || f.KindOf(filepath.Join(sub, "A.json")) != entity.KindStandard {
		t.Error("want the known manifest where none is on disk")
	}
}
