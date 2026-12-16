package rulediff

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/SteerSpec/strspc-manager/src/entity"
	"github.com/SteerSpec/strspc-manager/src/result"
)

// ruleNumRe extracts the numeric suffix from a rule ID (e.g. "FOO-042" → "042").
var ruleNumRe = regexp.MustCompile(`-(\d{3})$`)

// checkRules runs RD001–RD006, RD010–RD016, RD018, RD021, RD022, RD024–RD027, RD032, RD033, RD036 and RD038 for one entity's rules and notes.
// RD017 (entity inherits) is run by checkInherits. standard reports that the
// entity is a Standard Realm's (see validateTransition).
func checkRules(base, head *entity.File, standard bool, res *result.Result, path string) {
	baseMap, baseNums := buildRuleIndex(base.Rules)
	headMap := buildRuleMap(head.Rules)

	// RD005: rule removal — rules must never be deleted.
	for _, id := range slices.Sorted(maps.Keys(baseMap)) {
		if _, ok := headMap[id]; !ok {
			res.Add(result.Diagnostic{
				Module:   module,
				Code:     "RD005",
				Severity: result.Error,
				Message:  "rule removed: transition to state A or T instead of deleting",
				Path:     path + "/" + id,
			})
		}
	}

	// Single pass: RD001-RD004, RD006, RD010-RD011 per rule.
	var newRuleNums []int
	for _, id := range slices.Sorted(maps.Keys(headMap)) {
		h := headMap[id]
		if b, exists := baseMap[id]; exists {
			checkExistingRule(b, h, headMap, standard, res, path+"/"+id)
		} else {
			checkNewRule(h, baseNums, res, path+"/"+id)
			if n := extractRuleNum(h.ID); n >= 0 {
				newRuleNums = append(newRuleNums, n)
			}
		}
	}

	// RD004: new rule numbers must be consecutive starting at max(base)+1.
	checkSequentialRuleNums(newRuleNums, maxRuleNum(baseNums)+1, res, path)

	// RD011–RD016: notes.
	checkNotes(base.Notes, head.Notes, res, path)

	// RD025: structured notes of rules that have left Draft.
	checkStructuredFreeze(base, head, res, path)

	// RD036: applies_to notes of rules leaving or out of Draft.
	checkAppliesToFreeze(base, head, res, path)

	// RD032: an override entering Published is acknowledged.
	checkOverrideAcks(baseMap, head, res, path)
}

// checkOverrideAcks runs RD032: a rule that declares `overrides` and moves from
// Draft to Published holds an `override_ack` note whose content is its current
// revision (RUL-022). An override can name only a Published or Implemented
// inherited rule (RUL-009; realm-resolve reports any other as RR015, RR016, RR027 or RR028),
// so every override needs one.
func checkOverrideAcks(baseMap map[string]entity.Rule, head *entity.File, res *result.Result, path string) {
	for _, h := range head.Rules {
		b, existed := baseMap[h.ID]
		if !existed || b.State != entity.StateDraft || h.State != entity.StatePublished || h.Overrides == nil || *h.Overrides == "" {
			continue
		}
		if entity.HasOverrideAck(head.Notes, h.ID, h.Revision) {
			continue
		}
		res.Add(result.Diagnostic{
			Module:   module,
			Code:     "RD032",
			Severity: result.Error,
			Message: fmt.Sprintf("rule %s overrides %s and entered Published without an override_ack note acknowledging revision %d (RUL-022)",
				h.ID, *h.Overrides, h.Revision),
			Path: path + "/" + h.ID,
		})
	}
}

// checkExistingRule runs RD001, RD002, RD003, RD006 for a rule present in both versions.
func checkExistingRule(b, h entity.Rule, headMap map[string]entity.Rule, standard bool, res *result.Result, path string) {
	// RD001: an edit of a Draft rule moves its revision by exactly one, however
	// many of its body, `overrides`, `supersedes`, `clause` and `profiles` it
	// changes (RUL-027), so the revision counts its edits: an override_ack
	// names one (RUL-022).
	if edited := draftEdits(b, h); len(edited) > 0 && h.Revision != b.Revision+1 {
		res.Add(result.Diagnostic{
			Module:   module,
			Code:     "RD001",
			Severity: result.Error,
			Message:  fmt.Sprintf("draft %s edited but revision not incremented: expected %d, got %d (RUL-027)", strings.Join(edited, ", "), b.Revision+1, h.Revision),
			Path:     path,
		})
	}

	// RD001: the body and `overrides` don't change in the change in which the
	// rule leaves Draft (RUL-031). `supersedes`, `clause` and `profiles` are
	// RD024, RD026 and RD027's.
	if b.State == entity.StateDraft && h.Body != b.Body && h.State != entity.StateDraft {
		res.Add(result.Diagnostic{
			Module:   module,
			Code:     "RD001",
			Severity: result.Error,
			Message:  fmt.Sprintf("draft body edited but state changed to %q: body edits and state transitions must be separate (RUL-031)", h.State),
			Path:     path,
		})
	}
	if b.State == entity.StateDraft && !sameRef(b.Overrides, h.Overrides) && h.State != entity.StateDraft {
		res.Add(result.Diagnostic{
			Module:   module,
			Code:     "RD001",
			Severity: result.Error,
			Message:  fmt.Sprintf("draft overrides changed but state changed to %q: overrides edits and state transitions must be separate (RUL-031)", h.State),
			Path:     path,
		})
	}

	// RD002: body is immutable once a rule has left Draft.
	if b.State != entity.StateDraft && h.Body != b.Body {
		res.Add(result.Diagnostic{
			Module:   module,
			Code:     "RD002",
			Severity: result.Error,
			Message:  fmt.Sprintf("rule body is immutable in state %q: supersede the rule to change its body", b.State),
			Path:     path,
		})
	}

	// RD018: overrides is immutable once a rule has left Draft (RUL-007);
	// adding, removing or retargeting it would change which inherited rule
	// the entity enforces without a new rule.
	if b.State != entity.StateDraft && !sameRef(b.Overrides, h.Overrides) {
		res.Add(result.Diagnostic{
			Module:   module,
			Code:     "RD018",
			Severity: result.Error,
			Message:  fmt.Sprintf("rule overrides is immutable in state %q: changed from %s to %s; supersede the rule to change it", b.State, refString(b.Overrides), refString(h.Overrides)),
			Path:     path,
		})
	}

	// RD024: supersedes is immutable once a rule has left Draft (RUL-007);
	// adding, removing or retargeting it would rewrite which rule this one
	// replaces without a new rule. Nor does it change in the change in which
	// the rule leaves Draft (RUL-031), as for the body (RD001).
	if !sameRef(b.Supersedes, h.Supersedes) && (b.State != entity.StateDraft || h.State != entity.StateDraft) {
		msg := fmt.Sprintf("rule supersedes is immutable in state %q: changed from %s to %s; add a new rule to supersede a different one (RUL-007)", b.State, refString(b.Supersedes), refString(h.Supersedes))
		if b.State == entity.StateDraft {
			msg = fmt.Sprintf("rule supersedes changed from %s to %s with the move to state %q: edit it and change the state in separate changes (RUL-031)", refString(b.Supersedes), refString(h.Supersedes), h.State)
		}
		res.Add(result.Diagnostic{
			Module:   module,
			Code:     "RD024",
			Severity: result.Error,
			Message:  msg,
			Path:     path,
		})
	}

	// RD026 and RD027: clause and profiles are immutable once a rule has left
	// Draft (RUL-007), and don't change in the change in which it leaves
	// (RUL-031), as for the body (RD001).
	// That holds whatever its Realm's kind: a clause added later is what would
	// let a relabel pass as a transcription.
	frozen := b.State != entity.StateDraft || h.State != entity.StateDraft
	if frozen && h.Clause != b.Clause {
		msg := fmt.Sprintf("rule clause is immutable in state %q: changed from %q to %q; supersede the rule to change it (RUL-007)", b.State, b.Clause, h.Clause)
		if b.State == entity.StateDraft {
			msg = fmt.Sprintf("rule clause changed from %q to %q with the move to state %q: edit it and change the state in separate changes (RUL-031)", b.Clause, h.Clause, h.State)
		}
		res.Add(result.Diagnostic{
			Module:   module,
			Code:     "RD026",
			Severity: result.Error,
			Message:  msg,
			Path:     path,
		})
	}
	if frozen && !slices.Equal(b.Profiles, h.Profiles) {
		msg := fmt.Sprintf("rule profiles are immutable in state %q: changed from %q to %q; supersede the rule to change them (RUL-007)", b.State, b.Profiles, h.Profiles)
		if b.State == entity.StateDraft {
			msg = fmt.Sprintf("rule profiles changed from %q to %q with the move to state %q: edit them and change the state in separate changes (RUL-031)", b.Profiles, h.Profiles, h.State)
		}
		res.Add(result.Diagnostic{
			Module:   module,
			Code:     "RD027",
			Severity: result.Error,
			Message:  msg,
			Path:     path,
		})
	}

	// RD021: a rule's revision counts edits to the rule (RUL-027), so nothing
	// else may move it, a mapping to a standard above all (NTE-018).
	if h.Revision != b.Revision && h.Body == b.Body && !isDraftFieldEdit(b, h) {
		res.Add(result.Diagnostic{
			Module:   module,
			Code:     "RD021",
			Severity: result.Error,
			Message:  fmt.Sprintf("rule revision changed from %d to %d with no change to the rule (RUL-027)", b.Revision, h.Revision),
			Path:     path,
		})
	}

	// RD003: state transitions must follow the forward-only state machine. A
	// Published rule may also go to Terminated once a rule that supersedes it
	// is Published in head, in this change or an earlier one (RULST-012), or
	// at any time in a Standard Realm.
	if h.State != b.State {
		if err := validateTransition(b, h, headMap, standard); err != nil {
			res.Add(result.Diagnostic{
				Module:   module,
				Code:     "RD003",
				Severity: result.Error,
				Message:  "invalid state transition: " + err.Error(),
				Path:     path,
			})
		}
	}

	// RD006: when a superseding rule *transitions to* I, the superseded rule should be
	// R, or T if it went there from P without ever being in force (RULST-012). So a
	// successor can't reach I while the rule it supersedes is still P.
	// Scoped to the transition (b.State != I && h.State == I) to avoid false positives
	// in later PRs where the superseder is already I and unrelated changes are made.
	// Spec §7.2 allows retirement in a linked subsequent PR, so severity is Warning.
	if h.Supersedes != nil && b.State != entity.StateImplemented && h.State == entity.StateImplemented {
		supersededID := *h.Supersedes
		superseded, ok := headMap[supersededID]
		if !ok {
			res.Add(result.Diagnostic{
				Module:   module,
				Code:     "RD006",
				Severity: result.Warning,
				Message:  fmt.Sprintf("superseding rule reached I but superseded rule %q not found in file", supersededID),
				Path:     path,
			})
		} else if superseded.State != entity.StateRetired && superseded.State != entity.StateTerminated {
			res.Add(result.Diagnostic{
				Module:   module,
				Code:     "RD006",
				Severity: result.Warning,
				Message:  fmt.Sprintf("superseding rule reached I but superseded rule %q has state %q (expected R, or T for a rule that was Published, RULST-012; may be a linked follow-up PR)", supersededID, superseded.State),
				Path:     path,
			})
		}
	}
}

// validateTransition checks the move of rule b to h's state. The state machine
// covers every move but P→T, which RULST-012 allows only for a rule that a rule
// in head, of the same entity, supersedes and is Published or later. In a
// Standard Realm (standard) P→T needs no successor: its rules never become
// Implemented, so a Published rule could not end otherwise (GH #453 4.5).
func validateTransition(b, h entity.Rule, headMap map[string]entity.Rule, standard bool) error {
	if b.State == entity.StatePublished && h.State == entity.StateTerminated {
		if standard {
			return nil
		}
		return entity.ValidateSupersededTermination(h.ID, maps.Values(headMap))
	}
	return entity.ValidateTransition(b.State, h.State)
}

// draftEdits names the fields of the Draft rule b that h edits: its body,
// `overrides`, `supersedes`, `clause` and `profiles`. It is empty for a rule
// that has left Draft, which RD002, RD018, RD024, RD026 and RD027 cover.
func draftEdits(b, h entity.Rule) []string {
	if b.State != entity.StateDraft {
		return nil
	}
	var edited []string
	if h.Body != b.Body {
		edited = append(edited, "body")
	}
	if !sameRef(b.Overrides, h.Overrides) {
		edited = append(edited, "overrides")
	}
	if !sameRef(b.Supersedes, h.Supersedes) {
		edited = append(edited, "supersedes")
	}
	if h.Clause != b.Clause {
		edited = append(edited, "clause")
	}
	if !slices.Equal(b.Profiles, h.Profiles) {
		edited = append(edited, "profiles")
	}
	return edited
}

// isDraftFieldEdit reports whether h is one edit of the Draft rule b's
// `overrides`, `supersedes`, `clause` or `profiles`, the only edits besides the
// body that move a revision.
func isDraftFieldEdit(b, h entity.Rule) bool {
	changed := !sameRef(b.Overrides, h.Overrides) || !sameRef(b.Supersedes, h.Supersedes) ||
		h.Clause != b.Clause || !slices.Equal(b.Profiles, h.Profiles)
	return b.State == entity.StateDraft && h.State == entity.StateDraft && changed && h.Revision == b.Revision+1
}

// checkNewRule runs RD004, RD010, RD011 for a rule that appears only in head.
func checkNewRule(h entity.Rule, baseNums map[int]bool, res *result.Result, path string) {
	checkNewRuleConstraints(h, res, path)

	// RD010: new rule numbers must not reuse any number from the base version.
	if num := extractRuleNum(h.ID); num >= 0 && baseNums[num] {
		res.Add(result.Diagnostic{
			Module:   module,
			Code:     "RD010",
			Severity: result.Error,
			Message:  fmt.Sprintf("rule number %03d was previously used and must not be reused", num),
			Path:     path,
		})
	}
}

// checkNewRuleConstraints runs RD004 and RD011 for any new rule (used by both
// checkNewRule and checkNewEntityTree).
func checkNewRuleConstraints(r entity.Rule, res *result.Result, path string) {
	if r.Revision != 0 {
		res.Add(result.Diagnostic{
			Module:   module,
			Code:     "RD004",
			Severity: result.Error,
			Message:  fmt.Sprintf("new rule must have revision 0, got %d", r.Revision),
			Path:     path,
		})
	}
	if r.State != entity.StateDraft {
		res.Add(result.Diagnostic{
			Module:   module,
			Code:     "RD004",
			Severity: result.Error,
			Message:  fmt.Sprintf("new rule must have state D, got %q", r.State),
			Path:     path,
		})
	}
	checkAddedBy("rule", r.AddedBy, res, path)
}

// checkAddedBy runs RD011 for the added_by of a new rule or note. Its format is
// rule-lint's RL032 (RD019 is retired).
func checkAddedBy(kind, addedBy string, res *result.Result, path string) {
	if strings.TrimSpace(addedBy) == "" {
		res.Add(result.Diagnostic{
			Module:   module,
			Code:     "RD011",
			Severity: result.Error,
			Message:  fmt.Sprintf("new %s missing added_by", kind),
			Path:     path,
		})
	}
}

// checkNotes runs RD011–RD016, RD033 and RD038 for the notes of one entity:
// notes are never removed (NTE-009), append-only notes never change (NTE-010),
// an `override_ack` note never changes in any field (NTE-044), every other
// change to a note's content or type increments its revision by one, which
// starts at 0 (NTE-008), and a note added or changed in content or type holds
// at most 800 code points unless it is `structured` (NTE-050).
func checkNotes(baseNotes, headNotes []entity.Note, res *result.Result, path string) {
	headByID := make(map[string]entity.Note, len(headNotes))
	for _, n := range headNotes {
		headByID[n.ID] = n
	}

	for _, b := range baseNotes {
		notePath := path + "/notes/" + b.ID
		h, ok := headByID[b.ID]
		appendOnly := entity.IsAppendOnlyNoteType(b.Type)

		switch {
		case appendOnly && (!ok || h.Type != b.Type):
			// RD012: append-only notes must not be removed or retyped.
			res.Add(result.Diagnostic{
				Module:   module,
				Code:     "RD012",
				Severity: result.Error,
				Message:  fmt.Sprintf("append-only note %q (type %q) was removed or retyped", b.ID, b.Type),
				Path:     notePath,
			})
			if ok {
				checkStandardRetype(b, h, res, notePath)
			}
		case !ok:
			// RD014: no note is ever removed; append-only removal is RD012.
			res.Add(result.Diagnostic{
				Module:   module,
				Code:     "RD014",
				Severity: result.Error,
				Message:  fmt.Sprintf("note %q (type %q) removed: revise it in place instead of deleting", b.ID, b.Type),
				Path:     notePath,
			})
		case b.Type == entity.NoteTypeOverrideAck && h != b:
			// RD033: an override_ack note never changes in any field (NTE-044).
			res.Add(result.Diagnostic{
				Module:   module,
				Code:     "RD033",
				Severity: result.Error,
				Message: fmt.Sprintf("override_ack note %q changed (%s): it never changes once added, so add a new one instead (NTE-044)",
					b.ID, strings.Join(changedNoteFields(b, h), ", ")),
				Path: notePath,
			})
		case appendOnly && h.Content != b.Content:
			// RD016: append-only notes are immutable once added.
			res.Add(result.Diagnostic{
				Module:   module,
				Code:     "RD016",
				Severity: result.Error,
				Message:  fmt.Sprintf("content of append-only note %q (type %q) changed: add a new note instead", b.ID, b.Type),
				Path:     notePath,
			})
		default:
			checkNoteRevision(b, h, res, notePath)
			checkStandardRetype(b, h, res, notePath)
		}
		// RD038 apart from the switch, whose earlier arms an append-only or
		// override_ack note takes.
		if ok && (h.Content != b.Content || h.Type != b.Type) {
			checkNoteLength("note", h.ID, h.Type, h.Content, res, notePath)
		}
	}

	baseNoteSet := make(map[string]bool, len(baseNotes))
	for _, n := range baseNotes {
		baseNoteSet[n.ID] = true
	}
	for _, n := range headNotes {
		if !baseNoteSet[n.ID] {
			checkNewNote(n, res, path+"/notes/"+n.ID)
		}
	}
}

// changedNoteFields names the fields other than id and type in which h
// differs from b.
func changedNoteFields(b, h entity.Note) []string {
	var out []string
	for _, f := range []struct {
		name    string
		changed bool
	}{
		{"content", h.Content != b.Content},
		{"rule_ref", h.RuleRef != b.RuleRef},
		{"added_by", h.AddedBy != b.AddedBy},
		{"added_at", h.AddedAt != b.AddedAt},
		{"revision", h.Revision != b.Revision},
	} {
		if f.changed {
			out = append(out, f.name)
		}
	}
	return out
}

// checkStandardRetype runs RD022: a `standard` note is retyped only to or from
// `reference` (NTE-017), and a withdrawal keeps its content (NTE-019).
func checkStandardRetype(b, h entity.Note, res *result.Result, path string) {
	if b.Type == h.Type || (b.Type != entity.NoteTypeStandard && h.Type != entity.NoteTypeStandard) {
		return
	}
	var msg string
	switch {
	case b.Type != entity.NoteTypeReference && h.Type != entity.NoteTypeReference:
		msg = fmt.Sprintf("note retyped from %q to %q: a `standard` note changes only to or from `reference`", b.Type, h.Type)
	case h.Type == entity.NoteTypeReference && h.Content != b.Content:
		msg = "withdrawing a mapping keeps the note's content"
	default:
		return
	}
	res.Add(result.Diagnostic{
		Module:   module,
		Code:     "RD022",
		Severity: result.Error,
		Message:  msg,
		Path:     path,
	})
}

// checkNoteRevision runs RD013 for a note present in both versions: a change
// to its content or type must increment its revision by exactly one, and its
// revision must not move without such a change.
func checkNoteRevision(b, h entity.Note, res *result.Result, path string) {
	changed := h.Content != b.Content || h.Type != b.Type
	var msg string
	switch {
	case changed && h.Revision != b.Revision+1:
		msg = fmt.Sprintf("note content or type changed but revision not incremented: expected %d, got %d", b.Revision+1, h.Revision)
	case !changed && h.Revision != b.Revision:
		msg = fmt.Sprintf("note revision changed from %d to %d without a content or type change", b.Revision, h.Revision)
	default:
		return
	}
	res.Add(result.Diagnostic{
		Module:   module,
		Code:     "RD013",
		Severity: result.Error,
		Message:  msg,
		Path:     path,
	})
}

// maxNoteCodePoints is the most Unicode code points a note other than
// `structured` holds after a change that adds it or changes its content or
// type (NTE-050).
const maxNoteCodePoints = 800

// checkNoteLength runs RD038 for a note, or Realm Note, that a change added or
// whose content or type it changed: one of a type other than `structured`
// holds at most maxNoteCodePoints code points (NTE-050). kind names it in the
// message.
func checkNoteLength(kind, id, typ, content string, res *result.Result, path string) {
	if typ == entity.NoteTypeStructured {
		return
	}
	n := utf8.RuneCountInString(content)
	if n <= maxNoteCodePoints {
		return
	}
	res.Add(result.Diagnostic{
		Module:   module,
		Code:     "RD038",
		Severity: result.Error,
		Message: fmt.Sprintf("%s %s (type %q) holds %d code points after this change, more than %d: shorten it (NTE-050)",
			kind, id, typ, n, maxNoteCodePoints),
		Path: path,
	})
}

// checkNewNote runs RD011, RD015 and RD038 for a note that appears only in head.
func checkNewNote(n entity.Note, res *result.Result, path string) {
	checkAddedBy("note", n.AddedBy, res, path)
	checkNoteLength("note", n.ID, n.Type, n.Content, res, path)
	if n.Revision != 0 {
		res.Add(result.Diagnostic{
			Module:   module,
			Code:     "RD015",
			Severity: result.Error,
			Message:  fmt.Sprintf("new note must have revision 0, got %d", n.Revision),
			Path:     path,
		})
	}
}

// checkVersion runs RD007: rule_set.version must be strictly higher.
func checkVersion(base, head *entity.File, res *result.Result, path string) {
	if !isNewerSemver(base.RuleSet.Version, head.RuleSet.Version) {
		res.Add(result.Diagnostic{
			Module:   module,
			Code:     "RD007",
			Severity: result.Error,
			Message:  fmt.Sprintf("rule_set.version must be a valid semver and strictly higher than %q, got %q", base.RuleSet.Version, head.RuleSet.Version),
			Path:     path + "/rule_set.version",
		})
	}
}

// checkContainedVersions runs RD007 and RD009 for each Entity that head
// contains, at any depth, whose Rule Set Hash differs from that of the Entity
// base holds at the same path of IDs (RSTVRS-005). The hash covers the
// Entities it contains (RSTHSH-003), so an edit raises each Entity above it,
// and an untouched sibling stays as it is. A new Entity has no base to
// compare. The file's own Entity is checked whenever the file changed, by
// checkVersion and checkTimestamp. When the hashes of either side can't be
// computed, nothing is compared here: RD008 reports a head that fails.
func checkContainedVersions(base, head *entity.File, baseData, headData []byte, res *result.Result, path string) {
	baseHashes, err := entity.ContainedHashes(baseData)
	if err != nil {
		return
	}
	headHashes, err := entity.ContainedHashes(headData)
	if err != nil {
		return
	}
	hashOf := func(hashes []entity.ContainedHash) map[string]string {
		m := make(map[string]string, len(hashes))
		for _, c := range hashes {
			key := strings.Join(c.Path, " > ")
			if _, dup := m[key]; !dup {
				m[key] = c.Computed
			}
		}
		return m
	}
	baseHash, headHash := hashOf(baseHashes), hashOf(headHashes)
	baseSubs := containedByPath(base)
	for _, sub := range containedByPathOrdered(head) {
		b, ok := baseSubs[sub.key]
		if !ok || baseHash[sub.key] == headHash[sub.key] {
			continue
		}
		subPath := path + " > " + sub.key
		checkVersion(b, sub.file, res, subPath)
		checkTimestamp(b, sub.file, res, subPath)
	}
}

// containedEntity is an Entity that a file contains and its path of IDs below
// the file's own Entity, joined with " > ".
type containedEntity struct {
	key  string
	file *entity.File
}

// containedByPathOrdered returns the Entities f contains, at any depth, depth
// first in file order, as entity.ContainedHashes lists them.
func containedByPathOrdered(f *entity.File) []containedEntity {
	var out []containedEntity
	var walk func(parent *entity.File, prefix string)
	walk = func(parent *entity.File, prefix string) {
		for i := range parent.SubEntities {
			sub := &parent.SubEntities[i]
			key := sub.Entity.ID
			if prefix != "" {
				key = prefix + " > " + key
			}
			out = append(out, containedEntity{key: key, file: sub})
			walk(sub, key)
		}
	}
	walk(f, "")
	return out
}

// containedByPath indexes the Entities f contains by their path of IDs; the
// first of two at the same path wins, as in checkContainedVersions.
func containedByPath(f *entity.File) map[string]*entity.File {
	m := map[string]*entity.File{}
	for _, c := range containedByPathOrdered(f) {
		if _, dup := m[c.key]; !dup {
			m[c.key] = c.file
		}
	}
	return m
}

// sameRef reports whether two optional rule references are equal.
func sameRef(a, b *string) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

// refString renders an optional rule reference for a diagnostic message.
func refString(r *string) string {
	if r == nil {
		return "none"
	}
	return strconv.Quote(*r)
}

// checkInherits runs RD017: once an entity has a rule beyond Draft, its
// `inherits` value may not change or be removed, since re-parenting changes
// the inherited rules its published rules were written against. Adding
// `inherits` where there was none only adds rules and is allowed. So is
// removing it once no rule is Published or Implemented: nothing relies on the
// parent, and a consumer may have to leave a parent narrowed to `private`.
// An allowed change goes on to checkInheritsVisibility.
func checkInherits(base, head *entity.File, res *result.Result, path string) {
	if base.Entity.Inherits == "" || head.Entity.Inherits == base.Entity.Inherits {
		checkInheritsVisibility(base, head, res, path)
		return
	}
	removed := head.Entity.Inherits == ""
	for _, r := range base.Rules {
		if r.State == entity.StateDraft {
			continue
		}
		if removed && r.State != entity.StatePublished && r.State != entity.StateImplemented {
			continue
		}
		msg := fmt.Sprintf("inherits changed from %q to %q", base.Entity.Inherits, head.Entity.Inherits)
		if removed {
			msg = fmt.Sprintf("inherits %q removed", base.Entity.Inherits)
		}
		res.Add(result.Diagnostic{
			Module:   module,
			Code:     "RD017",
			Severity: result.Error,
			Message:  msg + fmt.Sprintf(" while rule %s is in state %q: create a new entity instead", r.ID, r.State),
			Path:     path + "/entity.inherits",
		})
		return
	}
	checkInheritsVisibility(base, head, res, path)
}

// checkInheritsVisibility runs RD020 on an `inherits` change that RD017 allows,
// on an entity that declares no `visibility` on either side. Such an entity
// takes the narrower of its container's visibility and that of the entity it
// inherits (ENT-011), so the change can narrow it. rule-diff cannot resolve the
// chain to tell, so it is Info, like any other RD020. A declared container
// does not silence it, as the inherited entity can still be narrower. When
// either side declares one, the `visibility` change itself is reported.
func checkInheritsVisibility(base, head *entity.File, res *result.Result, path string) {
	from, to := base.Entity.Inherits, head.Entity.Inherits
	if from == to || base.Entity.Visibility != "" || head.Entity.Visibility != "" {
		return
	}
	var msg string
	switch {
	case from == "":
		msg = fmt.Sprintf("inherits %q added", to)
	case to == "":
		msg = fmt.Sprintf("inherits %q removed", from)
	default:
		msg = fmt.Sprintf("inherits changed from %q to %q", from, to)
	}
	res.Add(result.Diagnostic{
		Module:   module,
		Code:     "RD020",
		Severity: result.Info,
		Message:  msg + " on an entity that declares no `visibility`: its visibility, and that of its undeclared sub-entities, follows the inherited entity (ENT-011); a narrowing needs a MAJOR bump of realm.version",
		Path:     path + "/entity.inherits",
	})
}

// checkVisibility runs RD020 on any change to the `visibility` of an entity.
// Removing the key is an Error, because it also catches a tool that drops the
// field and so silently changes the entity's visibility to the default; the
// fix is to set `public` explicitly. Any other change is Info, so strict mode
// doesn't block it, and says which version bump it needs. baseContainer is the
// effective visibility in base of the entity containing this one, "" when it
// cannot be known here.
func checkVisibility(base, head *entity.File, baseContainer string, res *result.Result, path string) {
	from, to := base.Entity.Visibility, head.Entity.Visibility
	if from == to {
		return
	}
	path += "/entity.visibility"
	if to == "" {
		res.Add(result.Diagnostic{
			Module:   module,
			Code:     "RD020",
			Severity: result.Error,
			Message:  fmt.Sprintf("visibility `%s` removed: set `public` explicitly if the entity is meant to be public", from),
			Path:     path,
		})
		return
	}
	before, after := visibilityOf(&base.Entity, baseContainer), to
	msg := fmt.Sprintf("visibility changed from `%s` to `%s`", from, to)
	if from == "" {
		msg = fmt.Sprintf("visibility changed from absent to `%s`", to)
	}
	switch {
	case before == "":
		msg += ": the absent visibility came from an inherited entity, so the version bump depends on that entity's visibility"
	case entity.VisibilityWider(before, after):
		msg += ": narrowing needs a MAJOR bump of realm.version"
	case entity.VisibilityWider(after, before):
		msg += ": widening needs a MINOR bump of realm.version"
	}
	res.Add(result.Diagnostic{Module: module, Code: "RD020", Severity: result.Info, Message: msg, Path: path})
}

// visibilityOf returns the effective visibility of e on one side of the diff,
// given that of the entity containing it, or "" when it cannot be known here:
// an entity that declares none takes the narrower of its container's and that
// of the entity it inherits (ENT-011), and rule-diff does not resolve the
// chain. That one is left to realm-resolve.
func visibilityOf(e *entity.Entity, container string) string {
	switch {
	case e.Visibility != "":
		return e.Visibility
	case e.Inherits != "":
		return ""
	default:
		return container
	}
}

// checkTimestamp runs RD009: rule_set.timestamp must be updated, and a change
// that raises rule_set.version sets it to a later time (RSTVRS-007). The two
// are compared as instants, so an offset from UTC counts. When either is not
// an RFC 3339 time, only the update is checked: its format is RSTVRS-006's.
func checkTimestamp(base, head *entity.File, res *result.Result, path string) {
	from, to := base.RuleSet.Timestamp, head.RuleSet.Timestamp
	msg := "rule_set.timestamp must be updated"
	if to != from {
		if !isNewerSemver(base.RuleSet.Version, head.RuleSet.Version) {
			return
		}
		b, errB := time.Parse(time.RFC3339, from)
		h, errH := time.Parse(time.RFC3339, to)
		if errB != nil || errH != nil || h.After(b) {
			return
		}
		msg = fmt.Sprintf("rule_set.timestamp must be later than %q when rule_set.version rises, got %q (RSTVRS-007)", from, to)
	}
	res.Add(result.Diagnostic{
		Module:   module,
		Code:     "RD009",
		Severity: result.Error,
		Message:  msg,
		Path:     path + "/rule_set.timestamp",
	})
}

// checkHashBytes runs RD008: rule_set.hash must match the recomputed blake3
// hash, for the file's own Entity and for each contained Entity at any depth,
// each over its own JSON. A nil hash field is skipped: rule-lint's RL049
// reports it (RSTHSH-007).
func checkHashBytes(head *entity.File, headData []byte, res *result.Result, path string) {
	mismatch := func(computed, stored, hashPath string) {
		if computed == stored {
			return
		}
		res.Add(result.Diagnostic{
			Module:   module,
			Code:     "RD008",
			Severity: result.Error,
			Message:  fmt.Sprintf("rule_set.hash mismatch: computed %q, file has %q", computed, stored),
			Path:     hashPath,
		})
	}
	if head.RuleSet.Hash != nil {
		computed, err := entity.ComputeHash(headData)
		if err != nil {
			res.Add(result.Diagnostic{
				Module:   module,
				Code:     "RD008",
				Severity: result.Error,
				Message:  "failed to compute hash: " + err.Error(),
				Path:     path + "/rule_set.hash",
			})
			return
		}
		mismatch(computed, *head.RuleSet.Hash, path+"/rule_set.hash")
	}

	contained, err := entity.ContainedHashes(headData)
	if err != nil {
		res.Add(result.Diagnostic{
			Module:   module,
			Code:     "RD008",
			Severity: result.Error,
			Message:  "failed to compute the hashes of contained Entities: " + err.Error(),
			Path:     path,
		})
		return
	}
	for _, c := range contained {
		if c.Stored != nil {
			mismatch(c.Computed, *c.Stored, path+" > "+strings.Join(c.Path, " > ")+"/rule_set.hash")
		}
	}
}

// checkNewEntityTree validates all rules and notes in a new entity (no prior version).
// Used by DiffNew and for sub-entities added for the first time.
func checkNewEntityTree(head *entity.File, res *result.Result, path string) {
	var nums []int
	for _, r := range head.Rules {
		checkNewRuleConstraints(r, res, path+"/"+r.ID)
		if n := extractRuleNum(r.ID); n >= 0 {
			nums = append(nums, n)
		}
	}
	// RD004: rules in a new entity must start at 1 and be consecutive.
	checkSequentialRuleNums(nums, 1, res, path)

	for _, n := range head.Notes {
		checkNewNote(n, res, path+"/notes/"+n.ID)
	}
	for i := range head.SubEntities {
		sub := &head.SubEntities[i]
		checkNewEntityTree(sub, res, path+" > "+sub.Entity.ID)
	}
}

// buildRuleIndex returns both a map of rules by ID and a set of rule numbers
// in a single pass over the slice.
func buildRuleIndex(rules []entity.Rule) (map[string]entity.Rule, map[int]bool) {
	byID := make(map[string]entity.Rule, len(rules))
	nums := make(map[int]bool, len(rules))
	for _, r := range rules {
		byID[r.ID] = r
		if n := extractRuleNum(r.ID); n >= 0 {
			nums[n] = true
		}
	}
	return byID, nums
}

// buildRuleMap indexes rules by ID for O(1) lookup.
func buildRuleMap(rules []entity.Rule) map[string]entity.Rule {
	m := make(map[string]entity.Rule, len(rules))
	for _, r := range rules {
		m[r.ID] = r
	}
	return m
}

// extractRuleNum returns the numeric suffix of a rule ID (e.g. "FOO-042" → 42), or -1.
func extractRuleNum(id string) int {
	m := ruleNumRe.FindStringSubmatch(id)
	if len(m) < 2 {
		return -1
	}
	n, err := strconv.Atoi(m[1])
	if err != nil {
		return -1
	}
	return n
}

// maxRuleNum returns the highest number in the set, or 0 if empty.
func maxRuleNum(nums map[int]bool) int {
	max := 0
	for n := range nums {
		if n > max {
			max = n
		}
	}
	return max
}

// checkSequentialRuleNums emits RD004 if nums (sorted ascending) do not form
// a consecutive sequence starting at nextExpected. No-op if nums is empty.
func checkSequentialRuleNums(nums []int, nextExpected int, res *result.Result, path string) {
	if len(nums) == 0 {
		return
	}
	sort.Ints(nums)
	for i, n := range nums {
		if n != nextExpected+i {
			res.Add(result.Diagnostic{
				Module:   module,
				Code:     "RD004",
				Severity: result.Error,
				Message:  fmt.Sprintf("new rule number %03d is not sequential: expected %03d", n, nextExpected+i),
				Path:     path,
			})
		}
	}
}

// checkStructuredFreeze runs RD025: a `structured` note is not added, changed or
// retyped once its rule has left Draft (NTE-041). The rule's state in the base
// decides, so a note may be added in the change that publishes its rule. A
// removed note is RD014.
func checkStructuredFreeze(base, head *entity.File, res *result.Result, path string) {
	frozen := make(map[string]bool, len(base.Rules))
	for _, r := range base.Rules {
		if r.State != entity.StateDraft {
			frozen[r.ID] = true
		}
	}
	baseNotes := make(map[string]entity.Note, len(base.Notes))
	for _, n := range base.Notes {
		baseNotes[n.ID] = n
	}
	for _, h := range head.Notes {
		if !frozen[h.RuleRef] {
			continue
		}
		b, existed := baseNotes[h.ID]
		intoStructured := h.Type == entity.NoteTypeStructured && (!existed || b.Type != entity.NoteTypeStructured || b.Content != h.Content)
		outOfStructured := existed && b.Type == entity.NoteTypeStructured && (h.Type != entity.NoteTypeStructured || b.Content != h.Content)
		if !intoStructured && !outOfStructured {
			continue
		}
		res.Add(result.Diagnostic{
			Module:   module,
			Code:     "RD025",
			Severity: result.Error,
			Message:  fmt.Sprintf("structured note %q of rule %s changed, added or retyped after the rule left Draft", h.ID, h.RuleRef),
			Path:     path + "/notes/" + h.ID,
		})
	}
}

// checkAppliesToFreeze runs RD036: the `applies_to` notes of a rule don't
// change in or after the change in which the rule leaves Draft (NTE-048). They
// change when one is added, when the content of one changes, and when a note
// is retyped to or from the type (NTE-048/03); moving one onto or off a rule
// adds it to or takes it from that rule. Unlike RD025, the change that moves
// the rule out of Draft is held to it too. A removed note is RD014.
func checkAppliesToFreeze(base, head *entity.File, res *result.Result, path string) {
	frozen := map[string]bool{}
	for _, rules := range [][]entity.Rule{base.Rules, head.Rules} {
		for _, r := range rules {
			if r.State != entity.StateDraft {
				frozen[r.ID] = true
			}
		}
	}
	baseNotes := make(map[string]entity.Note, len(base.Notes))
	for _, n := range base.Notes {
		baseNotes[n.ID] = n
	}
	for _, h := range head.Notes {
		b, existed := baseNotes[h.ID]
		if existed && b.Type == h.Type && b.Content == h.Content && b.RuleRef == h.RuleRef {
			continue
		}
		var rule, what string
		switch {
		case h.Type == entity.NoteTypeAppliesTo && frozen[h.RuleRef]:
			rule = h.RuleRef
			switch {
			case !existed:
				what = "added"
			case b.RuleRef != h.RuleRef:
				what = "moved onto it from " + b.RuleRef
			case b.Type != h.Type:
				what = fmt.Sprintf("retyped from %q", b.Type)
			default:
				what = "changed"
			}
		case existed && b.Type == entity.NoteTypeAppliesTo && frozen[b.RuleRef]:
			rule = b.RuleRef
			if b.RuleRef != h.RuleRef {
				what = "moved off it to " + h.RuleRef
			} else {
				what = fmt.Sprintf("retyped to %q", h.Type)
			}
		default:
			continue
		}
		res.Add(result.Diagnostic{
			Module:   module,
			Code:     "RD036",
			Severity: result.Error,
			Message: fmt.Sprintf("applies_to note %q of rule %s %s in or after the change in which the rule leaves Draft: its scope is final, so supersede the rule to change it (NTE-048)",
				h.ID, rule, what),
			Path: path + "/notes/" + h.ID,
		})
	}
}
