package realmresolve

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/SteerSpec/strspc-manager/src/entity"
	"github.com/SteerSpec/strspc-manager/src/result"
)

// homeAt makes dir the home directory for the test, so that the search for a
// repository holding a realm stops below it.
func homeAt(t *testing.T, dir string) {
	t.Helper()
	old := userHomeDir
	userHomeDir = func() (string, error) { return dir, nil }
	t.Cleanup(func() { userHomeDir = old })
}

// gitRepo makes dir a git repository, so that the local dependency sources
// of the realms below it may name any directory inside it.
func gitRepo(t *testing.T, dir string) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(dir, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".git", "HEAD"), []byte("ref: refs/heads/main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

// rootTree writes files below a new temporary directory, which it makes the
// home directory, and returns that directory with its links evaluated. A path
// ending in ".git/HEAD" makes its directory a git repository.
func rootTree(t *testing.T, files map[string]string) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	homeAt(t, dir)
	for rel, content := range files {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// manifestJSON returns a realm.json declaring id and, when source is not
// empty, a dependency on depID at source.
func manifestJSON(id, depID, source, rest string) string {
	deps := ""
	if source != "" {
		deps = `,"dependencies":[{"realm_id":"` + depID + `","version":"1.0.0","source":"` + source + `"}]`
	}
	return `{"realm":{"id":"` + id + `","title":"R","version":"1.0.0"}` + deps + rest + `}`
}

// entityJSON returns an entity file for id, inheriting inherits when it is
// not empty.
func entityJSON(id, inherits string) string {
	inh := ""
	if inherits != "" {
		inh = `,"inherits":"` + inherits + `"`
	}
	return `{"entity":{"id":"` + id + `","title":"E","visibility":"public"` + inh + `},"rule_set":{"version":"0.1.0","hash":null},"rules":[{"id":"` + id + `-001","state":"P","body":"Rule."}],"notes":[]}`
}

// readLog records the absolute path of each file the resolver reads.
type readLog struct {
	mu    sync.Mutex
	paths []string
}

func (l *readLog) read(p string) ([]byte, error) {
	abs, err := filepath.Abs(p)
	if err != nil {
		return nil, err
	}
	l.mu.Lock()
	l.paths = append(l.paths, abs)
	l.mu.Unlock()
	return entity.ReadFile(p)
}

// noneBelow fails the test when a file below dir was read.
func (l *readLog) noneBelow(t *testing.T, dir string) {
	t.Helper()
	for _, p := range l.paths {
		if p == dir || strings.HasPrefix(p, dir+string(filepath.Separator)) {
			t.Errorf("read %s, below %s", p, dir)
		}
	}
}

// resolveAt resolves the realm whose manifest is at dir/realm.json.
func resolveAt(t *testing.T, dir string, opts ...Option) (*ResolveResult, *result.Result) {
	t.Helper()
	rf, err := entity.LoadRealm(filepath.Join(dir, "realm.json"))
	if err != nil {
		t.Fatal(err)
	}
	return New(opts...).Resolve(context.Background(), rf, dir)
}

func codes(res *result.Result) []string {
	var out []string
	for _, d := range res.Diagnostics {
		out = append(out, d.Code)
	}
	return out
}

// A local source of a realm in a git repository must stay inside that
// repository; whether the directory it names exists or not, nothing there is
// read.
func TestResolve_LocalSourceMustStayInsideItsRoot(t *testing.T) {
	tests := []struct {
		source string
		want   string // "" for no diagnostic
	}{
		{"../core", ""},
		{"../../repo/core", ""},
		{"../core/../core", ""},
		{"../../elsewhere", "RR030"},
		{"../../missing", "RR030"},
		{"../core/../../elsewhere", "RR030"},
		{"../../../../../../../../../../../../elsewhere", "RR030"},
	}
	for _, tt := range tests {
		t.Run(tt.source, func(t *testing.T) {
			dir := rootTree(t, map[string]string{
				"repo/.git/HEAD":       "ref: refs/heads/main\n",
				"repo/app/realm.json":  manifestJSON("dev.app", "dev.core", tt.source, ""),
				"repo/core/realm.json": manifestJSON("dev.core", "", "", ""),
				"elsewhere/realm.json": manifestJSON("dev.core", "", "", ""),
			})
			log := &readLog{}
			got, res := resolveAt(t, filepath.Join(dir, "repo", "app"), WithReadFile(log.read))
			if tt.want == "" {
				if len(res.Diagnostics) != 0 || len(got.Dependencies) != 1 {
					t.Fatalf("got %v and %d dependencies, want none and 1", res.Diagnostics, len(got.Dependencies))
				}
				return
			}
			if c := codes(res); len(c) != 1 || c[0] != tt.want {
				t.Fatalf("got %v, want one %s", res.Diagnostics, tt.want)
			}
			d := res.Diagnostics[0]
			if d.Severity != result.Error || !strings.Contains(d.Message, `"dev.core"`) || !strings.Contains(d.Message, tt.source) {
				t.Errorf("diagnostic = %+v", d)
			}
			if len(got.Dependencies) != 0 {
				t.Errorf("resolved %d dependencies, want none", len(got.Dependencies))
			}
			log.noneBelow(t, filepath.Join(dir, "elsewhere"))
		})
	}
}

// With no git repository the root is the realm's own directory, unless the
// caller names another that holds it.
func TestResolve_LocalSourceRootWithoutGit(t *testing.T) {
	files := map[string]string{
		"app/realm.json":  manifestJSON("dev.app", "dev.core", "../core", ""),
		"core/realm.json": manifestJSON("dev.core", "", "", ""),
	}
	t.Run("default", func(t *testing.T) {
		dir := rootTree(t, files)
		_, res := resolveAt(t, filepath.Join(dir, "app"))
		if c := codes(res); len(c) != 1 || c[0] != "RR030" {
			t.Fatalf("got %v, want one RR030", res.Diagnostics)
		}
	})
	t.Run("named root", func(t *testing.T) {
		dir := rootTree(t, files)
		got, res := resolveAt(t, filepath.Join(dir, "app"), WithSourceRoot(dir))
		if len(res.Diagnostics) != 0 || len(got.Dependencies) != 1 {
			t.Fatalf("got %v and %d dependencies", res.Diagnostics, len(got.Dependencies))
		}
	})
	t.Run("named root as a relative path", func(t *testing.T) {
		dir := rootTree(t, files)
		t.Chdir(filepath.Join(dir, "app"))
		got, res := resolveAt(t, filepath.Join(dir, "app"), WithSourceRoot(".."))
		if len(res.Diagnostics) != 0 || len(got.Dependencies) != 1 {
			t.Fatalf("got %v and %d dependencies", res.Diagnostics, len(got.Dependencies))
		}
	})
}

// A root the caller names replaces the repository: it may be narrower.
func TestResolve_NamedSourceRootNarrowerThanTheRepository(t *testing.T) {
	dir := rootTree(t, map[string]string{
		"repo/.git/HEAD":       "ref: refs/heads/main\n",
		"repo/app/realm.json":  manifestJSON("dev.app", "dev.core", "../core", ""),
		"repo/core/realm.json": manifestJSON("dev.core", "", "", ""),
	})
	app := filepath.Join(dir, "repo", "app")
	_, res := resolveAt(t, app, WithSourceRoot(app))
	if c := codes(res); len(c) != 1 || c[0] != "RR030" {
		t.Fatalf("got %v, want one RR030", res.Diagnostics)
	}
}

// A named root that does not hold the realm, or does not resolve, is RR030
// and nothing is resolved.
func TestResolve_NamedSourceRootMustHoldTheRealm(t *testing.T) {
	for name, root := range map[string]string{"elsewhere": "other", "missing": "missing"} {
		t.Run(name, func(t *testing.T) {
			dir := rootTree(t, map[string]string{
				"app/realm.json":      manifestJSON("dev.app", "dev.core", "core", ""),
				"app/core/realm.json": manifestJSON("dev.core", "", "", ""),
				"app/APP.json":        entityJSON("APP", ""),
				"other/x.txt":         "",
			})
			log := &readLog{}
			got, res := resolveAt(t, filepath.Join(dir, "app"), WithSourceRoot(filepath.Join(dir, root)), WithReadFile(log.read))
			if c := codes(res); len(c) != 1 || c[0] != "RR030" {
				t.Fatalf("got %v, want one RR030", res.Diagnostics)
			}
			if len(got.Dependencies) != 0 || len(log.paths) != 0 {
				t.Errorf("resolved %d dependencies and read %v, want nothing", len(got.Dependencies), log.paths)
			}
		})
	}
}

// A named root does not hold a realm directory that does not resolve.
func TestTreeSourceRoot_NamedRootAndUnresolvedRealmDir(t *testing.T) {
	dir := t.TempDir()
	r := New(WithSourceRoot(dir))
	if root, err := r.treeSourceRoot(filepath.Join(dir, "missing")); err == nil {
		t.Fatalf("got root %q, want an error", root)
	}
}

// A directory is a repository when its .git is a directory holding HEAD, or
// a file naming a gitdir that exists.
func TestResolve_LocalSourceRootRepositoryMarkers(t *testing.T) {
	tests := []struct {
		name  string
		files map[string]string
		ok    bool
	}{
		{".git directory with HEAD", map[string]string{"repo/.git/HEAD": "ref: refs/heads/main\n"}, true},
		{".git directory without HEAD", map[string]string{"repo/.git/config": ""}, false},
		{"gitfile naming a relative gitdir", map[string]string{"repo/.git": "gitdir: ../gitdirs/repo\n", "gitdirs/repo/HEAD": ""}, true},
		{"gitfile naming an absolute gitdir", map[string]string{"repo/.git": "gitdir: {{dir}}/gitdirs/repo\n", "gitdirs/repo/HEAD": ""}, true},
		{"gitfile naming a missing gitdir", map[string]string{"repo/.git": "gitdir: ../gitdirs/repo\n"}, false},
		{"gitfile naming a file", map[string]string{"repo/.git": "gitdir: ../gitdirs/repo\n", "gitdirs/repo": ""}, false},
		{"gitfile without gitdir", map[string]string{"repo/.git": "ref: x\n"}, false},
		{"empty gitfile", map[string]string{"repo/.git": ""}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			files := map[string]string{
				"repo/app/realm.json":  manifestJSON("dev.app", "dev.core", "../core", ""),
				"repo/core/realm.json": manifestJSON("dev.core", "", "", ""),
			}
			for k, v := range tt.files {
				files[k] = strings.ReplaceAll(v, "{{dir}}", filepath.ToSlash(dir))
			}
			dir = rootTreeIn(t, dir, files)
			_, res := resolveAt(t, filepath.Join(dir, "repo", "app"))
			if tt.ok && len(res.Diagnostics) != 0 {
				t.Fatalf("got %v, want none", res.Diagnostics)
			}
			if !tt.ok && (len(res.Diagnostics) != 1 || res.Diagnostics[0].Code != "RR030") {
				t.Fatalf("got %v, want one RR030", res.Diagnostics)
			}
		})
	}
}

// rootTreeIn is rootTree in the directory dir.
func rootTreeIn(t *testing.T, dir string, files map[string]string) string {
	t.Helper()
	homeAt(t, dir)
	for rel, content := range files {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// The search for the repository holding a realm stops below the home
// directory: the home directory is never taken for it.
func TestResolve_LocalSourceRootStopsBelowHome(t *testing.T) {
	files := map[string]string{
		".git/HEAD":            "ref: refs/heads/main\n",
		"proj/app/realm.json":  manifestJSON("dev.app", "dev.core", "../core", ""),
		"proj/core/realm.json": manifestJSON("dev.core", "", "", ""),
	}
	dir := rootTree(t, files)
	_, res := resolveAt(t, filepath.Join(dir, "proj", "app"))
	if c := codes(res); len(c) != 1 || c[0] != "RR030" {
		t.Fatalf("home as the repository: got %v, want one RR030", res.Diagnostics)
	}

	files["proj/.git/HEAD"] = "ref: refs/heads/main\n"
	dir = rootTree(t, files)
	if _, res := resolveAt(t, filepath.Join(dir, "proj", "app")); len(res.Diagnostics) != 0 {
		t.Fatalf("repository below home: got %v, want none", res.Diagnostics)
	}

	// No home directory: the search goes up to the top.
	delete(files, "proj/.git/HEAD")
	dir = rootTree(t, files)
	userHomeDir = func() (string, error) { return "", os.ErrNotExist }
	if _, res := resolveAt(t, filepath.Join(dir, "proj", "app")); len(res.Diagnostics) != 0 {
		t.Fatalf("no home: got %v, want none", res.Diagnostics)
	}
}

// A sub-realm's own dependencies are held to the root of its tree, or to the
// innermost repository holding the sub-realm inside it.
func TestResolve_SubRealmLocalSourceStaysInsideItsRoot(t *testing.T) {
	tests := []struct {
		name, source string
		nested       bool
		want         string
	}{
		{"inside", "../../core", false, ""},
		{"not inside", "../../../elsewhere", false, "RR030"},
		{"nested repository", "../../core", true, "RR030"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			files := map[string]string{
				"repo/.git/HEAD":          "ref: refs/heads/main\n",
				"repo/app/realm.json":     manifestJSON("dev.app", "", "", `,"sub_realms":["sub"]`),
				"repo/app/sub/realm.json": manifestJSON("dev.app.sub", "dev.core", tt.source, ""),
				"repo/core/realm.json":    manifestJSON("dev.core", "", "", ""),
				"elsewhere/realm.json":    manifestJSON("dev.core", "", "", ""),
			}
			if tt.nested {
				files["repo/app/sub/.git/HEAD"] = ""
			}
			dir := rootTree(t, files)
			log := &readLog{}
			got, res := resolveAt(t, filepath.Join(dir, "repo", "app"), WithReadFile(log.read))
			if tt.want == "" {
				if len(res.Diagnostics) != 0 || len(got.SubRealms) != 1 || len(got.SubRealms[0].Dependencies) != 1 {
					t.Fatalf("got %v", res.Diagnostics)
				}
				return
			}
			if c := codes(res); len(c) != 1 || c[0] != tt.want {
				t.Fatalf("got %v, want one %s", res.Diagnostics, tt.want)
			}
			log.noneBelow(t, filepath.Join(dir, "elsewhere"))
			log.noneBelow(t, filepath.Join(dir, "repo", "core"))
		})
	}
}

// A dependency's own sources, loaded on demand for an inheritance chain, are
// held to the innermost repository holding it inside the root it was reached
// in: a dependency's root only narrows.
func TestResolve_DependencySourceRootOnlyNarrows(t *testing.T) {
	tests := []struct {
		name  string
		x, y  string // directories of dev.x and dev.y below repo/
		extra map[string]string
		root  string // a root to name, below the test directory
		want  string
	}{
		{"one repository", "x", "lib/y", nil, "", ""},
		{"nested repository", "x", "lib/y", map[string]string{"repo/lib/y/.git/HEAD": ""}, "", "RR030"},
		{"nested repository through a gitfile", "x", "lib/y", map[string]string{"repo/lib/y/.git": "gitdir: ../../../gitdirs/y\n", "gitdirs/y/HEAD": ""}, "", "RR030"},
		{"gitfile naming a missing gitdir", "x", "lib/y", map[string]string{"repo/lib/y/.git": "gitdir: ../../../gitdirs/y\n"}, "", ""},
		{"nested repository holding both", "lib/x", "lib/y", map[string]string{"repo/lib/.git/HEAD": ""}, "", "RR030"},
		{"named root narrower than the repository", "lib/x", "lib/y", nil, "repo/lib", "RR030"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rel := func(from, to string) string {
				r, err := filepath.Rel(filepath.FromSlash(from), filepath.FromSlash(to))
				if err != nil {
					t.Fatal(err)
				}
				return filepath.ToSlash(r)
			}
			files := map[string]string{
				"repo/.git/HEAD":               "ref: refs/heads/main\n",
				"repo/" + tt.x + "/realm.json": manifestJSON("dev.x", "dev.y", rel(tt.x, tt.y), ""),
				"repo/" + tt.x + "/CHD.json":   entityJSON("CHD", "dev.y:MID"),
				"repo/" + tt.y + "/realm.json": manifestJSON("dev.y", "dev.z", rel(tt.y, "z"), ""),
				"repo/" + tt.y + "/MID.json":   entityJSON("MID", "dev.z:PAR"),
				"repo/z/realm.json":            manifestJSON("dev.z", "", "", ""),
				"repo/z/PAR.json":              entityJSON("PAR", ""),
			}
			for k, v := range tt.extra {
				files[k] = v
			}
			dir := rootTree(t, files)
			log := &readLog{}
			opts := []Option{WithReadFile(log.read)}
			if tt.root != "" {
				opts = append(opts, WithSourceRoot(filepath.Join(dir, filepath.FromSlash(tt.root))))
			}
			_, res := resolveAt(t, filepath.Join(dir, "repo", filepath.FromSlash(tt.x)), opts...)
			if tt.want == "" {
				if len(res.Diagnostics) != 0 {
					t.Fatalf("got %v, want none", res.Diagnostics)
				}
				return
			}
			if len(diagsFor(res, tt.want, `"dev.z"`)) != 1 {
				t.Fatalf("got %v, want an %s for dev.z", res.Diagnostics, tt.want)
			}
			log.noneBelow(t, filepath.Join(dir, "repo", "z"))
		})
	}
}

// The manifest above a dependency is read for its parent only inside the
// dependency's root.
func TestResolve_DependencyParentManifestInsideItsRoot(t *testing.T) {
	dir := rootTree(t, map[string]string{
		"repo/.git/HEAD":        "ref: refs/heads/main\n",
		"repo/x/realm.json":     manifestJSON("dev.x", "dev.lib.y", "../lib/y", ""),
		"repo/x/CHD.json":       entityJSON("CHD", "dev.lib.y:MID"),
		"repo/lib/realm.json":   manifestJSON("dev.lib", "", "", `,"sub_realms":["y"]`),
		"repo/lib/y/.git/HEAD":  "",
		"repo/lib/y/realm.json": manifestJSON("dev.lib.y", "", "", ""),
		"repo/lib/y/MID.json":   entityJSON("MID", ""),
	})
	log := &readLog{}
	if _, res := resolveAt(t, filepath.Join(dir, "repo", "x"), WithReadFile(log.read)); len(res.Diagnostics) != 0 {
		t.Fatalf("got %v, want none", res.Diagnostics)
	}
	for _, p := range log.paths {
		if p == filepath.Join(dir, "repo", "lib", "realm.json") {
			t.Errorf("read %s, above the root of dev.lib.y", p)
		}
	}
}
