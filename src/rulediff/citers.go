package rulediff

import (
	"fmt"
	"maps"
	"path"
	"slices"
	"strings"

	"github.com/SteerSpec/strspc-manager/src/entity"
	"github.com/SteerSpec/strspc-manager/src/result"
	"github.com/SteerSpec/strspc-manager/src/rulerefs"
)

// realmTree is one Realm tree of head (RLM-016, RLM-020): a top-level Realm
// and the sub-realms it lists, or the files below no manifest.
type realmTree struct {
	realmIDs map[string]bool // the IDs a citation may qualify with
	depIDs   map[string]bool // the realm IDs its manifests depend on
	files    []string        // entity files, in walk order
	notes    []string        // manifests, in walk order, for Realm Notes
}

// resolves reports whether cit can name a rule of the tree: bare, qualified
// with one of its Realms, or with a qualifier that has no dot and names
// neither one of them nor a dependency, which is a label in prose, such as
// see:RUL-004, as rule-refs reads it. A realm ID may have one component, such
// as core.
func (tr *realmTree) resolves(cit rulerefs.Citation) bool {
	switch {
	case cit.Realm == "" || tr.realmIDs[cit.Realm]:
		return true
	case tr.depIDs[cit.Realm]:
		return false
	}
	return !strings.Contains(cit.Realm, ".")
}

// citedRules is what one side of a tree holds, by rule and note ID.
type citedRules struct {
	rules      map[string]entity.Rule
	notes      map[string]entity.Note
	realmNotes map[string]entity.RealmNote // by manifest path and ID: IDs repeat across manifests
}

// compareCiters runs RD034: for each rule the change moved, by a body edit,
// a rule that comes to supersede it (a new rule, or a Draft that gains or retargets `supersedes`), or retirement or termination, it lists as Info each note,
// Realm Note and rule body of the same Realm tree that cites the rule in the
// stored form and that the change left as it was. A citation qualified with a
// Realm outside the tree, such as a dependency, is not resolved, nor a rule
// body's citation of its own rule. A dead citer,
// Abandoned, Retired or Terminated, is left out. Files that don't parse are
// left to RD000. With no base, nothing moved.
func (c *realmComparison) compareCiters(manifests, files []string) {
	if c.base == "" {
		return
	}
	for _, tr := range c.realmTrees(manifests, files) {
		base, head := c.collectCited(c.base, tr), c.collectCited(c.head, tr)
		moved := movedRules(base, head)
		if len(moved) == 0 {
			continue
		}
		report := func(citer, text, self, p string) {
			reported := map[string]bool{} // bare and qualified forms of one rule
			for _, cit := range rulerefs.Citations(text) {
				if !tr.resolves(cit) || reported[cit.ID] {
					continue
				}
				why, ok := moved[cit.ID]
				if !ok || cit.ID == self {
					continue
				}
				reported[cit.ID] = true
				c.res.Add(result.Diagnostic{
					Module:   module,
					Code:     "RD034",
					Severity: result.Info,
					Message:  fmt.Sprintf("%s cites %s, %s: check that it still reads right", citer, cit.ID, why),
					Path:     p,
				})
			}
		}
		for _, rel := range tr.notes {
			rf := c.manifestIn(c.head, rel)
			if rf == nil {
				continue
			}
			for _, n := range rf.Notes {
				if b, ok := base.realmNotes[rel+"\x00"+n.ID]; ok && b.Content == n.Content {
					report("Realm Note "+n.ID, n.Content, "", rel+"/notes/"+n.ID)
				}
			}
		}
		for _, rel := range tr.files {
			f := c.entityIn(c.head, rel)
			if f == nil {
				continue
			}
			walkEntities(f, rel, func(ef *entity.File, p string) {
				for _, r := range ef.Rules {
					if b, ok := base.rules[r.ID]; ok && b.Body == r.Body && !dead(r.State) {
						report("the body of rule "+r.ID, r.Body, r.ID, p+"/"+r.ID)
					}
				}
				for _, n := range ef.Notes {
					r, live := head.rules[n.RuleRef]
					if live {
						live = !dead(r.State)
					}
					if b, ok := base.notes[n.ID]; ok && b.Content == n.Content && live {
						report("note "+n.ID, n.Content, "", p+"/notes/"+n.ID)
					}
				}
			})
		}
	}
}

// movedRules describes, by rule ID, what the change did to each rule of the
// tree that it moved.
func movedRules(base, head citedRules) map[string]string {
	moved := map[string]string{}
	add := func(id, why string) {
		if was, ok := moved[id]; ok {
			moved[id] = was + " and " + strings.TrimPrefix(why, "whose ")
		} else {
			moved[id] = why
		}
	}
	for _, id := range slices.Sorted(maps.Keys(head.rules)) {
		h, b := head.rules[id], base.rules[id]
		if _, ok := base.rules[id]; !ok {
			continue
		}
		if b.Body != h.Body {
			add(id, fmt.Sprintf("whose body changed (r%d to r%d)", b.Revision, h.Revision))
		}
		if b.State != h.State && (h.State == entity.StateRetired || h.State == entity.StateTerminated) {
			add(id, "which is now "+stateNames[h.State])
		}
	}
	for _, id := range slices.Sorted(maps.Keys(head.rules)) {
		h := head.rules[id]
		if h.Supersedes == nil || h.State == entity.StateAbandoned {
			continue
		}
		if b, ok := base.rules[id]; ok && sameRef(b.Supersedes, h.Supersedes) {
			continue
		}
		if _, ok := base.rules[*h.Supersedes]; ok {
			add(*h.Supersedes, "which "+id+" supersedes")
		}
	}
	return moved
}

// realmTrees groups head's manifests and entity files by Realm tree. A
// manifest's Realm joins its parent's tree when the parent lists its directory
// in sub_realms and its ID is the parent's ID and that name (RLM-011), as
// entity.ParentRealm finds it, but read through readIn.
func (c *realmComparison) realmTrees(manifests, files []string) []*realmTree {
	byDir := map[string]*entity.RealmFile{}
	for _, rel := range manifests {
		if rf := c.manifestIn(c.head, rel); rf != nil {
			byDir[path.Dir(rel)] = rf
		}
	}
	// top returns the directory of the top-level manifest of dir's tree, and
	// false when no manifest is at or above dir.
	top := func(dir string) (string, bool) {
		for byDir[dir] == nil {
			if dir == "." {
				return "", false
			}
			dir = path.Dir(dir)
		}
		for dir != "." {
			parent := path.Dir(dir)
			pm, name := byDir[parent], path.Base(dir)
			if pm == nil || !slices.Contains(pm.SubRealms, name) || pm.Realm.ID+"."+name != byDir[dir].Realm.ID {
				break
			}
			dir = parent
		}
		return dir, true
	}
	trees := map[string]*realmTree{}
	var order []string
	get := func(key string) *realmTree {
		tr, ok := trees[key]
		if !ok {
			tr = &realmTree{realmIDs: map[string]bool{}, depIDs: map[string]bool{}}
			trees[key] = tr
			order = append(order, key)
		}
		return tr
	}
	for _, rel := range manifests {
		dir := path.Dir(rel)
		rf := byDir[dir]
		if rf == nil {
			continue
		}
		key, _ := top(dir)
		tr := get(key)
		tr.notes = append(tr.notes, rel)
		if rf.Realm.ID != "" {
			tr.realmIDs[rf.Realm.ID] = true
		}
		for _, d := range rf.Dependencies {
			tr.depIDs[d.RealmID] = true
		}
	}
	for _, rel := range files {
		key, ok := top(path.Dir(rel))
		if !ok {
			key = "" // The files below no manifest are one tree.
		}
		tr := get(key)
		tr.files = append(tr.files, rel)
	}
	out := make([]*realmTree, 0, len(order))
	for _, key := range order {
		out = append(out, trees[key])
	}
	return out
}

// collectCited reads the rules, notes and Realm Notes of tr below root. The
// first rule or note of an ID wins.
func (c *realmComparison) collectCited(root string, tr *realmTree) citedRules {
	out := citedRules{rules: map[string]entity.Rule{}, notes: map[string]entity.Note{}, realmNotes: map[string]entity.RealmNote{}}
	for _, rel := range tr.notes {
		if rf := c.manifestIn(root, rel); rf != nil {
			for _, n := range rf.Notes {
				if key := rel + "\x00" + n.ID; out.realmNotes[key].ID == "" {
					out.realmNotes[key] = n
				}
			}
		}
	}
	for _, rel := range tr.files {
		f := c.entityIn(root, rel)
		if f == nil {
			continue
		}
		walkEntities(f, rel, func(ef *entity.File, _ string) {
			for _, r := range ef.Rules {
				if _, dup := out.rules[r.ID]; !dup {
					out.rules[r.ID] = r
				}
			}
			for _, n := range ef.Notes {
				if _, dup := out.notes[n.ID]; !dup {
					out.notes[n.ID] = n
				}
			}
		})
	}
	return out
}

// entityIn decodes the entity file at rel below root, or returns nil.
func (c *realmComparison) entityIn(root, rel string) *entity.File {
	data, err := c.readIn(root, rel)
	if err != nil || data == nil {
		return nil
	}
	f, err := decodeEntity(data)
	if err != nil {
		return nil
	}
	return f
}

// walkEntities calls fn for f and each of its sub-entities, with the path of
// each as the other checks name it.
func walkEntities(f *entity.File, p string, fn func(*entity.File, string)) {
	fn(f, p)
	for i := range f.SubEntities {
		sub := &f.SubEntities[i]
		walkEntities(sub, p+" > "+sub.Entity.ID, fn)
	}
}

// dead reports whether a rule in state is Abandoned, Retired or Terminated.
func dead(state string) bool {
	switch state {
	case entity.StateAbandoned, entity.StateRetired, entity.StateTerminated:
		return true
	}
	return false
}

// stateNames spells out the states a moved rule can enter.
var stateNames = map[string]string{entity.StateRetired: "Retired", entity.StateTerminated: "Terminated"}
