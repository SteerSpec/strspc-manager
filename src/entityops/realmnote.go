package entityops

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/SteerSpec/strspc-manager/src/entity"
)

// maxRealmNoteNumber is the highest number the REALM/NNN form holds (NTE-030).
const maxRealmNoteNumber = 999

// realmNoteIDRe matches a Realm Note identifier, capturing its number.
var realmNoteIDRe = regexp.MustCompile(`^REALM/(\d{3})$`)

// AddRealmNote appends a Realm Note at revision 0 to rf and returns its ID,
// REALM/NNN with NNN one past the highest number already used (NTE-030). An
// exclusion has a ref whose <id> names a Standard Reference of rf with a realm
// (NTE-034); no other type may be given one, since a reference has a ref only
// when withdrawn from an exclusion (NTE-035). addedBy must pass CheckAddedBy
// against contributors: pass the list entity.RealmContributors returns for the
// manifest's directory, which for a sub-realm is its parent's (CTRB-006), not
// rf.Realm.Contributors.
//
// linked are the Standard Realms the caller could read, as
// entity.LoadStandardRealm returns them for the dependencies that the
// references of rf name. When the Realm an exclusion's Standard Reference
// names is among them, the <clause> of its ref must be in that Realm's whole
// clause list, whatever the reference's profile, matched exactly
// (STDREF-031). An exclusion whose Realm isn't among them, or whose clause
// list wasn't read, is not checked here; realm-lint checks it (RM035) once
// the list can be read.
//
// Only the first entry with the Realm's ID is read, as RM035 reads only the
// pin it resolves. When the tree pins that Realm more than once, put first
// the pin realm-lint resolves for the manifest's Realm: its parent's for a
// sub-realm, which inherits its parent's dependencies (RLM-014), else its
// own, else that of another Realm of the tree. A pin whose clause list
// couldn't be read is given as a StandardRealm with that ID and nil Clauses,
// so that a later pin isn't read in its place.
//
// The Realm's version is left as is, and so is its hash: the caller writes the
// manifest with MarshalRealmManifest, which recomputes it (RLMMNFST-014).
//
// Deprecated: Use AddRealmNoteAt, which resolves the pin itself, as RM035
// does, so the result doesn't depend on the order of linked.
func AddRealmNote(rf *entity.RealmFile, noteType, content, ref, addedBy string, contributors []entity.Contributor, linked ...*entity.StandardRealm) (string, error) {
	if rf == nil {
		return "", errors.New("realm file is nil")
	}
	if !entity.IsValidRealmNoteType(noteType) {
		return "", fmt.Errorf("invalid Realm Note type %q: must be one of %s", noteType, strings.Join(entity.RealmNoteTypes(), ", "))
	}
	if content == "" {
		return "", errors.New("note content must not be empty")
	}
	if noteType == entity.NoteTypeExclusion {
		if err := entity.CheckExclusionRef(ref, rf.Realm.Standards); err != nil {
			return "", fmt.Errorf("exclusion %w (NTE-034)", err)
		}
		id, clause, _ := strings.Cut(ref, ":")
		realmID := entity.FindStandard(rf.Realm.Standards, id).Realm
		for _, sr := range linked {
			if sr == nil || sr.ID != realmID {
				continue
			}
			if err := checkExcludedClause(sr, clause); err != nil {
				return "", err
			}
			break
		}
	} else if ref != "" {
		return "", fmt.Errorf("a ref is not allowed on a Realm Note of type %q: only an exclusion takes one (NTE-034, NTE-035)", noteType)
	}
	if err := CheckAddedBy(addedBy, contributors); err != nil {
		return "", err
	}
	num := nextRealmNoteNumber(rf.Notes)
	if num > maxRealmNoteNumber {
		return "", fmt.Errorf("cannot add Realm Note: maximum number of Realm Notes (%d) exceeded", maxRealmNoteNumber)
	}
	id := fmt.Sprintf("REALM/%03d", num)
	rf.Notes = append(rf.Notes, entity.RealmNote{
		ID:       id,
		Type:     noteType,
		Ref:      ref,
		Content:  content,
		AddedBy:  addedBy,
		AddedAt:  nowFunc().Format(dateFormat),
		Revision: 0,
	})
	return id, nil
}

// StandardRealmLoader reads the Standard Realm held by dep, a dependency that
// the manifest of r declares, as entity.LoadStandardRealm returns it. It
// returns nil when it can't read it, when dep isn't a Standard Realm, or when
// what it read fails either RM014 check: dep's `version` differs from the
// release tag of its `github://` `source`, or the manifest read declares
// another `realm.id` or `realm.version` than dep. realm-lint checks no clause
// against such a pin (RM035), so neither may AddRealmNoteAt. The caller
// reports why. A Standard Realm whose clause list couldn't be read is
// returned with nil Clauses, or as nil.
type StandardRealmLoader func(r entity.TreeRealm, dep entity.RealmDep) *entity.StandardRealm

// AddRealmNoteAt is AddRealmNote for the manifest rf of the Realm at dir,
// resolving the pin of the Standard Realm an exclusion's Standard Reference
// names as RM035 does, rather than from the order the caller passes pins in.
// The pin is the nearest declaration of that Realm in entity.DependencyScope
// of the Realm's tree, entity.RealmTree(dir, rf): its parent's for a
// sub-realm, which inherits its parent's dependencies (RLM-014), else its own,
// else that of another Realm of the tree. load is asked for that pin, and
// only for an exclusion whose ref entity.CheckExclusionRef accepts. When no
// Realm of the tree pins it (RM026), the Realm that pins it is a sub-realm
// that is a link (RM008, whose pins realm-lint doesn't fetch), load is nil or
// load returns nil, the clause isn't checked here; realm-lint checks it
// (RM035) once the list can be read.
//
// For a sub-realm that is the pin realm-lint resolves when run on the tree's
// root, which checks every Realm of the tree. Run on such a sub-realm alone,
// realm-lint fetches neither its parent's pins nor a sibling's, so it checks
// the clause against the sub-realm's own pin, or, when the sub-realm pins
// nothing of its own, not at all. A sub-realm that repeats a dependency its
// parent declares, which it MUST NOT (RLM-027) and RM032 reports, is judged
// against a different pin by each run. Then load is asked for the
// sub-realm's own pin too, and the clause must be in each list that can be
// read, so that neither run reports the exclusion. So is a sub-realm that is
// a link and pins the Realm itself: run alone, realm-lint fetches its pins.
//
// rf stands for the manifest at dir, which isn't read again, so a caller may
// pass the one it is changing. The other manifests of the tree are read from
// disk.
func AddRealmNoteAt(dir string, rf *entity.RealmFile, noteType, content, ref, addedBy string, contributors []entity.Contributor, load StandardRealmLoader) (string, error) {
	var linked []*entity.StandardRealm
	if rf != nil && load != nil && noteType == entity.NoteTypeExclusion && entity.CheckExclusionRef(ref, rf.Realm.Standards) == nil {
		id, clause, _ := strings.Cut(ref, ":")
		realmID := entity.FindStandard(rf.Realm.Standards, id).Realm
		tree, self := entity.RealmTree(dir, rf)
		r, dep, ok := entity.NearestDeclaration(entity.DependencyScope(tree, self), realmID)
		// realm-lint fetches no pin of a sub-realm that is a link (RM008).
		if ok && (r.Dir == tree[0].Dir || entity.IsSubRealmDir(r.Dir)) {
			if sr := load(r, dep); sr != nil {
				linked = append(linked, sr)
			}
		}
		// Run on a sub-realm alone, realm-lint reads the sub-realm's own pin
		// first, as it doesn't fetch the parent, and fetches it even when the
		// sub-realm is a link. When that pin wasn't read above, because the
		// sub-realm repeats its parent's (RLM-027) or is a link, the clause
		// must be in its list too for neither run to report it (RM035).
		if own, d, mine := entity.NearestDeclaration(tree[self:self+1], realmID); mine && self != 0 && (r.Dir != own.Dir || !entity.IsSubRealmDir(own.Dir)) {
			if sr := load(own, d); sr != nil && sr.ID == realmID {
				if err := checkExcludedClause(sr, clause); err != nil {
					return "", err
				}
			}
		}
	}
	return AddRealmNote(rf, noteType, content, ref, addedBy, contributors, linked...)
}

// checkExcludedClause reports whether clause, the <clause> of an exclusion's
// ref, is in the clause list of sr, the Standard Realm its Standard Reference
// names (STDREF-031). A list that wasn't read accepts any clause.
func checkExcludedClause(sr *entity.StandardRealm, clause string) error {
	if sr.Clauses != nil && !sr.HasClause(clause) {
		return fmt.Errorf("exclusion names clause %q, which is not in the clause list of %s, the clauses of its live rules, so it would exclude nothing (STDREF-031)", clause, sr.ID)
	}
	return nil
}

// UpdateRealmNote revises the content and/or type of a Realm Note in place and
// increments its revision once (NTE-008). An empty content or noteType keeps
// the current value; at least one of them must change. The only change of type
// is the withdrawal of an exclusion, which retypes it to reference and keeps
// its ref and content (NTE-035). A ref never changes, and a Realm Note is never
// removed (NTE-009). Like AddRealmNote, it leaves the version and hash to the
// caller.
func UpdateRealmNote(rf *entity.RealmFile, id, content, noteType string) error {
	n, err := findRealmNote(rf, id)
	if err != nil {
		return err
	}
	if content == "" {
		content = n.Content
	}
	if noteType == "" {
		// Keep the current type as is, even one outside the enum (RM002
		// reports that), so a content-only edit is never refused for it.
		noteType = n.Type
	} else if !entity.IsValidRealmNoteType(noteType) {
		return fmt.Errorf("invalid Realm Note type %q: must be one of %s", noteType, strings.Join(entity.RealmNoteTypes(), ", "))
	}
	if content == n.Content && noteType == n.Type {
		return fmt.Errorf("note %q unchanged: content and type are the same", id)
	}
	if noteType != n.Type {
		if n.Type != entity.NoteTypeExclusion || noteType != entity.NoteTypeReference {
			return fmt.Errorf("cannot retype Realm Note %q from %q to %q: the only change of type is withdrawing an exclusion to reference (NTE-035)", id, n.Type, noteType)
		}
		if content != n.Content {
			return fmt.Errorf("note %q: withdrawing an exclusion keeps its content (NTE-035)", id)
		}
	}
	n.Content = content
	n.Type = noteType
	n.Revision++
	return nil
}

// nextRealmNoteNumber returns one past the highest REALM/NNN number in notes.
func nextRealmNoteNumber(notes []entity.RealmNote) int {
	highest := 0
	for _, n := range notes {
		if m := realmNoteIDRe.FindStringSubmatch(n.ID); m != nil {
			num, _ := strconv.Atoi(m[1]) // Three digits always parse.
			highest = max(highest, num)
		}
	}
	return highest + 1
}

// findRealmNote returns a pointer to the Realm Note of rf with the given ID,
// or an error.
func findRealmNote(rf *entity.RealmFile, id string) (*entity.RealmNote, error) {
	if rf == nil {
		return nil, errors.New("realm file is nil")
	}
	for i := range rf.Notes {
		if rf.Notes[i].ID == id {
			return &rf.Notes[i], nil
		}
	}
	return nil, fmt.Errorf("note %q not found", id)
}
