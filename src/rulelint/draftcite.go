package rulelint

import (
	"fmt"
	"path/filepath"

	"github.com/SteerSpec/strspc-manager/src/entity"
	"github.com/SteerSpec/strspc-manager/src/result"
	"github.com/SteerSpec/strspc-manager/src/rulerefs"
)

// citeScope is the Realm tree a lint run covers, for resolving a qualified
// citation: the IDs of its Realms and those its manifests depend on. It is
// empty for a directory with no manifest, where only bare citations and prose
// labels resolve.
type citeScope struct {
	realmIDs map[string]bool
	depIDs   map[string]bool
}

// treeScope returns the scope of the Realm tree rf heads in dir: its Realm,
// and each sub-realm it lists, whose ID is the parent's followed by a dot and
// the directory name (RLM-020), with the dependencies of all their manifests.
func treeScope(dir string, rf *entity.RealmFile) citeScope {
	sc := citeScope{realmIDs: map[string]bool{rf.Realm.ID: true}, depIDs: map[string]bool{}}
	addDeps := func(m *entity.RealmFile) {
		for _, d := range m.Dependencies {
			sc.depIDs[d.RealmID] = true
		}
	}
	addDeps(rf)
	for _, sub := range rf.SubRealms {
		if !isSubRealmName(sub) {
			continue // realm-lint reports it (RM008).
		}
		sc.realmIDs[rf.Realm.ID+"."+sub] = true
		if m, err := entity.LoadRealm(filepath.Join(dir, sub, "realm.json")); err == nil {
			addDeps(m)
		}
	}
	return sc
}

// checkDraftCitations runs RL046 (RULST-013) on ef and its sub-entities: the
// body of a Published or Implemented rule cites, in the stored form, a Draft
// rule of the Realm tree. A rule never returns to Draft and a body past Draft
// never changes (RUL-007), so the citer entered Published citing a Draft rule.
// Text in backticks is ignored, as are the rule's own ID and citations
// qualified with a Realm outside the tree, such as a dependency (RULST-013/02).
// states holds the rules of the tree by bare ID.
func checkDraftCitations(ef *entity.File, fpath string, states map[string]string, scope citeScope, res *result.Result) {
	for _, r := range ef.Rules {
		if r.State != entity.StatePublished && r.State != entity.StateImplemented {
			continue
		}
		reported := make(map[string]bool)
		for _, cit := range rulerefs.Citations(inlineCodeRe.ReplaceAllString(r.Body, " ")) {
			if cit.ID == r.ID || reported[cit.ID] || states[cit.ID] != entity.StateDraft || !cit.InTree(scope.realmIDs, scope.depIDs) {
				continue
			}
			reported[cit.ID] = true
			state := "Published"
			if r.State == entity.StateImplemented {
				state = "Implemented"
			}
			res.Add(result.Diagnostic{
				Module:   module,
				Code:     "RL046",
				Severity: result.Error,
				Message:  fmt.Sprintf("rule %s is %s and its body cites %s, a Draft rule of its Realm tree: publish %s (RULST-013)", r.ID, state, cit.ID, cit.ID),
				Path:     fpath,
			})
		}
	}
	for i := range ef.SubEntities {
		checkDraftCitations(&ef.SubEntities[i], fpath, states, scope, res)
	}
}

// checkDraftNoteCitations runs RL048 (NTE-045) on ef and its sub-entities: a
// note on a Published or Implemented rule cites, in the stored form, a Draft
// rule of the Realm tree. The condition is read on the result, so a note
// written on a Draft rule breaks it once its rule is Published while the cited
// rule stays Draft (NTE-045/02). A citation in backticks counts, as RUL-029
// sets no exemption for it; a citation qualified with a Realm outside the
// tree, such as a dependency, is left out. states holds the rules of the tree
// by bare ID. NTE-045 is Draft in the pinned core, so the finding is
// information and never fails a build, also under --strict.
func checkDraftNoteCitations(ef *entity.File, fpath string, states map[string]string, scope citeScope, res *result.Result) {
	for _, n := range ef.Notes {
		state := "Published"
		switch states[n.RuleRef] {
		case entity.StatePublished:
		case entity.StateImplemented:
			state = "Implemented"
		default:
			continue
		}
		reported := make(map[string]bool)
		for _, cit := range rulerefs.Citations(n.Content) {
			if reported[cit.ID] || states[cit.ID] != entity.StateDraft || !cit.InTree(scope.realmIDs, scope.depIDs) {
				continue
			}
			reported[cit.ID] = true
			res.Add(result.Diagnostic{
				Module:   module,
				Code:     "RL048",
				Severity: result.Info,
				Message:  fmt.Sprintf("note %s is on %s, a %s rule, and cites %s, a Draft rule of its Realm tree: publish %s (NTE-045)", n.ID, n.RuleRef, state, cit.ID, cit.ID),
				Path:     fpath,
			})
		}
	}
	for i := range ef.SubEntities {
		checkDraftNoteCitations(&ef.SubEntities[i], fpath, states, scope, res)
	}
}
