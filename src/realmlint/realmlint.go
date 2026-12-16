// Package realmlint validates Realm directory structure, including the
// realm.json manifest, schema directory, and EUID uniqueness across
// the Realm. Entity file validation is optionally delegated to a
// rulelint.Linter when one is provided via WithRuleLinter.
package realmlint

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"sync"

	"github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/SteerSpec/strspc-manager/src/entity"
	"github.com/SteerSpec/strspc-manager/src/remote"
	"github.com/SteerSpec/strspc-manager/src/result"
	"github.com/SteerSpec/strspc-manager/src/rulelint"
	"github.com/SteerSpec/strspc-manager/src/schema"

	"github.com/SteerSpec/strspc-manager/src/internal/realmfs"
)

const (
	module = "realm-lint"

	// coreRealmID is the Realm whose _schema/ the other Realms copy (RLM-003).
	coreRealmID = "dev.steerspec.core"
)

var (
	// versionTagRe matches a release tag, naming the version it pins in group 1.
	versionTagRe = regexp.MustCompile(`^v?(\d+\.\d+\.\d+.*)$`)

	// realmIDRe enforces RLM-023: reverse domain notation.
	realmIDRe = regexp.MustCompile(`^[a-z][a-z0-9]*(\.[a-z][a-z0-9]*)*$`)
	semverRe  = regexp.MustCompile(`^(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)(?:-((?:0|[1-9]\d*|\d*[a-zA-Z-][0-9a-zA-Z-]*)(?:\.(?:0|[1-9]\d*|\d*[a-zA-Z-][0-9a-zA-Z-]*))*))?(?:\+([0-9a-zA-Z-]+(?:\.[0-9a-zA-Z-]+)*))?$`)
)

// Config holds options for the RealmLinter.
type Config struct {
	// Strict treats warnings as errors.
	Strict bool
	// SchemaFetcher is the fetcher for the Realm v1 schema (realm/v1.json).
	SchemaFetcher *schema.Fetcher
	// RuleLinter is optional: when set, entity file checks are delegated to it.
	RuleLinter *rulelint.Linter
	// DependencyFetcher is optional: when set, RM014 also reads each
	// dependency's manifest, and RM015 and RM016 run.
	DependencyFetcher DependencyFetcher
	// EntityLintingDelegated states that the caller lints the entity files
	// itself, such as with rulelint.LintRealm, so a missing RuleLinter is not
	// reported as skipped validation (info RM005).
	EntityLintingDelegated bool
	// SubRealmLinters is optional: when set, a sub-realm that pins a core
	// Realm its parent doesn't is validated with the schemas it returns.
	SubRealmLinters SubRealmLinters
}

// DependencyFetcher returns the local directory holding dep, a dependency
// declared by the Realm in realmDir. It may download the dependency.
type DependencyFetcher func(ctx context.Context, realmDir string, dep entity.RealmDep) (string, error)

// SubRealmLinters returns the schema fetcher and rule linter for the sub-realm
// in dir.
type SubRealmLinters func(dir string) (*schema.Fetcher, *rulelint.Linter)

// Option configures the RealmLinter.
type Option func(*Config)

// WithStrict causes warnings to be reported as errors.
func WithStrict(b bool) Option {
	return func(c *Config) { c.Strict = b }
}

// WithSchemaFetcher sets the schema fetcher for realm.json validation.
func WithSchemaFetcher(f *schema.Fetcher) Option {
	return func(c *Config) { c.SchemaFetcher = f }
}

// WithRuleLinter sets the rulelint.Linter used to validate entity files.
func WithRuleLinter(l *rulelint.Linter) Option {
	return func(c *Config) { c.RuleLinter = l }
}

// WithEntityLintingDelegated states that the caller lints the entity files
// elsewhere, such as with rulelint.LintRealm, so realm-lint runs without a rule
// linter and does not report info RM005 (entity file validation skipped). RM005
// errors for paths it cannot read are still reported, and RL031 is left to the
// caller as it is whenever no rule linter is set. Combined with
// WithSubRealmLinters, a pinned sub-realm takes only its schema fetcher; the
// rule linter returned for it is not used.
func WithEntityLintingDelegated() Option {
	return func(c *Config) { c.EntityLintingDelegated = true }
}

// WithDependencyFetcher sets the fetcher used to compare a Realm with the
// dependencies it pins.
func WithDependencyFetcher(f DependencyFetcher) Option {
	return func(c *Config) { c.DependencyFetcher = f }
}

// WithSubRealmLinters sets where a sub-realm gets its schemas when it pins a
// core Realm and its parent pins none. Without it, every sub-realm uses the
// parent's, and so does one repeating its parent's pin (RLM-027).
func WithSubRealmLinters(f SubRealmLinters) Option {
	return func(c *Config) { c.SubRealmLinters = f }
}

// RealmLinter validates Realm directories.
type RealmLinter struct {
	cfg Config

	schemaMu sync.Mutex
	compiled *jsonschema.Schema
}

// New creates a RealmLinter with the given options.
func New(opts ...Option) *RealmLinter {
	cfg := Config{}
	for _, opt := range opts {
		opt(&cfg)
	}
	return &RealmLinter{cfg: cfg}
}

// Lint validates a Realm directory at the given path. ctx bounds the JSON
// Schema fetch (RM002) and is passed to the rule linter for entity files.
func (l *RealmLinter) Lint(ctx context.Context, dir string) *result.Result {
	res := &result.Result{}

	if err := realmfs.CheckRoot(dir); err != nil {
		res.Add(result.Diagnostic{Module: module, Code: "RM001", Severity: result.Error, Message: fmt.Sprintf("realm directory: %v", err), Path: dir})
		return res
	}

	// RM001: Read and parse realm.json.
	realmPath := filepath.Join(dir, "realm.json")
	data, err := realmfs.ReadFile(realmPath)
	if err != nil {
		res.Add(result.Diagnostic{
			Module:   module,
			Code:     "RM001",
			Severity: result.Error,
			Message:  fmt.Sprintf("reading realm.json: %s", err),
			Path:     realmPath,
		})
		return res
	}

	rf, err := entity.ParseRealm(data)
	if err != nil {
		res.Add(result.Diagnostic{
			Module:   module,
			Code:     "RM001",
			Severity: result.Error,
			Message:  fmt.Sprintf("parsing realm.json: %s", err),
			Path:     realmPath,
		})
		return res
	}

	// RM002: JSON Schema validation.
	l.checkRealmSchema(ctx, data, realmPath, res)

	// RM033: numbers written as digits only.
	checkManifestNumbers(data, realmPath, res)

	// RM007: Realm field validation.
	checkRealmFields(rf, realmPath, res)

	// RM021–RM025, RM030, RM031 and RM037: Standard Realm fields, Realm Notes,
	// the manifest hash, Realm Note authors and the license form.
	checkManifestNotesAndHash(rf, data, realmPath, res)

	// RM003 + RM004: Directory structure.
	checkSchemaDir(dir, res)

	// RM034: A Realm that is not a sub-realm depends on the core Realm.
	checkCoreDependency(dir, rf, realmPath, res)

	// RM014–RM016: Dependency pins and schema drift.
	fetched := make(fetchedDeps)
	coreDir := l.checkDependencies(ctx, dir, rf, realmPath, fetched, res)
	checkSchemaDrift(dir, coreDir, res)

	// RM008–RM011, RM013, RM017, RM020, RM032: Sub-realm validation.
	subRealmEUIDs := l.checkSubRealms(ctx, dir, rf, realmPath, coreDir, fetched, res)

	// RM005 + RM006: Entity file scanning (excludes sub-realm dirs).
	parentEUIDs := l.scanEntityFiles(ctx, dir, rf.Realm.Kind, rulelint.TreeRealmIDs(rf), rf.SubRealms, res)

	// RM012: EUID collision between parent and sub-realms.
	checkEUIDCollisions(parentEUIDs, subRealmEUIDs, res)

	// RM026–RM029, RM035: Standard References that link a Standard Realm,
	// and the exclusions of their clauses.
	checkLinkedStandards(dir, rf, realmPath, fetched, res)

	// RL031, RL033–RL041, RL045, RL047: Without a rule linter here the caller runs
	// LintRealm, which holds these checks.
	if l.cfg.RuleLinter != nil {
		rulelint.CheckRealmStandards(dir, rf, res)
		rulelint.CheckStandardRealm(dir, rf, res)
	}

	if l.cfg.Strict {
		promoteWarnings(res)
	}
	return res
}

// getCompiledSchema returns the cached compiled JSON Schema for realm.json.
// Only successful compilations are cached; transient failures are retried
// on subsequent calls. All access is synchronized via mutex.
func (l *RealmLinter) getCompiledSchema(ctx context.Context) (*jsonschema.Schema, error) {
	l.schemaMu.Lock()
	defer l.schemaMu.Unlock()

	if l.compiled != nil {
		return l.compiled, nil
	}

	compiled, err := l.compileSchema(ctx)
	if err != nil {
		return nil, err
	}
	l.compiled = compiled
	return l.compiled, nil
}

// compileSchema fetches and compiles the realm JSON Schema.
func (l *RealmLinter) compileSchema(ctx context.Context) (*jsonschema.Schema, error) {
	schemaData, err := l.cfg.SchemaFetcher.Fetch(ctx, schema.RealmV1Path)
	if err != nil {
		return nil, fmt.Errorf("fetching schema: %w", err)
	}

	sch, err := jsonschema.UnmarshalJSON(bytes.NewReader(schemaData))
	if err != nil {
		return nil, fmt.Errorf("parsing schema: %w", err)
	}

	c := jsonschema.NewCompiler()
	// No loaders: a core realm's schema comes from the directory under lint, so
	// it must not reach beyond itself. The JSON Schema metaschemas are built in.
	c.UseLoader(jsonschema.SchemeURLLoader{})
	if err := c.AddResource("realm.schema.json", sch); err != nil {
		return nil, fmt.Errorf("compiling schema: %w", err)
	}

	return c.Compile("realm.schema.json")
}

// RM002: JSON Schema validation of realm.json.
func (l *RealmLinter) checkRealmSchema(ctx context.Context, data []byte, realmPath string, res *result.Result) {
	if l.cfg.SchemaFetcher == nil {
		res.Add(result.Diagnostic{
			Module:   module,
			Code:     "RM002",
			Severity: result.Info,
			Message:  "schema validation skipped: no schema fetcher configured",
			Path:     realmPath,
		})
		return
	}

	compiled, err := l.getCompiledSchema(ctx)
	if err != nil {
		res.Add(result.Diagnostic{
			Module:   module,
			Code:     "RM002",
			Severity: result.Error,
			Message:  err.Error(),
			Path:     realmPath,
		})
		return
	}

	var doc any
	if err := json.Unmarshal(data, &doc); err != nil {
		return // RM001 already catches this
	}

	if err := compiled.Validate(doc); err != nil {
		res.Add(result.Diagnostic{
			Module:   module,
			Code:     "RM002",
			Severity: result.Error,
			Message:  fmt.Sprintf("schema validation failed: %s", err),
			Path:     realmPath,
		})
	}
}

// RM007: Validate realm ID format (RLM-023) and semver version.
func checkRealmFields(rf *entity.RealmFile, realmPath string, res *result.Result) {
	if rf.Realm.ID == "" {
		res.Add(result.Diagnostic{
			Module:   module,
			Code:     "RM007",
			Severity: result.Error,
			Message:  "realm ID is required",
			Path:     realmPath,
		})
	} else if !realmIDRe.MatchString(rf.Realm.ID) {
		res.Add(result.Diagnostic{
			Module:   module,
			Code:     "RM007",
			Severity: result.Error,
			Message:  fmt.Sprintf("invalid realm ID %q: must follow reverse domain notation (e.g., com.example.rules)", rf.Realm.ID),
			Path:     realmPath,
		})
	}

	if rf.Realm.Version == "" {
		res.Add(result.Diagnostic{
			Module:   module,
			Code:     "RM007",
			Severity: result.Error,
			Message:  "realm version is required",
			Path:     realmPath,
		})
	} else if !semverRe.MatchString(rf.Realm.Version) {
		res.Add(result.Diagnostic{
			Module:   module,
			Code:     "RM007",
			Severity: result.Error,
			Message:  fmt.Sprintf("invalid realm version %q: must be valid semver", rf.Realm.Version),
			Path:     realmPath,
		})
	}

	// RM018: The realm's `standards` array (RLMMNFST-007).
	for _, err := range entity.ValidateStandardRefs(rf.Realm.Standards) {
		res.Add(result.Diagnostic{
			Module:   module,
			Code:     "RM018",
			Severity: result.Error,
			Message:  err.Error(),
			Path:     realmPath,
		})
	}

	// RM019: The realm's `contributors` array (CTRB-001, CTRB-002).
	for _, err := range entity.ValidateContributors(rf.Realm.Contributors) {
		res.Add(result.Diagnostic{
			Module:   module,
			Code:     "RM019",
			Severity: result.Error,
			Message:  err.Error(),
			Path:     realmPath,
		})
	}

	// RM036: Two entries share a `github_id`, so rule-diff takes them for one
	// contributor (CTRB-008, CTRB-011). Info, as strict mode doesn't promote it.
	checkSharedGitHubIDs(rf.Realm.Contributors, realmPath, res)
}

// checkSharedGitHubIDs reports RM036 for each entry of a contributor list
// whose positive `github_id` an earlier entry holds, naming the first such
// entry. rule-diff takes both logins for one contributor (CTRB-008,
// CTRB-011), as after a rename at GitHub, so it is Info: strict mode promotes
// a Warning to an Error and would fail that rename's first step. An entry that
// RM019 reports, one whose id is not a contributor identifier or repeats an
// earlier id, is left out: a repeated login is one contributor.
func checkSharedGitHubIDs(list []entity.Contributor, realmPath string, res *result.Result) {
	first := map[int64]string{}
	for i, c := range list {
		if c.GitHubID <= 0 || !entity.IsContributorID(c.ID) || entity.FindContributor(list[:i], c.ID) != nil {
			continue
		}
		prev, ok := first[c.GitHubID]
		if !ok {
			first[c.GitHubID] = c.ID
			continue
		}
		res.Add(result.Diagnostic{
			Module:   module,
			Code:     "RM036",
			Severity: result.Info,
			Message:  fmt.Sprintf("contributors[%d]: %q holds github_id %d, as %q does, so rule-diff takes them for one contributor and lets an added_by move between them (CTRB-008, CTRB-011)", i, c.ID, c.GitHubID, prev),
			Path:     realmPath,
		})
	}
}

// RM003 + RM004: Validate _schema/ directory structure.
func checkSchemaDir(dir string, res *result.Result) {
	schemaDir := filepath.Join(dir, "_schema")
	info, err := os.Lstat(schemaDir)
	if err != nil {
		msg := fmt.Sprintf("failed to access _schema/ directory: %v", err)
		if os.IsNotExist(err) {
			msg = "_schema/ directory missing"
		}
		res.Add(result.Diagnostic{
			Module:   module,
			Code:     "RM003",
			Severity: result.Error,
			Message:  msg,
			Path:     schemaDir,
		})
		return
	}
	if !info.IsDir() {
		res.Add(result.Diagnostic{
			Module:   module,
			Code:     "RM003",
			Severity: result.Error,
			Message:  "_schema/ exists but is not a directory, or is a link",
			Path:     schemaDir,
		})
		return
	}
	// Links and special files are not allowed in a Realm tree, _schema/ included.
	_ = filepath.WalkDir(schemaDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || path == schemaDir {
			return nil
		}
		if _, cerr := realmfs.CheckWalked(path, d); cerr != nil {
			res.Add(result.Diagnostic{
				Module:   module,
				Code:     "RM003",
				Severity: result.Error,
				Message:  "_schema/ holds a link or special file: " + realmfs.ErrNotRegular.Error(),
				Path:     path,
			})
		}
		return nil
	})

	entitySchemaPath := filepath.Join(schemaDir, "entity.v1.schema.json")
	if _, err := os.Lstat(entitySchemaPath); err != nil { // A link is RM003 above.
		msg := "entity.v1.schema.json missing in _schema/"
		if !os.IsNotExist(err) {
			msg = fmt.Sprintf("unable to access entity.v1.schema.json in _schema/: %v", err)
		}
		res.Add(result.Diagnostic{
			Module:   module,
			Code:     "RM004",
			Severity: result.Error,
			Message:  msg,
			Path:     entitySchemaPath,
		})
	}
}

// checkDependencies validates the dependencies rf declares (RM014, RM016) and
// returns the directory of the core Realm it pins, "" if it pins none or the
// core could not be fetched or is not what was pinned. Each dependency that
// passes both halves of RM014 is recorded in fetched under dir, for the checks
// on the Standard Realms the tree links (RM026–RM029, RM035), which fetch
// nothing themselves.
func (l *RealmLinter) checkDependencies(ctx context.Context, dir string, rf *entity.RealmFile, realmPath string, fetched fetchedDeps, res *result.Result) string {
	coreDir := ""
	for _, dep := range rf.Dependencies {
		// RM014: a github:// source pinned to a release tag names the version.
		// A commit SHA or @latest names none, so only the manifest check applies.
		tagMatches := true
		if ref, err := remote.ParseGitHub(dep.Source); err == nil {
			if m := versionTagRe.FindStringSubmatch(ref.Ref); m != nil && m[1] != dep.Version {
				tagMatches = false
				res.Add(result.Diagnostic{
					Module:   module,
					Code:     "RM014",
					Severity: result.Error,
					Message:  fmt.Sprintf("dependency %q: version %q differs from source tag %q", dep.RealmID, dep.Version, ref.Ref),
					Path:     realmPath,
				})
			}
		}

		if l.cfg.DependencyFetcher == nil {
			continue
		}
		depDir, err := l.cfg.DependencyFetcher(ctx, dir, dep)
		var depRF *entity.RealmFile
		if err == nil {
			depRF, err = entity.LoadRealm(filepath.Join(depDir, "realm.json"))
		}
		if err != nil {
			res.Add(result.Diagnostic{
				Module:   module,
				Code:     "RM016",
				Severity: result.Warning,
				Message:  fmt.Sprintf("dependency %q: pin not checked: %v", dep.RealmID, err),
				Path:     realmPath,
			})
			continue
		}

		// RM014: the dependency's own manifest must declare what was pinned.
		if depRF.Realm.ID != dep.RealmID || depRF.Realm.Version != dep.Version {
			res.Add(result.Diagnostic{
				Module:   module,
				Code:     "RM014",
				Severity: result.Error,
				Message:  fmt.Sprintf("dependency %q version %q: the manifest at %q declares %q version %q", dep.RealmID, dep.Version, dep.Source, depRF.Realm.ID, depRF.Realm.Version),
				Path:     realmPath,
			})
			continue
		}
		// A dependency that fails either half of RM014 is not the one pinned,
		// so none of RM015, RM026–RM029 and RM035 compares anything with it.
		if !tagMatches {
			continue
		}
		fetched.add(dir, dep.RealmID, fetchedDep{dir: depDir, rf: depRF, declaredAt: realmPath})
		if dep.RealmID == coreRealmID {
			coreDir = depDir
		}
	}
	return coreDir
}

// declaresRealmKey reports whether a manifest holds the given key in its
// realm object, whatever its value. It reads the raw JSON because an empty or
// null value decodes the same as an absent key, and schema validation may be
// unavailable.
func declaresRealmKey(data []byte, key string) bool {
	var m struct {
		Realm map[string]json.RawMessage `json:"realm"`
	}
	if err := json.Unmarshal(data, &m); err != nil {
		return false
	}
	_, ok := m.Realm[key]
	return ok
}

// declaresCore reports whether rf itself pins the core Realm.
func declaresCore(rf *entity.RealmFile) bool {
	return rf.DependsOn(coreRealmID)
}

// checkCoreDependency reports RM034 when the Realm at dir, whose manifest is
// rf, is neither the core Realm nor a sub-realm and doesn't declare a
// dependency on the core Realm (RLM-031). Without one, nothing says which core
// version its files are validated against. A sub-realm inherits its parent's
// dependencies (RLM-014): sub-realms are skipped when linted from the parent,
// and one linted on its own is a sub-realm when its parent's manifest is on
// disk and lists it.
func checkCoreDependency(dir string, rf *entity.RealmFile, realmPath string, res *result.Result) {
	if rf.Realm.ID == coreRealmID || declaresCore(rf) || entity.ParentRealm(dir, rf.Realm.ID) != nil {
		return
	}
	res.Add(result.Diagnostic{
		Module:   module,
		Code:     "RM034",
		Severity: result.Error,
		Message:  fmt.Sprintf("realm %q declares no dependency on %s; a Realm that is neither %s nor a sub-realm must (RLM-031)", rf.Realm.ID, coreRealmID, coreRealmID),
		Path:     realmPath,
	})
}

// RM015: Files in _schema/ must match the core Realm's copies. A file the core
// lacks has no copy to match, so it is reported too; a core file the Realm
// lacks is not, as a Realm need not copy every core schema. Parsed JSON is
// compared, so formatting is not reported as drift.
func checkSchemaDrift(dir, coreDir string, res *result.Result) {
	if coreDir == "" {
		return
	}
	schemaDir := filepath.Join(dir, "_schema")
	if realmfs.Dir(schemaDir) != nil {
		return // RM003 already reports it, and a linked _schema/ isn't followed.
	}
	entries, err := os.ReadDir(schemaDir)
	if err != nil {
		return // RM003 already reports it
	}
	for _, e := range entries {
		if e.IsDir() || filepath.Ext(e.Name()) != ".json" {
			continue
		}
		corePath := filepath.Join(coreDir, "_schema", e.Name())
		localPath := filepath.Join(schemaDir, e.Name())
		if _, err := os.Stat(corePath); os.IsNotExist(err) {
			res.Add(result.Diagnostic{
				Module:   module,
				Code:     "RM015",
				Severity: result.Warning,
				Message:  "the pinned core has no file of this name to match; remove it or pin the core release that holds it",
				Path:     localPath,
			})
			continue
		}
		same, err := sameJSON(localPath, corePath)
		if err != nil {
			res.Add(result.Diagnostic{
				Module:   module,
				Code:     "RM015",
				Severity: result.Warning,
				Message:  fmt.Sprintf("comparing with the pinned core: %v", err),
				Path:     localPath,
			})
			continue
		}
		if !same {
			res.Add(result.Diagnostic{
				Module:   module,
				Code:     "RM015",
				Severity: result.Warning,
				Message:  "differs from the pinned core's copy; copy it from the core release",
				Path:     localPath,
			})
		}
	}
}

// sameJSON reports whether two files hold the same JSON value.
func sameJSON(a, b string) (bool, error) {
	va, err := readJSON(a)
	if err != nil {
		return false, err
	}
	vb, err := readJSON(b)
	if err != nil {
		return false, err
	}
	return reflect.DeepEqual(va, vb), nil
}

// readJSON reads and decodes a JSON file.
func readJSON(path string) (any, error) {
	data, err := realmfs.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var v any
	if err := json.Unmarshal(data, &v); err != nil {
		return nil, fmt.Errorf("parsing %s: %w", path, err)
	}
	return v, nil
}

// scanEntityFiles walks the Realm directory tree for .json entity files,
// checking EUID uniqueness (RM006) and optionally delegating to rulelint (RM005).
// The _schema/ subtree, realm.json files, and sub-realm directories are skipped.
// kind is the kind the Realm's manifest declares, for the rule checks that
// depend on it, and treeIDs the IDs of the Realm tree it belongs to, for
// reading qualified `overrides` targets (RL017). Returns the EUID map (euid →
// file path) collected from the scanned files.
func (l *RealmLinter) scanEntityFiles(ctx context.Context, dir, kind string, treeIDs, excludeDirs []string, res *result.Result) map[string]string {
	if l.cfg.RuleLinter == nil && !l.cfg.EntityLintingDelegated {
		res.Add(result.Diagnostic{
			Module:   module,
			Code:     "RM005",
			Severity: result.Info,
			Message:  "entity file validation skipped: no rule linter configured",
			Path:     dir,
		})
	}

	// relPath returns path relative to the Realm root for diagnostic messages.
	relPath := func(path string) string {
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return filepath.Base(path)
		}
		return rel
	}

	// EUID → first file path where it was seen.
	euids := make(map[string]string)

	// Parsed files, linted together after the walk so that checks spanning
	// files (RL017 supersession) see the whole directory.
	var files []rulelint.FileInput
	var filePaths []string

	var walkOpts []entity.WalkOption
	if len(excludeDirs) > 0 {
		walkOpts = append(walkOpts, entity.WithExcludeDirs(excludeDirs))
	}

	walkErr := entity.WalkEntityFiles(dir, func(path string, data []byte, ef *entity.File, parseErr error) error {
		if parseErr != nil {
			if data == nil {
				// Read/traversal error — always report regardless of RuleLinter config.
				res.Add(result.Diagnostic{
					Module:   module,
					Code:     "RM005",
					Severity: result.Error,
					Message:  fmt.Sprintf("accessing path: %s", parseErr),
					Path:     path,
				})
				return nil
			}
			// A file the walker refuses for its name or a "realm" key is an
			// error even when entity files aren't linted.
			if l.cfg.RuleLinter == nil && errors.Is(parseErr, entity.ErrNotEntityFile) {
				res.Add(result.Diagnostic{
					Module:   module,
					Code:     "RM005",
					Severity: result.Error,
					Message:  fmt.Sprintf("reading entity file: %s", parseErr),
					Path:     path,
				})
				return nil
			}
			// Parse error — delegate to rulelint if configured.
			if l.cfg.RuleLinter != nil {
				fileRes := l.cfg.RuleLinter.LintBytes(ctx, data)
				copyDiagnostics(fileRes, path, res)
				if fileRes.OK() {
					// The walker rejected the file for more than its bytes.
					res.Add(result.Diagnostic{
						Module:   module,
						Code:     "RM005",
						Severity: result.Error,
						Message:  fmt.Sprintf("reading entity file: %s", parseErr),
						Path:     path,
					})
				}
			}
			return nil
		}

		// RM006: EUID uniqueness.
		euid := ef.Entity.ID
		if euid != "" {
			if firstPath, exists := euids[euid]; exists {
				res.Add(result.Diagnostic{
					Module:   module,
					Code:     "RM006",
					Severity: result.Error,
					Message:  fmt.Sprintf("duplicate EUID %q (first seen in %s)", euid, relPath(firstPath)),
					Path:     path,
				})
			} else {
				euids[euid] = path
			}
		}

		// Collect EUIDs from sub-entities too.
		collectSubEntityEUIDs(ef, path, euids, relPath, res)

		// RM005: Delegate entity file validation to rulelint after the walk.
		if l.cfg.RuleLinter != nil {
			files = append(files, rulelint.FileInput{Data: data, File: ef})
			filePaths = append(filePaths, path)
		}

		return nil
	}, walkOpts...)
	if l.cfg.RuleLinter != nil {
		for i, fileRes := range l.cfg.RuleLinter.LintRealmFilesIn(ctx, kind, treeIDs, files) {
			copyDiagnostics(fileRes, filePaths[i], res)
		}
	}
	if walkErr != nil {
		res.Add(result.Diagnostic{
			Module:   module,
			Code:     "RM005",
			Severity: result.Error,
			Message:  fmt.Sprintf("walking directory: %s", walkErr),
			Path:     dir,
		})
	}
	return euids
}

// collectSubEntityEUIDs collects EUIDs from sub-entities and checks uniqueness.
func collectSubEntityEUIDs(ef *entity.File, fpath string, euids map[string]string, relPath func(string) string, res *result.Result) {
	for i := range ef.SubEntities {
		sub := &ef.SubEntities[i]
		euid := sub.Entity.ID
		if euid != "" {
			if firstPath, exists := euids[euid]; exists {
				res.Add(result.Diagnostic{
					Module:   module,
					Code:     "RM006",
					Severity: result.Error,
					Message:  fmt.Sprintf("duplicate EUID %q (first seen in %s)", euid, relPath(firstPath)),
					Path:     fpath,
				})
			} else {
				euids[euid] = fpath
			}
		}
		collectSubEntityEUIDs(sub, fpath, euids, relPath, res)
	}
}

// copyDiagnostics copies diagnostics from a sub-result into the main result,
// adding file path context.
func copyDiagnostics(from *result.Result, fpath string, to *result.Result) {
	for _, d := range from.Diagnostics {
		if d.Path == "" {
			d.Path = fpath
		} else {
			d.Path = fpath + ": " + d.Path
		}
		to.Add(d)
	}
}

// checkSubRealms validates all sub-realm entries declared in the parent realm.
// coreDir is the core Realm the parent pins, which a sub-realm inherits unless
// it pins one its parent doesn't (RLM-014, RLM-027). Returns a map of sub-realm name → EUID map for
// cross-realm collision checks.
func (l *RealmLinter) checkSubRealms(ctx context.Context, dir string, rf *entity.RealmFile, realmPath, coreDir string, fetched fetchedDeps, res *result.Result) map[string]map[string]string {
	if len(rf.SubRealms) == 0 {
		return nil
	}

	subRealmEUIDs := make(map[string]map[string]string, len(rf.SubRealms))

	for _, srName := range rf.SubRealms {
		// Validate sub-realm name is a clean directory name (no path traversal).
		if !entity.IsSubRealmName(srName) {
			res.Add(result.Diagnostic{
				Module:   module,
				Code:     "RM008",
				Severity: result.Error,
				Message:  fmt.Sprintf("sub_realms entry %q: invalid directory name", srName),
				Path:     realmPath,
			})
			continue
		}

		srDir := filepath.Join(dir, srName)

		// RM008: Sub-realm directory must exist, and not as a link.
		info, err := os.Lstat(srDir)
		if err != nil {
			msg := fmt.Sprintf("sub_realms entry %q: directory does not exist", srName)
			if !os.IsNotExist(err) {
				msg = fmt.Sprintf("sub_realms entry %q: unable to stat directory: %v", srName, err)
			}
			res.Add(result.Diagnostic{
				Module:   module,
				Code:     "RM008",
				Severity: result.Error,
				Message:  msg,
				Path:     realmPath,
			})
			continue
		}
		if !info.IsDir() {
			res.Add(result.Diagnostic{
				Module:   module,
				Code:     "RM008",
				Severity: result.Error,
				Message:  fmt.Sprintf("sub_realms entry %q: path is not a directory, or is a link", srName),
				Path:     realmPath,
			})
			continue
		}

		// RM009: Sub-realm must have realm.json.
		srRealmPath := filepath.Join(srDir, "realm.json")
		srData, err := realmfs.ReadFile(srRealmPath)
		if err != nil {
			msg := fmt.Sprintf("sub-realm %q: error reading realm.json: %v", srName, err)
			if os.IsNotExist(err) {
				msg = fmt.Sprintf("sub-realm %q: missing realm.json", srName)
			}
			res.Add(result.Diagnostic{
				Module:   module,
				Code:     "RM009",
				Severity: result.Error,
				Message:  msg,
				Path:     srRealmPath,
			})
			continue
		}

		srRF, err := entity.ParseRealm(srData)
		if err != nil {
			res.Add(result.Diagnostic{
				Module:   module,
				Code:     "RM009",
				Severity: result.Error,
				Message:  fmt.Sprintf("sub-realm %q: invalid realm.json: %s", srName, err),
				Path:     srRealmPath,
			})
			continue
		}

		// A sub-realm is a Realm in its own right (RLM-003, RLM-004,
		// RLMMNFST-002), so its manifest and layout get the same checks as
		// the parent: RM002 schema, RM007 fields, RM021–RM025, RM030, RM031 and
		// RM037 Standard Realm fields, notes, hash, note authors and license form,
		// RM003/RM004 _schema/, RM014–RM016 dependencies.
		sub := l.forSubRealm(srDir, srRF, rf)
		sub.checkRealmSchema(ctx, srData, srRealmPath, res)
		checkManifestNumbers(srData, srRealmPath, res)
		checkRealmFields(srRF, srRealmPath, res)
		checkManifestNotesAndHash(srRF, srData, srRealmPath, res)
		checkSchemaDir(srDir, res)
		srCoreDir := l.checkDependencies(ctx, srDir, srRF, srRealmPath, fetched, res)
		if !declaresCore(srRF) || declaresCore(rf) {
			srCoreDir = coreDir // The parent's pin wins (RLM-014, RLM-027).
		}
		checkSchemaDrift(srDir, srCoreDir, res)

		// RM010: Sub-realm ID must be parentID + "." + dirname.
		expectedID := rf.Realm.ID + "." + srName
		if srRF.Realm.ID != expectedID {
			res.Add(result.Diagnostic{
				Module:   module,
				Code:     "RM010",
				Severity: result.Error,
				Message:  fmt.Sprintf("sub-realm %q: ID %q must be %q", srName, srRF.Realm.ID, expectedID),
				Path:     srRealmPath,
			})
		}

		// RM011: Sub-realms must not declare their own sub_realms.
		if len(srRF.SubRealms) > 0 {
			res.Add(result.Diagnostic{
				Module:   module,
				Code:     "RM011",
				Severity: result.Error,
				Message:  fmt.Sprintf("sub-realm %q: nested sub_realms not allowed", srName),
				Path:     srRealmPath,
			})
		}

		// RM013: A sub-realm inherits its parent's Rule Identifier Format
		// (RLM-015), so its manifest leaves rule_identifier_format null.
		if srRF.RuleIdentifierFormat != nil {
			res.Add(result.Diagnostic{
				Module:   module,
				Code:     "RM013",
				Severity: result.Error,
				Message:  fmt.Sprintf("sub-realm %q: rule_identifier_format must be null; a sub-realm inherits its parent's format (RLM-015, RLM-026)", srName),
				Path:     srRealmPath,
			})
		}

		// RM017: A sub-realm inherits its parent's language (RLM-018), so its
		// manifest leaves language out (RLM-022).
		if declaresRealmKey(srData, "language") {
			res.Add(result.Diagnostic{
				Module:   module,
				Code:     "RM017",
				Severity: result.Error,
				Message:  fmt.Sprintf("sub-realm %q: language must be left out (RLM-022); a sub-realm inherits its parent's language (RLM-018)", srName),
				Path:     srRealmPath,
			})
		}

		// RM020: A sub-realm uses its parent's contributors (CTRB-006), so
		// its manifest leaves the key out, even empty or null.
		if declaresRealmKey(srData, "contributors") {
			res.Add(result.Diagnostic{
				Module:   module,
				Code:     "RM020",
				Severity: result.Error,
				Message:  fmt.Sprintf("sub-realm %q: contributors must be left out; a sub-realm uses its parent's contributors (CTRB-006, CTRB-010)", srName),
				Path:     srRealmPath,
			})
		}

		// RM032: A sub-realm inherits its parent's dependencies (RLM-014), so
		// it MUST NOT declare one its parent declares, at any version
		// (RLM-027).
		checkRepeatedParentDeps(rf, srRF, srName, srRealmPath, res)

		// Scan sub-realm entity files for EUID collection.
		// If the sub-realm violates RM011 (nested sub_realms), exclude those
		// dirs so their entities don't leak into this sub-realm's EUID set.
		srEUIDs := sub.scanEntityFiles(ctx, srDir, srRF.Realm.Kind, rulelint.TreeRealmIDs(rf), srRF.SubRealms, res)
		subRealmEUIDs[srName] = srEUIDs
	}

	return subRealmEUIDs
}

// checkRepeatedParentDeps reports RM032 for each dependency of the sub-realm
// srRF whose realm ID its parent rf also declares (RLM-027).
func checkRepeatedParentDeps(rf, srRF *entity.RealmFile, srName, srRealmPath string, res *result.Result) {
	parentIDs := make(map[string]struct{}, len(rf.Dependencies))
	for _, d := range rf.Dependencies {
		parentIDs[d.RealmID] = struct{}{}
	}
	for _, d := range srRF.Dependencies {
		if _, ok := parentIDs[d.RealmID]; !ok {
			continue
		}
		res.Add(result.Diagnostic{
			Module:   module,
			Code:     "RM032",
			Severity: result.Error,
			Message:  fmt.Sprintf("sub-realm %q: dependency %q is declared by the parent too; a sub-realm inherits it and must not declare it (RLM-027)", srName, d.RealmID),
			Path:     srRealmPath,
		})
	}
}

// forSubRealm returns the linter holding the schemas for the sub-realm in dir,
// whose manifest is rf and whose parent's is parent: its own when it pins a
// core Realm its parent doesn't, otherwise the parent's (RLM-014). A sub-realm
// MUST NOT repeat its parent's pin (RLM-027, RM032), so the parent's wins when
// it does.
func (l *RealmLinter) forSubRealm(dir string, rf, parent *entity.RealmFile) *RealmLinter {
	if l.cfg.SubRealmLinters == nil || !declaresCore(rf) || declaresCore(parent) {
		return l
	}
	cfg := l.cfg
	fetcher, ruleLinter := l.cfg.SubRealmLinters(dir)
	cfg.SchemaFetcher = fetcher
	// A caller that lints entity files itself does so for the sub-realm too.
	if !cfg.EntityLintingDelegated {
		cfg.RuleLinter = ruleLinter
	}
	return &RealmLinter{cfg: cfg}
}

// checkEUIDCollisions checks for EUID collisions between parent and sub-realms,
// and between sibling sub-realms (RM012).
func checkEUIDCollisions(parentEUIDs map[string]string, subRealmEUIDs map[string]map[string]string, res *result.Result) {
	if len(subRealmEUIDs) == 0 {
		return
	}

	// Check parent vs each sub-realm.
	for srName, srEUIDs := range subRealmEUIDs {
		for euid, srPath := range srEUIDs {
			if parentPath, exists := parentEUIDs[euid]; exists {
				res.Add(result.Diagnostic{
					Module:   module,
					Code:     "RM012",
					Severity: result.Error,
					Message:  fmt.Sprintf("EUID %q in sub-realm %q collides with parent realm (%s)", euid, srName, filepath.Base(parentPath)),
					Path:     srPath,
				})
			}
		}
	}

	// Check sibling sub-realms against each other.
	names := make([]string, 0, len(subRealmEUIDs))
	for name := range subRealmEUIDs {
		names = append(names, name)
	}
	sort.Strings(names)

	for i := 0; i < len(names); i++ {
		for j := i + 1; j < len(names); j++ {
			for euid, pathI := range subRealmEUIDs[names[i]] {
				if _, exists := subRealmEUIDs[names[j]][euid]; exists {
					res.Add(result.Diagnostic{
						Module:   module,
						Code:     "RM012",
						Severity: result.Error,
						Message:  fmt.Sprintf("EUID %q in sub-realm %q collides with sub-realm %q", euid, names[i], names[j]),
						Path:     pathI,
					})
				}
			}
		}
	}
}

// promoteWarnings promotes all Warning-severity diagnostics to Error.
func promoteWarnings(res *result.Result) {
	for i := range res.Diagnostics {
		if res.Diagnostics[i].Severity == result.Warning {
			res.Diagnostics[i].Severity = result.Error
		}
	}
}

// checkManifestNumbers reports RM033 for each number of the manifest data at
// path written other than as decimal digits only: with a sign, a fraction or
// an exponent (RSTHSH-008).
func checkManifestNumbers(data []byte, path string, res *result.Result) {
	nums, err := entity.NonDigitNumbers(data)
	if err != nil {
		return // The manifest parsed, so this can't happen.
	}
	for _, n := range nums {
		res.Add(result.Diagnostic{
			Module:   module,
			Code:     "RM033",
			Severity: result.Error,
			Message:  fmt.Sprintf("number %s at %s must be written as decimal digits only, with no sign, fraction or exponent (RSTHSH-008)", n.Literal, n.Path),
			Path:     path,
		})
	}
}
