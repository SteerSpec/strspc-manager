package entity_test

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/SteerSpec/strspc-manager/src/entity"
)

// recorder is a ReadFileFunc that reads through entity.ReadFile and records
// each path it is asked for.
type recorder struct{ paths []string }

func (r *recorder) read(path string) ([]byte, error) {
	r.paths = append(r.paths, path)
	return entity.ReadFile(path)
}

// TestReadFile reads a regular file and refuses a directory, as LoadRealm
// does without a reader.
func TestReadFile(t *testing.T) {
	data, err := entity.ReadFile(filepath.Join(walkTestDir, "ENT.json"))
	if err != nil || !strings.Contains(string(data), `"ENT"`) {
		t.Fatalf("ReadFile = %q, %v", data, err)
	}
	if _, err := entity.ReadFile(walkTestDir); err == nil {
		t.Error("ReadFile of a directory: want an error")
	}
}

func TestWalkEntityFiles_WithReadFile(t *testing.T) {
	for _, mode := range walkModes {
		t.Run(mode.name, func(t *testing.T) {
			// Each file parsed comes from the reader: it sees the path, and
			// the bytes it serves are those parsed and handed to fn.
			var rec recorder
			var ids, paths []string
			read := func(path string) ([]byte, error) {
				data, err := rec.read(path)
				if filepath.Base(path) == "ENT.json" {
					data = []byte(strings.Replace(string(data), `"ENT"`, `"SWAPPED"`, 1))
				}
				return data, err
			}
			err := entity.WalkEntityFiles(walkTestDir, func(path string, data []byte, ef *entity.File, parseErr error) error {
				if parseErr != nil {
					return nil
				}
				if !strings.Contains(string(data), ef.Entity.ID) {
					t.Errorf("%s: data handed to fn is not what was parsed", path)
				}
				ids = append(ids, ef.Entity.ID)
				paths = append(paths, path)
				return nil
			}, entity.WithRecursive(mode.recursive), entity.WithReadFile(read))
			if err != nil {
				t.Fatalf("WalkEntityFiles: %v", err)
			}
			if !slices.Contains(ids, "SWAPPED") || slices.Contains(ids, "ENT") {
				t.Errorf("ids = %v, want SWAPPED in place of ENT", ids)
			}
			for _, p := range paths {
				if !slices.Contains(rec.paths, p) {
					t.Errorf("%s was parsed but not read through the reader (read %v)", p, rec.paths)
				}
			}
		})
	}
}

func TestWalkEntityFiles_WithReadFileError(t *testing.T) {
	boom := errors.New("not validated")
	var got error
	err := entity.WalkEntityFiles(walkTestDir, func(path string, data []byte, ef *entity.File, parseErr error) error {
		if filepath.Base(path) == "ENT.json" {
			if data != nil || ef != nil {
				t.Errorf("a read error hands over data %q and file %v", data, ef)
			}
			got = parseErr
		}
		return nil
	}, entity.WithReadFile(func(path string) ([]byte, error) {
		if filepath.Base(path) == "ENT.json" {
			return nil, boom
		}
		return entity.ReadFile(path)
	}))
	if err != nil {
		t.Fatalf("WalkEntityFiles: %v", err)
	}
	if !errors.Is(got, boom) {
		t.Errorf("parseErr = %v, want the reader's error", got)
	}
}

// A reader that returns no bytes and no error served an empty file: the walk
// hands over empty, non-nil data with the parse error, as for an empty file on
// disk, so the caller doesn't take it for a read error.
func TestWalkEntityFiles_WithReadFileNilData(t *testing.T) {
	var data []byte
	var parseErr error
	err := entity.WalkEntityFiles(walkTestDir, func(path string, d []byte, _ *entity.File, pe error) error {
		if filepath.Base(path) == "ENT.json" {
			data, parseErr = d, pe
		}
		return nil
	}, entity.WithReadFile(func(path string) ([]byte, error) {
		if filepath.Base(path) == "ENT.json" {
			return nil, nil
		}
		return entity.ReadFile(path)
	}))
	if err != nil {
		t.Fatalf("WalkEntityFiles: %v", err)
	}
	if data == nil || len(data) != 0 || parseErr == nil {
		t.Errorf("data = %#v, parseErr = %v: want empty non-nil data and a parse error", data, parseErr)
	}
}

// TestWalkEntityFiles_WithReadFileNil keeps the default reader.
func TestWalkEntityFiles_WithReadFileNil(t *testing.T) {
	var ids []string
	err := entity.WalkEntityFiles(walkTestDir, func(_ string, _ []byte, ef *entity.File, parseErr error) error {
		if parseErr == nil {
			ids = append(ids, ef.Entity.ID)
		}
		return nil
	}, entity.WithReadFile(nil), entity.WithRecursive(false))
	if err != nil || !slices.Contains(ids, "ENT") {
		t.Errorf("ids = %v, err = %v; want ENT read from disk", ids, err)
	}
}

func TestLoadRealmUsing(t *testing.T) {
	path := filepath.Join(walkTestDir, "realm.json")
	var rec recorder
	rf, err := entity.LoadRealmUsing(path, func(p string) ([]byte, error) {
		data, err := rec.read(p)
		return []byte(strings.Replace(string(data), `"version"`, `"version": "9.9.9", "_was"`, 1)), err
	})
	if err != nil {
		t.Fatalf("LoadRealmUsing: %v", err)
	}
	if rf.Realm.Version != "9.9.9" || !slices.Equal(rec.paths, []string{path}) {
		t.Errorf("version = %q, read %v; want the reader's bytes, read once at %s", rf.Realm.Version, rec.paths, path)
	}

	boom := errors.New("not validated")
	if _, err := entity.LoadRealmUsing(path, func(string) ([]byte, error) { return nil, boom }); !errors.Is(err, boom) {
		t.Errorf("err = %v, want the reader's error", err)
	}

	want, err := entity.LoadRealm(path)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := entity.LoadRealmUsing(path, nil); err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("nil reader: got %+v, %v; want %+v", got, err, want)
	}
}

func TestParentRealmUsing(t *testing.T) {
	dir := t.TempDir()
	parent := `{"realm": {"id": "dev.p", "title": "P", "version": "1.0.0"}, "sub_realms": ["team"]}`
	if err := os.WriteFile(filepath.Join(dir, "realm.json"), []byte(parent), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "team"), 0o755); err != nil {
		t.Fatal(err)
	}
	child := filepath.Join(dir, "team")

	var rec recorder
	if got := entity.ParentRealmUsing(child, "dev.p.team", rec.read); got == nil || got.Realm.ID != "dev.p" {
		t.Fatalf("ParentRealmUsing = %+v, want dev.p", got)
	}
	if want := filepath.Join(dir, "realm.json"); !slices.Equal(rec.paths, []string{want}) {
		t.Errorf("read %v, want [%s]", rec.paths, want)
	}

	// Bytes the reader serves decide: here they no longer list the child.
	unlisted := func(string) ([]byte, error) {
		return []byte(`{"realm": {"id": "dev.p", "title": "P", "version": "1.0.0"}}`), nil
	}
	if got := entity.ParentRealmUsing(child, "dev.p.team", unlisted); got != nil {
		t.Errorf("ParentRealmUsing = %+v, want nil once the reader's manifest drops the child", got)
	}
	failing := func(string) ([]byte, error) { return nil, errors.New("not validated") }
	if got := entity.ParentRealmUsing(child, "dev.p.team", failing); got != nil {
		t.Errorf("ParentRealmUsing = %+v, want nil when the reader fails", got)
	}

	// No manifest on disk: the reader isn't asked.
	rec.paths = nil
	if got := entity.ParentRealmUsing(t.TempDir(), "dev.x.y", rec.read); got != nil || len(rec.paths) != 0 {
		t.Errorf("ParentRealmUsing = %+v, read %v; want nil, nothing read", got, rec.paths)
	}
	if got := entity.ParentRealmUsing(child, "dev.p.team", nil); got == nil {
		t.Error("nil reader: want the manifest on disk")
	}
}
