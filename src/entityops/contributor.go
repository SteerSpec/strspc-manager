package entityops

import (
	"fmt"
	"slices"

	"github.com/SteerSpec/strspc-manager/src/entity"
)

// CheckAddedBy returns an error unless addedBy may be written as the
// `added_by` of a new Rule or Note. It must be a contributor identifier such
// as `github:<login>` (CTRB-003); a GitHub @handle or an email address is
// rejected. When contributors is not empty, addedBy must name one of them
// (CTRB-005), as entity.FindContributor matches it. Pass the list
// entity.RealmContributors returns; AddRule, AddNote and SupersedeRule pass
// none and so check the format only.
func CheckAddedBy(addedBy string, contributors []entity.Contributor) error {
	if addedBy == "" {
		return fmt.Errorf("added_by must not be empty")
	}
	if _, _, err := entity.ParseContributorID(addedBy); err != nil {
		return fmt.Errorf("invalid added_by: %w", err)
	}
	if len(contributors) > 0 && entity.FindContributor(contributors, addedBy) == nil {
		return fmt.Errorf("added_by %q names none of the Realm's contributors (CTRB-005)", addedBy)
	}
	return nil
}

// KeptNote names an `override_ack` note that RewriteAddedByReport left as it
// was although its `added_by` is a key of the map: the note never changes once
// added (NTE-044), so it goes on naming the identifier AddedBy.
type KeptNote struct {
	// EntityID is the ID of the entity whose file holds the note.
	EntityID string
	// NoteID is the note's ID.
	NoteID string
	// AddedBy is the note's `added_by`, which stays as it is.
	AddedBy string
}

// AddedByRewrite is what RewriteAddedByReport did.
type AddedByRewrite struct {
	// Replaced is how many `added_by` values were replaced.
	Replaced int
	// Kept lists the `override_ack` notes left as they were, in file order,
	// each sub-entity's before its parent's.
	Kept []KeptNote
}

// RewriteAddedBy is RewriteAddedByReport returning only how many values it
// replaced.
func RewriteAddedBy(f *entity.File, m map[string]string) (int, error) {
	rw, err := RewriteAddedByReport(f, m)
	return rw.Replaced, err
}

// RewriteAddedByOptions holds the optional inputs of RewriteAddedByReportWith.
type RewriteAddedByOptions struct {
	// Contributors are the contributors the Realm declares (CTRB-004), as
	// entity.RealmContributors returns them for the tree as it is before the
	// rewrite, which is the base rule-diff reads them from. A change of `added_by` from one
	// contributor identifier to another must stay with one contributor
	// (CTRB-011), as entity.SameContributor decides against this list. Empty
	// means the Realm declares none, and only a change of case passes.
	Contributors []entity.Contributor
}

// RewriteAddedByReport is RewriteAddedByReportWith with no contributors: it
// rewrites a value that is not a contributor identifier, such as an @handle,
// to one, and refuses a change from one contributor identifier to another
// other than of case (CTRB-011).
func RewriteAddedByReport(f *entity.File, m map[string]string) (AddedByRewrite, error) {
	return RewriteAddedByReportWith(f, m, RewriteAddedByOptions{})
}

// RewriteAddedByReportWith replaces the `added_by` of every Rule and Note of f
// and of its sub-entities that is a key of m with its value, except that it
// leaves a Note of type `override_ack` as it is and lists it in Kept
// (NTE-044/01). Each value must be a contributor identifier (CTRB-001,
// CTRB-002). A key that is a contributor identifier too maps only to another
// identifier of the same contributor (CTRB-011): one GitHub login in another
// case, or one that an entry of opts.Contributors holding the same github_id
// names (CTRB-008), as rule-diff's RD037 checks it. To follow a rename, list
// the new login as an entry with the old one's github_id first. A key that is
// not an identifier, as a migration from @handles has, maps to any. Revisions
// stay as they are: `added_by` is not part of the body or content a revision
// counts. Every file whose subtree changed, f included, gets a patch bump and
// refreshed metadata, innermost first, as each hash covers its subtree; a
// file whose only matches are `override_ack` notes is left alone. Nothing is
// changed when m holds an invalid value or a refused change; on a later error,
// such as a version that does not parse, f may be partly changed and should
// be discarded. Only a key that a Rule or Note of f would change is checked
// against CTRB-011: one that matches nothing, or only `override_ack` notes,
// changes nothing.
func RewriteAddedByReportWith(f *entity.File, m map[string]string, opts RewriteAddedByOptions) (AddedByRewrite, error) {
	var rw AddedByRewrite
	if f == nil {
		return rw, fmt.Errorf("entity file is nil")
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		if k == "" {
			return rw, fmt.Errorf("cannot rewrite an empty added_by")
		}
		if _, _, err := entity.ParseContributorID(m[k]); err != nil {
			return rw, fmt.Errorf("rewriting %q: %w", k, err)
		}
	}
	rewritable := map[string]bool{}
	collectRewritable(f, rewritable)
	for _, k := range keys {
		if !rewritable[k] {
			continue
		}
		if err := checkSameContributor(k, m[k], opts.Contributors); err != nil {
			return rw, err
		}
	}
	err := rewriteAddedBy(f, m, &rw)
	return rw, err
}

// collectRewritable adds to out the `added_by` of every Rule and Note of f
// and of its sub-entities that a rewrite may change: all but those of
// `override_ack` notes, which it keeps (NTE-044/01).
func collectRewritable(f *entity.File, out map[string]bool) {
	for i := range f.SubEntities {
		collectRewritable(&f.SubEntities[i], out)
	}
	for _, r := range f.Rules {
		out[r.AddedBy] = true
	}
	for _, n := range f.Notes {
		if n.Type != entity.NoteTypeOverrideAck {
			out[n.AddedBy] = true
		}
	}
}

// checkSameContributor refuses a change of `added_by` from the contributor
// identifier from to another contributor's, or to one that contributors
// don't show to be the same contributor's (CTRB-011).
func checkSameContributor(from, to string, contributors []entity.Contributor) error {
	if from == to || !entity.IsContributorID(from) || entity.SameContributor(contributors, from, to) {
		return nil
	}
	why := "the Realm declares no contributors to show it"
	if len(contributors) > 0 {
		why = "no two entries of the Realm's contributors with one github_id name both"
	}
	return fmt.Errorf("cannot rewrite added_by %q to %q: it changes only to another identifier of the same contributor, and %s (CTRB-011)", from, to, why)
}

func rewriteAddedBy(f *entity.File, m map[string]string, rw *AddedByRewrite) error {
	before := rw.Replaced
	for i := range f.SubEntities {
		if err := rewriteAddedBy(&f.SubEntities[i], m, rw); err != nil {
			return err
		}
	}
	for i := range f.Rules {
		if to, ok := m[f.Rules[i].AddedBy]; ok && to != f.Rules[i].AddedBy {
			f.Rules[i].AddedBy = to
			rw.Replaced++
		}
	}
	for i := range f.Notes {
		n := &f.Notes[i]
		to, ok := m[n.AddedBy]
		if !ok || to == n.AddedBy {
			continue
		}
		if n.Type == entity.NoteTypeOverrideAck {
			rw.Kept = append(rw.Kept, KeptNote{EntityID: f.Entity.ID, NoteID: n.ID, AddedBy: n.AddedBy})
			continue
		}
		n.AddedBy = to
		rw.Replaced++
	}
	if rw.Replaced == before {
		return nil
	}
	v, err := BumpPatch(f.RuleSet.Version)
	if err != nil {
		return fmt.Errorf("bumping version of %s: %w", f.Entity.ID, err)
	}
	f.RuleSet.Version = v
	if err := UpdateMeta(f); err != nil {
		return fmt.Errorf("updating metadata of %s: %w", f.Entity.ID, err)
	}
	return nil
}
