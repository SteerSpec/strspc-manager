package rulelint

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/SteerSpec/strspc-manager/src/entity"
	"github.com/SteerSpec/strspc-manager/src/result"
)

// checkStandards runs RL028 on the entity's `standards` array, and RL029 and
// RL030 on its `standard` notes (STDREF-002 to STDREF-004, STDREF-008,
// STDREF-032, NTE-014, NTE-015). Whether a note's id is declared needs the manifests, so that is
// RL031, in LintRealm.
func checkStandards(ef *entity.File, res *result.Result, path string) {
	for _, err := range entity.ValidateStandardRefs(ef.Entity.Standards) {
		res.Add(result.Diagnostic{
			Module:   module,
			Code:     "RL028",
			Severity: result.Error,
			Message:  err.Error(),
			Path:     path,
		})
	}
	seen := make(map[string]bool)
	for _, n := range ef.Notes {
		if n.Type != entity.NoteTypeStandard {
			continue
		}
		if _, _, err := entity.ParseStandardNote(n.Content); err != nil {
			res.Add(result.Diagnostic{
				Module:   module,
				Code:     "RL029",
				Severity: result.Error,
				Message:  fmt.Sprintf("note %s: %s", n.ID, err),
				Path:     path,
			})
		}
		key := n.RuleRef + "\x00" + n.Content
		if seen[key] {
			res.Add(result.Diagnostic{
				Module:   module,
				Code:     "RL030",
				Severity: result.Error,
				Message:  fmt.Sprintf("note %s: rule %s already maps %q (NTE-015)", n.ID, n.RuleRef, n.Content),
				Path:     path,
			})
		}
		seen[key] = true
	}
}

// UnresolvedNote is a `standard` note whose id resolves to no declaration in the
// tree around its rule (NTE-016): an RL031 finding as data.
type UnresolvedNote struct {
	// Path is the entity file holding the note.
	Path string `json:"path"`
	// NoteID is the note's id.
	NoteID string `json:"note_id"`
	// StandardID is the standard id the note names.
	StandardID string `json:"standard_id"`
}

// CheckRealmStandards runs RL031 over a Realm and its sub-realms: the id of a
// `standard` note resolves in the tree of declarations around its rule
// (NTE-016). LintRealm calls it, and realm-lint when it lints entity files
// itself. A source with no manifest has no Realm to resolve against, so neither
// reaches it for one.
func CheckRealmStandards(dir string, rf *entity.RealmFile, res *result.Result) {
	for _, u := range UnresolvedStandardNotes(dir, rf) {
		res.Add(result.Diagnostic{
			Module:   module,
			Code:     "RL031",
			Severity: result.Error,
			Message:  fmt.Sprintf("note %s: standard %q is not declared by the entity, an entity containing it, the Realm or its parent (NTE-016)", u.NoteID, u.StandardID),
			Path:     u.Path,
		})
	}
}

// UnresolvedStandardNotes returns the `standard` notes of the Realm at dir and
// of its sub-realms whose id resolves to no declaration (NTE-016), in walk
// order. rf is used as given and dir/realm.json is not read again, so a caller
// can pass a manifest it has changed in memory. A sub-realm whose manifest can't
// be loaded is skipped: realm-lint reports it (RM009). A note whose content
// doesn't parse is left to RL029.
func UnresolvedStandardNotes(dir string, rf *entity.RealmFile) []UnresolvedNote {
	var out []UnresolvedNote
	WalkRealmStandards(dir, rf, func(path string, ef *entity.File, scopes [][]entity.StandardRef) {
		out = append(out, unresolvedNotes(ef, scopes, path)...)
	})
	return out
}

// WalkRealmStandards calls fn on each entity of the Realm at dir and of its
// sub-realms, sub-entities included, depth first in walk order, with the
// Standard References its `standard` notes resolve against (NTE-016): its
// own, those of the entities containing it, then those of its Realm and of
// that Realm's parent, nearest first, as entity.ResolveStandard takes them.
// path is the entity file holding the entity. rf is used as given and
// dir/realm.json is not read again. A sub_realms entry that isn't a directory
// directly inside dir, or whose manifest can't be loaded, is skipped:
// realm-lint reports it (RM008, RM009). A file that can't be read or parsed
// is skipped too, as the first pass of either linter reports it.
func WalkRealmStandards(dir string, rf *entity.RealmFile, fn func(path string, ef *entity.File, scopes [][]entity.StandardRef)) {
	var opts []entity.WalkOption
	if len(rf.SubRealms) > 0 {
		opts = append(opts, entity.WithExcludeDirs(rf.SubRealms))
	}
	walkDirStandards(dir, rootScopes(dir, rf), fn, opts...)
	for _, name := range rf.SubRealms {
		if !isSubRealmName(name) {
			continue // RM008.
		}
		subDir := filepath.Join(dir, name)
		sub, err := entity.LoadRealm(filepath.Join(subDir, "realm.json"))
		if err != nil {
			continue // RM009.
		}
		walkDirStandards(subDir, subRealmScopes(sub, rf), fn)
	}
}

// walkDirStandards calls fn on each entity of the entity files of one Realm
// directory. outer holds the Realm scopes.
func walkDirStandards(dir string, outer [][]entity.StandardRef, fn func(string, *entity.File, [][]entity.StandardRef), opts ...entity.WalkOption) {
	_ = entity.WalkEntityFiles(dir, func(fpath string, _ []byte, ef *entity.File, parseErr error) error {
		if parseErr == nil {
			walkEntityStandards(ef, outer, fpath, fn)
		}
		return nil
	}, opts...)
}

// walkEntityStandards calls fn on ef and its sub-entities, each with its own
// Standard References in front of outer. The entity an `inherits` names is
// not among them, so it passes on nothing (STDREF-009).
func walkEntityStandards(ef *entity.File, outer [][]entity.StandardRef, path string, fn func(string, *entity.File, [][]entity.StandardRef)) {
	scopes := append([][]entity.StandardRef{ef.Entity.Standards}, outer...)
	fn(path, ef, scopes)
	for i := range ef.SubEntities {
		walkEntityStandards(&ef.SubEntities[i], scopes, path, fn)
	}
}

// RealmStandardScopes returns the Realm declarations a `standard` note in the
// entity file at path resolves against after its entities (NTE-016), as
// UnresolvedStandardNotes uses them: the Realm at dir then its parent, or, for a
// file inside one of dir's sub-realms, that sub-realm then dir's Realm. Without
// a manifest at dir there are none. A sub_realms entry that isn't a directory
// directly inside dir names no sub-realm (RM008). When the sub-realm's manifest can't be
// loaded, dir's Realm alone is returned, so a removal guard still checks
// against it.
func RealmStandardScopes(dir, path string) [][]entity.StandardRef {
	rf, err := entity.LoadRealm(filepath.Join(dir, "realm.json"))
	if err != nil {
		return nil
	}
	if rel, err := filepath.Rel(dir, path); err == nil {
		if first, _, nested := strings.Cut(filepath.ToSlash(rel), "/"); nested && isSubRealmName(first) && slices.Contains(rf.SubRealms, first) {
			sub, err := entity.LoadRealm(filepath.Join(dir, first, "realm.json"))
			if err != nil {
				return [][]entity.StandardRef{rf.Realm.Standards}
			}
			return subRealmScopes(sub, rf)
		}
	}
	return rootScopes(dir, rf)
}

// rootScopes returns the declarations around the entities of the Realm rf at
// dir: rf, then the Realm whose manifest lists dir as a sub-realm, for a
// sub-realm linted on its own.
func rootScopes(dir string, rf *entity.RealmFile) [][]entity.StandardRef {
	var parent []entity.StandardRef
	if p := entity.ParentRealm(dir, rf.Realm.ID); p != nil {
		parent = p.Realm.Standards
	}
	return [][]entity.StandardRef{rf.Realm.Standards, parent}
}

// subRealmScopes returns the declarations around the entities of sub, a
// sub-realm of rf: sub, then rf.
func subRealmScopes(sub, rf *entity.RealmFile) [][]entity.StandardRef {
	return [][]entity.StandardRef{sub.Realm.Standards, rf.Realm.Standards}
}

// UnresolvedEntityNotes returns the `standard` notes of ef and its sub-entities
// whose id resolves to no declaration (NTE-016); path is copied into each
// result. outer holds the declarations around ef, nearest first: those of the
// entities containing it, then the Realm scopes RealmStandardScopes returns.
// The entity an `inherits` names is not among them, so it passes on nothing
// (STDREF-009). A note whose content doesn't parse is left to RL029.
func UnresolvedEntityNotes(ef *entity.File, outer [][]entity.StandardRef, path string) []UnresolvedNote {
	var out []UnresolvedNote
	walkEntityStandards(ef, outer, path, func(path string, e *entity.File, scopes [][]entity.StandardRef) {
		out = append(out, unresolvedNotes(e, scopes, path)...)
	})
	return out
}

// unresolvedNotes returns the `standard` notes of ef alone whose id resolves
// in none of scopes.
func unresolvedNotes(ef *entity.File, scopes [][]entity.StandardRef, path string) []UnresolvedNote {
	var out []UnresolvedNote
	for _, n := range ef.Notes {
		if n.Type != entity.NoteTypeStandard {
			continue
		}
		id, _, err := entity.ParseStandardNote(n.Content)
		if err != nil {
			continue // RL029.
		}
		if entity.ResolveStandard(id, scopes...) == nil {
			out = append(out, UnresolvedNote{Path: path, NoteID: n.ID, StandardID: id})
		}
	}
	return out
}
