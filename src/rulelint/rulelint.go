// Package rulelint provides stateless validation of SteerSpec entity files.
// It checks a single entity file against the JSON schema and the business
// rules defined in the Rule Manager Spec §7.1 (RL001–RL031).
package rulelint

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/SteerSpec/strspc-manager/src/entity"
	"github.com/SteerSpec/strspc-manager/src/result"
	"github.com/SteerSpec/strspc-manager/src/schema"
)

const module = "rule-lint"

var (
	euidRe   = regexp.MustCompile(`^[A-Z0-9]{3,18}$`) // ENTUQID-001, ENTUQID-004
	ruleIDRe = regexp.MustCompile(`^([A-Za-z0-9]+)-(\d{3})$`)
	noteIDRe = regexp.MustCompile(`^([A-Za-z0-9]+-\d{3})/(\d{2})$`)
	semverRe = regexp.MustCompile(`^(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)(?:-((?:0|[1-9]\d*|\d*[a-zA-Z-][0-9a-zA-Z-]*)(?:\.(?:0|[1-9]\d*|\d*[a-zA-Z-][0-9a-zA-Z-]*))*))?(?:\+([0-9a-zA-Z-]+(?:\.[0-9a-zA-Z-]+)*))?$`)
	hashRe   = regexp.MustCompile(`^blake3:[a-f0-9]{64}$`)

	// crossRefRe finds rule references inside note content, optionally
	// qualified with a realm ID (`dev.steerspec.core:ENT-001`, or a
	// single-component ID such as `core:ENT-001`, per RLM-023). Group 1 is
	// the EUID, group 2 the three-digit sequence number.
	crossRefRe = regexp.MustCompile(`\b(?:[a-z][a-z0-9]*(?:\.[a-z][a-z0-9]*)*:)?([A-Za-z0-9]{3,18})-(\d{3})\b`)

	// inlineCodeRe finds backtick spans in a rule body. Their text is code or
	// a literal, not prose or a citation, so body checks ignore it.
	inlineCodeRe = regexp.MustCompile("`[^`]*`")
	// keywordRe finds the key words of KWRD-002 to KWRD-006, in upper case only
	// (KWRD-007). Rule bodies written under RUL-001 spell DEFINE as DEFINES, so
	// both forms count.
	keywordRe = regexp.MustCompile(`\b(?:MUST|REQUIRED|SHALL|HAS|IS|DEFINES?|SHOULD|RECOMMENDED|MAY|OPTIONAL)\b`)
	// abbreviationRe finds abbreviations whose full stop ends no sentence:
	// initialisms such as e.g. or U.S., plus etc. and vs., and e.g. spelt
	// "e. g." or "eg.".
	abbreviationRe = regexp.MustCompile(`\b(?:(?:[A-Za-z]\.){2,}|(?:etc|vs)\.|(?i:e\.\s+g|eg)\.)`)
	// sentenceBreakRe finds the end of one sentence, with any closing quote or
	// bracket, and the start of the next.
	sentenceBreakRe = regexp.MustCompile(`[.!?]["')\]]*\s+\S`)
	// inlineExampleRe finds the phrases that introduce an example in prose,
	// which NTE-020 keeps out of rule bodies and of most notes.
	// An abbreviation must end there, or `cf.foo` would count.
	inlineExampleRe = regexp.MustCompile(`(?i)\bsuch\s+as\b|\bfor\s+example\b|\b(?:e\.g|cf)\.(?:\W|$)`)
)

// maxInheritHops is the longest inheritance chain allowed by ENT-008.
const maxInheritHops = 3

// exampleNoteTypes are the note types meant to hold an example (NTE-020).
var exampleNoteTypes = map[string]bool{
	"example":         true,
	"counter_example": true,
}

// relationNoteTypes are the note types whose content is expected to
// reference other rules (checked by RL014).
var relationNoteTypes = map[string]bool{
	"supersedes": true,
	"extends":    true,
	"related":    true,
}

// Config holds options for the Linter.
type Config struct {
	// SchemaVersion is the schema version to validate against (default: "v1").
	SchemaVersion string
	// Strict treats warnings as errors.
	Strict bool
	// SchemaFetcher is the fetcher for JSON schemas (nil = skip schema check).
	SchemaFetcher *schema.Fetcher
	// SubRealmLinter is optional: when set, LintRealm lints the entity files of
	// a sub-realm that pins its own core Realm, one its parent doesn't, with
	// the linter it returns.
	SubRealmLinter SubRealmLinter
	// RealmKind is the kind declared by the manifest of the Realm whose files
	// LintFile, LintBytes and LintFiles check: entity.KindStandard, or empty
	// for a code Realm. LintDir and LintRealm take it from the manifests they
	// read, and use it only for a directory without one.
	RealmKind string
	// RealmIDs are the IDs of the Realm tree whose files LintFile, LintBytes
	// and LintFiles check, and of LintDir and LintRealm for a directory
	// without a manifest: a rule ID qualified with one of them names the
	// same rule as the bare ID.
	RealmIDs []string
}

// SubRealmLinter returns the linter for the entity files of the sub-realm in
// dir, built from that sub-realm's own core pin. A nil return keeps the
// parent's linter.
type SubRealmLinter func(dir string) *Linter

// Option configures the Linter.
type Option func(*Config)

// WithStrict causes warnings to be reported as errors.
func WithStrict(b bool) Option {
	return func(c *Config) { c.Strict = b }
}

// WithRealmKind sets the kind of the Realm whose files are linted, as its
// manifest declares it (RLMMNFST-008). The body checks that don't apply in a
// Standard Realm, RL021 and RL026, are skipped when it is entity.KindStandard:
// Draft rules in strspc-rules#186 exempt the standard's wording from both.
func WithRealmKind(kind string) Option {
	return func(c *Config) { c.RealmKind = kind }
}

// WithRealmIDs sets the IDs of the Realm tree whose files are linted: the
// Realm's own and, to read them as one, those of its top-level Realm and the
// other sub-realms of the tree. An `overrides` or `inherits` target
// qualified with one of them names the same rule or entity as the bare ID,
// as realm-resolve reads it (see targetKey): RL016 and RL057 look it up,
// RL017 compares it, and RL018 follows the chain through it. Without them,
// such a target is left to realm-resolve.
func WithRealmIDs(ids ...string) Option {
	return func(c *Config) { c.RealmIDs = ids }
}

// WithSchemaVersion sets the schema version for validation.
func WithSchemaVersion(v string) Option {
	return func(c *Config) { c.SchemaVersion = v }
}

// WithSchemaFetcher sets the schema fetcher for JSON Schema validation.
func WithSchemaFetcher(f *schema.Fetcher) Option {
	return func(c *Config) { c.SchemaFetcher = f }
}

// WithSubRealmLinters sets how LintRealm lints a sub-realm that pins its own
// core Realm (a dependency on dev.steerspec.core) when its parent doesn't:
// only with the linter f returns for its directory, so its entities are
// checked against its pin and not also against the parent's. A sub-realm
// without that dependency, or repeating a parent's (RLM-027, RM032), keeps the
// parent's schemas (RLM-014), as it does without this option. Checks that span
// files still run across the whole tree. It mirrors
// realmlint.WithSubRealmLinters.
func WithSubRealmLinters(f SubRealmLinter) Option {
	return func(c *Config) { c.SubRealmLinter = f }
}

// Linter validates entity files against schema and business rules.
type Linter struct {
	cfg Config

	schemaMu sync.Mutex
	compiled *jsonschema.Schema
}

// New creates a Linter with the given options.
func New(opts ...Option) *Linter {
	cfg := Config{SchemaVersion: "v1"}
	for _, opt := range opts {
		opt(&cfg)
	}
	return &Linter{cfg: cfg}
}

// LintFile validates a parsed entity file. For JSON Schema validation (RL002)
// and hash verification (RL011), use LintBytes which has access to raw JSON.
func (l *Linter) LintFile(ef *entity.File) *result.Result {
	res := &result.Result{}
	if ef == nil {
		res.Add(result.Diagnostic{
			Module:   module,
			Code:     "RL000",
			Severity: result.Error,
			Message:  "entity file is nil",
		})
		return res
	}
	l.lintEntity(ef, entity.VisibilityPublic, l.standardRealm(), res, "")
	checkFileInheritance(ef, realmSet(l.cfg.RealmIDs), res)
	if l.cfg.Strict {
		promoteWarnings(res)
	}
	return res
}

// LintBytes parses raw JSON and validates the entity file. ctx bounds the
// JSON Schema fetch (RL002); a cancelled context reports RL002 as an error.
func (l *Linter) LintBytes(ctx context.Context, data []byte) *result.Result {
	f, res := l.parseAndValidate(data)
	if f == nil {
		return res
	}
	res = l.lintParsed(ctx, f, data, l.standardRealm())
	checkFileInheritance(f, realmSet(l.cfg.RealmIDs), res)
	return res
}

// FileInput is one already-read entity file passed to LintFiles.
type FileInput struct {
	// Data is the raw JSON the file was parsed from (for RL002 and RL011).
	Data []byte
	// File is the parsed entity file.
	File *entity.File
}

// LintFiles lints a set of entity files read together, such as the files of
// one realm directory scanned by realm-lint, and returns one result per
// input in order. Each file gets the checks LintBytes runs, except that RL017
// follows `supersedes` across the whole set, so two overrides joined by a
// supersession chain through another file are not reported, and RL057 looks
// an `overrides` target up across the whole set. The other cross-file reference
// checks (RL012, RL014, RL016, RL019, RL020) stay with LintDir and LintRealm.
func (l *Linter) LintFiles(ctx context.Context, files []FileInput) []*result.Result {
	return l.LintRealmFiles(ctx, l.cfg.RealmKind, files)
}

// LintRealmFiles is LintFiles for the files of a Realm whose manifest declares
// kind, which it uses in place of the configured RealmKind.
func (l *Linter) LintRealmFiles(ctx context.Context, kind string, files []FileInput) []*result.Result {
	return l.LintRealmFilesIn(ctx, kind, l.cfg.RealmIDs, files)
}

// LintRealmFilesIn is LintRealmFiles for the files of a Realm of the tree
// whose Realm IDs are realmIDs, which it uses in place of the configured
// RealmIDs (see WithRealmIDs and TreeRealmIDs).
func (l *Linter) LintRealmFilesIn(ctx context.Context, kind string, realmIDs []string, files []FileInput) []*result.Result {
	standard := kind == entity.KindStandard
	scope := make([]dirEntry, len(files))
	for i, f := range files {
		scope[i] = dirEntry{file: f.File}
	}
	supersedes := collectSupersedes(scope)
	overrides := collectOverrides(scope)
	realms := realmSet(realmIDs)
	out := make([]*result.Result, len(files))
	for i, f := range files {
		res := l.lintParsed(ctx, f.File, f.Data, standard)
		checkFileInheritanceWith(f.File, supersedes, overrides, realms, res)
		out[i] = res
	}
	return out
}

// parseAndValidate parses raw JSON (RL001). On failure it returns a nil
// file and a result holding the RL001 diagnostic.
func (l *Linter) parseAndValidate(data []byte) (*entity.File, *result.Result) {
	res := &result.Result{}
	f, err := entity.Parse(data)
	if err == nil && entity.IsRealmJSON(data) {
		err = errors.New(`parsing entity JSON: an entity file can't have a top-level "realm" key`)
	}
	if err != nil {
		res.Add(parseDiagnostic(err))
		return nil, res
	}
	return f, res
}

// parseDiagnostic builds the RL001 diagnostic for a JSON parse failure.
func parseDiagnostic(err error) result.Diagnostic {
	return result.Diagnostic{
		Module:   module,
		Code:     "RL001",
		Severity: result.Error,
		Message:  err.Error(),
	}
}

// standardRealm reports whether the configured RealmKind is a Standard Realm.
func (l *Linter) standardRealm() bool {
	return l.cfg.RealmKind == entity.KindStandard
}

// realmOf returns the kind and the ID declared by the manifest in dir, or the
// configured RealmKind and RealmIDs when dir has no manifest that can be
// loaded.
func (l *Linter) realmOf(dir string) (kind string, realmIDs []string) {
	rf, err := entity.LoadRealm(filepath.Join(dir, "realm.json"))
	if err != nil {
		return l.cfg.RealmKind, l.cfg.RealmIDs
	}
	return rf.Realm.Kind, []string{rf.Realm.ID}
}

// lintParsed runs every per-file check on an already-parsed entity file.
// data must be the raw bytes f was parsed from: RL002 (schema) and RL011
// (hash) need them. Callers that already hold a parsed file, such as the
// directory walker, use this to avoid parsing twice. standard reports whether
// the file belongs to a Standard Realm.
func (l *Linter) lintParsed(ctx context.Context, f *entity.File, data []byte, standard bool) *result.Result {
	res := &result.Result{}

	// RL002: JSON Schema validation (requires raw bytes).
	l.checkSchema(ctx, data, res)

	// RL011: Blake3 hash verification (requires raw bytes).
	l.checkHash(f, data, res)

	// RL050: numbers written as digits only (requires raw bytes).
	checkNumbers(f, data, res)

	// Remaining checks on parsed structure.
	l.lintEntity(f, entity.VisibilityPublic, standard, res, "")

	if l.cfg.Strict {
		promoteWarnings(res)
	}
	return res
}

// dirEntry holds a parsed entity file from a directory scan.
type dirEntry struct {
	path string
	file *entity.File
}

// LintDir validates all entity JSON files in a directory and runs cross-file
// reference checks (RL012). Only immediate children are scanned (shallow).
// The Realm kind and ID are the ones dir/realm.json declares, when there is
// one. ctx bounds the JSON Schema fetch (RL002).
func (l *Linter) LintDir(ctx context.Context, dir string) *result.Result {
	kind, realmIDs := l.realmOf(dir)
	return l.lintDir(ctx, dir, kind, citeScope{}, realmIDs, entity.WithRecursive(false))
}

// LintRealm validates all entity JSON files in a realm directory tree recursively
// and runs cross-entity reference checks (RL012, RL014) and, given a manifest,
// the check of `standard` notes against declarations (RL031) and the checks
// that depend on the Realm's kind (RL033 to RL041, RL045, RL047), and RL046 and
// RL048 with citations qualified with the tree's Realms resolved. ctx bounds the JSON
// Schema fetch (RL002).
// When the realm declares sub_realms, each sub-realm directory is linted
// separately, and cross-references are validated globally across the
// parent realm and all sub-realms.
func (l *Linter) LintRealm(ctx context.Context, dir string) *result.Result {
	// Try to load realm.json to check for sub_realms.
	rf, err := entity.LoadRealm(filepath.Join(dir, "realm.json"))
	if err != nil {
		// No realm.json: fall back to recursive walk.
		return l.lintDir(ctx, dir, l.cfg.RealmKind, citeScope{}, l.cfg.RealmIDs)
	}

	var res *result.Result
	if len(rf.SubRealms) == 0 {
		res = l.lintDir(ctx, dir, rf.Realm.Kind, treeScope(dir, rf), TreeRealmIDs(rf))
	} else {
		// Sub-realm-aware linting: lint parent excluding sub-realm dirs,
		// then lint each sub-realm dir, and validate cross-refs globally.
		res = l.lintRealmWithSubs(ctx, dir, rf)
	}
	CheckRealmStandards(dir, rf, res)
	CheckStandardRealm(dir, rf, res)
	return res
}

// lintRealmWithSubs lints the parent realm and each sub-realm separately,
// then validates RL012/RL014 cross-references across the combined rule ID set.
// Each Realm is linted as the kind its own manifest declares: a sub-realm
// without one is a code Realm (RLMMNFST-009). A sub_realms entry that isn't a
// directory directly inside dir is never walked: realm-lint reports it (RM008).
func (l *Linter) lintRealmWithSubs(ctx context.Context, dir string, rf *entity.RealmFile) *result.Result {
	subRealms := rf.SubRealms
	res := &result.Result{}

	// Shared state for global RL012 cross-ref validation.
	allRuleIDs := make(map[string]string)
	var allParsed []dirEntry

	// Lint parent dir, excluding sub-realm directories.
	l.lintDirCollect(ctx, dir, rf.Realm.Kind == entity.KindStandard, res, allRuleIDs, &allParsed, entity.WithExcludeDirs(subRealms))

	// Lint each sub-realm directory, with its own linter when it pins a core
	// Realm its parent doesn't.
	for _, sub := range subRealms {
		if !isSubRealmName(sub) {
			continue // realm-lint reports it (RM008).
		}
		subDir := filepath.Join(dir, sub)
		l.forSubRealm(subDir, rf).lintDirCollect(ctx, subDir, subRealmKind(subDir) == entity.KindStandard, res, allRuleIDs, &allParsed)
	}

	// Cross-file supersedes/relation/inheritance/body references (RL012,
	// RL014, RL016, RL018–RL020, RL057) across entire realm tree.
	inherits := collectInherits(allParsed)
	supersedes := collectSupersedes(allParsed)
	overrides := collectOverrides(allParsed)
	states := collectRuleStates(allParsed)
	scope := treeScope(dir, rf)
	realms := realmSet(TreeRealmIDs(rf))
	for _, de := range allParsed {
		checkCrossRefs(de.file, de.path, allRuleIDs, crossIndex{inherits, supersedes, overrides, states}, realms, res, l.cfg.Strict)
		checkDraftCitations(de.file, de.path, states, scope, res)
		checkDraftNoteCitations(de.file, de.path, states, scope, res)
	}

	return res
}

// subRealmKind returns the kind declared by the manifest of the sub-realm in
// dir, or empty, a code Realm, when it can't be loaded: realm-lint reports
// that (RM009).
func subRealmKind(dir string) string {
	rf, err := entity.LoadRealm(filepath.Join(dir, "realm.json"))
	if err != nil {
		return ""
	}
	return rf.Realm.Kind
}

// forSubRealm returns the linter for the entity files of the sub-realm in dir,
// whose parent's manifest is parent: the one SubRealmLinter returns when the
// sub-realm depends on core and its parent doesn't, otherwise l. A sub-realm
// MUST NOT repeat its parent's dependency (RLM-027, RM032), so the parent's
// pin wins when it does. A manifest that can't be loaded keeps l; realm-lint
// reports it (RM009).
func (l *Linter) forSubRealm(dir string, parent *entity.RealmFile) *Linter {
	if l.cfg.SubRealmLinter == nil || parent.DependsOn(schema.CoreRealmID) {
		return l
	}
	rf, err := entity.LoadRealm(filepath.Join(dir, "realm.json"))
	if err != nil || !rf.DependsOn(schema.CoreRealmID) {
		return l
	}
	if sub := l.cfg.SubRealmLinter(dir); sub != nil {
		return sub
	}
	return l
}

// lintDirCollect lints entity files in dir and appends results to shared
// collections (allRuleIDs, allParsed) for later cross-ref validation.
// standard reports whether the files belong to a Standard Realm.
func (l *Linter) lintDirCollect(ctx context.Context, dir string, standard bool, res *result.Result, allRuleIDs map[string]string, allParsed *[]dirEntry, walkOpts ...entity.WalkOption) {
	walkErr := entity.WalkEntityFiles(dir, func(fpath string, data []byte, ef *entity.File, parseErr error) error {
		if parseErr != nil {
			if data == nil {
				res.Add(result.Diagnostic{
					Module: module, Code: "RL000", Severity: result.Error,
					Message: fmt.Sprintf("reading file: %s", parseErr), Path: fpath,
				})
			} else {
				// RL001: the walker already tried entity.Parse; report its error.
				d := parseDiagnostic(parseErr)
				d.Path = fpath
				res.Add(d)
			}
			return nil
		}

		// Reuse the walker's parsed file instead of parsing a second time.
		for _, d := range l.lintParsed(ctx, ef, data, standard).Diagnostics {
			if d.Path == "" {
				d.Path = fpath
			} else {
				d.Path = fpath + ": " + d.Path
			}
			res.Add(d)
		}

		collectRuleIDs(ef, fpath, allRuleIDs)
		*allParsed = append(*allParsed, dirEntry{path: fpath, file: ef})
		return nil
	}, walkOpts...)
	if walkErr != nil {
		res.Add(result.Diagnostic{
			Module: module, Code: "RL000", Severity: result.Error,
			Message: fmt.Sprintf("reading directory: %s", walkErr), Path: dir,
		})
	}
}

// lintDir is the internal implementation used by LintDir and LintRealm; recursion
// behavior is controlled via the provided entity.WalkOption values. kind is the
// kind of the Realm the files belong to, and realmIDs the IDs of the Realms
// they belong to, for reading qualified `overrides` targets (RL016, RL017).
func (l *Linter) lintDir(ctx context.Context, dir, kind string, scope citeScope, realmIDs []string, walkOpts ...entity.WalkOption) *result.Result {
	res := &result.Result{}
	allRuleIDs := make(map[string]string)
	var parsed []dirEntry

	l.lintDirCollect(ctx, dir, kind == entity.KindStandard, res, allRuleIDs, &parsed, walkOpts...)

	// Second pass: cross-file supersedes/relation/inheritance/body references
	// (RL012, RL014, RL016, RL018–RL020, RL057).
	inherits := collectInherits(parsed)
	supersedes := collectSupersedes(parsed)
	overrides := collectOverrides(parsed)
	states := collectRuleStates(parsed)
	realms := realmSet(realmIDs)
	for _, de := range parsed {
		checkCrossRefs(de.file, de.path, allRuleIDs, crossIndex{inherits, supersedes, overrides, states}, realms, res, l.cfg.Strict)
		checkDraftCitations(de.file, de.path, states, scope, res)
		checkDraftNoteCitations(de.file, de.path, states, scope, res)
	}

	return res
}

// lintEntity runs the per-entity checks on ef and its sub-entities. container
// is the effective visibility of the entity containing ef, and standard reports
// whether ef belongs to a Standard Realm. The path prefix is used for
// sub-entity context.
func (l *Linter) lintEntity(ef *entity.File, container string, standard bool, res *result.Result, pathPrefix string) {
	path := pathPrefix
	if path != "" {
		path += " > "
	}
	path += ef.Entity.ID

	checkEUID(ef, res, path)
	checkRuleIDs(ef, res, path)
	checkSequential(ef, res, path)
	checkStates(ef, res, path)
	checkNoteRuleRefs(ef, res, path)
	checkNoteIDs(ef, res, path)
	checkNoteSequence(ef, res, path)
	checkNoteTypes(ef, res, path)
	checkAppliesToNotes(ef, res, path)
	checkSemver(ef, res, path)
	checkTimestamp(ef, res, path)
	checkDraftBodies(ef, standard, res, path)
	checkStandards(ef, res, path)
	checkStructured(ef, res, path)
	checkOverrideAcks(ef, res, path)
	checkAddedBy(ef, res, path)
	checkVisibility(ef, container, res, path)
	checkSupersedesEntity(ef, res, path)
	checkSupersededImplemented(ef, res, path)
	checkSupersedesTarget(ef, res, path)
	checkSupersedesCycle(ef, res, path)
	checkSupersededPublished(ef, res, path)

	effective := entity.EffectiveVisibility(ef.Entity.Visibility, container)
	for i := range ef.SubEntities {
		sub := &ef.SubEntities[i]
		subPath := path + " > " + sub.Entity.ID
		checkSubEntityParent(sub, ef.Entity.ID, res, subPath)
		l.lintEntity(sub, effective, standard, res, path)
	}
}

// checkVisibility runs RL023 and RL024: a declared visibility is a known value
// and no wider than the effective visibility of the entity containing it
// (ENT-018). container comes from `parent` links alone: the limit from an
// inherited entity, and the narrower default an undeclared container takes
// from what it inherits (ENT-011), need the chain, so they stay with
// realm-resolve (RR024, RR026).
func checkVisibility(ef *entity.File, container string, res *result.Result, path string) {
	v := ef.Entity.Visibility
	if v == "" {
		return
	}
	if !entity.ValidVisibility(v) {
		res.Add(result.Diagnostic{
			Module:   module,
			Code:     "RL023",
			Severity: result.Error,
			Message:  fmt.Sprintf("visibility %q is not private, protected or public", v),
			Path:     path + "/entity.visibility",
		})
		return
	}
	if entity.VisibilityWider(v, container) {
		res.Add(result.Diagnostic{
			Module:   module,
			Code:     "RL024",
			Severity: result.Error,
			Message:  fmt.Sprintf("visibility `%s` is wider than `%s` of the containing entity", v, container),
			Path:     path + "/entity.visibility",
		})
	}
}

// checkSupersedesEntity runs RL025: `supersedes` names a rule of the same
// entity (RUL-012). Whether that rule exists is RL012's check.
func checkSupersedesEntity(ef *entity.File, res *result.Result, path string) {
	for _, r := range ef.Rules {
		if r.Supersedes == nil || strings.HasPrefix(*r.Supersedes, ef.Entity.ID+"-") {
			continue
		}
		res.Add(result.Diagnostic{
			Module:   module,
			Code:     "RL025",
			Severity: result.Error,
			Message:  fmt.Sprintf("rule %s supersedes %q, which is not a rule of entity %s", r.ID, *r.Supersedes, ef.Entity.ID),
			Path:     path + "/rules/" + r.ID,
		})
	}
}

// checkSupersededImplemented runs RL051: an Implemented rule that is
// superseded stays Implemented only while one of its successors is Draft or
// Published (RULST-015). A rule is superseded once a Published, Implemented,
// Retired or Terminated rule names it in `supersedes` (RUL-032). A successor
// names the rule in `supersedes`, directly or through other rules (RUL-042),
// but not through an Abandoned one, which is not waited for; successors live
// in the rule's own entity (RUL-012), and a rule that names itself is not its
// own successor.
func checkSupersededImplemented(ef *entity.File, res *result.Result, path string) {
	named := namedBy(ef)
	for _, r := range ef.Rules {
		if r.State != entity.StateImplemented || !slices.ContainsFunc(named[r.ID], supersedes) {
			continue
		}
		var successors []string
		live := false
		seen := map[string]bool{r.ID: true}
		queue := slices.Clone(named[r.ID])
		for len(queue) > 0 && !live {
			s := queue[0]
			queue = queue[1:]
			if seen[s.ID] {
				continue
			}
			seen[s.ID] = true
			if s.State == entity.StateDraft || s.State == entity.StatePublished {
				live = true
			}
			successors = append(successors, fmt.Sprintf("%s (%s)", s.ID, s.State))
			if s.State != entity.StateAbandoned {
				// An Abandoned successor never took effect: it is not waited
				// for, and doesn't hand the wait on (RULST-015/01).
				queue = append(queue, named[s.ID]...)
			}
		}
		if live {
			continue
		}
		res.Add(result.Diagnostic{
			Module:   module,
			Code:     "RL051",
			Severity: result.Error,
			Message: fmt.Sprintf("rule %s is Implemented, but none of its successors %s is Draft or Published (RULST-015, RUL-042)",
				r.ID, strings.Join(successors, ", ")),
			Path: path + "/rules/" + r.ID,
		})
	}
}

// namedBy maps the ID of each rule that a rule of ef names in `supersedes` to
// the rules naming it, in file order. A rule naming itself is left out: that is
// RL055's finding.
func namedBy(ef *entity.File) map[string][]entity.Rule {
	named := map[string][]entity.Rule{}
	for _, r := range ef.Rules {
		if r.Supersedes != nil && *r.Supersedes != r.ID {
			named[*r.Supersedes] = append(named[*r.Supersedes], r)
		}
	}
	return named
}

// checkSupersedesTarget runs RL054: the `supersedes` of a rule, whatever its
// state, names no Draft or Abandoned rule (RUL-033). A rule naming itself is
// RL055's finding, and a target that isn't a rule of the entity is left to
// RL012 and RL025.
func checkSupersedesTarget(ef *entity.File, res *result.Result, path string) {
	states := make(map[string]string, len(ef.Rules))
	for _, r := range ef.Rules {
		if _, dup := states[r.ID]; !dup {
			states[r.ID] = r.State
		}
	}
	for _, r := range ef.Rules {
		if r.Supersedes == nil || *r.Supersedes == r.ID {
			continue
		}
		state, ok := states[*r.Supersedes]
		if !ok || (state != entity.StateDraft && state != entity.StateAbandoned) {
			continue
		}
		res.Add(result.Diagnostic{
			Module:   module,
			Code:     "RL054",
			Severity: result.Error,
			Message:  fmt.Sprintf("rule %s supersedes %s, which is in state %s (RUL-033)", r.ID, *r.Supersedes, state),
			Path:     path + "/rules/" + r.ID,
		})
	}
}

// checkSupersedesCycle runs RL055: no rule, whatever its state, supersedes
// itself, directly or through other rules (RUL-034). A rule names at most one
// rule, so following `supersedes` from a rule either ends or enters a loop; a
// rule is reported only when the walk returns to it, not when it merely leads
// into a loop of other rules. Successors live in the rule's own entity
// (RUL-012), so the walk stays within ef.
func checkSupersedesCycle(ef *entity.File, res *result.Result, path string) {
	next := make(map[string]string, len(ef.Rules))
	for _, r := range ef.Rules {
		if _, dup := next[r.ID]; dup || r.Supersedes == nil {
			continue
		}
		next[r.ID] = *r.Supersedes
	}
	for _, r := range ef.Rules {
		loop := []string{r.ID}
		seen := map[string]bool{r.ID: true}
		for id, ok := next[r.ID]; ok; id, ok = next[id] {
			loop = append(loop, id)
			if seen[id] {
				break
			}
			seen[id] = true
		}
		if len(loop) < 2 || loop[len(loop)-1] != r.ID {
			continue
		}
		res.Add(result.Diagnostic{
			Module:   module,
			Code:     "RL055",
			Severity: result.Error,
			Message:  fmt.Sprintf("rule %s supersedes itself: %s (RUL-034)", r.ID, strings.Join(loop, " → ")),
			Path:     path + "/rules/" + r.ID,
		})
	}
}

// checkSupersededPublished runs RL056: a superseded rule is not Published
// (RULST-014). A rule is superseded once a Published, Implemented, Retired or
// Terminated rule names it in `supersedes` (RUL-032), as for RL051, so a
// Published rule named only by a Draft or Abandoned rule is not reported. A
// rule naming itself is RL055's finding.
func checkSupersededPublished(ef *entity.File, res *result.Result, path string) {
	named := namedBy(ef)
	for _, r := range ef.Rules {
		if r.State != entity.StatePublished {
			continue
		}
		var by []string
		for _, s := range named[r.ID] {
			if supersedes(s) {
				by = append(by, fmt.Sprintf("%s (%s)", s.ID, s.State))
			}
		}
		if len(by) == 0 {
			continue
		}
		res.Add(result.Diagnostic{
			Module:   module,
			Code:     "RL056",
			Severity: result.Error,
			Message: fmt.Sprintf("rule %s is Published, but %s supersedes it (RULST-014, RUL-032)",
				r.ID, strings.Join(by, ", ")),
			Path: path + "/rules/" + r.ID,
		})
	}
}

// supersedes reports whether r, naming a rule in `supersedes`, supersedes it:
// whether r is Published, Implemented, Retired or Terminated (RUL-032).
func supersedes(r entity.Rule) bool {
	switch r.State {
	case entity.StatePublished, entity.StateImplemented, entity.StateRetired, entity.StateTerminated:
		return true
	}
	return false
}

// getCompiledSchema returns the cached compiled JSON Schema. On first
// successful call the result is cached. Transient failures are retried
// on subsequent calls so a temporary network issue doesn't permanently
// disable RL002. All access is synchronized via mutex.
func (l *Linter) getCompiledSchema(ctx context.Context) (*jsonschema.Schema, error) {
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

// compileSchema fetches and compiles the entity JSON Schema.
func (l *Linter) compileSchema(ctx context.Context) (*jsonschema.Schema, error) {
	schemaPath := schema.EntityV1Path
	if l.cfg.SchemaVersion != "" && l.cfg.SchemaVersion != "v1" {
		schemaPath = "entity/" + l.cfg.SchemaVersion + ".json"
	}

	schemaData, err := l.cfg.SchemaFetcher.Fetch(ctx, schemaPath)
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
	if err := c.AddResource("entity.schema.json", sch); err != nil {
		return nil, fmt.Errorf("compiling schema: %w", err)
	}

	return c.Compile("entity.schema.json")
}

// RL002: JSON Schema validation.
func (l *Linter) checkSchema(ctx context.Context, data []byte, res *result.Result) {
	if l.cfg.SchemaFetcher == nil {
		res.Add(result.Diagnostic{
			Module:   module,
			Code:     "RL002",
			Severity: result.Info,
			Message:  "schema validation skipped: no schema fetcher configured",
		})
		return
	}

	compiled, err := l.getCompiledSchema(ctx)
	if err != nil {
		res.Add(result.Diagnostic{
			Module:   module,
			Code:     "RL002",
			Severity: result.Error,
			Message:  err.Error(),
		})
		return
	}

	var doc any
	if err := json.Unmarshal(data, &doc); err != nil {
		return // RL001 already catches this
	}

	if err := compiled.Validate(doc); err != nil {
		res.Add(result.Diagnostic{
			Module:   module,
			Code:     "RL002",
			Severity: result.Error,
			Message:  fmt.Sprintf("schema validation failed: %s", err),
		})
	}
}

// RL003: EUID format, 3–18 upper-case letters A to Z and digits (ENTUQID-001,
// ENTUQID-004).
func checkEUID(ef *entity.File, res *result.Result, path string) {
	if !euidRe.MatchString(ef.Entity.ID) {
		res.Add(result.Diagnostic{
			Module:   module,
			Code:     "RL003",
			Severity: result.Error,
			Message:  fmt.Sprintf("invalid EUID %q: must be 3-18 upper-case letters A to Z and digits (ENTUQID-001, ENTUQID-004)", ef.Entity.ID),
			Path:     path,
		})
	}
}

// RL004: Rule IDs must be prefixed with entity ID.
func checkRuleIDs(ef *entity.File, res *result.Result, path string) {
	for _, r := range ef.Rules {
		m := ruleIDRe.FindStringSubmatch(r.ID)
		if m == nil {
			res.Add(result.Diagnostic{
				Module:   module,
				Code:     "RL004",
				Severity: result.Error,
				Message:  fmt.Sprintf("rule ID %q does not match format <EUID>-<NNN>", r.ID),
				Path:     path,
			})
			continue
		}
		if m[1] != ef.Entity.ID {
			res.Add(result.Diagnostic{
				Module:   module,
				Code:     "RL004",
				Severity: result.Error,
				Message:  fmt.Sprintf("rule ID %q prefix %q does not match entity ID %q", r.ID, m[1], ef.Entity.ID),
				Path:     path,
			})
		}
	}
}

// RL005: Sequential rule numbers, no gaps, no duplicates.
func checkSequential(ef *entity.File, res *result.Result, path string) {
	seen := make(map[int]bool)
	maxNum := 0

	for _, r := range ef.Rules {
		m := ruleIDRe.FindStringSubmatch(r.ID)
		if m == nil {
			continue // RL004 already reported
		}
		n, err := strconv.Atoi(m[2])
		if err != nil {
			continue
		}
		if n == 0 {
			res.Add(result.Diagnostic{
				Module:   module,
				Code:     "RL005",
				Severity: result.Error,
				Message:  fmt.Sprintf("invalid rule number in %q (expected sequential from 001)", r.ID),
				Path:     path,
			})
			continue
		}
		if seen[n] {
			res.Add(result.Diagnostic{
				Module:   module,
				Code:     "RL005",
				Severity: result.Error,
				Message:  fmt.Sprintf("duplicate rule number %d in %q", n, r.ID),
				Path:     path,
			})
		}
		seen[n] = true
		if n > maxNum {
			maxNum = n
		}
	}

	if maxNum == 0 {
		return
	}

	// Check for sequential numbering from 1 to max.
	for i := 1; i <= maxNum; i++ {
		if !seen[i] {
			res.Add(result.Diagnostic{
				Module:   module,
				Code:     "RL005",
				Severity: result.Error,
				Message:  fmt.Sprintf("missing rule number %03d (expected sequential from 001)", i),
				Path:     path,
			})
		}
	}
}

// RL006: State values in allowed enum.
func checkStates(ef *entity.File, res *result.Result, path string) {
	for _, r := range ef.Rules {
		if !entity.IsValidState(r.State) {
			res.Add(result.Diagnostic{
				Module:   module,
				Code:     "RL006",
				Severity: result.Error,
				Message:  fmt.Sprintf("rule %s has invalid state %q (allowed: D, A, P, I, R, T)", r.ID, r.State),
				Path:     path,
			})
		}
	}
}

// RL007: Sub-entity parent matches containing entity ID.
func checkSubEntityParent(sub *entity.File, parentID string, res *result.Result, subPath string) {
	if sub.Entity.Parent != parentID {
		res.Add(result.Diagnostic{
			Module:   module,
			Code:     "RL007",
			Severity: result.Error,
			Message:  fmt.Sprintf("sub-entity %q parent %q does not match containing entity %q", sub.Entity.ID, sub.Entity.Parent, parentID),
			Path:     subPath,
		})
	}
}

// RL008: Note rule_ref points to existing rule in same entity.
func checkNoteRuleRefs(ef *entity.File, res *result.Result, path string) {
	ruleIDs := make(map[string]bool, len(ef.Rules))
	for _, r := range ef.Rules {
		ruleIDs[r.ID] = true
	}
	for _, n := range ef.Notes {
		if !ruleIDs[n.RuleRef] {
			res.Add(result.Diagnostic{
				Module:   module,
				Code:     "RL008",
				Severity: result.Error,
				Message:  fmt.Sprintf("note %q references non-existent rule %q", n.ID, n.RuleRef),
				Path:     path,
			})
		}
	}
}

// RL009: Note ID format (<rule_id>/<incremental>).
func checkNoteIDs(ef *entity.File, res *result.Result, path string) {
	for _, n := range ef.Notes {
		m := noteIDRe.FindStringSubmatch(n.ID)
		if m == nil {
			res.Add(result.Diagnostic{
				Module:   module,
				Code:     "RL009",
				Severity: result.Error,
				Message:  fmt.Sprintf("note ID %q does not match format <rule_id>/<NN>", n.ID),
				Path:     path,
			})
			continue
		}
		if m[1] != n.RuleRef {
			res.Add(result.Diagnostic{
				Module:   module,
				Code:     "RL009",
				Severity: result.Error,
				Message:  fmt.Sprintf("note ID %q prefix %q does not match rule_ref %q", n.ID, m[1], n.RuleRef),
				Path:     path,
			})
		}
	}
}

// RL015: Note numbers under each rule are sequential from 01, with no gaps
// and no duplicates (NTE-011). IDs that fail RL009 are skipped.
func checkNoteSequence(ef *entity.File, res *result.Result, path string) {
	seen := make(map[string]map[int]bool)
	maxNum := make(map[string]int)
	var ruleOrder []string

	for _, n := range ef.Notes {
		m := noteIDRe.FindStringSubmatch(n.ID)
		if m == nil {
			continue // RL009 already reported
		}
		num, err := strconv.Atoi(m[2])
		if err != nil {
			continue
		}
		if num == 0 {
			res.Add(result.Diagnostic{
				Module:   module,
				Code:     "RL015",
				Severity: result.Error,
				Message:  fmt.Sprintf("invalid note number in %s (expected sequential from 01)", n.ID),
				Path:     path,
			})
			continue
		}
		ruleID := m[1]
		if seen[ruleID] == nil {
			seen[ruleID] = make(map[int]bool)
			ruleOrder = append(ruleOrder, ruleID)
		}
		if seen[ruleID][num] {
			res.Add(result.Diagnostic{
				Module:   module,
				Code:     "RL015",
				Severity: result.Error,
				Message:  fmt.Sprintf("duplicate note ID %s", n.ID),
				Path:     path,
			})
		}
		seen[ruleID][num] = true
		if num > maxNum[ruleID] {
			maxNum[ruleID] = num
		}
	}

	for _, ruleID := range ruleOrder {
		for i := 1; i <= maxNum[ruleID]; i++ {
			if !seen[ruleID][i] {
				res.Add(result.Diagnostic{
					Module:   module,
					Code:     "RL015",
					Severity: result.Error,
					Message:  fmt.Sprintf("missing note number %s/%02d (expected sequential from 01)", ruleID, i),
					Path:     path,
				})
			}
		}
	}
}

// RL010: Note types in closed enum.
func checkNoteTypes(ef *entity.File, res *result.Result, path string) {
	for _, n := range ef.Notes {
		if !entity.IsValidNoteType(n.Type) {
			res.Add(result.Diagnostic{
				Module:   module,
				Code:     "RL010",
				Severity: result.Error,
				Message:  fmt.Sprintf("note %q has invalid type %q", n.ID, n.Type),
				Path:     path,
			})
		}
	}
}

// checkAppliesToNotes runs RL052: a rule holds at most one note of type
// applies_to (NTE-047). Each rule holding more is reported once, in rule
// order; notes on a rule the entity lacks are RL008's.
func checkAppliesToNotes(ef *entity.File, res *result.Result, path string) {
	byRule := map[string][]string{} // rule ID → its applies_to note IDs
	for _, n := range ef.Notes {
		if n.Type == entity.NoteTypeAppliesTo {
			byRule[n.RuleRef] = append(byRule[n.RuleRef], n.ID)
		}
	}
	for _, r := range ef.Rules {
		ids := byRule[r.ID]
		if len(ids) < 2 {
			continue
		}
		res.Add(result.Diagnostic{
			Module:   module,
			Code:     "RL052",
			Severity: result.Error,
			Message: fmt.Sprintf("rule %s holds %d notes of type applies_to (%s); a rule holds at most one (NTE-047)",
				r.ID, len(ids), strings.Join(ids, ", ")),
			Path: path + "/rules/" + r.ID,
		})
		delete(byRule, r.ID) // a duplicated rule ID (RL005) is reported once
	}
}

// RL011: Blake3 hash verification, for the file's own Entity and then for
// each contained Entity at any depth, each over its own JSON. RL049: a missing
// or null hash, which can't be the Rule Set Hash (RSTHSH-007).
func (l *Linter) checkHash(ef *entity.File, data []byte, res *result.Result) {
	if ef.RuleSet.Hash == nil {
		nullHash(res, ef.Entity.ID+"/rule_set.hash")
	} else {
		hashPath := ef.Entity.ID + "/rule_set.hash"
		if hashFormatOK(*ef.RuleSet.Hash, res, hashPath) {
			computed, err := entity.ComputeHash(data)
			if err != nil {
				res.Add(result.Diagnostic{
					Module:   module,
					Code:     "RL011",
					Severity: result.Error,
					Message:  fmt.Sprintf("computing hash: %s", err),
					Path:     hashPath,
				})
				return
			}
			hashMatches(computed, *ef.RuleSet.Hash, res, hashPath)
		}
	}

	contained, err := entity.ContainedHashes(data)
	if err != nil {
		res.Add(result.Diagnostic{
			Module:   module,
			Code:     "RL011",
			Severity: result.Error,
			Message:  fmt.Sprintf("computing the hashes of contained Entities: %s", err),
			Path:     ef.Entity.ID,
		})
		return
	}
	for _, c := range contained {
		hashPath := ef.Entity.ID + " > " + strings.Join(c.Path, " > ") + "/rule_set.hash"
		if c.Stored == nil {
			nullHash(res, hashPath)
			continue
		}
		if hashFormatOK(*c.Stored, res, hashPath) {
			hashMatches(c.Computed, *c.Stored, res, hashPath)
		}
	}
}

// nullHash reports RL049 for the missing or null hash at hashPath (RSTHSH-007).
func nullHash(res *result.Result, hashPath string) {
	res.Add(result.Diagnostic{
		Module:   module,
		Code:     "RL049",
		Severity: result.Error,
		Message:  "rule_set.hash is missing or null; it must be the Rule Set Hash of its Entity (RSTHSH-007)",
		Path:     hashPath,
	})
}

// checkNumbers reports RL050 for each number of the file written other than
// as decimal digits only: with a sign, a fraction or an exponent (RSTHSH-008).
// A fraction or an exponent in a field typed as an integer already fails the
// parse (RL001), so in practice this finds a sign, such as -0 or -1.
func checkNumbers(ef *entity.File, data []byte, res *result.Result) {
	nums, err := entity.NonDigitNumbers(data)
	if err != nil {
		return // The file parsed, so this can't happen.
	}
	for _, n := range nums {
		res.Add(result.Diagnostic{
			Module:   module,
			Code:     "RL050",
			Severity: result.Error,
			Message:  fmt.Sprintf("number %s at %s must be written as decimal digits only, with no sign, fraction or exponent (RSTHSH-008)", n.Literal, n.Path),
			Path:     ef.Entity.ID + "/" + n.Path,
		})
	}
}

// hashFormatOK reports RL011 when expected is not blake3:<64 hex>.
func hashFormatOK(expected string, res *result.Result, hashPath string) bool {
	if hashRe.MatchString(expected) {
		return true
	}
	res.Add(result.Diagnostic{
		Module:   module,
		Code:     "RL011",
		Severity: result.Error,
		Message:  fmt.Sprintf("hash format invalid: %q (expected blake3:<64 hex>)", expected),
		Path:     hashPath,
	})
	return false
}

// hashMatches reports RL011 when the computed hash differs from the stored one.
func hashMatches(computed, expected string, res *result.Result, hashPath string) {
	if computed == expected {
		return
	}
	res.Add(result.Diagnostic{
		Module:   module,
		Code:     "RL011",
		Severity: result.Error,
		Message:  fmt.Sprintf("hash mismatch: computed %s, expected %s", computed, expected),
		Path:     hashPath,
	})
}

// RL013: Valid semver version.
func checkSemver(ef *entity.File, res *result.Result, path string) {
	if !semverRe.MatchString(ef.RuleSet.Version) {
		res.Add(result.Diagnostic{
			Module:   module,
			Code:     "RL013",
			Severity: result.Error,
			Message:  fmt.Sprintf("invalid semver version %q", ef.RuleSet.Version),
			Path:     path,
		})
	}
}

// RL017: Within an entity, two rules that are not Abandoned, Retired or
// Terminated don't override the same inherited rule unless one supersedes
// the other, directly or through other rules (RUL-035). Targets are compared
// as targetKey reads them against realms, so `BASE-001` and
// `<realm-id>:BASE-001` for a Realm of realms are one rule. supersedes maps each
// rule of the scope to the rule it names in `supersedes`, whatever its state
// (see collectSupersedes), so a chain may pass through a rule of another
// file, or one that declares no `overrides`. A superseded rule still counts:
// it may stay Implemented and keep replacing the inherited rule. Each rule is
// reported once, against the first earlier rule it conflicts with.
func checkOverrideConflicts(ef *entity.File, supersedes map[string]string, realms map[string]bool, res *result.Result, path string) {
	type overrider struct{ id, target string }
	byTarget := make(map[string][]overrider)
	for _, r := range ef.Rules {
		if r.Overrides == nil || !isLiveState(r.State) {
			continue
		}
		target := *r.Overrides
		key := targetKey(target, realms)
		for _, prev := range byTarget[key] {
			if inSupersessionLine(prev.id, r.ID, supersedes) {
				continue
			}
			msg := fmt.Sprintf("rules %s and %s both override %q and neither supersedes the other", prev.id, r.ID, target)
			if prev.target != target {
				msg = fmt.Sprintf("rules %s and %s both override one rule, written %q and %q, and neither supersedes the other", prev.id, r.ID, prev.target, target)
			}
			res.Add(result.Diagnostic{
				Module:   module,
				Code:     "RL017",
				Severity: result.Error,
				Message:  msg,
				Path:     path,
			})
			break
		}
		byTarget[key] = append(byTarget[key], overrider{r.ID, target})
	}
}

// targetKey returns the `overrides` or `inherits` target written as target
// in the form that names it once: the bare rule ID or EUID when target is
// qualified with a Realm of realms, and target otherwise. Like realm-resolve
// (inherit.Target), it reads the Realms of one tree as one namespace. ENT-007
// states the form of an `inherits` target and RUL-043 that of an `overrides`
// target: the bare form names an entity or rule of the Realm tree, and one
// outside it is qualified. A bare `overrides` target outside the tree is not
// in the scanned files (RL016); realm-resolve, which loads the inherited
// entities, names its Realm (RR031).
func targetKey(target string, realms map[string]bool) string {
	if realm, id, ok := strings.Cut(target, ":"); ok && realms[realm] {
		return id
	}
	return target
}

// realmSet returns ids as a set, without the empty ID, which names no Realm.
func realmSet(ids []string) map[string]bool {
	out := make(map[string]bool, len(ids))
	for _, id := range ids {
		if id != "" {
			out[id] = true
		}
	}
	return out
}

// TreeRealmIDs returns the IDs of the Realm tree that rf heads: its Realm,
// and each sub-realm it lists, whose ID is the parent's followed by a dot and
// the directory name (RLM-020). It is what LintRealmFilesIn takes for the
// files of any Realm of that tree.
func TreeRealmIDs(rf *entity.RealmFile) []string {
	ids := []string{rf.Realm.ID}
	for _, sub := range rf.SubRealms {
		if isSubRealmName(sub) {
			ids = append(ids, rf.Realm.ID+"."+sub)
		}
	}
	return ids
}

// inSupersessionLine reports whether a supersedes b or b supersedes a,
// directly or through other rules.
func inSupersessionLine(a, b string, supersedes map[string]string) bool {
	return supersedesThrough(a, b, supersedes) || supersedesThrough(b, a, supersedes)
}

// supersedesThrough reports whether from reaches to by following supersedes.
// A cycle, which RUL-034 forbids and RL055 reports, ends the walk.
func supersedesThrough(from, to string, supersedes map[string]string) bool {
	seen := map[string]bool{from: true}
	for id, ok := supersedes[from]; ok && !seen[id]; id, ok = supersedes[id] {
		if id == to {
			return true
		}
		seen[id] = true
	}
	return false
}

// RL012: Cross-file supersedes references.
// RL014: Rule references in relation notes (supersedes, extends, related).
// RL016: Unqualified inherits/overrides targets.
// RL017: Duplicate override targets, with supersession chains across scanned files.
// RL018: Inheritance chains within the scanned files.
// RL019: Rule references in live rule bodies.
// RL020: References to Abandoned rules from live rules.
// RL057: Overrides of a rule that declares `overrides`.
func checkCrossRefs(ef *entity.File, fpath string, allRuleIDs map[string]string, idx crossIndex, realms map[string]bool, res *result.Result, strict bool) {
	sev := result.Warning
	if strict {
		sev = result.Error
	}

	for _, r := range ef.Rules {
		if r.Supersedes == nil {
			continue
		}
		ref := *r.Supersedes
		if _, ok := allRuleIDs[ref]; !ok {
			res.Add(result.Diagnostic{
				Module:   module,
				Code:     "RL012",
				Severity: sev,
				Message:  fmt.Sprintf("rule %s supersedes %q which was not found in scanned files", r.ID, ref),
				Path:     fpath,
			})
		}
	}

	checkNoteCrossRefs(ef, fpath, allRuleIDs, res, sev)
	checkBodyCrossRefs(ef, fpath, allRuleIDs, idx.states, res, sev)
	checkNoteAbandonedRefs(ef, fpath, idx.states, res, sev)
	checkInheritRefs(ef, fpath, allRuleIDs, idx.inherits, realms, res, sev)
	checkInheritChain(ef, fpath, idx.inherits, realms, res)
	checkOverrideConflicts(ef, idx.supersedes, realms, res, fpath)
	checkOverrideOfOverride(ef, idx.overrides, realms, res, fpath)

	for i := range ef.SubEntities {
		checkCrossRefs(&ef.SubEntities[i], fpath, allRuleIDs, idx, realms, res, strict)
	}
}

// crossIndex holds the indexes of the scanned files that the cross-file
// checks read: collectInherits, collectSupersedes, collectOverrides and
// collectRuleStates.
type crossIndex struct {
	inherits, supersedes, overrides, states map[string]string
}

// checkOverrideOfOverride runs RL057: the `overrides` of a rule that is not
// Abandoned, Retired or Terminated names no rule that itself declares
// `overrides`, whatever that rule's state (RUL-026), as realm-resolve's RR029
// does. overrides maps each scanned rule that declares `overrides` to its
// target (collectOverrides). Only a target in the scanned files is looked up,
// bare or qualified with a Realm of realms (targetKey), as RL016 does. A
// target qualified with another Realm, such as a dependency, or not in the
// scanned files, is left to RR029.
func checkOverrideOfOverride(ef *entity.File, overrides map[string]string, realms map[string]bool, res *result.Result, path string) {
	for _, r := range ef.Rules {
		if r.Overrides == nil || !isLiveState(r.State) {
			continue
		}
		key := targetKey(*r.Overrides, realms)
		if strings.Contains(key, ":") {
			continue
		}
		next, ok := overrides[key]
		if !ok {
			continue
		}
		res.Add(result.Diagnostic{
			Module:   module,
			Code:     "RL057",
			Severity: result.Error,
			Message: fmt.Sprintf("rule %s overrides %q, which itself overrides %q: an override cannot name a rule that declares `overrides` (RUL-026)",
				r.ID, *r.Overrides, next),
			Path: path,
		})
	}
}

// checkInheritRefs implements RL016: an `inherits` target that is
// unqualified or qualified with a Realm of realms, the Realms scanned, must be
// an entity in the scanned set, and such an `overrides` target a rule in it.
// Other qualified (<realm-id>:...) targets point outside the scanned Realms
// and are resolved by realm-resolve.
func checkInheritRefs(ef *entity.File, fpath string, allRuleIDs, inherits map[string]string, realms map[string]bool, res *result.Result, sev result.Severity) {
	if t := ef.Entity.Inherits; t != "" {
		key := targetKey(t, realms)
		if _, ok := inherits[key]; !ok && !strings.Contains(key, ":") {
			res.Add(result.Diagnostic{
				Module:   module,
				Code:     "RL016",
				Severity: sev,
				Message:  fmt.Sprintf("entity %s inherits %q which was not found in scanned files", ef.Entity.ID, t),
				Path:     fpath,
			})
		}
	}
	for _, r := range ef.Rules {
		if r.Overrides == nil {
			continue
		}
		key := targetKey(*r.Overrides, realms)
		if strings.Contains(key, ":") {
			continue
		}
		if _, ok := allRuleIDs[key]; !ok {
			res.Add(result.Diagnostic{
				Module:   module,
				Code:     "RL016",
				Severity: sev,
				Message:  fmt.Sprintf("rule %s overrides %q which was not found in scanned files", r.ID, *r.Overrides),
				Path:     fpath,
			})
		}
	}
}

// checkFileInheritance runs RL017, RL018 and RL057 over the entities of a
// single file, for the single-file entry points (LintFile, LintBytes) that
// have no directory pass. Directory and realm scans skip it and run these
// checks in checkCrossRefs with indexes built across all scanned files, so a
// supersession, inheritance or override link in another file is seen and
// diagnostics are not doubled.
func checkFileInheritance(ef *entity.File, realms map[string]bool, res *result.Result) {
	scope := []dirEntry{{file: ef}}
	checkFileInheritanceWith(ef, collectSupersedes(scope), collectOverrides(scope), realms, res)
}

// checkFileInheritanceWith is checkFileInheritance with the supersession and
// override indexes supplied by the caller, which LintFiles builds across all
// its files.
func checkFileInheritanceWith(ef *entity.File, supersedes, overrides map[string]string, realms map[string]bool, res *result.Result) {
	inherits := collectInherits([]dirEntry{{file: ef}})
	var walk func(f *entity.File, path string)
	walk = func(f *entity.File, path string) {
		checkInheritChain(f, "", inherits, realms, res)
		checkOverrideConflicts(f, supersedes, realms, res, path)
		checkOverrideOfOverride(f, overrides, realms, res, path)
		for i := range f.SubEntities {
			sub := &f.SubEntities[i]
			walk(sub, path+" > "+sub.Entity.ID)
		}
	}
	walk(ef, ef.Entity.ID)
}

// checkInheritChain implements RL018: the inheritance chain starting at ef,
// followed through the scanned files, must not cycle and must not exceed
// maxInheritHops (ENT-008). A target qualified with a Realm of realms is
// followed as its bare EUID (targetKey). The walk stops at a target qualified
// with another Realm, or unknown; realm-resolve checks the part of the chain
// outside the scanned files.
func checkInheritChain(ef *entity.File, fpath string, inherits map[string]string, realms map[string]bool, res *result.Result) {
	report := func(msg string) {
		res.Add(result.Diagnostic{
			Module:   module,
			Code:     "RL018",
			Severity: result.Error,
			Message:  fmt.Sprintf("entity %s: %s", ef.Entity.ID, msg),
			Path:     fpath,
		})
	}
	chain := []string{ef.Entity.ID}
	seen := map[string]bool{ef.Entity.ID: true}
	next := ef.Entity.Inherits
	for next != "" {
		chain = append(chain, next)
		if len(chain)-1 > maxInheritHops {
			report(fmt.Sprintf("inheritance chain %s exceeds %d hops", strings.Join(chain, " → "), maxInheritHops))
			return
		}
		key := targetKey(next, realms)
		if seen[key] {
			report(fmt.Sprintf("inheritance chain %s is cyclic", strings.Join(chain, " → ")))
			return
		}
		seen[key] = true
		if strings.Contains(key, ":") {
			return
		}
		parent, ok := inherits[key]
		if !ok {
			return
		}
		next = parent
	}
}

// checkNoteCrossRefs implements RL014: every unqualified rule reference
// (<EUID>-<NNN>) found in the content of a supersedes/extends/related note
// must resolve to a rule in the scanned set. Qualified references
// (<realm-id>:<EUID>-<NNN>) are checked by realm-resolve (RR017, RR018).
func checkNoteCrossRefs(ef *entity.File, fpath string, allRuleIDs map[string]string, res *result.Result, sev result.Severity) {
	for _, n := range ef.Notes {
		if !relationNoteTypes[n.Type] {
			continue
		}
		reported := make(map[string]bool)
		for _, m := range crossRefRe.FindAllStringSubmatch(n.Content, -1) {
			if strings.Contains(m[0], ":") {
				continue // cross-realm reference; resolved by realm-resolve
			}
			ref := m[1] + "-" + m[2]
			if reported[ref] {
				continue
			}
			if _, ok := allRuleIDs[ref]; !ok {
				reported[ref] = true
				res.Add(result.Diagnostic{
					Module:   module,
					Code:     "RL014",
					Severity: sev,
					Message:  fmt.Sprintf("note %s (%s) references %q which was not found in scanned files", n.ID, n.Type, ref),
					Path:     fpath,
				})
			}
		}
	}
}

// checkBodyCrossRefs implements RL019 and RL020 for rule bodies: every
// unqualified rule reference in the body of a live rule must resolve to a rule
// in the scanned set, and that rule must not be Abandoned. Text in backticks
// and references to the rule itself are skipped, as are qualified references
// (see checkNoteCrossRefs).
func checkBodyCrossRefs(ef *entity.File, fpath string, allRuleIDs, states map[string]string, res *result.Result, sev result.Severity) {
	for _, r := range ef.Rules {
		if !isLiveState(r.State) {
			continue
		}
		reported := make(map[string]bool)
		for _, m := range crossRefRe.FindAllStringSubmatch(inlineCodeRe.ReplaceAllString(r.Body, " "), -1) {
			if strings.Contains(m[0], ":") {
				continue // qualified reference; checked by realm-resolve (RR019–RR021)
			}
			ref := m[1] + "-" + m[2]
			if ref == r.ID || reported[ref] {
				continue
			}
			reported[ref] = true
			if _, ok := allRuleIDs[ref]; !ok {
				res.Add(result.Diagnostic{
					Module:   module,
					Code:     "RL019",
					Severity: sev,
					Message:  fmt.Sprintf("rule %s body references %q which was not found in scanned files", r.ID, ref),
					Path:     fpath,
				})
			} else if states[ref] == entity.StateAbandoned {
				res.Add(result.Diagnostic{
					Module:   module,
					Code:     "RL020",
					Severity: sev,
					Message:  fmt.Sprintf("rule %s body references Abandoned rule %q", r.ID, ref),
					Path:     fpath,
				})
			}
		}
	}
}

// checkNoteAbandonedRefs implements RL020 for extends and related notes on live
// rules. A supersedes note is exempt: it names the rule it replaces, which may
// well be Abandoned.
func checkNoteAbandonedRefs(ef *entity.File, fpath string, states map[string]string, res *result.Result, sev result.Severity) {
	for _, n := range ef.Notes {
		if n.Type == "supersedes" || !relationNoteTypes[n.Type] || !isLiveState(states[n.RuleRef]) {
			continue
		}
		reported := make(map[string]bool)
		for _, m := range crossRefRe.FindAllStringSubmatch(n.Content, -1) {
			if strings.Contains(m[0], ":") {
				continue // qualified reference; realm-resolve checks it exists, not its state
			}
			ref := m[1] + "-" + m[2]
			if reported[ref] || states[ref] != entity.StateAbandoned {
				continue
			}
			reported[ref] = true
			res.Add(result.Diagnostic{
				Module:   module,
				Code:     "RL020",
				Severity: sev,
				Message:  fmt.Sprintf("note %s (%s) references Abandoned rule %q", n.ID, n.Type, ref),
				Path:     fpath,
			})
		}
	}
}

// isLiveState reports whether a rule in this state can be expected to cite only
// rules that exist and took effect: Draft, Published or Implemented.
func isLiveState(state string) bool {
	return state == entity.StateDraft || state == entity.StatePublished || state == entity.StateImplemented
}

// checkDraftBodies implements RL021, RL022, RL026 and RL027, which enforce
// KWRD, RUL-004 and NTE-020. They cover Draft rules only: any other body is
// immutable (RUL-007), so a finding there could only be fixed by superseding
// the rule. In a Standard Realm (standard), a body is the standard's own
// wording, which Draft rules in strspc-rules#186 let hold no key word and keep
// its examples, so RL021 and RL026 are skipped there.
func checkDraftBodies(ef *entity.File, standard bool, res *result.Result, path string) {
	drafts := make(map[string]bool, len(ef.Rules))
	for _, r := range ef.Rules {
		if r.State != entity.StateDraft {
			continue
		}
		drafts[r.ID] = true
		body := inlineCodeRe.ReplaceAllString(r.Body, " ")
		// A rule ID's EUID can spell a key word, as in HAS-001.
		keywords := len(keywordRe.FindAllString(crossRefRe.ReplaceAllString(body, " "), 2))
		if keywords == 0 && !standard {
			res.Add(result.Diagnostic{
				Module:   module,
				Code:     "RL021",
				Severity: result.Warning,
				Message:  fmt.Sprintf("rule %s body has no key word: use one defined by KWRD, such as MUST, SHOULD or MAY", r.ID),
				Path:     path,
			})
		}
		if sentenceBreakRe.MatchString(abbreviationRe.ReplaceAllString(body, "")) {
			res.Add(result.Diagnostic{
				Module:   module,
				Code:     "RL022",
				Severity: result.Warning,
				Message:  fmt.Sprintf("rule %s body has more than one sentence: a rule is a single phrase (RUL-004)", r.ID),
				Path:     path,
			})
		}
		if !standard && inlineExampleRe.MatchString(body) {
			res.Add(result.Diagnostic{
				Module:   module,
				Code:     "RL026",
				Severity: result.Warning,
				Message:  fmt.Sprintf("rule %s body holds an inline example: move it to a note of type `example` (NTE-020)", r.ID),
				Path:     path,
			})
		}
		if keywords > 1 {
			res.Add(result.Diagnostic{
				Module:   module,
				Code:     "RL027",
				Severity: result.Info,
				Message:  fmt.Sprintf("rule %s body has more than one key word: it may hold two statements (RUL-004)", r.ID),
				Path:     path,
			})
		}
	}
	if !standard {
		checkDraftNotes(ef, drafts, res, path)
	}
}

// checkDraftNotes runs RL026 on the notes of the Draft rules in drafts. Only
// the types meant to hold an example may hold one. The payload of a
// `structured` note is opaque (NTE-039), so its words are not prose to scan.
func checkDraftNotes(ef *entity.File, drafts map[string]bool, res *result.Result, path string) {
	for _, n := range ef.Notes {
		if !drafts[n.RuleRef] || exampleNoteTypes[n.Type] || n.Type == entity.NoteTypeStructured {
			continue
		}
		if inlineExampleRe.MatchString(inlineCodeRe.ReplaceAllString(n.Content, " ")) {
			res.Add(result.Diagnostic{
				Module:   module,
				Code:     "RL026",
				Severity: result.Warning,
				Message:  fmt.Sprintf("note %s (%s) holds an inline example: move it to a note of type `example` (NTE-020)", n.ID, n.Type),
				Path:     path,
			})
		}
	}
}

// collectInherits maps every scanned entity's EUID, sub-entities included, to
// its `inherits` value ("" when it inherits nothing).
func collectInherits(parsed []dirEntry) map[string]string {
	out := make(map[string]string)
	var walk func(ef *entity.File)
	walk = func(ef *entity.File) {
		out[ef.Entity.ID] = ef.Entity.Inherits
		for i := range ef.SubEntities {
			walk(&ef.SubEntities[i])
		}
	}
	for _, de := range parsed {
		walk(de.file)
	}
	return out
}

// collectSupersedes maps each rule of any scanned entity, sub-entities
// included, that declares `supersedes` to the rule it names, whatever its
// state: RUL-035 speaks of the declaration, not of the superseded status
// that RUL-032 starts only once the declaring rule is Published.
func collectSupersedes(parsed []dirEntry) map[string]string {
	out := make(map[string]string)
	var walk func(ef *entity.File)
	walk = func(ef *entity.File) {
		for _, r := range ef.Rules {
			if r.Supersedes != nil {
				out[r.ID] = *r.Supersedes
			}
		}
		for i := range ef.SubEntities {
			walk(&ef.SubEntities[i])
		}
	}
	for _, de := range parsed {
		walk(de.file)
	}
	return out
}

// collectOverrides maps each rule of any scanned entity, sub-entities
// included, that declares `overrides` to its target as written, whatever its
// state: RUL-026 forbids naming such a rule whatever state it is in.
func collectOverrides(parsed []dirEntry) map[string]string {
	out := make(map[string]string)
	var walk func(ef *entity.File)
	walk = func(ef *entity.File) {
		for _, r := range ef.Rules {
			if r.Overrides != nil {
				out[r.ID] = *r.Overrides
			}
		}
		for i := range ef.SubEntities {
			walk(&ef.SubEntities[i])
		}
	}
	for _, de := range parsed {
		walk(de.file)
	}
	return out
}

// collectRuleStates maps every scanned rule ID, sub-entities included, to its
// state.
func collectRuleStates(parsed []dirEntry) map[string]string {
	out := make(map[string]string)
	var walk func(ef *entity.File)
	walk = func(ef *entity.File) {
		for _, r := range ef.Rules {
			out[r.ID] = r.State
		}
		for i := range ef.SubEntities {
			walk(&ef.SubEntities[i])
		}
	}
	for _, de := range parsed {
		walk(de.file)
	}
	return out
}

// collectRuleIDs gathers all rule IDs from an entity file into the map.
func collectRuleIDs(ef *entity.File, fpath string, out map[string]string) {
	for _, r := range ef.Rules {
		out[r.ID] = fpath
	}
	for i := range ef.SubEntities {
		collectRuleIDs(&ef.SubEntities[i], fpath, out)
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
