package realmresolve

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/SteerSpec/strspc-manager/src/entity"
	"github.com/SteerSpec/strspc-manager/src/result"
)

// sortedDiags returns the diagnostics of res as sorted strings: some checks
// range over maps, so their order may vary between runs.
func sortedDiags(res *result.Result) []string {
	out := make([]string, 0, len(res.Diagnostics))
	for _, d := range res.Diagnostics {
		out = append(out, fmt.Sprintf("%s %s %s %s", d.Code, d.Severity, d.Path, d.Message))
	}
	slices.Sort(out)
	return out
}

// TestWithReadFile_EveryParsedFileFromTheReader resolves each Realm of the
// test data twice: from disk, then with every JSON file on disk corrupted and
// a reader serving the bytes they held. Both must give the same result, so
// nothing the resolver parses, on any path (dependencies and theirs loaded on
// demand, sub-realms, a parent manifest, a dependency's sub-realm manifests,
// manifests read for a Realm's kind), bypasses the reader.
func TestWithReadFile_EveryParsedFileFromTheReader(t *testing.T) {
	tmp := gitRepo(t, t.TempDir())
	if err := os.CopyFS(tmp, os.DirFS("testdata")); err != nil {
		t.Fatal(err)
	}
	snapshot := map[string][]byte{}
	var roots []string
	err := filepath.WalkDir(tmp, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || filepath.Ext(path) != ".json" {
			return err
		}
		data, err := os.ReadFile(path)
		snapshot[path] = data
		if d.Name() == "realm.json" {
			roots = append(roots, filepath.Dir(path))
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}

	type run struct {
		out   *ResolveResult
		diags []string
	}
	manifests := map[string]*entity.RealmFile{}
	baseline := map[string]run{}
	for _, root := range roots {
		rf, err := entity.LoadRealm(filepath.Join(root, "realm.json"))
		if err != nil {
			continue // A fixture of a broken manifest: nothing to resolve.
		}
		manifests[root] = rf
		out, res := New().Resolve(context.Background(), rf, root)
		baseline[root] = run{out, sortedDiags(res)}
	}
	if len(baseline) < 40 {
		t.Fatalf("resolved %d Realms, want the test data's", len(baseline))
	}

	for path := range snapshot {
		if err := os.WriteFile(path, []byte(`{"corrupted": `), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	read := map[string]bool{}
	reader := WithReadFile(func(path string) ([]byte, error) {
		abs, err := filepath.Abs(path)
		if err != nil {
			return nil, err
		}
		read[abs] = true
		if data, ok := snapshot[abs]; ok {
			return data, nil
		}
		return entity.ReadFile(path) // Not there: the same error as from disk.
	})
	for root, want := range baseline {
		out, res := New(reader).Resolve(context.Background(), manifests[root], root)
		if got := sortedDiags(res); !slices.Equal(got, want.diags) {
			t.Errorf("%s: diagnostics\n got %v\nwant %v", root, got, want.diags)
		}
		if !reflect.DeepEqual(out, want.out) {
			t.Errorf("%s: the result differs once read through the reader", root)
		}
	}

	// read-hook/app inherits from a Standard Realm's entity: the kind of the
	// hop comes from manifests read through the reader.
	app := baseline[filepath.Join(tmp, "read-hook", "app")].out
	if len(app.Inheritance) != 1 || len(app.Inheritance[0].Ancestors) != 1 || app.Inheritance[0].Ancestors[0].RealmKind != entity.KindStandard {
		t.Errorf("read-hook/app: want one chain to a standard hop, got %+v", app.Inheritance)
	}

	// Each kind of read went through the reader.
	for _, rel := range []string{
		"extended/core/BASE.json",             // entity of a dependency's dependency, loaded on demand
		"extended/mid/realm.json",             // manifest of a dependency
		"note-refs/lib/extra/realm.json",      // manifest of a dependency's sub-realm
		"note-refs/root/auth/realm.json",      // manifest of a sub-realm
		"note-refs/root/realm.json",           // parent manifest of a sub-realm resolved alone
		"inherit-prefix/core/auth/CAUTH.json", // entity in a dependency's sub-realm
		"read-hook/std/realm.json",            // parent manifest of a dependency that is a sub-realm
		"read-hook/std/part/realm.json",       // manifest read for the kind of an inherited entity
	} {
		if p := filepath.Join(tmp, filepath.FromSlash(rel)); !read[p] {
			t.Errorf("%s was not read through the reader", rel)
		}
	}
}

// A reader that serves other bytes changes what is resolved.
func TestWithReadFile_AlteredBytes(t *testing.T) {
	dir := absTestdata(t, "extended/root")
	alter := func(suffix, old, repl string) Option {
		return WithReadFile(func(path string) ([]byte, error) {
			data, err := entity.ReadFile(path)
			if strings.HasSuffix(filepath.ToSlash(path), suffix) {
				data = []byte(strings.Replace(string(data), old, repl, 1))
			}
			return data, err
		})
	}

	// The target of an extends note, in a dependency's dependency.
	out, res := New(alter("extended/core/BASE.json", "Base rule.", "Altered rule.")).Resolve(context.Background(), loadTestRealm(t, "extended/root"), dir)
	if len(res.Errors()) != 0 {
		t.Fatalf("unexpected errors: %v", res.Errors())
	}
	if got := out.Extended["dev.mid:MID-001"]; len(got) != 1 || got[0].Body != "Altered rule." {
		t.Errorf("Extended[dev.mid:MID-001] = %v, want the reader's body", got)
	}

	// A dependency's manifest.
	_, res = New(alter("extended/mid/realm.json", `"version": "0.1.0"`, `"version": "0.2.0"`)).Resolve(context.Background(), loadTestRealm(t, "extended/root"), dir)
	if len(diagsFor(res, "RR004", `declared "0.1.0" but found "0.2.0"`)) != 1 {
		t.Errorf("want RR004 for the reader's version, got %v", res.Diagnostics)
	}
}

// An error from the reader is reported where a read error from disk would be.
func TestWithReadFile_Error(t *testing.T) {
	boom := errors.New("not what was validated")
	failOn := func(suffix string) Option {
		return WithReadFile(func(path string) ([]byte, error) {
			if strings.HasSuffix(filepath.ToSlash(path), suffix) {
				return nil, boom
			}
			return entity.ReadFile(path)
		})
	}
	for _, tc := range []struct{ realm, suffix, code, substr string }{
		{"extended/root", "extended/mid/realm.json", "RR002", "cannot load realm.json"},
		{"extended/root", "extended/root/ROOT.json", "RR002", "accessing path"},
		{"inherit-chain/x", "inherit-chain/z/BASE.json", "RR002", "accessing path"}, // loaded on demand
	} {
		t.Run(tc.suffix, func(t *testing.T) {
			_, res := New(failOn(tc.suffix)).Resolve(context.Background(), loadTestRealm(t, tc.realm), absTestdata(t, tc.realm))
			found := false
			for _, d := range diagsFor(res, tc.code, tc.substr) {
				found = found || strings.Contains(d.Message, boom.Error())
			}
			if !found {
				t.Errorf("want %s with the reader's error, got %v", tc.code, res.Diagnostics)
			}
		})
	}

	// The target of an extends note that won't read is left out, as one that
	// fails to resolve is.
	out, _ := New(failOn("extended/core/BASE.json")).Resolve(context.Background(), loadTestRealm(t, "extended/root"), absTestdata(t, "extended/root"))
	if got, ok := out.Extended["dev.mid:MID-001"]; ok {
		t.Errorf("Extended[dev.mid:MID-001] = %v, want none", got)
	}

	// A sub-realm's manifest.
	_, res := New(failOn("note-refs/root/auth/realm.json")).Resolve(context.Background(), loadTestRealm(t, "note-refs/root"), absTestdata(t, "note-refs/root"))
	if d := diagsFor(res, "RR008", boom.Error()); len(d) != 1 {
		t.Errorf("want RR008 with the reader's error, got %v", res.Diagnostics)
	}
}

// A reader that returns no bytes and no error served an empty file: it fails
// to parse, as an empty file on disk does, and is not a read error.
func TestWithReadFile_NilData(t *testing.T) {
	read := WithReadFile(func(path string) ([]byte, error) {
		if strings.HasSuffix(filepath.ToSlash(path), "extended/root/ROOT.json") {
			return nil, nil
		}
		return entity.ReadFile(path)
	})
	_, res := New(read).Resolve(context.Background(), loadTestRealm(t, "extended/root"), absTestdata(t, "extended/root"))
	if d := diagsFor(res, "RR002", "accessing path"); len(d) != 0 {
		t.Errorf("want no read error, got %v", d)
	}
	if d := diagsFor(res, "RR002", "parsing entity"); len(d) != 1 || !strings.HasSuffix(filepath.ToSlash(d[0].Path), "extended/root/ROOT.json") {
		t.Errorf("want one RR002 parse error on ROOT.json, got %v", res.Diagnostics)
	}
}

// The files of a github:// dependency are read through the reader, from the
// directory the fetcher extracted them to, and its bytes are what resolve.
func TestWithReadFile_RemoteDependency(t *testing.T) {
	fetcher := remoteFetcher(t, tarballFromDir(t, "o-r-abc", "rules/dep", absTestdata(t, "dep-a")))
	var read []string
	reader := WithReadFile(func(path string) ([]byte, error) {
		read = append(read, path)
		data, err := entity.ReadFile(path)
		if filepath.Base(path) == "realm.json" {
			data = []byte(strings.Replace(string(data), `"0.1.0"`, `"0.3.0"`, 1))
		}
		return data, err
	})
	rf := remoteParent("dev.dep.a", "0.1.0", "github://o/r@v0.1.0/rules/dep")
	got, res := New(WithRemoteFetcher(fetcher), reader).Resolve(context.Background(), rf, absTestdata(t, "parent"))
	if len(diagsFor(res, "RR004", `found "0.3.0"`)) != 1 || len(got.Dependencies) != 0 {
		t.Errorf("want RR004 for the reader's version, got %v", res.Diagnostics)
	}
	var cached []string
	for _, p := range read {
		if strings.HasPrefix(p, fetcher.CacheDir) {
			cached = append(cached, filepath.Base(p))
		}
	}
	if !slices.Contains(cached, "realm.json") {
		t.Errorf("read %v, want the cached realm.json read through the reader", read)
	}

	// With the bytes as they are, the cached entity file is read through it too.
	read = nil
	got, res = New(WithRemoteFetcher(fetcher), WithReadFile(func(path string) ([]byte, error) {
		read = append(read, path)
		return entity.ReadFile(path)
	})).Resolve(context.Background(), rf, absTestdata(t, "parent"))
	if !res.OK() || len(got.Dependencies) != 1 {
		t.Fatalf("want the dependency resolved, got %v", res.Diagnostics)
	}
	if p := got.Dependencies[0].EUIDs["DEP"]; !strings.HasPrefix(p, fetcher.CacheDir) || !slices.Contains(read, p) {
		t.Errorf("DEP at %q, read %v; want it read through the reader from the cache", p, read)
	}
}

// The kinds of the tree's entities follow the manifests Resolve holds, the
// root one passed in included, whatever the reader serves for them again.
func TestWithReadFile_KindsFollowTheSuppliedManifest(t *testing.T) {
	dir := t.TempDir()
	write := func(rel, content string) {
		t.Helper()
		p := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	entityJSON := func(id, inherits string) string {
		return `{"entity": {"id": "` + id + `", "title": "` + id + `"` + inherits + `},
  "rule_set": {"version": "0.1.0", "timestamp": "2026-10-29T00:00:00Z", "hash": null},
  "rules": [{"id": "` + id + `-001", "revision": 0, "state": "P", "body": "Rule of ` + id + `.",
    "added_by": "t", "added_at": "2026-10-29", "supersedes": null}],
  "notes": []}`
	}
	write("realm.json", `{"realm": {"id": "dev.std", "title": "S", "version": "0.1.0", "kind": "standard"}, "sub_realms": ["part"]}`)
	write("part/realm.json", `{"realm": {"id": "dev.std.part", "title": "P", "version": "0.1.0", "kind": "standard"}}`)
	write("STD.json", entityJSON("STD", ""))
	write("part/PART.json", entityJSON("PART", `, "inherits": "STD"`))
	rf, err := entity.LoadRealm(filepath.Join(dir, "realm.json"))
	if err != nil {
		t.Fatal(err)
	}

	served := map[string]string{
		"failing": "",
		"altered": `{"realm": {"id": "dev.other", "title": "O", "version": "0.1.0"}, "sub_realms": []}`,
	}
	for name, root := range served {
		t.Run(name, func(t *testing.T) {
			reread := 0
			reader := WithReadFile(func(path string) ([]byte, error) {
				if path != filepath.Join(dir, "realm.json") {
					return entity.ReadFile(path)
				}
				reread++
				if root == "" {
					return nil, errors.New("not what was validated")
				}
				return []byte(root), nil
			})
			out, res := New(reader).Resolve(context.Background(), rf, dir)
			if len(res.Errors()) != 0 {
				t.Errorf("unexpected errors: %v", res.Errors())
			}
			kinds := map[string]string{}
			for _, e := range out.Entities {
				kinds[e.Entity.Entity.Entity.ID] = e.Entity.RealmKind
				for _, a := range e.Ancestors {
					kinds["ancestor "+a.Entity.Entity.ID] = a.RealmKind
				}
			}
			want := map[string]string{"STD": entity.KindStandard, "PART": entity.KindStandard, "ancestor STD": entity.KindStandard}
			if !reflect.DeepEqual(kinds, want) {
				t.Errorf("kinds = %v, want %v", kinds, want)
			}
			if reread != 0 {
				t.Errorf("the root manifest was read %d times, want none: Resolve has it", reread)
			}
		})
	}
}
