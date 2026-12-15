package rulediff

import (
	"fmt"

	"github.com/SteerSpec/strspc-manager/src/entity"
	"github.com/SteerSpec/strspc-manager/src/result"
)

// WithContributors gives the contributors the Realm declares (CTRB-004), so
// the Differ runs RD023. Pass the list base holds, as entity.RealmContributors
// returns it for the base tree: a list read from head lets a change list its
// own author, or drop the list, and pass. CompareDir chooses the lists itself,
// from base by realm ID, and falls back to this one where no Realm holds a
// file or its Realm declares none. An empty list means the Realm declares
// none, and RD023 does not run. RD037 reads this list too unless
// WithAddedByContributors gives its own.
func WithContributors(list []entity.Contributor) Option {
	return func(c *Config) { c.Contributors = list }
}

// checkContributors runs RD023 for the rules and notes of head, and of its
// sub-entities, that base does not hold: the added_by of each must name one
// of the Realm's contributors (CTRB-005). base is nil for a new entity. An
// added_by that RD011 reports, or that is not a contributor identifier and so
// is left to rule-lint's RL032, is not checked again.
func checkContributors(base, head *entity.File, list []entity.Contributor, res *result.Result, path string) {
	if len(list) == 0 {
		return
	}
	oldRules := map[string]bool{}
	oldNotes := map[string]bool{}
	oldSubs := map[string]*entity.File{}
	if base != nil {
		for _, r := range base.Rules {
			oldRules[r.ID] = true
		}
		for _, n := range base.Notes {
			oldNotes[n.ID] = true
		}
		for i := range base.SubEntities {
			oldSubs[base.SubEntities[i].Entity.ID] = &base.SubEntities[i]
		}
	}
	for _, r := range head.Rules {
		if !oldRules[r.ID] {
			checkContributor("rule", r.AddedBy, list, res, path+"/"+r.ID)
		}
	}
	for _, n := range head.Notes {
		if !oldNotes[n.ID] {
			checkContributor("note", n.AddedBy, list, res, path+"/notes/"+n.ID)
		}
	}
	for i := range head.SubEntities {
		sub := &head.SubEntities[i]
		checkContributors(oldSubs[sub.Entity.ID], sub, list, res, path+" > "+sub.Entity.ID)
	}
}

func checkContributor(kind, addedBy string, list []entity.Contributor, res *result.Result, path string) {
	if len(list) == 0 || !entity.IsContributorID(addedBy) || entity.FindContributor(list, addedBy) != nil {
		return
	}
	res.Add(result.Diagnostic{
		Module:   module,
		Code:     "RD023",
		Severity: result.Error,
		Message:  fmt.Sprintf("new %s has added_by %q, which names none of the Realm's contributors (CTRB-005)", kind, addedBy),
		Path:     path,
	})
}

// checkAddedByChanges runs RD037 for the rules and notes that base and head,
// and their sub-entities matched by ID, both hold: an `added_by` changes only
// to another identifier of the same contributor (CTRB-011), as
// entity.SameContributor decides against list, the contributors the Realm
// declares in base. An `override_ack` note is RD033's, which refuses any
// change to it (NTE-044).
func checkAddedByChanges(base, head *entity.File, list []entity.Contributor, res *result.Result, path string) {
	oldRules := make(map[string]string, len(base.Rules))
	for _, r := range base.Rules {
		oldRules[r.ID] = r.AddedBy
	}
	oldNotes := make(map[string]entity.Note, len(base.Notes))
	for _, n := range base.Notes {
		oldNotes[n.ID] = n
	}
	oldSubs := make(map[string]*entity.File, len(base.SubEntities))
	for i := range base.SubEntities {
		oldSubs[base.SubEntities[i].Entity.ID] = &base.SubEntities[i]
	}
	for _, r := range head.Rules {
		if from, ok := oldRules[r.ID]; ok {
			checkAddedByChange("rule", from, r.AddedBy, list, res, path+"/"+r.ID)
		}
	}
	for _, n := range head.Notes {
		if b, ok := oldNotes[n.ID]; ok && b.Type != entity.NoteTypeOverrideAck {
			checkAddedByChange("note", b.AddedBy, n.AddedBy, list, res, path+"/notes/"+n.ID)
		}
	}
	for i := range head.SubEntities {
		sub := &head.SubEntities[i]
		if b := oldSubs[sub.Entity.ID]; b != nil {
			checkAddedByChanges(b, sub, list, res, path+" > "+sub.Entity.ID)
		}
	}
}

// checkAddedByChange runs RD037 for one rule, note or Realm Note whose
// `added_by` was from in base and is to in head. A from that is not a
// contributor identifier, left to rule-lint's RL032, changes only to a
// contributor identifier, as a repair does.
func checkAddedByChange(kind, from, to string, list []entity.Contributor, res *result.Result, path string) {
	if from == to {
		return
	}
	var msg string
	switch {
	case !entity.IsContributorID(from):
		if entity.IsContributorID(to) {
			return
		}
		msg = fmt.Sprintf("%s added_by changed from %q to %q: a value that is not a contributor identifier changes only to one (CTRB-003, CTRB-011)", kind, from, to)
	case entity.SameContributor(list, from, to):
		return
	default:
		why := "the Realm declares no contributors to show it"
		if len(list) > 0 {
			why = "no two entries of the Realm's contributors with one github_id name both"
		}
		msg = fmt.Sprintf("%s added_by changed from %q to %q: it changes only to another identifier of the same contributor, and %s (CTRB-011)", kind, from, to, why)
	}
	res.Add(result.Diagnostic{
		Module:   module,
		Code:     "RD037",
		Severity: result.Error,
		Message:  msg,
		Path:     path,
	})
}
