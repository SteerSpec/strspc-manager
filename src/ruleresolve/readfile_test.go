package ruleresolve

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/SteerSpec/strspc-manager/src/entity"
)

// TestWithReadFile_Local reads every file it parses, entity files and the
// manifest read for the Realm's kind, through the reader, and parses the bytes
// it serves.
func TestWithReadFile_Local(t *testing.T) {
	dir := testdataPath("with_realm")
	var read []string
	r, err := New([]SourceEntry{{Source: dir, Scope: ScopeGlobal}}, WithReadFile(func(path string) ([]byte, error) {
		read = append(read, path)
		data, err := entity.ReadFile(path)
		if filepath.Base(path) == "realm.json" {
			data = []byte(strings.Replace(string(data), `"version"`, `"kind": "standard", "version"`, 1))
		}
		if filepath.Base(path) == "NTE.json" {
			data = []byte(strings.Replace(string(data), `"title": "Note"`, `"title": "Served"`, 1))
		}
		return data, err
	}))
	if err != nil {
		t.Fatal(err)
	}
	files, res := r.Resolve(context.Background())
	if !res.OK() {
		t.Fatalf("unexpected errors: %v", res.Errors())
	}
	if len(files) != 1 || files[0].File.Entity.Title != "Served" || files[0].RealmKind != entity.KindStandard {
		t.Fatalf("files = %+v, want NTE as the reader served it, in a standard Realm", files)
	}
	for _, name := range []string{"NTE.json", "realm.json"} {
		if !slices.Contains(read, filepath.Join(dir, name)) {
			t.Errorf("%s was not read through the reader (read %v)", name, read)
		}
	}
}

// An error from the reader is a read error, RSV002, and the file is left out.
func TestWithReadFile_Error(t *testing.T) {
	boom := errors.New("not what was validated")
	r, err := New([]SourceEntry{{Source: testdataPath("valid"), Scope: ScopeGlobal}}, WithReadFile(func(path string) ([]byte, error) {
		if filepath.Base(path) == "RUL.json" {
			return nil, boom
		}
		return entity.ReadFile(path)
	}))
	if err != nil {
		t.Fatal(err)
	}
	files, res := r.Resolve(context.Background())
	if d := diagnostic(t, res, "RSV002"); !strings.Contains(d.Message, boom.Error()) || filepath.Base(d.Path) != "RUL.json" {
		t.Errorf("RSV002 = %+v, want the reader's error on RUL.json", d)
	}
	if len(files) != 1 || files[0].File.Entity.ID != "NTE" {
		t.Errorf("files = %v, want only NTE", files)
	}
}

// The files of a github:// source are read through the reader from the
// directory the fetcher extracted them to.
func TestWithReadFile_GitHub(t *testing.T) {
	fetcher := fakeGitHubServer(t, tarballFromDirs(t, "SteerSpec-rules-abc", map[string]string{
		"rules/core": testdataPath("valid"),
	}))
	var read []string
	r, err := New([]SourceEntry{{Source: "github://SteerSpec/rules@v1.0.0/rules/core/", Scope: ScopeGlobal}},
		WithRemoteFetcher(fetcher), WithReadFile(func(path string) ([]byte, error) {
			read = append(read, path)
			return entity.ReadFile(path)
		}))
	if err != nil {
		t.Fatal(err)
	}
	files, res := r.Resolve(context.Background())
	if !res.OK() || len(files) != 2 {
		t.Fatalf("files = %v, errors %v; want 2 files", files, res.Errors())
	}
	for _, f := range files {
		if !slices.Contains(read, f.Path) || !strings.HasPrefix(f.Path, fetcher.CacheDir) {
			t.Errorf("%s: want it read through the reader from the cache (read %v)", f.Path, read)
		}
	}
}

// A reader that returns no bytes and no error served an empty file: it fails
// to parse, RSV003, as an empty file on disk does, and is not a read error.
func TestWithReadFile_NilData(t *testing.T) {
	r, err := New([]SourceEntry{{Source: testdataPath("valid"), Scope: ScopeGlobal}}, WithReadFile(func(path string) ([]byte, error) {
		if filepath.Base(path) == "RUL.json" {
			return nil, nil
		}
		return entity.ReadFile(path)
	}))
	if err != nil {
		t.Fatal(err)
	}
	files, res := r.Resolve(context.Background())
	for _, d := range res.Diagnostics {
		if d.Code == "RSV002" {
			t.Errorf("RSV002 = %+v, want none", d)
		}
	}
	if d := diagnostic(t, res, "RSV003"); filepath.Base(d.Path) != "RUL.json" {
		t.Errorf("RSV003 = %+v, want it on RUL.json", d)
	}
	if len(files) != 1 || files[0].File.Entity.ID != "NTE" {
		t.Errorf("files = %v, want only NTE", files)
	}
}
