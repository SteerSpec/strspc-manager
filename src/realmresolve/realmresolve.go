// Package realmresolve resolves Realm dependencies declared in realm.json.
// It fetches remote Realms (e.g. github:// URIs), resolves local paths,
// caches results, and detects EUID collisions across dependent Realms
// (RR001–RR012). It also resolves the inheritance chains of the Realm's
// entities across Realms, loading dependencies of dependencies on demand
// (RR013–RR016, RR027, RR028), checks the realm-qualified references in their relation notes
// and bodies (RR017–RR021), and checks both against entity visibility
// (RR022–RR025). A local dependency source must stay inside its root
// (RR030, WithSourceRoot).
package realmresolve

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/SteerSpec/strspc-manager/src/entity"
	"github.com/SteerSpec/strspc-manager/src/inherit"
	"github.com/SteerSpec/strspc-manager/src/internal/realmfs"
	"github.com/SteerSpec/strspc-manager/src/remote"
	"github.com/SteerSpec/strspc-manager/src/result"
)

const module = "realm-resolve"

// ResolveResult holds the resolved dependencies and sub-realms for a realm.
type ResolveResult struct {
	// Dependencies holds the Realms declared in the manifest's dependencies, in
	// declaration order.
	Dependencies []*ResolvedRealm
	// SubRealms holds the child Realms named in the manifest's sub_realms, each
	// with its effective dependencies.
	SubRealms []*ResolvedRealm
	// Inheritance holds the resolved chain of every entity of the Realm and
	// its sub-realms that declares `inherits` and whose chain resolved, in
	// EUID order.
	Inheritance []*Inheritance
	// Entities holds every entity of the Realm and its sub-realms, sorted by
	// EUID: those of Inheritance as they are there, and each other one with no
	// Ancestors. An entity whose chain failed to resolve has none either, and
	// a diagnostic says why.
	Entities []*Inheritance
	// Extended maps the qualified ID (<realm-id>:<rule id>) of each rule of
	// the Realm, its sub-realms and their inheritance chains that has an
	// `extends` note to the live rules the note names, in note order.
	Extended map[string][]inherit.Extended
}

// ResolvedRealm represents a single resolved dependency or sub-realm.
type ResolvedRealm struct {
	// Realm is the parsed realm.json manifest of the resolved Realm.
	Realm *entity.RealmFile
	// Dir is the absolute path to the resolved realm directory.
	Dir string
	// EUIDs maps each EUID to its absolute file path.
	EUIDs map[string]string
	// Entities maps each EUID to its parsed entity: the entity file, or the
	// sub-entity within it.
	Entities map[string]*entity.File

	// Dependencies holds the resolved effective dependencies of a
	// sub-realm (inherited from the parent plus its own). Nil for
	// dependencies themselves.
	Dependencies []*ResolvedRealm

	// origin is the github:// reference Dir was fetched from, or the
	// reference it maps to inside the resolver's Origin; nil for a purely
	// local realm. Relative dependencies of the realm, loaded on demand for
	// inheritance chains, are rebased against it.
	origin *remote.Ref
	// root is the directory, with its links evaluated, that the realm's own
	// local dependency sources must stay inside; "" when it is unknown, and
	// then none is resolved.
	root string
}

// Config holds options for the RealmResolver.
type Config struct {
	// CacheTTL is the cache time-to-live for mutable remote refs such as
	// @latest (default: 24h).
	CacheTTL time.Duration
	// CacheDir is the path to the cache directory; remote dependencies land
	// under <CacheDir>/github/.
	CacheDir string

	// Fetcher downloads github:// dependency sources. When nil and CacheDir
	// is set, New builds one from CacheDir, CacheTTL and the
	// GITHUB_TOKEN/GH_TOKEN environment variables. When nil and no cache
	// dir is configured, remote dependencies fail with RR012.
	Fetcher *remote.Fetcher

	// Origin is the github:// reference the resolved realm was fetched
	// from, when it is not a local realm. The fetcher extracts only the
	// requested subtree, so a relative dependency that leaves that subtree
	// (`../core/` next to `rules/cli`) does not exist on disk although it
	// does in the repository; with Origin set such sources are rewritten
	// to github:// references on the same repository and ref, for the
	// realm and its sub-realms alike.
	Origin *remote.Ref

	// ReadFile reads each file the resolver parses: the entity files and
	// realm.json of the Realm's tree, of its dependencies and of theirs loaded
	// on demand for inheritance chains and qualified references, sub-realm and
	// parent manifests, and those read for a Realm's kind. Files of a github://
	// dependency are read with it too, from the directory the fetcher
	// extracted them to; the fetcher's own download and cache bookkeeping is
	// not. Directories are still listed and checked on disk, and the root
	// manifest is the one passed to Resolve. Nil reads with entity.ReadFile.
	ReadFile entity.ReadFileFunc

	// SourceRoot is the directory that the local dependency sources of the
	// realm passed to Resolve, and of its sub-realms, must stay inside; it
	// must hold that realm. When empty, the root is the innermost git
	// repository holding the realm (a directory whose .git is a directory
	// holding HEAD, or a file naming a gitdir that exists), searched no
	// higher than below the home directory; with none, it is the realm's
	// own directory, and with Origin the materialised subtree. A sub-realm,
	// or a dependency reached inside a root, holds its own sources to the
	// innermost repository holding it inside that root, or to that root: a
	// root only narrows. A source that names a directory not inside its root
	// is RR030.
	SourceRoot string
}

// Option configures the RealmResolver.
type Option func(*Config)

// WithCacheTTL sets the cache time-to-live.
func WithCacheTTL(ttl time.Duration) Option {
	return func(c *Config) { c.CacheTTL = ttl }
}

// WithCacheDir sets the cache directory path.
func WithCacheDir(dir string) Option {
	return func(c *Config) { c.CacheDir = dir }
}

// WithOrigin declares that the realm passed to Resolve is the subtree
// ref.Path of a remote repository, materialised at baseDir. Relative
// dependency sources that leave the subtree are resolved against the
// repository at that ref instead of the local cache layout.
func WithOrigin(ref remote.Ref) Option {
	return func(c *Config) { c.Origin = &ref }
}

// WithReadFile makes the resolver parse the bytes read returns for each file it
// would read (Config.ReadFile), so a caller that validates each file in read
// and returns the bytes it validated knows nothing else is resolved.
// read gets the path the resolver opens. The entity files below baseDir,
// outside its sub-realms, come joined to baseDir as given, so relative when
// baseDir is; every other file (sub-realm files and manifests, dependencies,
// parent manifests, manifests read for a Realm's kind) comes as an absolute
// path. A caller that keys on paths normalises them with filepath.Abs. read
// may be asked for one path more than once: return the same bytes each
// time for one view of the file. Nil bytes with no error are an empty file,
// which doesn't parse. Its error is treated as a read error from
// disk would be: reported, mostly as RR002 or RR008, except where such an
// error is silent and leaves out what the file would give (an extends target
// in a dependency first loaded for it, a dependency's sub-realm manifest, a
// parent manifest, a manifest read for a Realm's kind). A caller that must
// fail on every refusal records them in read. Wrap entity.ReadFile to keep
// its refusal of links.
func WithReadFile(read entity.ReadFileFunc) Option {
	return func(c *Config) { c.ReadFile = read }
}

// WithSourceRoot sets the directory that the local dependency sources of the
// realm passed to Resolve, and of its sub-realms, must stay inside
// (Config.SourceRoot). It replaces the default, the innermost git repository
// holding the realm, and may be wider or narrower than that; it must hold the
// realm, or Resolve reports RR030 and resolves nothing.
func WithSourceRoot(dir string) Option {
	return func(c *Config) { c.SourceRoot = dir }
}

// WithRemoteFetcher supplies the fetcher used for github:// dependency
// sources, overriding the one New would build from CacheDir/CacheTTL.
func WithRemoteFetcher(f *remote.Fetcher) Option {
	return func(c *Config) { c.Fetcher = f }
}

// RealmResolver resolves Realm dependencies.
type RealmResolver struct {
	cfg Config
}

// New creates a RealmResolver with the given options.
func New(opts ...Option) *RealmResolver {
	cfg := Config{CacheTTL: 24 * time.Hour}
	for _, opt := range opts {
		opt(&cfg)
	}
	if cfg.Fetcher == nil && cfg.CacheDir != "" {
		cfg.Fetcher = &remote.Fetcher{
			Token:       remote.TokenFromEnv(),
			TokenOwners: remote.TokenOwnersFromEnv(),
			CacheDir:    cfg.CacheDir,
			TTL:         cfg.CacheTTL,
		}
	}
	return &RealmResolver{cfg: cfg}
}

// Resolve fetches and resolves all dependencies declared in a RealmFile.
// baseDir is the directory containing the parent realm.json.
func (r *RealmResolver) Resolve(ctx context.Context, rf *entity.RealmFile, baseDir string) (*ResolveResult, *result.Result) {
	res := &result.Result{}
	out := &ResolveResult{}

	if err := realmfs.CheckRoot(baseDir); err != nil {
		res.Add(result.Diagnostic{Module: module, Code: "RR002", Severity: result.Error, Message: fmt.Sprintf("realm directory: %v", err), Path: baseDir})
		return out, res
	}

	if err := ctx.Err(); err != nil {
		res.Add(result.Diagnostic{
			Module:   module,
			Code:     "RR000",
			Severity: result.Error,
			Message:  err.Error(),
			Path:     baseDir,
		})
		return out, res
	}

	// Sub-realm dependencies are resolved relative to their own directory;
	// rootDir anchors them to the realm root for origin rebasing.
	rootDir, err := filepath.Abs(baseDir)
	if err != nil {
		rootDir = baseDir
	}

	// RR030: the root the tree's local dependency sources must stay inside.
	srcRoot, err := r.treeSourceRoot(rootDir)
	if err != nil {
		res.Add(result.Diagnostic{Module: module, Code: "RR030", Severity: result.Error, Message: err.Error(), Path: baseDir})
		return out, res
	}

	// Collect parent realm EUIDs. When sub-realms are declared, exclude
	// their directories so their entities don't appear in the parent's
	// EUID set (they are checked separately).
	walkOpts := []entity.WalkOption{entity.WithReadFile(r.cfg.ReadFile)}
	if len(rf.SubRealms) > 0 {
		walkOpts = append(walkOpts, entity.WithExcludeDirs(rf.SubRealms))
	}
	parentEUIDs, parentEntities := collectEUIDs(ctx, baseDir, res, walkOpts...)

	// Track all dependency EUIDs for dep-vs-dep collision detection.
	allDepEUIDs := make(map[string]string) // EUID → realm_id
	// Resolved parent dependencies by realm_id, reused by sub-realms.
	parentResolved := make(map[string]*ResolvedRealm)

	for _, dep := range rf.Dependencies {
		if err := ctx.Err(); err != nil {
			res.Add(result.Diagnostic{
				Module:   module,
				Code:     "RR000",
				Severity: result.Error,
				Message:  err.Error(),
				Path:     baseDir,
			})
			return out, res
		}

		// RR006: self-referencing dependency.
		if dep.RealmID == rf.Realm.ID {
			res.Add(result.Diagnostic{
				Module:   module,
				Code:     "RR006",
				Severity: result.Error,
				Message:  fmt.Sprintf("self-referencing dependency: realm_id %q matches parent realm", dep.RealmID),
				Path:     baseDir,
			})
			continue
		}

		resolved := r.resolveDep(ctx, dep, baseDir, rootDir, srcRoot, res)
		if resolved == nil {
			continue
		}
		resolvedDir := resolved.Dir

		// RR005: EUID collisions — parent vs dependency.
		for euid, depPath := range resolved.EUIDs {
			if parentPath, ok := parentEUIDs[euid]; ok {
				res.Add(result.Diagnostic{
					Module:   module,
					Code:     "RR005",
					Severity: result.Error,
					Message:  fmt.Sprintf("EUID collision: %q exists in parent (%s) and dependency %q (%s)", euid, parentPath, dep.RealmID, depPath),
					Path:     resolvedDir,
				})
			}
		}

		// RR005: EUID collisions — dependency vs dependency.
		for euid, depPath := range resolved.EUIDs {
			if prevRealm, ok := allDepEUIDs[euid]; ok {
				res.Add(result.Diagnostic{
					Module:   module,
					Code:     "RR005",
					Severity: result.Error,
					Message:  fmt.Sprintf("EUID collision: %q exists in dependency %q and dependency %q (%s)", euid, prevRealm, dep.RealmID, depPath),
					Path:     resolvedDir,
				})
			}
			allDepEUIDs[euid] = dep.RealmID
		}

		parentResolved[dep.RealmID] = resolved
		out.Dependencies = append(out.Dependencies, resolved)
	}

	// --- Sub-realm resolution ---
	allSubRealmEUIDs := make(map[string]string) // EUID → "sub-realm-name (file-path)"

	for _, subRealmName := range rf.SubRealms {
		if err := ctx.Err(); err != nil {
			res.Add(result.Diagnostic{
				Module:   module,
				Code:     "RR000",
				Severity: result.Error,
				Message:  err.Error(),
				Path:     baseDir,
			})
			return out, res
		}

		// Validate sub-realm name is a clean directory name (no path traversal).
		if subRealmName == "" || subRealmName == "." || subRealmName == ".." ||
			strings.ContainsAny(subRealmName, "/\\") || filepath.IsAbs(subRealmName) ||
			filepath.VolumeName(subRealmName) != "" {
			res.Add(result.Diagnostic{
				Module:   module,
				Code:     "RR007",
				Severity: result.Error,
				Message:  fmt.Sprintf("sub-realm %q: invalid directory name", subRealmName),
				Path:     baseDir,
			})
			continue
		}

		subDir := filepath.Join(baseDir, subRealmName)
		subDir, err := filepath.Abs(subDir)
		if err != nil {
			res.Add(result.Diagnostic{
				Module:   module,
				Code:     "RR007",
				Severity: result.Error,
				Message:  fmt.Sprintf("sub-realm %q: cannot resolve absolute path: %v", subRealmName, err),
				Path:     baseDir,
			})
			continue
		}

		// RR007: sub-realm directory must exist and be a directory, not a
		// link to one.
		if err := realmfs.Dir(subDir); err != nil {
			res.Add(result.Diagnostic{
				Module:   module,
				Code:     "RR007",
				Severity: result.Error,
				Message:  fmt.Sprintf("sub-realm %q: directory %q does not exist, is not a directory or is a link", subRealmName, subDir),
				Path:     subDir,
			})
			continue
		}

		// RR008: load realm.json from sub-realm directory.
		subRealmPath := filepath.Join(subDir, "realm.json")
		subRF, err := entity.LoadRealmUsing(subRealmPath, r.cfg.ReadFile)
		if err != nil {
			res.Add(result.Diagnostic{
				Module:   module,
				Code:     "RR008",
				Severity: result.Error,
				Message:  fmt.Sprintf("sub-realm %q: cannot load realm.json from %q: %v", subRealmName, subRealmPath, err),
				Path:     subRealmPath,
			})
			continue
		}

		// RR009: sub-realm ID must match parent.id + "." + dirname.
		expectedID := rf.Realm.ID + "." + subRealmName
		if subRF.Realm.ID != expectedID {
			res.Add(result.Diagnostic{
				Module:   module,
				Code:     "RR009",
				Severity: result.Error,
				Message:  fmt.Sprintf("sub-realm %q: expected ID %q but found %q", subRealmName, expectedID, subRF.Realm.ID),
				Path:     subRealmPath,
			})
			continue
		}

		// RR010: sub-realm must not declare its own sub_realms.
		if len(subRF.SubRealms) > 0 {
			res.Add(result.Diagnostic{
				Module:   module,
				Code:     "RR010",
				Severity: result.Error,
				Message:  fmt.Sprintf("sub-realm %q declares nested sub_realms; only one level of nesting is allowed", subRealmName),
				Path:     subRealmPath,
			})
			continue
		}

		// Collect EUIDs from the sub-realm directory.
		subEUIDs, subEntities := collectEUIDs(ctx, subDir, res, entity.WithReadFile(r.cfg.ReadFile))

		// RR011: EUID collision — sub-realm vs parent.
		for euid, subPath := range subEUIDs {
			if parentPath, ok := parentEUIDs[euid]; ok {
				res.Add(result.Diagnostic{
					Module:   module,
					Code:     "RR011",
					Severity: result.Error,
					Message:  fmt.Sprintf("EUID collision: %q exists in parent (%s) and sub-realm %q (%s)", euid, parentPath, subRealmName, subPath),
					Path:     subDir,
				})
			}
		}

		// RR011: EUID collision — sub-realm vs sibling sub-realm.
		for euid, subPath := range subEUIDs {
			if prevSub, ok := allSubRealmEUIDs[euid]; ok {
				res.Add(result.Diagnostic{
					Module:   module,
					Code:     "RR011",
					Severity: result.Error,
					Message:  fmt.Sprintf("EUID collision: %q exists in %s and sub-realm %q (%s)", euid, prevSub, subRealmName, subPath),
					Path:     subDir,
				})
			} else {
				allSubRealmEUIDs[euid] = fmt.Sprintf("sub-realm %q (%s)", subRealmName, subPath)
			}
		}

		// Dependency inheritance: merge parent deps with sub-realm's own,
		// then resolve the effective list. Inherited deps reuse the parent's
		// resolution; the sub-realm's own deps are resolved relative to its
		// directory.
		// A sub-realm MUST NOT repeat a dependency its parent declares
		// (RLM-027, which realm-lint reports as RM032), so the parent's wins
		// and the repeat isn't resolved.
		parentIDs := make(map[string]struct{}, len(rf.Dependencies))
		for _, d := range rf.Dependencies {
			parentIDs[d.RealmID] = struct{}{}
		}
		ownIDs := make(map[string]struct{}, len(subRF.Dependencies))
		for _, d := range subRF.Dependencies {
			if _, repeated := parentIDs[d.RealmID]; !repeated {
				ownIDs[d.RealmID] = struct{}{}
			}
		}
		subRF.Dependencies = mergeDepLists(rf.Dependencies, subRF.Dependencies)
		// A sub-realm that is a repository of its own narrows the root.
		subRoot := srcRoot
		if real, err := realDir(subDir); err == nil && srcRoot != "" {
			subRoot = narrowRoot(srcRoot, real)
		}
		subDeps := r.resolveSubRealmDeps(ctx, subRF, subDir, rootDir, subRoot, ownIDs, parentResolved, res)

		// RR011: EUID collision — sub-realm vs its effective dependencies.
		for _, dep := range subDeps {
			for euid, depPath := range dep.EUIDs {
				if subPath, ok := subEUIDs[euid]; ok {
					res.Add(result.Diagnostic{
						Module:   module,
						Code:     "RR011",
						Severity: result.Error,
						Message:  fmt.Sprintf("EUID collision: %q exists in sub-realm %q (%s) and dependency %q (%s)", euid, subRealmName, subPath, dep.Realm.Realm.ID, depPath),
						Path:     subDir,
					})
				}
			}
		}

		out.SubRealms = append(out.SubRealms, &ResolvedRealm{
			Realm:        subRF,
			Dir:          subDir,
			EUIDs:        subEUIDs,
			Entities:     subEntities,
			Dependencies: subDeps,
			root:         subRoot,
		})
	}

	root := &ResolvedRealm{
		Realm:        rf,
		Dir:          rootDir,
		EUIDs:        parentEUIDs,
		Entities:     parentEntities,
		Dependencies: out.Dependencies,
		origin:       r.cfg.Origin,
		root:         srcRoot,
	}
	out.Inheritance = r.resolveInheritance(ctx, root, out.SubRealms, res)
	out.Entities = treeChains(root, out.SubRealms, out.Inheritance, r.cfg.ReadFile)
	r.checkNoteRefs(ctx, root, out.SubRealms, res)
	out.Extended = r.resolveExtended(ctx, root, out.SubRealms, res)

	return out, res
}

// resolveSubRealmDeps resolves a sub-realm's effective (merged) dependency
// list. Dependencies inherited from the parent (realm IDs not in ownIDs)
// reuse the parent's resolution and are skipped when the parent failed to
// resolve them, avoiding duplicate diagnostics. Dependencies the sub-realm
// declares itself, none of which its parent declares (mergeDepLists), are
// resolved against subDir and checked for EUID collisions with the dependencies already collected
// (RR005); parent-only collisions are reported once by the parent loop.
// Their local sources must stay inside srcRoot, the root of the sub-realm.
func (r *RealmResolver) resolveSubRealmDeps(ctx context.Context, subRF *entity.RealmFile, subDir, rootDir, srcRoot string, ownIDs map[string]struct{}, parentResolved map[string]*ResolvedRealm, res *result.Result) []*ResolvedRealm {
	var deps []*ResolvedRealm
	for _, dep := range subRF.Dependencies {
		if err := ctx.Err(); err != nil {
			res.Add(result.Diagnostic{
				Module:   module,
				Code:     "RR000",
				Severity: result.Error,
				Message:  err.Error(),
				Path:     subDir,
			})
			return deps
		}
		if _, own := ownIDs[dep.RealmID]; !own {
			if parent, ok := parentResolved[dep.RealmID]; ok {
				deps = append(deps, parent)
			}
			continue
		}
		if dep.RealmID == subRF.Realm.ID {
			res.Add(result.Diagnostic{
				Module:   module,
				Code:     "RR006",
				Severity: result.Error,
				Message:  fmt.Sprintf("self-referencing dependency: realm_id %q matches sub-realm", dep.RealmID),
				Path:     subDir,
			})
			continue
		}
		resolved := r.resolveDep(ctx, dep, subDir, rootDir, srcRoot, res)
		if resolved == nil {
			continue
		}
		// RR005: EUID collisions — own dependency vs the effective
		// dependencies collected so far (inherited first, then own).
		for euid, depPath := range resolved.EUIDs {
			for _, prev := range deps {
				if _, ok := prev.EUIDs[euid]; ok {
					res.Add(result.Diagnostic{
						Module:   module,
						Code:     "RR005",
						Severity: result.Error,
						Message:  fmt.Sprintf("EUID collision: %q exists in dependency %q and dependency %q (%s) of sub-realm %q", euid, prev.Realm.Realm.ID, dep.RealmID, depPath, subRF.Realm.ID),
						Path:     resolved.Dir,
					})
					break
				}
			}
		}
		deps = append(deps, resolved)
	}
	return deps
}

// resolveDep validates a dependency's source and resolves it, locally or
// through the remote fetcher. Relative paths are taken against baseDir;
// when the resolver has an Origin, relative paths that leave the fetched
// subtree (rootDir) are rebased onto the origin repository first. A local
// path must stay inside srcRoot, the root of the realm declaring it (RR030).
// Returns nil when the dependency cannot be resolved (diagnostics added).
func (r *RealmResolver) resolveDep(ctx context.Context, dep entity.RealmDep, baseDir, rootDir, srcRoot string, res *result.Result) *ResolvedRealm {
	// RR001: empty source.
	if dep.Source == "" {
		res.Add(result.Diagnostic{
			Module:   module,
			Code:     "RR001",
			Severity: result.Error,
			Message:  fmt.Sprintf("dependency %q has empty source", dep.RealmID),
			Path:     baseDir,
		})
		return nil
	}

	// RR001: a backslash is a separator on Windows and a plain character
	// elsewhere, so the directory a source with one names would depend on the
	// OS, and the checks comparing sources would disagree with resolution.
	if strings.Contains(dep.Source, "\\") && !strings.Contains(dep.Source, "://") {
		res.Add(result.Diagnostic{
			Module:   module,
			Code:     "RR001",
			Severity: result.Error,
			Message:  fmt.Sprintf("dependency %q has source %q with a backslash; write local paths with / only", dep.RealmID, dep.Source),
			Path:     baseDir,
		})
		return nil
	}

	// RR001: absolute paths not allowed.
	if filepath.IsAbs(dep.Source) {
		res.Add(result.Diagnostic{
			Module:   module,
			Code:     "RR001",
			Severity: result.Error,
			Message:  fmt.Sprintf("dependency %q has absolute source path %q; only relative paths are allowed", dep.RealmID, dep.Source),
			Path:     baseDir,
		})
		return nil
	}

	// Relative source of a remote realm: rebase onto the origin repository
	// when it leaves the subtree that was fetched.
	if r.cfg.Origin != nil && !strings.Contains(dep.Source, "://") {
		rebased, escapes := rebaseOnOrigin(*r.cfg.Origin, dep.Source, baseDir, rootDir)
		if escapes {
			res.Add(result.Diagnostic{
				Module:   module,
				Code:     "RR001",
				Severity: result.Error,
				Message:  fmt.Sprintf("dependency %q source %q escapes the repository root of %s", dep.RealmID, dep.Source, r.cfg.Origin.String()),
				Path:     baseDir,
			})
			return nil
		}
		if rebased != "" {
			dep.Source = rebased
		}
	}

	// Remote source: fetch into the cache, then treat as local.
	if strings.Contains(dep.Source, "://") {
		dir, ref, err := r.fetchRemote(ctx, dep)
		if err != nil {
			res.Add(result.Diagnostic{
				Module:   module,
				Code:     "RR012",
				Severity: result.Error,
				Message:  fmt.Sprintf("dependency %q: %v", dep.RealmID, err),
				Path:     dep.Source,
			})
			return nil
		}
		resolved := resolveLocalDep(ctx, dep, dir, r.cfg.ReadFile, res)
		if resolved != nil {
			resolved.origin = &ref
			// Its own local sources stay inside the subtree fetched; those
			// that leave it are rebased on its repository.
			resolved.root, _ = realDir(dir)
		}
		return resolved
	}

	// RR030: the directory the source names must be inside the root.
	target, err := "", errors.New("the root of the realm declaring it is unknown")
	if srcRoot != "" {
		target, err = sourceTarget(baseDir, dep.Source)
	}
	if err == nil && !within(srcRoot, target) {
		err = fmt.Errorf("it names %s, which is not inside the root %s: a local source must stay inside its root", target, srcRoot)
	}
	if err != nil {
		res.Add(result.Diagnostic{
			Module:   module,
			Code:     "RR030",
			Severity: result.Error,
			Message:  fmt.Sprintf("dependency %q: source %q: %v", dep.RealmID, dep.Source, err),
			Path:     baseDir,
		})
		return nil
	}

	// Resolve local path, through real directories only: a link on the way
	// could fetch another tree under the same ID, unseen by rule-diff.
	// No lexical fallback: "missing/../link" must not reach link.
	resolvedDir, walkErr := realmfs.DirFrom(baseDir, dep.Source)
	if walkErr != nil {
		msg := fmt.Sprintf("dependency %q: source %q: %v", dep.RealmID, dep.Source, walkErr)
		path := baseDir
		if errors.Is(walkErr, fs.ErrNotExist) {
			path = filepath.Join(baseDir, dep.Source)
			msg = fmt.Sprintf("dependency %q: resolved directory %q does not exist or is not a directory", dep.RealmID, path)
		}
		res.Add(result.Diagnostic{Module: module, Code: "RR002", Severity: result.Error, Message: msg, Path: path})
		return nil
	}
	resolved := resolveLocalDep(ctx, dep, resolvedDir, r.cfg.ReadFile, res)
	if resolved != nil {
		resolved.origin = originWithin(r.cfg.Origin, rootDir, resolvedDir)
		resolved.root = narrowRoot(srcRoot, target)
	}
	return resolved
}

// originWithin returns the repository reference of dir when it lies inside
// rootDir, the materialised subtree origin.Path of a remote repository; nil
// when there is no origin or dir is outside the subtree.
func originWithin(origin *remote.Ref, rootDir, dir string) *remote.Ref {
	if origin == nil {
		return nil
	}
	rel, err := filepath.Rel(rootDir, dir)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return nil
	}
	o := *origin
	o.Path = path.Join(origin.Path, filepath.ToSlash(rel))
	if o.Path == "." {
		o.Path = "" // the repository root
	}
	return &o
}

// rebaseOnOrigin maps a relative dependency source, declared in baseDir of
// a realm whose root rootDir holds origin.Path of the repository, to its
// repository path. It returns the github:// reference when that path lies
// outside the fetched subtree (so it is absent from the cache), "" when the
// source stays inside the subtree and local resolution applies, and
// escapes=true when the path leaves the repository root.
func rebaseOnOrigin(origin remote.Ref, source, baseDir, rootDir string) (rebased string, escapes bool) {
	rel, err := filepath.Rel(rootDir, baseDir)
	if err != nil || rel == "." {
		rel = ""
	}
	joined := path.Clean(path.Join(origin.Path, filepath.ToSlash(rel), filepath.ToSlash(source)))
	if joined == ".." || strings.HasPrefix(joined, "../") {
		return "", true
	}
	if joined == "." {
		joined = ""
	}
	inside := origin.Path == "" || joined == origin.Path || strings.HasPrefix(joined, origin.Path+"/")
	if inside {
		return "", false
	}
	return remote.Ref{Owner: origin.Owner, Repo: origin.Repo, Ref: origin.Ref, Path: joined}.String(), false
}

// fetchRemote materialises a remote dependency source in the cache and
// returns the local directory holding it and the parsed reference.
func (r *RealmResolver) fetchRemote(ctx context.Context, dep entity.RealmDep) (string, remote.Ref, error) {
	if !strings.HasPrefix(dep.Source, remote.Scheme) {
		return "", remote.Ref{}, fmt.Errorf("unsupported remote source scheme in %q (only %s is supported)", dep.Source, remote.Scheme)
	}
	ref, err := remote.ParseGitHub(dep.Source)
	if err != nil {
		return "", remote.Ref{}, err
	}
	if r.cfg.Fetcher == nil {
		return "", remote.Ref{}, fmt.Errorf("remote source %s requires a cache directory (WithCacheDir) or fetcher (WithRemoteFetcher)", ref.String())
	}
	dir, err := r.cfg.Fetcher.EnsureDir(ctx, ref)
	if err != nil {
		return "", remote.Ref{}, fmt.Errorf("fetching %s: %w", ref.String(), err)
	}
	return dir, ref, nil
}

// mergeDepLists merges parent and child dependency lists: the parent's first,
// then the child's own. A child entry with the realm_id of a parent entry is
// dropped: a sub-realm MUST NOT repeat its parent's dependency (RLM-027,
// which realm-lint reports as RM032), so the parent's wins.
func mergeDepLists(parent, child []entity.RealmDep) []entity.RealmDep {
	parentIDs := make(map[string]struct{}, len(parent))
	for _, d := range parent {
		parentIDs[d.RealmID] = struct{}{}
	}
	merged := make([]entity.RealmDep, 0, len(parent)+len(child))
	merged = append(merged, parent...)
	for _, d := range child {
		if _, repeated := parentIDs[d.RealmID]; !repeated {
			merged = append(merged, d)
		}
	}
	return merged
}

// collectEUIDs walks a directory and returns maps of EUID → file path and
// EUID → parsed entity, including sub-entities.
func collectEUIDs(ctx context.Context, dir string, res *result.Result, walkOpts ...entity.WalkOption) (map[string]string, map[string]*entity.File) {
	euids := make(map[string]string)
	entities := make(map[string]*entity.File)
	err := entity.WalkEntityFiles(dir, func(path string, data []byte, ef *entity.File, parseErr error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if parseErr != nil {
			msg := fmt.Sprintf("accessing path: %s", parseErr)
			if data != nil {
				msg = fmt.Sprintf("parsing entity: %s", parseErr)
			}
			res.Add(result.Diagnostic{
				Module:   module,
				Code:     "RR002",
				Severity: result.Error,
				Message:  msg,
				Path:     path,
			})
			return nil
		}
		addEUIDs(ef, path, euids, entities)
		return nil
	}, walkOpts...)
	if err != nil && ctx.Err() == nil {
		res.Add(result.Diagnostic{
			Module:   module,
			Code:     "RR002",
			Severity: result.Error,
			Message:  fmt.Sprintf("failed to walk directory %q: %v", dir, err),
			Path:     dir,
		})
	}
	return euids, entities
}

// addEUIDs recursively collects EUIDs and entities from an entity file and
// its sub-entities.
func addEUIDs(ef *entity.File, path string, euids map[string]string, entities map[string]*entity.File) {
	if id := ef.Entity.ID; id != "" {
		euids[id] = path
		entities[id] = ef
	}
	for i := range ef.SubEntities {
		addEUIDs(&ef.SubEntities[i], path, euids, entities)
	}
}
