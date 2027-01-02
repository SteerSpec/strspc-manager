package realmresolve

import (
	"context"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/SteerSpec/strspc-manager/src/entity"
	"github.com/SteerSpec/strspc-manager/src/inherit"
	"github.com/SteerSpec/strspc-manager/src/internal/realmkind"
	"github.com/SteerSpec/strspc-manager/src/result"
)

// maxInheritHops is the longest inheritance chain allowed by ENT-008.
const maxInheritHops = 3

// Inheritance is the resolved inheritance chain of one entity of the
// resolved Realm or one of its sub-realms.
type Inheritance struct {
	// Entity is the inheriting entity. Its RealmID is the resolved Realm's
	// ID, also for entities of its sub-realms.
	Entity inherit.Hop
	// Ancestors lists the inherited entities, nearest first, each with the
	// ID of the Realm holding it.
	Ancestors []inherit.Hop
	// Path is the file holding the inheriting entity.
	Path string
}

// node is a Realm an inheritance hop can sit in, with what is needed to
// resolve that hop's `inherits` target.
type node struct {
	// realm is the Realm holding the hop's entity (for the resolved Realm
	// tree: the Realm itself or one of its sub-realms).
	realm *ResolvedRealm
	// ns is the namespace of the hop: the Realm tree's ID.
	ns string
	// subRealmIDs are the IDs of the sub-realms the tree's manifest
	// declares; a qualifier naming one of them stays in the namespace.
	subRealmIDs []string
	// entities indexes the EUIDs visible as short references: the whole
	// tree for the resolved Realm (RLM-013), the dependency's own directory
	// otherwise.
	entities map[string]*entity.File
	// deps holds the resolved effective dependencies by realm ID, or nil
	// for a dependency Realm, whose own dependencies load on demand.
	deps map[string]*ResolvedRealm
	// parent is the manifest of the Realm declaring this one as a sub-realm,
	// or nil.
	parent *entity.RealmFile
	// subManifests holds the manifests of a dependency's sub-realms by the
	// directory of each, for entities its flat index doesn't tell apart.
	subManifests map[string]*entity.RealmFile
	// kinds finds the kind of the Realm holding each entity; made on first use.
	// Unlike the manifests above, which fall back on the dependency's for
	// Standard References, it never falls back on a standard kind.
	kinds *realmkind.Finder
	// kindRoot is the top of the tree the node is in, which kinds reads from:
	// the resolved Realm's directory, also for its sub-realms, or a
	// dependency's. A sub-realm's own would hide its parent's manifest.
	kindRoot string
	// read is the resolver's reader, which kinds reads the manifests with.
	read entity.ReadFileFunc
	// known holds, by directory, the manifests of the tree the resolver
	// already has, which kinds takes instead of reading them again: the root
	// one is the manifest passed to Resolve.
	known map[string]*entity.RealmFile
}

// hop returns e as a hop of this node.
func (n *node) hop(e *entity.File) inherit.Hop {
	realm, parent := n.realm.Realm, n.parent
	var kind string
	if path, ok := n.realm.EUIDs[e.Entity.ID]; ok {
		if n.kinds == nil {
			n.kinds = realmkind.NewReading(n.kindRoot, n.read)
			for dir, rf := range n.known {
				n.kinds.Know(dir, rf)
			}
		}
		kind = n.kinds.KindOf(path)
		for dir, sub := range n.subManifests {
			if strings.HasPrefix(path, dir+string(filepath.Separator)) {
				realm, parent = sub, n.realm.Realm
				break
			}
		}
	}
	return inherit.Hop{
		RealmID: n.ns, RealmKind: kind, SubRealmIDs: n.subRealmIDs, Entity: e,
		Scopes: standardScopes(e, n.entities, realm, parent),
	}
}

// standardScopes returns the Standard References around e, nearest first: the
// entities holding it in `sub_entities`, realm, then parent (NTE-016). entities
// resolves `parent`. An `inherits` target is no part of them (STDREF-009).
func standardScopes(e *entity.File, entities map[string]*entity.File, realm, parent *entity.RealmFile) [][]entity.StandardRef {
	var scopes [][]entity.StandardRef
	seen := map[string]bool{e.Entity.ID: true}
	for cur := e; ; {
		next, ok := entities[cur.Entity.Parent]
		if cur.Entity.Parent == "" || !ok || seen[next.Entity.ID] || !holds(next, cur.Entity.ID) {
			break
		}
		seen[next.Entity.ID] = true
		scopes = append(scopes, next.Entity.Standards)
		cur = next
	}
	scopes = append(scopes, realm.Realm.Standards)
	if parent != nil {
		scopes = append(scopes, parent.Realm.Standards)
	}
	return scopes
}

// parentOf returns the manifest above rr in a tree rooted at root: root's for a
// sub-realm, or for root itself the one on disk when root is a sub-realm
// resolved alone, read with read.
func parentOf(rr, root *ResolvedRealm, read entity.ReadFileFunc) *entity.RealmFile {
	if rr != root {
		return root.Realm
	}
	return entity.ParentRealmUsing(root.Dir, root.Realm.Realm.ID, read)
}

// holds reports whether f holds the entity id in its `sub_entities`.
func holds(f *entity.File, id string) bool {
	return slices.ContainsFunc(f.SubEntities, func(s entity.File) bool { return s.Entity.ID == id })
}

// dependencySubManifests loads the manifests of the sub-realms dep declares, by
// directory, with read. A sub-realm that won't load is left out: its own
// validation reports that, and its entities then resolve against dep.
func dependencySubManifests(dep *ResolvedRealm, read entity.ReadFileFunc) map[string]*entity.RealmFile {
	out := make(map[string]*entity.RealmFile, len(dep.Realm.SubRealms))
	for _, name := range dep.Realm.SubRealms {
		if name == "." || !filepath.IsLocal(name) || strings.ContainsAny(name, `/\`) {
			continue
		}
		dir := filepath.Join(dep.Dir, name)
		if sub, err := entity.LoadRealmUsing(filepath.Join(dir, "realm.json"), read); err == nil {
			out[dir] = sub
		}
	}
	return out
}

// treeChains lists every entity of the root Realm and its sub-realms, with the
// chains of those in chains. Manifests it needs are read with read.
func treeChains(root *ResolvedRealm, subs []*ResolvedRealm, chains []*Inheritance, read entity.ReadFileFunc) []*Inheritance {
	entities, paths := treeEntities(root, subs)
	byID := make(map[string]*Inheritance, len(chains))
	for _, c := range chains {
		byID[c.Entity.Entity.Entity.ID] = c
	}
	rootSubs := subRealmIDs(root.Realm)
	known := treeManifests(root, subs)
	nodes := make(map[string]*node, len(entities))
	for _, rr := range append([]*ResolvedRealm{root}, subs...) {
		n := &node{realm: rr, ns: root.Realm.Realm.ID, subRealmIDs: rootSubs, entities: entities, parent: parentOf(rr, root, read), kindRoot: root.Dir, read: read, known: known}
		for id := range rr.Entities {
			nodes[id] = n
		}
	}
	out := make([]*Inheritance, 0, len(entities))
	for _, id := range sortedIDs(entities) {
		if c, ok := byID[id]; ok {
			out = append(out, c)
			continue
		}
		out = append(out, &Inheritance{Entity: nodes[id].hop(entities[id]), Path: paths[id]})
	}
	return out
}

// chainState carries one Resolve call's inheritance resolution: the
// Realms loaded on demand and the nodes built for them.
type chainState struct {
	r   *RealmResolver
	ctx context.Context
	res *result.Result
	// loaded caches dependency Realms by realm_id@version; a nil value
	// records a failed load so its diagnostics are reported once.
	loaded map[string]*ResolvedRealm
	nodes  map[*ResolvedRealm]*node
	// treeNode maps each EUID of the resolved Realm tree to the node of the
	// Realm or sub-realm that holds it.
	treeNode map[string]*node
	// superseded caches supersededRules by node.
	superseded map[*node]map[string]bool
	// holder maps each ancestor reached by walk to the node holding it.
	holder map[*entity.File]*node
}

// resolveInheritance resolves the inheritance chain of every entity of the
// root Realm and its sub-realms (RR013, RR014) and checks their overrides
// against the inherited rule sets (RR015, RR016, RR027 to RR029, RR031) and both against the
// visibility of the entities in the chain (RR022 to RR024), and each declared
// visibility against that of the containing entity where inheritance narrows
// it (RR026). Nothing is loaded
// when no entity uses inheritance.
func (r *RealmResolver) resolveInheritance(ctx context.Context, root *ResolvedRealm, subs []*ResolvedRealm, res *result.Result) []*Inheritance {
	entities, paths := treeEntities(root, subs)
	if !usesInheritance(entities) {
		return nil
	}
	s := r.newChainState(ctx, root, subs, entities, res)
	ids := sortedIDs(entities)

	var out []*Inheritance
	chains := make(map[string][]inherit.Hop)
	failed := make(map[string]bool)
	for _, id := range ids {
		if err := ctx.Err(); err != nil {
			res.Add(result.Diagnostic{Module: module, Code: "RR000", Severity: result.Error, Message: err.Error(), Path: root.Dir})
			return out
		}
		e := entities[id]
		if e.Entity.Inherits == "" {
			continue
		}
		ancestors, ok := s.walk(s.treeNode[id], e, paths[id])
		if !ok {
			failed[id] = true
			continue
		}
		chains[id] = ancestors
		out = append(out, &Inheritance{
			Entity:    s.treeNode[id].hop(e),
			Ancestors: ancestors,
			Path:      paths[id],
		})
	}

	for _, id := range ids {
		if failed[id] {
			continue
		}
		child := s.treeNode[id].hop(entities[id])
		checkOverrides(child, chains[id], paths[id], res)
		s.checkVisibility(s.treeNode[id], child, chains[id], paths[id])
	}
	for _, id := range ids {
		s.checkContainment(entities, entities[id], paths[id])
	}
	return out
}

// treeManifests returns the manifests of the root Realm and its sub-realms by
// directory.
func treeManifests(root *ResolvedRealm, subs []*ResolvedRealm) map[string]*entity.RealmFile {
	out := make(map[string]*entity.RealmFile, len(subs)+1)
	for _, rr := range append([]*ResolvedRealm{root}, subs...) {
		out[rr.Dir] = rr.Realm
	}
	return out
}

// treeEntities indexes the entities of the root Realm and its sub-realms by
// EUID, with the file holding each.
func treeEntities(root *ResolvedRealm, subs []*ResolvedRealm) (entities map[string]*entity.File, paths map[string]string) {
	entities = make(map[string]*entity.File)
	paths = make(map[string]string)
	for _, rr := range append([]*ResolvedRealm{root}, subs...) {
		for id, e := range rr.Entities {
			entities[id] = e
			paths[id] = rr.EUIDs[id]
		}
	}
	return entities, paths
}

// sortedIDs returns the keys of entities in order.
func sortedIDs(entities map[string]*entity.File) []string {
	ids := make([]string, 0, len(entities))
	for id := range entities {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

// newChainState builds the state and tree nodes for resolving references
// made by the entities of the root Realm and its sub-realms.
func (r *RealmResolver) newChainState(ctx context.Context, root *ResolvedRealm, subs []*ResolvedRealm, entities map[string]*entity.File, res *result.Result) *chainState {
	s := &chainState{
		r:          r,
		ctx:        ctx,
		res:        res,
		loaded:     make(map[string]*ResolvedRealm),
		nodes:      make(map[*ResolvedRealm]*node),
		treeNode:   make(map[string]*node),
		superseded: make(map[*node]map[string]bool),
		holder:     make(map[*entity.File]*node),
	}
	rootSubs := subRealmIDs(root.Realm)
	known := treeManifests(root, subs)
	for _, rr := range append([]*ResolvedRealm{root}, subs...) {
		n := &node{realm: rr, ns: root.Realm.Realm.ID, subRealmIDs: rootSubs, entities: entities, deps: make(map[string]*ResolvedRealm), kindRoot: root.Dir, read: r.cfg.ReadFile, known: known}
		n.parent = parentOf(rr, root, r.cfg.ReadFile)
		for _, d := range rr.Dependencies {
			n.deps[d.Realm.Realm.ID] = d
			s.loaded[d.Realm.Realm.ID+"@"+d.Realm.Realm.Version] = d
		}
		s.nodes[rr] = n
		for id := range rr.Entities {
			s.treeNode[id] = n
		}
	}
	// Declared dependencies that failed to resolve are cached as failed, so
	// a dependency Realm declaring the same realm_id@version does not load
	// it again and repeat its diagnostics.
	for _, rr := range append([]*ResolvedRealm{root}, subs...) {
		for _, decl := range rr.Realm.Dependencies {
			if _, ok := s.loaded[decl.RealmID+"@"+decl.Version]; !ok {
				s.loaded[decl.RealmID+"@"+decl.Version] = nil
			}
		}
	}
	return s
}

// subRealmIDs returns the IDs of the sub-realms rf declares.
func subRealmIDs(rf *entity.RealmFile) []string {
	ids := make([]string, 0, len(rf.SubRealms))
	for _, name := range rf.SubRealms {
		ids = append(ids, rf.Realm.ID+"."+name)
	}
	return ids
}

// supersededRules returns the IDs of the rules superseded across entities:
// named in `supersedes` by a Published, Implemented, Retired or Terminated
// rule (RUL-032). A Draft rule may still change or be abandoned, so its
// declaration supersedes nothing yet.
func supersededRules(entities map[string]*entity.File) map[string]bool {
	out := make(map[string]bool)
	for _, e := range entities {
		for _, r := range e.Rules {
			if r.Supersedes != nil && r.State != entity.StateDraft && r.State != entity.StateAbandoned {
				out[*r.Supersedes] = true
			}
		}
	}
	return out
}

// isLive reports whether r is a rule to cite: not Abandoned, Retired or
// Terminated, and not in superseded, which names a rule with a successor to
// cite instead. A superseded rule may still be in force: see outOfForce.
func isLive(r entity.Rule, superseded map[string]bool) bool {
	return !outOfForce(r.State) && !superseded[r.ID]
}

// usesInheritance reports whether any entity declares inherits or has a
// rule declaring overrides.
func usesInheritance(entities map[string]*entity.File) bool {
	for _, e := range entities {
		if e.Entity.Inherits != "" {
			return true
		}
		for _, r := range e.Rules {
			if r.Overrides != nil {
				return true
			}
		}
	}
	return false
}

// walk follows the inheritance chain of e, held by node start, and returns
// its ancestors nearest first. It reports RR013 for an unresolvable target
// and RR014 for a cycle or a chain longer than maxInheritHops.
func (s *chainState) walk(start *node, e *entity.File, path string) ([]inherit.Hop, bool) {
	chain := []string{start.ns + ":" + e.Entity.ID}
	seen := map[string]bool{chain[0]: true}
	var ancestors []inherit.Hop
	cur, curEnt := start, e
	for curEnt.Entity.Inherits != "" {
		if err := s.ctx.Err(); err != nil {
			s.res.Add(result.Diagnostic{Module: module, Code: "RR000", Severity: result.Error, Message: err.Error(), Path: path})
			return nil, false
		}
		if len(ancestors) == maxInheritHops {
			s.res.Add(result.Diagnostic{
				Module:   module,
				Code:     "RR014",
				Severity: result.Error,
				Message:  fmt.Sprintf("entity %s: inheritance chain %s → %s exceeds %d hops", e.Entity.ID, strings.Join(chain, " → "), curEnt.Entity.Inherits, maxInheritHops),
				Path:     path,
			})
			return nil, false
		}
		next, target, failure := s.lookup(cur, curEnt.Entity.Inherits)
		if target == nil {
			who := e.Entity.ID
			if curEnt != e {
				who = fmt.Sprintf("%s (through %s)", e.Entity.ID, chain[len(chain)-1])
			}
			s.res.Add(result.Diagnostic{
				Module:   module,
				Code:     "RR013",
				Severity: result.Error,
				Message:  fmt.Sprintf("entity %s: inherits %q cannot be resolved: %s", who, curEnt.Entity.Inherits, failure.reason),
				Path:     path,
			})
			return nil, false
		}
		key := next.ns + ":" + target.Entity.ID
		chain = append(chain, key)
		if seen[key] {
			s.res.Add(result.Diagnostic{
				Module:   module,
				Code:     "RR014",
				Severity: result.Error,
				Message:  fmt.Sprintf("entity %s: inheritance chain %s is cyclic", e.Entity.ID, strings.Join(chain, " → ")),
				Path:     path,
			})
			return nil, false
		}
		seen[key] = true
		ancestors = append(ancestors, next.hop(target))
		s.holder[target] = next
		cur, curEnt = next, target
	}
	return ancestors, true
}

// lookupFailure says why lookup found no entity.
type lookupFailure struct {
	kind   failureKind
	reason string
}

// failureKind classifies a failed lookup.
type failureKind int

const (
	// noEntity: the Realm is known but does not hold the entity.
	noEntity failureKind = iota
	// undeclaredRealm: the qualifier is neither n's namespace, a dependency
	// of n's Realm nor a declared sub-realm of one.
	undeclaredRealm
	// unresolvedDependency: the Realm is declared but failed to resolve, and
	// its diagnostics were already reported.
	unresolvedDependency
)

// lookup resolves a reference to an entity made by an entity held by n. A
// short EUID, or one qualified with n's Realm or a sub-realm its manifest
// declares, names an entity of n's own namespace; any other qualifier must
// be a dependency of n's Realm or a declared sub-realm of one, loaded on
// demand for dependency Realms. On failure it returns a nil entity and the
// reason.
func (s *chainState) lookup(n *node, ref string) (*node, *entity.File, lookupFailure) {
	realmID, euid, qualified := strings.Cut(ref, ":")
	if !qualified {
		euid = ref
		realmID = n.ns
	}
	if realmID == n.ns || slices.Contains(n.subRealmIDs, realmID) {
		if e, ok := n.entities[euid]; ok {
			return s.nodeOf(n, euid), e, lookupFailure{}
		}
		problem := fmt.Sprintf("no entity %s in realm %s", euid, n.ns)
		if !qualified {
			if dep := s.knownDepHolding(n, euid); dep != "" {
				problem += fmt.Sprintf("; it exists in dependency %s, so use the qualified form %s:%s", dep, dep, euid)
			}
		}
		return nil, nil, lookupFailure{noEntity, problem}
	}
	depID := realmID
	dep, declared := s.dependency(n, realmID)
	if !declared {
		dep, depID, declared = s.dependencySubRealm(n, realmID)
	}
	switch {
	case !declared:
		return nil, nil, lookupFailure{undeclaredRealm, fmt.Sprintf("realm %s is not a dependency of realm %s", realmID, n.realm.Realm.Realm.ID)}
	case dep == nil:
		return nil, nil, lookupFailure{unresolvedDependency, fmt.Sprintf("dependency %s of realm %s could not be resolved", depID, n.realm.Realm.Realm.ID)}
	}
	e, ok := dep.Entities[euid]
	if !ok {
		return nil, nil, lookupFailure{noEntity, fmt.Sprintf("no entity %s in realm %s", euid, realmID)}
	}
	return s.depNode(dep), e, lookupFailure{}
}

// nodeOf returns the node holding euid within n's namespace: for the
// resolved Realm tree, the Realm or sub-realm whose files declare it.
func (s *chainState) nodeOf(n *node, euid string) *node {
	if t, ok := s.treeNode[euid]; ok && n.deps != nil && n.ns == t.ns {
		return t
	}
	return n
}

// knownDepHolding names an already resolved dependency of n that holds
// euid, for the RR013 hint on a short cross-realm reference.
func (s *chainState) knownDepHolding(n *node, euid string) string {
	var ids []string
	if n.deps != nil {
		for id := range n.deps {
			ids = append(ids, id)
		}
	} else {
		for _, d := range n.realm.Realm.Dependencies {
			ids = append(ids, d.RealmID)
		}
	}
	sort.Strings(ids)
	for _, id := range ids {
		var dep *ResolvedRealm
		if n.deps != nil {
			dep = n.deps[id]
		} else {
			dep = s.loaded[id+"@"+depVersion(n.realm.Realm.Dependencies, id)]
		}
		if dep != nil {
			if _, ok := dep.Entities[euid]; ok {
				return id
			}
		}
	}
	return ""
}

// dependency returns the dependency realmID of n's Realm. declared is false
// when the Realm does not declare it. For a dependency Realm the Realm is
// resolved on first use, relative to its own directory and origin, and
// cached by realm_id@version; a nil Realm means it failed to resolve (its
// diagnostics were reported).
func (s *chainState) dependency(n *node, realmID string) (dep *ResolvedRealm, declared bool) {
	if n.deps != nil {
		d, ok := n.deps[realmID]
		if !ok {
			for _, decl := range n.realm.Realm.Dependencies {
				if decl.RealmID == realmID {
					return nil, true // declared but failed to resolve
				}
			}
		}
		return d, ok
	}
	for _, decl := range n.realm.Realm.Dependencies {
		if decl.RealmID != realmID {
			continue
		}
		key := decl.RealmID + "@" + decl.Version
		if d, ok := s.loaded[key]; ok {
			return d, true
		}
		sub := &RealmResolver{cfg: s.r.cfg}
		sub.cfg.Origin = n.realm.origin
		d := sub.resolveDep(s.ctx, decl, n.realm.Dir, n.realm.Dir, n.realm.root, s.res)
		s.loaded[key] = d
		return d, true
	}
	return nil, false
}

// dependencySubRealm returns the dependency of n's Realm whose manifest
// declares realmID as one of its sub-realms, and that dependency's ID:
// entities of a sub-realm are found in the dependency's directory, and a
// qualifier naming the sub-realm is a qualifier of that dependency. A
// declared dependency that failed to resolve, and whose ID prefixes
// realmID, is returned as nil with declared true, so the failure is
// reported rather than a missing dependency. declared is false when no
// dependency matches.
func (s *chainState) dependencySubRealm(n *node, realmID string) (dep *ResolvedRealm, depID string, declared bool) {
	decls := make([]string, 0, len(n.realm.Realm.Dependencies))
	for _, d := range n.realm.Realm.Dependencies {
		decls = append(decls, d.RealmID)
	}
	sort.Strings(decls)
	for _, id := range decls {
		if !strings.HasPrefix(realmID, id+".") {
			continue
		}
		d, ok := s.dependency(n, id)
		if ok && d == nil {
			return nil, id, true
		}
		if d != nil && slices.Contains(subRealmIDs(d.Realm), realmID) {
			return d, id, true
		}
	}
	return nil, "", false
}

// depNode returns the node of a dependency Realm, built on first use. Its
// entities are the dependency directory's, sub-realm directories included;
// those entities resolve their own references against the dependency's
// root dependencies, not a sub-realm's merged list.
func (s *chainState) depNode(dep *ResolvedRealm) *node {
	if n, ok := s.nodes[dep]; ok {
		return n
	}
	n := &node{
		realm: dep, ns: dep.Realm.Realm.ID, subRealmIDs: subRealmIDs(dep.Realm), entities: dep.Entities,
		parent: s.dependencyParent(dep), subManifests: dependencySubManifests(dep, s.r.cfg.ReadFile),
		kindRoot: dep.Dir, read: s.r.cfg.ReadFile,
	}
	n.known = map[string]*entity.RealmFile{dep.Dir: dep.Realm}
	maps.Copy(n.known, n.subManifests)
	s.nodes[dep] = n
	return n
}

// dependencyParent returns the manifest of the Realm that lists dep as a
// sub-realm (entity.ParentRealmUsing), read only when its directory is inside
// dep's root.
func (s *chainState) dependencyParent(dep *ResolvedRealm) *entity.RealmFile {
	if parent, err := realDir(filepath.Dir(dep.Dir)); err != nil || dep.root == "" || !within(dep.root, parent) {
		return nil
	}
	return entity.ParentRealmUsing(dep.Dir, dep.Realm.Realm.ID, s.r.cfg.ReadFile)
}

// depVersion returns the version deps declares for realmID.
func depVersion(deps []entity.RealmDep, realmID string) string {
	for _, d := range deps {
		if d.RealmID == realmID {
			return d.Version
		}
	}
	return ""
}

// checkOverrides checks every overriding rule of child that is not
// Abandoned, Retired or Terminated, a superseded one included (RUL-037),
// against the rule set it inherits from ancestors: RR029 when the target, in
// whatever state, itself declares `overrides` (RUL-026), on top of what
// follows; RR015 when the entity
// inherits nothing or the target is not a rule of an inherited entity, RR028
// when a Published or Implemented override names a target that is Draft in the
// chain (RUL-028), RR016 when the target exists in the chain but is not
// Published or Implemented otherwise, so the override has no effect, and RR027,
// for a Published or Implemented override only, when an ancestor's override
// already replaces the target, so it is not in the set the entity inherits
// (RUL-040). A bare target that is not a rule of the entity's Realm tree but
// names one of an ancestor outside it is RR031 instead of RR015: it must be
// qualified (RUL-043).
func checkOverrides(child inherit.Hop, ancestors []inherit.Hop, path string, res *result.Result) {
	var inherited []inherit.Rule
	var byID map[string]bool
	for _, r := range child.Entity.Rules {
		if r.Overrides == nil || outOfForce(r.State) {
			continue
		}
		if child.Entity.Entity.Inherits == "" {
			res.Add(result.Diagnostic{
				Module:   module,
				Code:     "RR015",
				Severity: result.Error,
				Message:  fmt.Sprintf("rule %s overrides %q but entity %s inherits nothing", r.ID, *r.Overrides, child.Entity.Entity.ID),
				Path:     path,
			})
			continue
		}
		if byID == nil {
			inherited = inherit.Inherited(ancestors)
			byID = make(map[string]bool, len(inherited))
			for _, ir := range inherited {
				byID[ir.QualifiedID()] = true
			}
		}
		target := inherit.Target(child, ancestors, *r.Overrides)
		if tr, owner, ok := ancestorRule(target, ancestors); ok && tr.Overrides != nil {
			// One layer of override only: the rule named must not be an
			// override itself, whatever its state (RUL-026).
			res.Add(result.Diagnostic{
				Module:   module,
				Code:     "RR029",
				Severity: result.Error,
				Message: fmt.Sprintf("rule %s overrides %q: %s in %s itself overrides %q, and an override cannot name a rule that declares `overrides` (RUL-026)",
					r.ID, *r.Overrides, target, owner, *tr.Overrides),
				Path: path,
			})
		}
		if byID[target] {
			continue
		}
		why, kind := explainMissing(target, ancestors, inherited)
		msg := fmt.Sprintf("rule %s overrides %q: %s", r.ID, *r.Overrides, why)
		inForce := r.State == entity.StatePublished || r.State == entity.StateImplemented
		switch {
		case kind == targetDraft && inForce:
			// A Draft rule is not inherited and may still change, so a
			// Published or Implemented rule must not override it (RUL-028).
			msg += ", and a Published or Implemented rule cannot override a Draft rule (RUL-028)"
			res.Add(result.Diagnostic{Module: module, Code: "RR028", Severity: result.Error, Message: msg, Path: path})
		case kind == targetDraft, kind == targetNotInForce:
			msg += ", so it is not inherited and the override has no effect"
			res.Add(result.Diagnostic{Module: module, Code: "RR016", Severity: result.Warning, Message: msg, Path: path})
		case kind == targetReplaced:
			// A Draft override replaces nothing yet and may still change, so
			// only a Published or Implemented one is reported (RUL-040).
			if inForce {
				res.Add(result.Diagnostic{Module: module, Code: "RR027", Severity: result.Warning, Message: msg, Path: path})
			}
		default:
			if q := outsideTree(*r.Overrides, ancestors); q != "" {
				// A bare target names a rule of the declaring entity's Realm
				// tree; one outside it must be qualified (RUL-043).
				res.Add(result.Diagnostic{
					Module:   module,
					Code:     "RR031",
					Severity: result.Error,
					Message: fmt.Sprintf("rule %s overrides %q: %s is outside the Realm tree of %s, so the target must be written %q (RUL-043)",
						r.ID, *r.Overrides, q, child.RealmID, q),
					Path: path,
				})
				continue
			}
			res.Add(result.Diagnostic{Module: module, Code: "RR015", Severity: result.Error, Message: msg, Path: path})
		}
	}
}

// outsideTree returns the qualified ID of a rule named ref in an ancestor,
// the nearest first, when ref is the bare `overrides` target of a rule and
// "" when ref is qualified or no ancestor holds it. It is called only when
// explainMissing found no rule of the inherited entities at ref as the
// declaring entity's tree reads it, a rule of an ancestor in that tree
// included (its hops carry the tree's namespace), so an ancestor holding ref
// is outside the tree, and the target must be qualified (RUL-043).
func outsideTree(ref string, ancestors []inherit.Hop) string {
	if strings.Contains(ref, ":") {
		return ""
	}
	for _, h := range ancestors {
		for _, r := range h.Entity.Rules {
			if r.ID == ref {
				return h.RealmID + ":" + ref
			}
		}
	}
	return ""
}

// ancestorRule returns the rule of ancestors whose qualified ID is target and the
// ID of the entity holding it.
func ancestorRule(target string, ancestors []inherit.Hop) (entity.Rule, string, bool) {
	for _, h := range ancestors {
		for _, r := range h.Entity.Rules {
			if h.RealmID+":"+r.ID == target {
				return r, h.Entity.Entity.ID, true
			}
		}
	}
	return entity.Rule{}, "", false
}

// missingTarget says why the target of an override is not in the inherited
// set.
type missingTarget int

const (
	// targetUnknown: no inherited entity holds the target (RR015).
	targetUnknown missingTarget = iota
	// targetDraft: the target is Draft (RR028 for a Published or Implemented
	// override, RR016 for a Draft one).
	targetDraft
	// targetNotInForce: the target is Abandoned, Retired or Terminated (RR016).
	targetNotInForce
	// targetReplaced: an ancestor's override replaces the target (RR027).
	targetReplaced
)

// explainMissing says why target, absent from the inherited set, is absent:
// it is Draft, or otherwise not Published or Implemented, an ancestor's
// override replaces it, which the message names in order, or it is not a rule
// of any inherited entity. For a target that is not Published or Implemented,
// why names its state and the entity holding it, and the caller says what
// follows.
func explainMissing(target string, ancestors []inherit.Hop, inherited []inherit.Rule) (why string, kind missingTarget) {
	for _, h := range ancestors {
		for _, r := range h.Entity.Rules {
			if h.RealmID+":"+r.ID != target {
				continue
			}
			if r.State != entity.StatePublished && r.State != entity.StateImplemented {
				kind = targetNotInForce
				if r.State == entity.StateDraft {
					kind = targetDraft
				}
				return fmt.Sprintf("%s is in state %q in %s", target, r.State, h.Entity.Entity.ID), kind
			}
			var by []string
			for _, ir := range inherited {
				if ir.Overrides == target {
					by = append(by, ir.QualifiedID()+" in "+ir.Owner)
				}
			}
			if len(by) == 0 {
				return fmt.Sprintf("%s is already replaced by an ancestor's override, so this override replaces nothing (RUL-040)", target), targetReplaced
			}
			sort.Strings(by)
			return fmt.Sprintf("%s is already replaced by %s, so this override replaces nothing (RUL-040)", target, strings.Join(by, ", ")), targetReplaced
		}
	}
	return fmt.Sprintf("%s is not a rule of any inherited entity", target), targetUnknown
}
