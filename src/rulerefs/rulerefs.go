// Package rulerefs validates the rule identifiers that text files cite, such as
// agent prompts, READMEs and CI config, against a set of known rules. It
// reports citations that are unknown or no longer live (RF001–RF006) and text
// that copies a rule's body instead of citing it (RF007). After the texts are
// checked, Checker.Coverage reports the rules of chosen entities that none of
// them cites (RF008). It is deterministic and reads no files: the caller
// chooses them and passes their content to Checker.CheckText.
package rulerefs

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/SteerSpec/strspc-manager/src/entity"
	"github.com/SteerSpec/strspc-manager/src/render"
	"github.com/SteerSpec/strspc-manager/src/result"
)

const module = "rule-refs"

// ignoreMarker exempts the line that holds it and the next line. Any comment
// syntax can carry it, such as an HTML comment in markdown.
const ignoreMarker = "strspc-refs: ignore"

// minCopyWords is the shortest body the copy check compares. A shorter one, such
// as "MAY possess one or more properties", reads as ordinary prose.
const minCopyWords = 5

// realmQualifier matches an optional realm prefix, as group 1 of a pattern. A
// component may hold hyphens, as in the standard id nist.sp-800-53
// (STDREF-002); the first one starts with a letter, so that 1.5:ABC-123 stays
// prose.
const realmQualifier = `(?:([a-z][a-z0-9]*(?:-[a-z0-9]+)*(?:\.[a-z0-9]+(?:-[a-z0-9]+)*)*):)?`

var (
	// citationRe finds the stored form of a rule identifier, which is a
	// substring of the rendered one under the default format, optionally
	// qualified by a realm. Group 1 is the realm, group 2 the EUID and group 3
	// the rule number.
	citationRe = regexp.MustCompile(`\b` + realmQualifier + `([A-Za-z0-9]{3,18})-(\d{3})\b`)

	// urlRe finds URLs, whose path segments are not citations. Schemes are
	// case-insensitive.
	urlRe = regexp.MustCompile(`(?i)[a-z][a-z0-9+.-]*://\S+`)

	// markupRe finds HTML comments and tags, which a rendered copy doesn't show.
	markupRe = regexp.MustCompile(`(?s:<!--.*?-->)|</?[A-Za-z][^<>]*>`)

	// reportableEUIDRe selects the unknown prefixes worth reporting. EUIDs in
	// practice are uppercase, while a lowercase or numeric shape is usually a
	// branch name or a range, such as feat-123 or 100-200.
	reportableEUIDRe = regexp.MustCompile(`^[A-Z][A-Z0-9]{2,17}$`)
)

// Source is the set of rules of one Realm, or of an entity source with no
// manifest.
type Source struct {
	// RealmID is the Realm's realm_id; citations qualified with it resolve
	// only here. Empty when the source has no manifest.
	RealmID string
	// Format is the Realm's rule_identifier_format; nil keeps the RLIFRMT
	// defaults. For a sub-realm, pass the parent Realm's format (RLM-015).
	Format *entity.RuleIdentifierFormat
	// Entities holds the parsed entity files; their sub-entities are included.
	Entities []*entity.File
	// Local marks a source of the Realm being checked, such as the Realm and
	// its sub-realms, as against a dependency. Coverage reports only on the
	// entities of local sources.
	Local bool
}

// Config holds options for the Checker.
type Config struct {
	// Strict treats warnings as errors.
	Strict bool
	// AllowedStates lists the rule states whose citations are accepted.
	AllowedStates []string
	// Ignore lists exact identifiers that are not citations, such as SHA-256.
	Ignore []string
	// Standards lists the ids of declared external standards, such as
	// mitre.cwe, whose clauses may be shaped like a rule ID. The standards that
	// the entities of the sources declare are already known.
	Standards []string
}

// Option configures the Checker.
type Option func(*Config)

// WithStrict causes warnings to be reported as errors.
func WithStrict(b bool) Option {
	return func(c *Config) { c.Strict = b }
}

// WithAllowedStates accepts citations of rules in the given states.
func WithAllowedStates(states ...string) Option {
	return func(c *Config) { c.AllowedStates = append(c.AllowedStates, states...) }
}

// WithIgnore names identifiers that are not citations, such as SHA-256.
func WithIgnore(ids ...string) Option {
	return func(c *Config) { c.Ignore = append(c.Ignore, ids...) }
}

// WithStandards names declared external standards beyond those the entities of
// the sources declare, such as the ones a Realm manifest lists (RLMMNFST-007).
// A clause qualified with one of them, as in mitre.cwe:CWE-787, is not a rule
// citation, even though its shape is that of one.
func WithStandards(ids ...string) Option {
	return func(c *Config) { c.Standards = append(c.Standards, ids...) }
}

// citedRule is what a citation is judged against.
type citedRule struct {
	id             string
	realm          string // the RealmID of the source that holds the rule
	entity         string // the ID of the entity that holds the rule
	state          string
	successor      string // the rule that replaces this one, if any
	successorState string
	cited          bool // a checked text cites it, since the last ResetCoverage
}

// form is a Realm's rendered identifier shape, when it differs from the stored
// one. It matches only that Realm's EUIDs: shapes such as MAX_100 and 100-200
// are too common to report as unknown prefixes.
type form struct {
	re         *regexp.Regexp
	euidGroup  int
	numGroup   int
	knownEUIDs map[string]bool
}

// Checker judges the citations in text against a set of sources. CheckText
// records the rules each text cites, for Coverage, so a Checker is not safe for
// concurrent use.
type Checker struct {
	cfg     Config
	allowed map[string]bool
	ignored map[string]bool
	// standards holds the ids of the declared external standards.
	standards map[string]bool
	rules     map[string]*citedRule            // by rule ID; the first source wins
	realms    map[string]map[string]*citedRule // by realm ID, then rule ID
	euids     map[string]bool
	forms     []form
	bodies    []ruleBody
	seen      map[string]bool // normalized bodies already in bodies
	// local holds, by entity ID, the rules of that entity and of its
	// sub-entities in the local sources; localRules holds them all, in source
	// order with each parent before its sub-entities.
	local      map[string][]*citedRule
	localRules []*citedRule
}

// ruleBody is a rule's normalized body. Rules that share a body are one entry,
// under the first rule found.
type ruleBody struct {
	id    string
	words string
}

// New creates a Checker for the given sources, in priority order. It returns an
// error for a state outside the rule lifecycle, allowed or held by a source
// rule, and for an invalid rule_identifier_format.
func New(sources []Source, opts ...Option) (*Checker, error) {
	c := &Checker{
		allowed:   make(map[string]bool),
		ignored:   make(map[string]bool),
		standards: make(map[string]bool),
		rules:     make(map[string]*citedRule),
		realms:    make(map[string]map[string]*citedRule),
		euids:     make(map[string]bool),
		seen:      make(map[string]bool),
		local:     make(map[string][]*citedRule),
	}
	for _, opt := range opts {
		opt(&c.cfg)
	}
	for _, s := range c.cfg.AllowedStates {
		if !entity.IsValidState(s) {
			return nil, fmt.Errorf("unknown rule state %q", s)
		}
		c.allowed[s] = true
	}
	for _, id := range c.cfg.Ignore {
		c.ignored[id] = true
	}
	for _, id := range c.cfg.Standards {
		c.standards[id] = true
	}

	var unmatched []*entity.Rule // superseders whose target is in another source
	for _, s := range sources {
		formatter, err := render.NewRuleIDFormatter(s.Format)
		if err != nil {
			return nil, fmt.Errorf("realm %q: %w", s.RealmID, err)
		}
		own := make(map[string]*citedRule)
		euids := make(map[string]bool)
		var replaced []*entity.Rule
		for _, ef := range s.Entities {
			if _, err := c.collect(ef, s.RealmID, s.Local, own, euids, &replaced); err != nil {
				return nil, fmt.Errorf("realm %q: %w", s.RealmID, err)
			}
		}
		for _, r := range replaced {
			if target := own[*r.Supersedes]; target != nil {
				target.recordSuccessor(r)
			} else {
				unmatched = append(unmatched, r)
			}
		}
		for id, r := range own {
			if _, dup := c.rules[id]; !dup {
				c.rules[id] = r
			}
		}
		for euid := range euids {
			c.euids[euid] = true
		}
		if _, dup := c.realms[s.RealmID]; s.RealmID != "" && !dup {
			c.realms[s.RealmID] = own
		}
		if f, ok := newForm(formatter, euids); ok {
			c.forms = append(c.forms, f)
		}
	}
	for _, r := range unmatched {
		if target := c.rules[*r.Supersedes]; target != nil {
			target.recordSuccessor(r)
		}
	}
	return c, nil
}

// collect adds the rules of ef and of its sub-entities to rules and euids, and
// appends every rule that supersedes another to replaced. realm is the source's
// Realm, and local whether the source is local, in which case each entity's
// rules and its sub-entities' are indexed for Coverage. It returns the rules of
// ef and of its sub-entities. A rule in an unknown state is an error: no
// citation of it could be judged.
func (c *Checker) collect(ef *entity.File, realm string, local bool, rules map[string]*citedRule, euids map[string]bool, replaced *[]*entity.Rule) ([]*citedRule, error) {
	if ef == nil {
		return nil, nil
	}
	euids[ef.Entity.ID] = true
	for _, ref := range ef.Entity.Standards {
		c.standards[ref.ID] = true
	}
	var tree []*citedRule
	for i := range ef.Rules {
		r := &ef.Rules[i]
		if !entity.IsValidState(r.State) {
			return nil, fmt.Errorf("rule %s has unknown state %q", r.ID, r.State)
		}
		cr := &citedRule{id: r.ID, realm: realm, entity: ef.Entity.ID, state: r.State}
		rules[r.ID] = cr
		tree = append(tree, cr)
		if c.citable(realm, r.ID) {
			c.addBody(r)
		}
		if r.Supersedes != nil {
			*replaced = append(*replaced, r)
		}
	}
	if local {
		c.localRules = append(c.localRules, tree...)
	}
	for i := range ef.SubEntities {
		sub, err := c.collect(&ef.SubEntities[i], realm, local, rules, euids, replaced)
		if err != nil {
			return nil, err
		}
		tree = append(tree, sub...)
	}
	if local {
		c.local[ef.Entity.ID] = append(c.local[ef.Entity.ID], tree...)
	}
	return tree, nil
}

// citable reports whether a citation can resolve to rule id of the source being
// collected, in realm: by its realm qualifier, unless an earlier source holds
// that Realm, or by the bare ID, unless an earlier source holds that ID.
func (c *Checker) citable(realm, id string) bool {
	if _, held := c.realms[realm]; realm != "" && !held {
		return true
	}
	_, held := c.rules[id]
	return !held
}

// addBody indexes the body of r for the copy check.
func (c *Checker) addBody(r *entity.Rule) {
	body := words(blank(r.Body))
	if len(body) < minCopyWords {
		return
	}
	joined := strings.Join(body, " ")
	if !c.seen[joined] {
		c.seen[joined] = true
		c.bodies = append(c.bodies, ruleBody{r.ID, joined})
	}
}

// blank removes the URLs and the markup of s, keeping its line breaks so that
// lines stay where they were.
func blank(s string) string {
	return markupRe.ReplaceAllStringFunc(urlRe.ReplaceAllString(s, " "), func(m string) string {
		return " " + strings.Repeat("\n", strings.Count(m, "\n"))
	})
}

// words returns the lowercased words of s, without punctuation.
func words(s string) []string {
	return strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
}

// successorRank orders the states of a superseder by how much they replace the
// rule. A Draft or Abandoned superseder has no rank: it replaces nothing yet.
var successorRank = map[string]int{
	entity.StatePublished:   1,
	entity.StateRetired:     2,
	entity.StateTerminated:  2,
	entity.StateImplemented: 3,
}

// recordSuccessor keeps r as the rule's successor if r outranks the current one.
func (c *citedRule) recordSuccessor(r *entity.Rule) {
	if successorRank[r.State] > successorRank[c.successorState] {
		c.successor = r.ID
		c.successorState = r.State
	}
}

// newForm returns the form of f, and false when f keeps the stored shape.
func newForm(f render.RuleIDFormatter, euids map[string]bool) (form, bool) {
	const euid, num = `([A-Za-z0-9]{3,18})`, `(\d{3})`
	split := f.IDSplitter
	if split == "" {
		split = "-"
	}
	if f.EUIDClosing {
		return form{regexp.MustCompile(`\b` + realmQualifier + num + split + euid + `\b`), 3, 2, euids}, true
	}
	if split != "-" {
		return form{regexp.MustCompile(`\b` + realmQualifier + euid + split + num + `\b`), 2, 3, euids}, true
	}
	return form{}, false
}

// site is the place a citation was found.
type site struct {
	path string
	line int
}

// add records d, a finding at s.
func (s site) add(res *result.Result, d result.Diagnostic) {
	d.Module = module
	d.Path = s.path
	d.Line = s.line
	res.Add(d)
}

// CheckText reports the citations in data that are unknown or no longer live,
// and the copies of a rule's body. path names the text in the diagnostics. It
// records each rule a citation resolves to, whatever its state, for Coverage.
func (c *Checker) CheckText(path string, data []byte) *result.Result {
	res := &result.Result{}
	lines := strings.Split(string(data), "\n")
	skipped := make([]bool, len(lines))
	exempt := false
	for i, line := range lines {
		marked := strings.Contains(line, ignoreMarker)
		skipped[i] = marked || exempt
		if !skipped[i] {
			c.checkLine(line, site{path, i + 1}, res)
		}
		exempt = marked
	}
	c.checkCopies(string(data), skipped, path, res)
	if c.cfg.Strict {
		for i := range res.Diagnostics {
			if res.Diagnostics[i].Severity == result.Warning {
				res.Diagnostics[i].Severity = result.Error
			}
		}
	}
	return res
}

// checkCopies reports each copy of a rule's body in data, whose lines are those
// of skipped. It compares normalized words, so a copy may differ in case and
// punctuation and may wrap across lines. A copy is exempt when the line it starts
// on is. The state of the rule doesn't matter: a copy goes stale in any state.
func (c *Checker) checkCopies(data string, skipped []bool, path string, res *result.Result) {
	var text strings.Builder
	var starts, wordLines []int
	text.WriteByte(' ')
	for i, line := range strings.Split(blank(data), "\n") {
		for _, w := range words(line) {
			starts = append(starts, text.Len())
			wordLines = append(wordLines, i)
			text.WriteString(w)
			text.WriteByte(' ')
		}
	}
	joined := text.String()
	for _, b := range c.bodies {
		if c.ignored[b.id] {
			continue
		}
		needle := " " + b.words + " "
		for from := 0; ; {
			at := strings.Index(joined[from:], needle)
			if at < 0 {
				break
			}
			at += from
			// The closing space opens the next match, so copies can abut.
			from = at + len(needle) - 1
			word, _ := slices.BinarySearch(starts, at+1)
			if line := wordLines[word]; !skipped[line] {
				site{path, line + 1}.add(res, result.Diagnostic{
					Code:     "RF007",
					Severity: result.Error,
					Message:  fmt.Sprintf("text copies the body of rule %s; cite its ID instead", b.id),
				})
			}
		}
	}
}

// checkLine judges each distinct citation on line.
func (c *Checker) checkLine(line string, at site, res *result.Result) {
	line = urlRe.ReplaceAllStringFunc(line, func(u string) string { return strings.Repeat(" ", len(u)) })
	seen := make(map[string]bool)
	cite := func(realm, euid, num string) {
		key := realm + ":" + euid + "-" + num
		if !seen[key] {
			seen[key] = true
			c.judge(realm, euid, num, at, res)
		}
	}
	storedCitations(line, cite)
	for _, f := range c.forms {
		for _, m := range f.re.FindAllStringSubmatchIndex(line, -1) {
			euid := line[m[2*f.euidGroup]:m[2*f.euidGroup+1]]
			if f.knownEUIDs[euid] && !embedded(line, m[0], m[1]) {
				cite(qualifier(line, m), euid, line[m[2*f.numGroup]:m[2*f.numGroup+1]])
			}
		}
	}
}

// storedCitations calls cite for each rule identifier in the stored form on
// line, whose URLs are already blanked, with its realm qualifier, EUID and
// number. A match inside a longer hyphenated token is skipped.
func storedCitations(line string, cite func(realm, euid, num string)) {
	for _, m := range citationRe.FindAllStringSubmatchIndex(line, -1) {
		if embedded(line, m[0], m[1]) {
			continue
		}
		cite(qualifier(line, m), line[m[4]:m[5]], line[m[6]:m[7]])
	}
}

// Citation is a rule identifier that a text cites in the stored form
// <EUID>-<NNN>, optionally qualified by a realm.
type Citation struct {
	// Realm is the realm qualifier, as in dev.steerspec.core:RUL-004; empty
	// for a bare identifier.
	Realm string
	// ID is the rule identifier, as in RUL-004.
	ID string
}

// InTree reports whether c can name a rule of a Realm tree whose Realms are
// realmIDs: bare, or qualified with one of its Realms. A qualified citation
// names the rule of the Realm it is qualified with (RUL-029), whatever the
// qualifier's shape, so see:RUL-004 names a Realm "see" and not the tree's
// RUL-004. A realm ID may have one component, such as core. depIDs, the
// Realms the tree's manifests depend on, no longer changes the answer, as a
// dependency is never one of realmIDs; it is kept for compatibility.
func (c Citation) InTree(realmIDs, _ map[string]bool) bool {
	return c.Realm == "" || realmIDs[c.Realm]
}

// maxRangeExpansion bounds the rules that the ranges of one text cite beyond
// their ends. A range past what is left of the bound cites only its ends. One
// range spans at most 999 rules, so a single range always expands in full.
const maxRangeExpansion = 1000

// textCitationRe finds a stored identifier, optionally qualified by a realm,
// with no boundary of its own: Citations checks RUL-029's boundaries in code,
// as Go's \b is ASCII-only and counts an underscore as a word character.
// Groups are those of citationRe.
var textCitationRe = regexp.MustCompile(realmQualifier + `([A-Za-z0-9]{3,18})-(\d{3})`)

// rangeJoinRe matches what joins the two ends of a range (RUL-030).
var rangeJoinRe = regexp.MustCompile(`^[ \t]+to[ \t]+$`)

// citationEnd is a citation found in a line, with its place, for reading
// ranges.
type citationEnd struct {
	cit        Citation
	euid       string
	num        int
	start, end int
}

// Citations returns the distinct citations in text, in the order they first
// appear, in the stored form (RUL-029): an identifier <EUID>-NNN, optionally
// qualified as <realm-id>:<EUID>-NNN, outside URLs, neither preceded by a
// letter, a digit, a colon or a dot nor followed by a letter or a digit, in
// any script. A hyphen or an underscore next to it is no letter or digit, so
// RUL-004 in foo-RUL-004 or RUL-004_bar is a citation.
// A qualified citation keeps its qualifier, whatever its shape. A range, two
// identifiers of one Entity with the same qualifier joined by "to" on one
// line, cites each rule from the first to the last (RUL-030); the rules
// between its ends come in ascending order, after the first end. A range
// whose ends name different Entities or qualifiers, or whose first end is the
// greater, cites only its ends, as does any range past maxRangeExpansion. It
// resolves none of the citations, and it doesn't read a Realm's rendered form
// or the ignore marker. CheckText still reads the stored form with its own,
// older grammar.
func Citations(text string) []Citation {
	var out []Citation
	seen := make(map[Citation]bool)
	add := func(c Citation) {
		if !seen[c] {
			seen[c] = true
			out = append(out, c)
		}
	}
	budget := maxRangeExpansion
	for _, orig := range strings.Split(text, "\n") {
		// Blanking keeps every offset, so the join of a range is read in orig:
		// a URL between two ends is no join.
		line := urlRe.ReplaceAllStringFunc(orig, func(u string) string { return strings.Repeat(" ", len(u)) })
		var prev *citationEnd
		for _, m := range textCitationRe.FindAllStringSubmatchIndex(line, -1) {
			if !citationStart(line, m[0]) || !citationEnds(line, m[1]) {
				prev = nil
				continue
			}
			euid, digits := line[m[4]:m[5]], line[m[6]:m[7]]
			num := 0
			for _, d := range digits {
				num = num*10 + int(d-'0')
			}
			cur := &citationEnd{Citation{Realm: qualifier(line, m), ID: euid + "-" + digits}, euid, num, m[0], m[1]}
			if prev != nil && inRange(orig, prev, cur) && cur.num-prev.num-1 <= budget {
				budget -= cur.num - prev.num - 1
				for n := prev.num + 1; n < cur.num; n++ {
					add(Citation{Realm: cur.cit.Realm, ID: fmt.Sprintf("%s-%03d", euid, n)})
				}
			}
			add(cur.cit)
			prev = cur
		}
	}
	return out
}

// citationStart reports whether a citation may start at line[start]: it is not
// preceded by a letter, a digit, a colon or a dot (RUL-029). A qualifier's tail,
// such as shop:RUL-004 in com.acme.shop:RUL-004, is no citation.
func citationStart(line string, start int) bool {
	if start == 0 {
		return true
	}
	r, _ := utf8.DecodeLastRuneInString(line[:start])
	return r != ':' && r != '.' && !unicode.IsLetter(r) && !unicode.IsDigit(r)
}

// citationEnds reports whether a citation may end at line[end]: it is not
// followed by a letter or a digit (RUL-029). A hyphen or an underscore may
// follow it.
func citationEnds(line string, end int) bool {
	if end == len(line) {
		return true
	}
	r, _ := utf8.DecodeRuneInString(line[end:])
	return !unicode.IsLetter(r) && !unicode.IsDigit(r)
}

// inRange reports whether first and last are the ends of a range that cites
// rules between them (RUL-030): joined by "to", of one Entity and one
// qualifier, and in ascending order with a rule between them.
func inRange(line string, first, last *citationEnd) bool {
	return rangeJoinRe.MatchString(line[first.end:last.start]) &&
		first.euid == last.euid && first.cit.Realm == last.cit.Realm && first.num < last.num
}

// qualifier returns the realm prefix of a match, if it has one.
func qualifier(line string, m []int) string {
	if m[2] < 0 {
		return ""
	}
	return line[m[2]:m[3]]
}

// embedded reports whether line[start:end] is part of a longer hyphenated token
// such as foo-RUL-004 or RUL-004-bar.
func embedded(line string, start, end int) bool {
	return (start > 0 && line[start-1] == '-') || (end < len(line) && line[end] == '-')
}

// judge reports what is wrong with one citation, if anything. A qualifier with
// no dot that names no Realm in scope is taken for a label in prose, such as
// see:RUL-004.
func (c *Checker) judge(realm, euid, num string, at site, res *result.Result) {
	id := euid + "-" + num
	if c.ignored[id] {
		return
	}
	var rule *citedRule
	rules, inScope := c.realms[realm]
	switch {
	case inScope:
		rule = rules[id]
	case c.standards[realm]:
		// The clause of a declared standard, such as mitre.cwe:CWE-787: its
		// qualifier is not a Realm and the clause is not a rule.
		return
	case strings.Contains(realm, "."):
		// Named a Realm that is not in scope: nothing can resolve.
	default:
		realm = ""
		rule = c.rules[id]
	}
	switch {
	case rule != nil:
		rule.cited = true
		if !c.allowed[rule.state] {
			rule.report(id, at, res)
		}
	case inScope || c.euids[euid] || reportableEUIDRe.MatchString(euid):
		at.add(res, result.Diagnostic{Code: "RF001", Severity: result.Error, Message: unknownMessage(id, realm, inScope)})
	}
}

// unknownMessage describes a citation that resolves to no rule.
func unknownMessage(id, realm string, inScope bool) string {
	switch {
	case realm == "":
		return fmt.Sprintf("cited rule %s was not found in the realm or its dependencies", id)
	case inScope:
		return fmt.Sprintf("cited rule %s was not found in realm %s", id, realm)
	default:
		return fmt.Sprintf("cited rule %s names realm %s, which is not a dependency", id, realm)
	}
}

// report adds the finding for a citation of the rule, if it is not live. The
// state comes first: a Retired rule usually has a superseder in force, and that
// must not turn every citation of it into an error.
func (c *citedRule) report(id string, at site, res *result.Result) {
	switch {
	case c.state == entity.StateAbandoned:
		at.add(res, result.Diagnostic{Code: "RF002", Severity: result.Error, Message: fmt.Sprintf("cited rule %s is Abandoned", id)})
	case c.state == entity.StateRetired || c.state == entity.StateTerminated:
		msg := fmt.Sprintf("cited rule %s is no longer in force (state %s)", id, c.state)
		if c.successor != "" {
			msg += fmt.Sprintf("; %s replaces it", c.successor)
		}
		at.add(res, result.Diagnostic{Code: "RF003", Severity: result.Warning, Message: msg})
	case c.successorState == entity.StatePublished:
		at.add(res, result.Diagnostic{Code: "RF005", Severity: result.Warning, Message: fmt.Sprintf("cited rule %s will be replaced by %s, which is Published", id, c.successor)})
	case c.successor != "":
		at.add(res, result.Diagnostic{Code: "RF004", Severity: result.Error, Message: fmt.Sprintf("cited rule %s is replaced by %s (state %s)", id, c.successor, c.successorState)})
	case c.state == entity.StateDraft:
		at.add(res, result.Diagnostic{Code: "RF006", Severity: result.Warning, Message: fmt.Sprintf("cited rule %s is still a Draft", id)})
	}
}

// coverageStates are the states Coverage checks when it is given none: the
// live ones.
var coverageStates = []string{entity.StateDraft, entity.StatePublished, entity.StateImplemented}

// Coverage reports RF008 for each rule that belongs to one of entities, a
// rule of a sub-entity counting toward its parent, is in one of states, and
// that no text checked since New or the last ResetCoverage cites. Empty
// states means D, P and I. Only the entities of local sources are in scope.
// It returns an error, and no result, when entities is empty or names an
// entity that no local source holds, or when a state is outside the rule
// lifecycle. Rules come in source order, each parent's before its
// sub-entities', and each once. A rule that no citation can resolve to,
// because an earlier source shadows it, is left out.
func (c *Checker) Coverage(entities, states []string) (*result.Result, error) {
	if len(entities) == 0 {
		return nil, fmt.Errorf("coverage names no entity")
	}
	if len(states) == 0 {
		states = coverageStates
	}
	want := make(map[string]bool, len(states))
	for _, s := range states {
		if !entity.IsValidState(s) {
			return nil, fmt.Errorf("unknown rule state %q", s)
		}
		want[s] = true
	}
	named := make(map[*citedRule]bool)
	for _, id := range entities {
		rules, ok := c.local[id]
		if !ok {
			return nil, fmt.Errorf("entity %q is not in the local realm", id)
		}
		for _, r := range rules {
			named[r] = true
		}
	}
	res := &result.Result{}
	for _, r := range c.localRules {
		if named[r] && want[r.state] && !r.cited && c.reachable(r) {
			res.Add(result.Diagnostic{
				Module:   module,
				Code:     "RF008",
				Severity: result.Error,
				Message:  fmt.Sprintf("%s (entity %s) is not cited in any file of this coverage set", r.id, r.entity),
			})
		}
	}
	return res, nil
}

// reachable reports whether a citation can resolve to r: by its bare ID or by
// its Realm's qualifier. A rule that an earlier source shadows for both cannot
// be cited.
func (c *Checker) reachable(r *citedRule) bool {
	if c.rules[r.id] == r {
		return true
	}
	return r.realm != "" && c.realms[r.realm][r.id] == r
}

// ResetCoverage forgets which rules the texts checked so far cite, so that the
// next Coverage covers only the texts checked after it.
func (c *Checker) ResetCoverage() {
	for _, r := range c.rules {
		r.cited = false
	}
	for _, rules := range c.realms {
		for _, r := range rules {
			r.cited = false
		}
	}
	for _, r := range c.localRules {
		r.cited = false
	}
}
