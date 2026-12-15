// Package ruleresolve fetches and caches rule sets from configured sources.
// It handles GitHub references, local paths, and URL archives as described
// in the Rule Manager Spec §8.2.
package ruleresolve

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/SteerSpec/strspc-manager/src/entity"
	"github.com/SteerSpec/strspc-manager/src/internal/localpath"
	"github.com/SteerSpec/strspc-manager/src/remote"
	"github.com/SteerSpec/strspc-manager/src/result"
)

const module = "rule-resolve"

// Scope represents the applicability of a rule source.
type Scope string

// Rule source scope values.
const (
	// ScopeGlobal marks a source whose rules apply to the whole repository.
	ScopeGlobal Scope = "global"
	// ScopeLocal marks a source whose rules apply only to files under the
	// source directory.
	ScopeLocal Scope = "local"
)

// SourceEntry represents a single rule source from config.yaml.
type SourceEntry struct {
	// Source is the URI: "./rules/", "github://...", etc.
	Source string
	// Scope says whether the source's rules apply globally or only under the
	// source directory.
	Scope Scope
}

// ResolvedFile wraps an entity.File with metadata from resolution.
type ResolvedFile struct {
	// File is the parsed entity file.
	File *entity.File
	// Origin is the config.yaml source entry the file was resolved from.
	Origin SourceEntry
	// Path is the filesystem path (for diagnostics).
	Path string
	// ResolvedSource is the absolute path or normalized URI of the source.
	ResolvedSource string
	// RealmKind is the kind of the Realm holding the file, as in
	// SourceFile.RealmKind.
	RealmKind string
}

// SourceFile pairs a parsed entity file with the path it was loaded from.
type SourceFile struct {
	// File is the parsed entity file.
	File *entity.File
	// Path is the filesystem path or URL.
	Path string
	// RealmKind is the kind declared by the manifest of the Realm holding the
	// file: entity.KindStandard, or empty for a code Realm (RLMMNFST-009) and
	// for a file in no Realm.
	RealmKind string
}

// Source represents a location rules can be fetched from.
type Source interface {
	// Fetch retrieves entity files from the source at the given reference.
	Fetch(ctx context.Context, ref string) ([]SourceFile, *result.Result)
}

// sourceBinding pairs a concrete Source with the SourceEntry it was parsed from.
type sourceBinding struct {
	source Source
	entry  SourceEntry
}

// Config holds options for the Resolver.
type Config struct {
	// CacheTTL is the cache time-to-live for mutable remote refs such as
	// @latest (default: 24h).
	CacheTTL time.Duration
	// ForceSync bypasses the remote cache and re-downloads.
	ForceSync bool
	// CacheDir is the path to the cache directory; remote sources land under
	// <CacheDir>/github/.
	CacheDir string
	// BaseDir is the base directory for resolving relative source paths.
	BaseDir string

	// Fetcher downloads github:// sources. When nil, New builds one from
	// CacheDir, CacheTTL, ForceSync and the GITHUB_TOKEN/GH_TOKEN
	// environment variables.
	Fetcher *remote.Fetcher

	// ReadFile reads each file the resolver parses: the entity files of each
	// source and the manifests read for the kind of the Realm holding them.
	// Files of a github:// source are read with it too, from the directory
	// the fetcher extracted them to; the fetcher's own download and cache
	// bookkeeping is not. Directories are still listed and checked on disk.
	// Nil reads with entity.ReadFile.
	ReadFile entity.ReadFileFunc
}

// Option configures the Resolver.
type Option func(*Config)

// WithCacheTTL sets the cache time-to-live.
func WithCacheTTL(ttl time.Duration) Option {
	return func(c *Config) { c.CacheTTL = ttl }
}

// WithForceSync bypasses the cache.
func WithForceSync(b bool) Option {
	return func(c *Config) { c.ForceSync = b }
}

// WithCacheDir sets the cache directory path.
func WithCacheDir(dir string) Option {
	return func(c *Config) { c.CacheDir = dir }
}

// WithBaseDir sets the base directory for resolving relative source paths.
// Defaults to the current working directory.
func WithBaseDir(dir string) Option {
	return func(c *Config) { c.BaseDir = dir }
}

// WithReadFile makes the resolver parse, and verify the hash of, the bytes read
// returns for each file it would read (Config.ReadFile), so a caller that
// validates each file in read and returns the bytes it validated knows nothing
// else is resolved. read gets the path the resolver opens, which
// ResolvedFile.Path reports: an absolute path, made with filepath.Abs from the
// source, or from the cache directory for a github:// source, so a caller
// that keys on paths normalises its own with filepath.Abs to match. It may be
// asked for one manifest more than once:
// return the same bytes each time for one view of the file. Nil bytes with no
// error are an empty file, which doesn't parse: RSV003. Its error is a read
// error: RSV002 for an entity file; for a manifest read for a Realm's kind it
// is silent, and the Realm counts as a code Realm's. A caller that must fail
// on every refusal records them in read. Wrap entity.ReadFile to keep its
// refusal of links.
func WithReadFile(read entity.ReadFileFunc) Option {
	return func(c *Config) { c.ReadFile = read }
}

// WithRemoteFetcher supplies the fetcher used for github:// sources,
// overriding the one New would build from CacheDir/CacheTTL/ForceSync.
func WithRemoteFetcher(f *remote.Fetcher) Option {
	return func(c *Config) { c.Fetcher = f }
}

// Resolver fetches and caches rules from configured sources.
type Resolver struct {
	bindings []sourceBinding
	cfg      Config
}

// New creates a Resolver from the given source entries and options.
// It returns an error if any entry uses an unsupported URI scheme.
func New(entries []SourceEntry, opts ...Option) (*Resolver, error) {
	cfg := Config{CacheTTL: 24 * time.Hour}
	for _, opt := range opts {
		opt(&cfg)
	}

	if cfg.BaseDir == "" {
		wd, err := os.Getwd()
		if err != nil {
			return nil, fmt.Errorf("resolving base directory: %w", err)
		}
		cfg.BaseDir = wd
	}

	bindings := make([]sourceBinding, 0, len(entries))
	for _, e := range entries {
		src, err := parseSource(e, &cfg)
		if err != nil {
			return nil, err
		}
		bindings = append(bindings, sourceBinding{source: src, entry: e})
	}

	return &Resolver{bindings: bindings, cfg: cfg}, nil
}

// Resolve fetches all rules from configured sources and checks for
// EUID collisions across sources.
func (r *Resolver) Resolve(ctx context.Context) ([]*ResolvedFile, *result.Result) {
	res := &result.Result{}

	if err := ctx.Err(); err != nil {
		res.Add(result.Diagnostic{
			Module:   module,
			Code:     "RSV000",
			Severity: result.Error,
			Message:  err.Error(),
		})
		return nil, res
	}

	var all []*ResolvedFile
	for _, b := range r.bindings {
		if err := ctx.Err(); err != nil {
			res.Add(result.Diagnostic{
				Module:   module,
				Code:     "RSV000",
				Severity: result.Error,
				Message:  err.Error(),
			})
			return nil, res
		}

		ref := b.entry.Source
		if strings.Contains(ref, "://") {
			// Remote URI: normalise for consistent collision comparison.
			if parsed, err := remote.ParseGitHub(ref); err == nil {
				ref = parsed.String()
			}
		} else {
			// Resolve relative paths against BaseDir and canonicalize.
			if !filepath.IsAbs(ref) {
				ref = filepath.Join(r.cfg.BaseDir, ref)
			}
			if absRef, err := filepath.Abs(ref); err == nil {
				ref = filepath.Clean(absRef)
			}
		}

		files, fetchRes := b.source.Fetch(ctx, ref)
		if fetchRes != nil {
			res.Diagnostics = append(res.Diagnostics, fetchRes.Diagnostics...)
		}
		for _, sf := range files {
			all = append(all, &ResolvedFile{
				File:           sf.File,
				Origin:         b.entry,
				Path:           sf.Path,
				ResolvedSource: ref,
				RealmKind:      sf.RealmKind,
			})
		}
	}

	checkCollisions(all, res)
	return all, res
}

// isLocalPath reports whether a local source names a location on a local
// drive. Tests replace it to exercise the Windows-only refusal.
var isLocalPath = localpath.IsLocal

// parseSource dispatches a SourceEntry to a concrete Source implementation.
// For github:// sources it lazily builds cfg.Fetcher when none was supplied.
func parseSource(e SourceEntry, cfg *Config) (Source, error) {
	s := e.Source
	switch {
	case strings.HasPrefix(s, remote.Scheme):
		if _, err := remote.ParseGitHub(s); err != nil {
			return nil, err
		}
		if cfg.Fetcher == nil {
			if cfg.CacheDir == "" {
				return nil, fmt.Errorf("github source %s requires a cache directory (WithCacheDir)", s)
			}
			cfg.Fetcher = &remote.Fetcher{
				Token:       remote.TokenFromEnv(),
				TokenOwners: remote.TokenOwnersFromEnv(),
				CacheDir:    cfg.CacheDir,
				TTL:         cfg.CacheTTL,
				Force:       cfg.ForceSync,
			}
		}
		return &GitHubSource{Fetcher: cfg.Fetcher, ReadFile: cfg.ReadFile}, nil
	case strings.Contains(s, "://"):
		return nil, fmt.Errorf("unsupported source scheme: %s", s)
	default:
		// Local path (relative or absolute).
		if !isLocalPath(s) {
			return nil, fmt.Errorf("local source %s must be a local directory, not a network or device path", s)
		}
		return &LocalSource{ReadFile: cfg.ReadFile}, nil
	}
}
