package rulediff

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	semver "github.com/Masterminds/semver/v3"

	"github.com/SteerSpec/strspc-manager/src/entity"
	"github.com/SteerSpec/strspc-manager/src/internal/realmfs"
	"github.com/SteerSpec/strspc-manager/src/internal/realmkind"
	"github.com/SteerSpec/strspc-manager/src/remote"
	"github.com/SteerSpec/strspc-manager/src/result"
)

const manifestName = "realm.json"

// CompareRealms validates what a change does to the Realms of two whole trees,
// baseDir the old version and headDir the new, which no comparison of one
// entity file can see, as an entity file needn't change for any of it:
//
//   - RD028: the kind of a Realm changed, by its field or by the manifests
//     around a file that was already there. A Standard Realm's rules aren't
//     evaluated (STDRLM-011), so this is how evaluation would be switched off.
//   - RD029, and RD011, RD013, RD014, RD015 and RD038: Realm Notes (NTE-035,
//     NTE-008, NTE-009, NTE-050).
//   - RD030: a Draft rule of a Standard Realm came to supersede a rule that is
//     not Published after the change, or a rule left Draft superseding one
//     that was not Published before it (STDRLM-017).
//   - RD035: the version of a Realm went down (RLMMNFST-019), at a manifest's
//     path or, for a manifest moved or added, from the base manifests of its
//     ID, or the highest version its manifests declare went down.
//   - RD034, as Info: the unchanged notes, Realm Notes and rule bodies of a
//     Realm tree that cite a rule the change moved (gh #434).
//
// It doesn't compare entity files otherwise: Compare and CompareNew do. Both
// directories must exist, so a wrong base fails instead of comparing with
// nothing; pass an empty one for a new tree. baseDir needs every file of the
// tree, manifests included. Paths are relative to headDir.
//
// Both directories are Realm trees, such as the rules/ directory a source
// names; a repository root is one only when the whole repository is. Every
// JSON file below them, outside _schema directories, is compared, and every
// realm.json read as a manifest, so test fixtures meant to be invalid are
// reported as any other file, such as RD000 for a manifest that doesn't parse.
// No path can be left out, as a file left out is a change nobody compares:
// pass the Realm's directory instead of a root that also holds fixtures.
func CompareRealms(baseDir, headDir string, opts ...Option) *result.Result {
	if baseDir == "" {
		res := &result.Result{}
		addReadError(res, baseDir, errors.New("no base directory"))
		return res
	}
	return compareRealms(baseDir, headDir, opts...)
}

// compareRealms is CompareRealms, with an empty baseDir for no base.
func compareRealms(baseDir, headDir string, opts ...Option) *result.Result {
	return runRealms(baseDir, headDir, opts...).res
}

// runRealms runs compareRealms and returns the comparison, which also gives
// the contributors of each entity file (fileContributors).
func runRealms(baseDir, headDir string, opts ...Option) *realmComparison {
	cfg := New(opts...).cfg
	c := &realmComparison{
		res:          &result.Result{},
		baseKinds:    map[string]*realmkind.Finder{},
		headKinds:    map[string]*realmkind.Finder{},
		contributors: cfg.Contributors,
		addedBy:      cfg.addedByContributors(),
		baseIDs:      map[string]map[string]string{},
		headIDs:      map[string]map[string]string{},
		baseDeps:     map[string][]depSource{},
		baseRealms:   map[string]*entity.RealmFile{},
		headDeps:     map[string][]depSource{},
		baseVersions: map[string]map[string]string{},
		headVersions: map[string]map[string]string{},
		standard:     map[string]bool{},
	}
	c.run(baseDir, headDir)
	if cfg.Strict {
		promoteWarnings(c.res)
	}
	return c
}

// realmComparison holds one CompareRealms.
type realmComparison struct {
	res        *result.Result
	base, head string // resolved roots; base is empty when there is none.
	// A Finder for each root a source could have, by slash path below the tree.
	baseKinds, headKinds map[string]*realmkind.Finder
	// contributors is the WithContributors list, for RD023 on new Realm Notes
	// of a Realm that declares no contributors of its own.
	contributors []entity.Contributor
	// addedBy is the list RD037 reads where no Realm holds a file or Realm
	// Note in base: the WithAddedByContributors list, else the
	// WithContributors one.
	addedBy []entity.Contributor
	// kinds records, by realm ID, the kinds and manifests seen in each tree.
	baseIDs, headIDs map[string]map[string]string
	// baseRealms holds base's manifests by realm ID, for RD023's lists.
	baseRealms map[string]*entity.RealmFile
	// deps records, by dependency realm ID, the sources each tree declares.
	baseDeps, headDeps map[string][]depSource
	// versions records, by realm ID, the version each manifest declares.
	baseVersions, headVersions map[string]map[string]string
	// standard records the head files compareFile found to be a Standard
	// Realm's for every source root (standardFile).
	standard map[string]bool
	// manifests holds the manifests readIn read, by root and slash path.
	manifests map[string][]byte
}

// depSource is a dependency source declared by the manifest at rel.
type depSource struct{ source, rel string }

func (c *realmComparison) run(baseDir, headDir string) {
	var err error
	if c.head, err = resolveDir(headDir); err != nil {
		addReadError(c.res, ".", fmt.Errorf("%s: %w", headDir, err)) // Paths are relative to headDir.
		return
	}
	if baseDir != "" {
		if c.base, err = resolveDir(baseDir); err != nil {
			addReadError(c.res, baseDir, err)
			return
		}
	}

	manifests := map[string]bool{}
	// A tree compared with itself is read once, as head: scanning it as base
	// too would only repeat head's diagnostics.
	if c.base != "" && c.base != c.head {
		baseManifests, _ := c.scan(c.base)
		for _, rel := range baseManifests {
			manifests[rel] = true
		}
	}
	headManifests, headFiles := c.scan(c.head)
	for _, rel := range headManifests {
		manifests[rel] = true
	}

	for _, rel := range slices.Sorted(maps.Keys(manifests)) {
		if rf := c.manifestIn(c.base, rel); rf != nil && rf.Realm.ID != "" {
			if _, seen := c.baseRealms[rf.Realm.ID]; !seen {
				c.baseRealms[rf.Realm.ID] = rf
			}
		}
	}
	for _, rel := range slices.Sorted(maps.Keys(manifests)) {
		c.compareManifest(rel)
	}
	c.compareKindsByID()
	c.compareVersionsByID()
	c.compareDependencySources()
	for _, rel := range headFiles {
		c.compareFile(rel)
	}
	c.compareCiters(headManifests, headFiles)
}

// resolveDir resolves a tree's root, links in the path naming it included, to
// the real directory it names (realmfs.Root). An empty dir is refused: it
// would resolve to the working directory.
func resolveDir(dir string) (string, error) {
	return realmfs.Root(dir)
}

// scan lists the manifests and the other JSON files below root, outside
// _schema directories. In head, an entry that is a link or a special file is
// RD000, as is a name that is realm.json but for case, or two names in one
// directory that differ only by case: a reader on another system would see
// other files. In base, such entries are skipped, never followed, so that the
// change removing them passes.
func (c *realmComparison) scan(root string) (manifests, files []string) {
	head := root == c.head
	names := map[string]string{} // directory and folded name → name seen, for case collisions
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		rel, relErr := filepath.Rel(root, path)
		if relErr != nil {
			return relErr
		}
		if err != nil {
			addReadError(c.res, filepath.ToSlash(rel), err)
			return nil
		}
		if path == root {
			return nil
		}
		if head {
			dir, name := filepath.Dir(rel), d.Name()
			key := dir + "/" + realmfs.FoldKey(name)
			if seen, ok := names[key]; ok {
				addReadError(c.res, filepath.ToSlash(rel), fmt.Errorf("%q and %q differ only by case", seen, name))
			} else {
				names[key] = name
			}
			if skip, err := realmfs.CheckWalked(path, d); err != nil {
				addReadError(c.res, filepath.ToSlash(rel), err)
				return nil
			} else if skip {
				return nil
			}
			if name != manifestName && strings.EqualFold(name, manifestName) {
				addReadError(c.res, filepath.ToSlash(rel), fmt.Errorf("a manifest must be named %s exactly", manifestName))
				return nil
			}
			if name == "index.json" && !d.IsDir() {
				if data, err := realmfs.ReadFile(path); err != nil || !entity.IsPublishedIndex(data) {
					addReadError(c.res, filepath.ToSlash(rel), errors.New("index.json is reserved for a published index of the Realm"))
				}
				return nil // A published index is no entity file.
			}
			if name != manifestName && !d.IsDir() && strings.HasSuffix(name, ".json") {
				// A manifest under another name is refused, as the walker does,
				// even when it decodes as an empty entity.
				if data, err := realmfs.ReadFile(path); err == nil && entity.IsRealmJSON(data) {
					// Still compared below, so the key costs no other check.
					addReadError(c.res, filepath.ToSlash(rel), errors.New(`a file with a top-level "realm" key must be named realm.json`))
				}
			}
			if !d.IsDir() && realmfs.IsJSONName(name) && !strings.HasSuffix(name, ".json") {
				addReadError(c.res, filepath.ToSlash(rel), errors.New("a JSON file name must end in .json in lower case"))
				return nil
			}
		} else if realmfs.CheckEntry(d) != nil {
			// Never read. A JSON one, deleted or replaced, fails closed: what
			// it held can't be compared.
			if realmfs.IsJSONName(d.Name()) {
				c.res.Add(result.Diagnostic{
					Module:   module,
					Code:     "RD000",
					Severity: result.Error,
					Message:  baseLinkMessage(filepath.ToSlash(rel)),
					Path:     filepath.ToSlash(rel),
				})
			}
			return nil
		}
		if d.IsDir() {
			if d.Name() == "_schema" {
				c.checkNoLinks(path, root, head)
				return fs.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(d.Name(), ".json") {
			return nil
		}
		if d.Name() == manifestName {
			manifests = append(manifests, filepath.ToSlash(rel))
		} else {
			files = append(files, filepath.ToSlash(rel))
		}
		return nil
	})
	if err != nil {
		addReadError(c.res, ".", err)
	}
	return manifests, files
}

// checkNoLinks reports RD000 for each link or special file named *.json
// below dir, a directory whose files aren't compared, such as _schema: in
// head it is refused, and in base it fails closed as elsewhere.
func (c *realmComparison) checkNoLinks(dir, root string, head bool) {
	_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || path == dir {
			return nil
		}
		if _, cerr := realmfs.CheckWalked(path, d); cerr != nil {
			rel, _ := filepath.Rel(root, path)
			if head {
				addReadError(c.res, filepath.ToSlash(rel), cerr)
			} else {
				c.res.Add(result.Diagnostic{Module: module, Code: "RD000", Severity: result.Error, Message: baseLinkMessage(filepath.ToSlash(rel)), Path: filepath.ToSlash(rel)})
			}
		}
		return nil
	})
}

// readIn returns the file at rel below root, or nil when there is none. A
// link there, or in a directory on the way, is never read: in head it is an
// error, and in base errUnreadableBase. A manifest read is kept, as several
// checks read each one; a manifest that isn't there, or can't be read, is
// tried again on each call.
func (c *realmComparison) readIn(root, rel string) ([]byte, error) {
	if root == "" {
		return nil, nil
	}
	key := root + "\x00" + rel
	if data, ok := c.manifests[key]; ok {
		return data, nil
	}
	data, err := realmfs.ReadUnder(root, rel)
	if err == nil && path.Base(rel) == manifestName {
		if c.manifests == nil {
			c.manifests = map[string][]byte{}
		}
		c.manifests[key] = data
	}
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil, nil
	case errors.Is(err, realmfs.ErrNotDirOnPath) && root != c.head:
		// The file can't be there in base: a link or a file stands where a
		// directory on its way would be, so a manifest at rel in head is new.
		return nil, nil
	case errors.Is(err, realmfs.ErrNotRegular) && root != c.head:
		return nil, errUnreadableBase
	}
	return data, err
}

// errUnreadableBase reports a base link readIn won't follow: what it held
// can't be compared.
var errUnreadableBase = errors.New("a link the comparison can't read")

// compareManifest runs the checks on one realm.json.
func (c *realmComparison) compareManifest(rel string) {
	parse := func(root string) (*entity.RealmFile, []byte, bool) {
		data, err := c.readIn(root, rel)
		if errors.Is(err, errUnreadableBase) {
			return nil, nil, false // scan reported it.
		}
		if err != nil {
			addReadError(c.res, rel, err)
			return nil, nil, false
		}
		if data == nil {
			return nil, nil, true
		}
		rf, err := entity.ParseRealm(data)
		if err != nil {
			if root != c.head {
				// A broken base holds nothing to keep: the change repairing or
				// deleting it is judged by its head alone.
				return nil, data, true
			}
			addReadError(c.res, rel, err)
			return nil, data, false
		}
		return rf, data, true
	}
	// A tree compared with itself is read once, as head (see run).
	same := c.base == c.head
	var base *entity.RealmFile
	var baseData []byte
	baseOK := true
	if !same {
		base, baseData, baseOK = parse(c.base)
	}
	head, headData, headOK := parse(c.head)
	if same {
		base, baseData, baseOK = head, headData, headOK
	}
	record(c.baseIDs, base, rel)
	record(c.headIDs, head, rel)
	recordDeps(c.baseDeps, base, rel)
	recordDeps(c.headDeps, head, rel)
	recordVersion(c.baseVersions, base, rel)
	recordVersion(c.headVersions, head, rel)
	if !baseOK || !headOK || bytes.Equal(baseData, headData) {
		return
	}

	var baseNotes, headNotes []entity.RealmNote
	if base != nil {
		baseNotes = base.Notes
	}
	if head != nil {
		headNotes = head.Notes
	}
	if base != nil && head != nil && kindChanged(base.Realm.Kind, head.Realm.Kind) {
		c.res.Add(result.Diagnostic{
			Module:   module,
			Code:     "RD028",
			Severity: result.Error,
			Message:  fmt.Sprintf("realm.kind changed from %s to %s: a Realm keeps its kind, which decides whether its rules are evaluated (STDRLM-011); create a new Realm instead", kindName(base.Realm.Kind), kindName(head.Realm.Kind)),
			Path:     rel,
		})
	}
	addedBy := c.addedBy
	if base != nil {
		addedBy = c.baseRealmContributors(rel, base)
	}
	checkRealmNotes(baseNotes, headNotes, c.listAt(base, head, baseData), addedBy, c.res, rel)
}

// listAt returns the contributors RD023 checks against for the Realm whose
// manifest is base in base and head in head at one path, baseData being base's
// bytes. The Realm base declares at the path decides, as head's ID is the
// change's to set. When the change sets another ID, the Realm is that one too,
// so the author must be listed for both.
func (c *realmComparison) listAt(base, head *entity.RealmFile, baseData []byte) []entity.Contributor {
	switch {
	case base != nil && head != nil && base.Realm.ID != head.Realm.ID:
		return bothLists(c.realmContributors(base.Realm.ID), c.realmContributors(head.Realm.ID))
	case base != nil:
		return c.realmContributors(base.Realm.ID)
	case head != nil && baseData != nil && len(c.contributors) > 0:
		// Base is there but broken, so the ID head sets can't be trusted to
		// choose: the caller's list decides.
		return c.contributors
	case head != nil:
		return c.realmContributors(head.Realm.ID)
	}
	// Neither can be read: the caller's list, so RD023 isn't turned off.
	return c.contributors
}

// fileContributors returns the contributors RD023 checks the entity file at
// the slash path rel below head against. Base and head each give one list:
// that of the file's Realm on that side, the nearest manifest at or above it,
// chosen as for that Realm's Realm Notes (listAt), or the WithContributors
// list when no Realm holds the file there. When the two differ, as when a
// change adds, removes or moves a manifest, the author must be in both.
func (c *realmComparison) fileContributors(rel string) []entity.Contributor {
	var lists [][]entity.Contributor
	seen := map[string]bool{}
	for _, root := range []string{c.head, c.base} {
		at, ok := c.nearestManifest(root, rel)
		switch {
		case !ok:
			lists = append(lists, c.contributors)
		case !seen[at]:
			seen[at] = true
			baseData, _ := c.readIn(c.base, at)
			var base *entity.RealmFile
			if baseData != nil {
				base, _ = entity.ParseRealm(baseData)
			}
			lists = append(lists, c.listAt(base, c.manifestIn(c.head, at), baseData))
		}
	}
	list := lists[0]
	for _, l := range lists[1:] {
		list = bothLists(list, l)
	}
	return list
}

// baseFileContributors returns the contributors RD037 reads for the entity
// file at the slash path rel: those of the Realm whose manifest is nearest the
// file in base, at or above it (baseRealmContributors), or the list the
// caller gave for RD037 when no manifest that can be read holds the file in
// base. Head's manifests and realm IDs play no part, so a change can't choose
// the list its own added_by changes are checked against.
func (c *realmComparison) baseFileContributors(rel string) []entity.Contributor {
	at, ok := c.nearestManifest(c.base, rel)
	if !ok {
		return c.addedBy
	}
	rf := c.manifestIn(c.base, at)
	if rf == nil {
		return c.addedBy
	}
	return c.baseRealmContributors(at, rf)
}

// baseRealmContributors returns the contributors RD037 reads for the Realm
// whose manifest in base is rf, at the slash path at. A sub-realm uses its
// parent's (CTRB-006): the manifest in base in the directory above, when it
// lists the directory as a sub-realm and its ID makes rf's that sub-realm's
// (RLM-011), as entity.RealmContributors climbs. A Realm that declares none
// gives an empty list, so entity.SameContributor passes only a change of
// case: the caller's lists don't stand in for it.
func (c *realmComparison) baseRealmContributors(at string, rf *entity.RealmFile) []entity.Contributor {
	for dir := path.Dir(at); dir != "."; dir = path.Dir(at) {
		above := path.Join(path.Dir(dir), manifestName)
		parent, name := c.manifestIn(c.base, above), path.Base(dir)
		if parent == nil || !slices.Contains(parent.SubRealms, name) || parent.Realm.ID+"."+name != rf.Realm.ID {
			break
		}
		at, rf = above, parent
	}
	return rf.Realm.Contributors
}

// nearestManifest returns the slash path of the manifest nearest the file rel
// in root, at or above it, or false when there is none.
func (c *realmComparison) nearestManifest(root, rel string) (string, bool) {
	if root == "" {
		return "", false
	}
	for dir := path.Dir(rel); ; dir = path.Dir(dir) {
		at := path.Join(dir, manifestName)
		if data, err := c.readIn(root, at); err != nil || data != nil {
			return at, true // One that can't be read is there too.
		}
		if dir == "." {
			return "", false
		}
	}
}

// realmContributors returns the contributors new Realm Notes of the Realm id
// are checked against (RD023). They come from base only, by realm ID, so a
// change can't widen them, move the Realm or give it a new parent to list the
// author of its own note. A sub-realm uses its parent's (CTRB-006): one its
// parent lists in base, or a Realm base doesn't hold, which takes the list of
// its nearest ancestor base holds, however many new Realms lie between. A
// Realm that declares none, or one base doesn't hold with no ancestor there,
// uses the WithContributors list.
func (c *realmComparison) realmContributors(id string) []entity.Contributor {
	for {
		rf := c.baseRealms[id]
		if k := strings.LastIndex(id, "."); k > 0 {
			// A sub-realm as CTRB-006 has it, listed by its parent in base, or
			// a Realm base doesn't hold under a parent it does.
			if parent := c.baseRealms[id[:k]]; parent != nil && (rf == nil || slices.Contains(parent.SubRealms, id[k+1:])) {
				id = id[:k]
				continue
			}
			if rf == nil {
				// Base holds neither this Realm nor its parent: climb on to
				// the nearest ancestor it does hold.
				id = id[:k]
				continue
			}
		}
		if rf != nil && len(rf.Realm.Contributors) > 0 {
			return rf.Realm.Contributors
		}
		break
	}
	return c.contributors
}

// bothLists returns the contributors in both a and b, an empty list meaning
// no check. When neither is empty and they share no one, it returns a list
// no added_by can match, so that every new note fails.
func bothLists(a, b []entity.Contributor) []entity.Contributor {
	switch {
	case len(a) == 0:
		return b
	case len(b) == 0:
		return a
	}
	var out []entity.Contributor
	for _, x := range a {
		if entity.FindContributor(b, x.ID) != nil {
			out = append(out, x)
		}
	}
	if len(out) == 0 {
		out = []entity.Contributor{{ID: "none:"}}
	}
	return out
}

// manifestIn parses the manifest at rel below root, or returns nil.
func (c *realmComparison) manifestIn(root, rel string) *entity.RealmFile {
	data, err := c.readIn(root, rel)
	if err != nil || data == nil {
		return nil
	}
	rf, err := entity.ParseRealm(data)
	if err != nil {
		return nil
	}
	return rf
}

// recordDeps notes the dependency sources rf declares, at rel, in deps.
func recordDeps(deps map[string][]depSource, rf *entity.RealmFile, rel string) {
	if rf == nil {
		return
	}
	for _, d := range rf.Dependencies {
		deps[d.RealmID] = append(deps[d.RealmID], depSource{source: d.Source, rel: rel})
	}
}

// kindChanged reports whether a manifest's kind changed from was to now in a
// way RD028 forbids: what it evaluates as changed, or a valid kind became
// another value. Repairing an invalid kind to the one it evaluates as passes.
func kindChanged(was, now string) bool {
	standard := func(k string) bool { return k == entity.KindStandard }
	if standard(was) != standard(now) {
		return true
	}
	return was != now && (was == "" || standard(was))
}

// record notes the kind the Realm rf declares evaluates as, at rel, in ids.
func record(ids map[string]map[string]string, rf *entity.RealmFile, rel string) {
	if rf == nil || rf.Realm.ID == "" {
		return
	}
	if ids[rf.Realm.ID] == nil {
		ids[rf.Realm.ID] = map[string]string{}
	}
	kind := "" // Evaluated as code (STDRLM-011): any kind but standard.
	if rf.Realm.Kind == entity.KindStandard {
		kind = entity.KindStandard
	}
	if _, ok := ids[rf.Realm.ID][kind]; !ok {
		ids[rf.Realm.ID][kind] = rel
	}
}

// compareKindsByID runs RD028 by realm ID: a Realm keeps its kind wherever its
// manifest is, so a copy with its ID and another kind, at another path, is a
// change of kind too.
func (c *realmComparison) compareKindsByID() {
	for _, id := range slices.Sorted(maps.Keys(c.headIDs)) {
		was, ok := c.baseIDs[id]
		if !ok {
			continue
		}
		for _, kind := range slices.Sorted(maps.Keys(c.headIDs[id])) {
			if _, same := was[kind]; same {
				continue
			}
			for _, old := range slices.Sorted(maps.Keys(was)) {
				if was[old] == c.headIDs[id][kind] {
					continue // The same manifest: its field change is RD028 already.
				}
				c.res.Add(result.Diagnostic{
					Module:   module,
					Code:     "RD028",
					Severity: result.Error,
					Message:  fmt.Sprintf("Realm %s is %s at %s in base and %s at %s: a Realm keeps its kind wherever its manifest is (STDRLM-011); create a new Realm instead", id, kindName(old), was[old], kindName(kind), c.headIDs[id][kind]),
					Path:     c.headIDs[id][kind],
				})
			}
		}
	}
}

// recordVersion notes the version the Realm rf declares, at rel, in versions.
func recordVersion(versions map[string]map[string]string, rf *entity.RealmFile, rel string) {
	if rf == nil || rf.Realm.ID == "" {
		return
	}
	if versions[rf.Realm.ID] == nil {
		versions[rf.Realm.ID] = map[string]string{}
	}
	versions[rf.Realm.ID][rel] = rf.Realm.Version
}

// compareVersionsByID runs RD035: a change MUST NOT lower a Realm's version
// by semver precedence (RLMMNFST-019). Two manifests may declare one realm
// ID, as a fixture copy does, so each head manifest is compared with what it
// was: the version base declares at its path, when base held a manifest of
// that ID there. Otherwise it is a manifest moved, renamed or added: it is
// compared with the highest version of the base manifests of the ID that head
// no longer holds at their path, as it may come from any of them, or of all
// of them when there are none, so that a lower copy can't be added. The
// highest version head declares for the ID must not be lower than the highest
// base declares either, as when the manifest declaring it is deleted: that is
// reported on the head manifest declaring the highest, unless it is reported
// already. A version that isn't semver is left to RM007 and the schema.
func (c *realmComparison) compareVersionsByID() {
	for _, id := range slices.Sorted(maps.Keys(c.headVersions)) {
		was, now := c.baseVersions[id], c.headVersions[id]
		gone := map[string]string{}
		for rel, v := range was {
			if _, kept := now[rel]; !kept {
				gone[rel] = v
			}
		}
		if len(gone) == 0 {
			gone = was
		}
		reported := map[string]bool{}
		for _, rel := range slices.Sorted(maps.Keys(now)) {
			from := gone
			if v, ok := was[rel]; ok {
				from = map[string]string{rel: v}
			}
			top, topRel := highestVersion(from)
			if top == nil {
				continue
			}
			v, err := semver.StrictNewVersion(now[rel])
			if err != nil || !v.LessThan(top) {
				continue
			}
			c.res.Add(result.Diagnostic{
				Module:   module,
				Code:     "RD035",
				Severity: result.Error,
				Message:  fmt.Sprintf("realm.version of %s went down from %s (%s in base) to %s; a change must not lower a Realm's version (RLMMNFST-019)", id, top.Original(), topRel, v.Original()),
				Path:     rel,
			})
			reported[rel] = true
		}
		baseTop, baseRel := highestVersion(was)
		headTop, headRel := highestVersion(now)
		if baseTop == nil || headTop == nil || !headTop.LessThan(baseTop) || reported[headRel] {
			continue
		}
		c.res.Add(result.Diagnostic{
			Module:   module,
			Code:     "RD035",
			Severity: result.Error,
			Message:  fmt.Sprintf("the highest realm.version of %s went down from %s (%s in base) to %s (%s); a change must not lower a Realm's version (RLMMNFST-019)", id, baseTop.Original(), baseRel, headTop.Original(), headRel),
			Path:     headRel,
		})
	}
}

// highestVersion returns the highest semver version of versions, by path, and
// its path, or nil when none is semver.
func highestVersion(versions map[string]string) (*semver.Version, string) {
	var top *semver.Version
	var topRel string
	for _, rel := range slices.Sorted(maps.Keys(versions)) {
		v, err := semver.StrictNewVersion(versions[rel])
		if err == nil && (top == nil || v.GreaterThan(top)) {
			top, topRel = v, rel
		}
	}
	return top, topRel
}

// compareDependencySources runs RD031: a dependency keeps its realm ID, so the
// source it is fetched from may change only its ref, wherever it is declared.
// A head source for a realm ID that base depends on must name a tree a base
// source for that ID names: a sub-realm repeating the dependency (RLM-027), or a
// manifest at a new path, can't fetch another tree under the same ID.
func (c *realmComparison) compareDependencySources() {
	for _, id := range slices.Sorted(maps.Keys(c.headDeps)) {
		was, ok := c.baseDeps[id]
		if !ok {
			continue
		}
		for _, h := range c.headDeps[id] {
			// The tree's declarations in base; those of this manifest bound it
			// when there are any, so one declaration can't be held to another's.
			var same, own []string
			kept := false
			for _, b := range was {
				if sameSource(b, h) {
					same = append(same, b.source)
					if b.rel == h.rel {
						own = append(own, b.source)
						kept = kept || b.source == h.source
					}
				}
			}
			if slices.ContainsFunc(own, func(src string) bool { _, ok := refBound(src); return ok }) {
				same = own // Its own versions bound it; otherwise the tree's do.
			}
			msg := fmt.Sprintf("source %q names another tree than base declares (%q); only the ref of a github source may change, so add a dependency with a new realm ID instead", h.source, was[0].source)
			switch {
			case kept:
				msg = "" // The manifest declared this source already.
			case len(same) > 0:
				msg = refChange(same, h.source)
			}
			if msg == "" {
				continue
			}
			c.res.Add(result.Diagnostic{
				Module:   module,
				Code:     "RD031",
				Severity: result.Error,
				Message:  fmt.Sprintf("dependency %s: %s", id, msg),
				Path:     h.rel,
			})
		}
	}
}

// releaseTag matches the ref a changed github source may name: a release tag.
var releaseTag = regexp.MustCompile(`^v\d+\.\d+\.\d+$`)

// refChange explains why a dependency declaration may not move to source now,
// from the base sources was that bound it and name the same tree, or returns
// "". A github ref must be a release tag vX.Y.Z, no lower than any version a
// bounding ref names (v1, v2.0 and release candidates included): a commit or
// a branch may come from a fork of the repository, which GitHub serves
// through it, and an older release may hold weaker rules. A tag that doesn't
// parse as a version fails. A local source naming the same directory passes.
func refChange(was []string, now string) string {
	after, err := remote.ParseGitHub(now)
	if err != nil {
		return "" // Local sources naming the same directory.
	}
	if !releaseTag.MatchString(after.Ref) {
		return fmt.Sprintf("ref %q is not a release tag vX.Y.Z: a changed github source must pin a release", after.Ref)
	}
	head, err := semver.StrictNewVersion(strings.TrimPrefix(after.Ref, "v"))
	if err != nil {
		return fmt.Sprintf("ref %q is not a version: %v", after.Ref, err)
	}
	for _, w := range was {
		if bound, ok := refBound(w); ok && head.LessThan(bound) {
			before, _ := remote.ParseGitHub(w)
			return fmt.Sprintf("ref %s is lower than %s, which base declares: a dependency may not move back to an older release", after.Ref, before.Ref)
		}
	}
	return ""
}

// commitRef matches a ref taken for a commit, which names no version: hex
// digits only, 7 to 40 of them, or 64 for SHA-256. Any other ref with a digit may name a version
// (v1, 2.0.0, V9, release-9, rules-v9.0.0), so it bounds a move, failing
// closed when it doesn't parse as one; a ref with no digit, such as main or
// latest, names none.
var (
	commitRef    = regexp.MustCompile(`^([0-9a-fA-F]{7,40}|[0-9a-fA-F]{64})$`)
	anyDigit     = regexp.MustCompile(`\d`)
	firstVersion = regexp.MustCompile(`\d+(\.\d+){0,2}`)
	semverLike   = regexp.MustCompile(`^[vV]?\d+(\.\d+){0,2}[-+]`)
)

// refBound returns the version the ref of the github source src names, when
// it names one.
func refBound(src string) (*semver.Version, bool) {
	ref, err := remote.ParseGitHub(src)
	if err != nil || commitRef.MatchString(ref.Ref) || !anyDigit.MatchString(ref.Ref) {
		return nil, false
	}
	if v, err := semver.NewVersion(ref.Ref); err == nil {
		return v, true
	}
	if semverLike.MatchString(ref.Ref) {
		// Shaped as a version but invalid, such as v9.0.0-01: no part of it
		// can be trusted as the bound, so it bounds every move.
		return semver.New(^uint64(0)>>1, 0, 0, "", ""), true
	}
	// Another shape, such as release-1.2, V9 or py3-v9.0.0: the highest
	// version in it bounds the move; one too large to parse bounds every move.
	var bound *semver.Version
	for _, m := range firstVersion.FindAllString(ref.Ref, -1) {
		v, err := semver.NewVersion(m)
		if err != nil {
			return semver.New(^uint64(0)>>1, 0, 0, "", ""), true
		}
		if bound == nil || v.GreaterThan(bound) {
			bound = v
		}
	}
	return bound, true
}

// sameSource reports whether two dependency sources name the same tree, but
// for the ref of a github source. A local source is relative to the directory
// of the manifest declaring it.
func sameSource(a, b depSource) bool {
	ra, errA := remote.ParseGitHub(a.source)
	rb, errB := remote.ParseGitHub(b.source)
	switch {
	case errA == nil && errB == nil:
		return strings.EqualFold(ra.Owner, rb.Owner) && strings.EqualFold(ra.Repo, rb.Repo) && ra.Path == rb.Path
	case errA == nil || errB == nil:
		return false
	case strings.Contains(a.source, "://") || strings.Contains(b.source, "://"):
		// Another scheme, or a github source that doesn't parse: only the
		// same text names the same tree.
		return a.source == b.source
	}
	local := func(d depSource) string {
		return path.Join(path.Dir(d.rel), filepath.ToSlash(d.source))
	}
	return local(a) == local(b)
}

// compareFile runs the checks that need the kind of the Realm holding a file.
// A source may be rooted at any directory above a file, and a root changes
// which manifests count, so each is tried. A kind depends only on the
// manifests from the root down (realmkind.Finder.HasManifest), so it is looked
// up at the tree's root and below each directory holding a manifest on either
// side: the roots in between give the same kinds, and so the same
// diagnostics. That keeps the cost linear in the depth of the file.
func (c *realmComparison) compareFile(rel string) {
	existed := false
	if c.base != "" {
		// Through real directories only: a link in base is never followed.
		var err error
		if existed, err = realmfs.RegularUnder(c.base, rel); err != nil {
			addReadError(c.res, rel, err)
			return
		}
	}

	changed, standardRoot, everyRoot := false, "", true
	c.walkRoots(rel, existed, func(root, was, now string) {
		if now != entity.KindStandard || existed && was != entity.KindStandard {
			everyRoot = false
		}
		if existed && was != now && !changed {
			changed = true
			c.res.Add(result.Diagnostic{
				Module:   module,
				Code:     "RD028",
				Severity: result.Error,
				Message:  fmt.Sprintf("file moved from a %s Realm to a %s Realm for a source rooted at %q%s: the manifests around rules that already exist may not change their kind (STDRLM-011); add a new Realm with new files instead", kindName(was), kindName(now), root, c.whyCode(root, rel, was, now)),
				Path:     rel,
			})
		}
		if now == entity.KindStandard && standardRoot == "" {
			standardRoot = root
		}
	})
	if everyRoot {
		c.standard[rel] = true
	}
	if standardRoot != "" {
		c.checkSupersession(rel, existed, standardRoot)
	}
}

// walkRoots calls visit with the kind of the file at rel in base (was, empty
// unless existed) and in head (now) for a source rooted at the tree's root
// and below each directory holding a manifest on either side, as compareFile
// describes: the roots in between give the same kinds.
func (c *realmComparison) walkRoots(rel string, existed bool, visit func(root, was, now string)) {
	root, rest := ".", rel
	for lookUp := true; ; {
		if lookUp {
			was, now := "", kindIn(c.headKinds, c.head, root, rel)
			if existed {
				was = kindIn(c.baseKinds, c.base, root, rel)
			}
			visit(root, was, now)
		}
		dir, below, ok := strings.Cut(rest, "/")
		if !ok {
			return
		}
		// A source rooted below root no longer sees root's manifest, if it
		// has one; otherwise it sees the same manifests.
		lookUp = c.hasManifest(root, existed)
		if root == "." {
			root = dir
		} else {
			root += "/" + dir
		}
		rest = below
	}
}

// StandardRealmFile reports whether the entity file at the slash path rel
// below headDir is a Standard Realm's, as CompareRealms and CompareDir decide
// it for WithStandardRealm: for every directory a source could be rooted at,
// in headDir and, when baseDir holds the file, in baseDir too. Only then may
// its Published rules go to Terminated with no successor (STDRLM-010). An
// empty baseDir means there is no base. Anything that can't be read, a link,
// a manifest that doesn't parse, or a path that isn't local, counts as not
// standard, which keeps RULST-012 (fail closed). Callers comparing one file,
// such as a diff of a single entity file, use it to pass WithStandardRealm.
func StandardRealmFile(baseDir, headDir, rel string) bool {
	// Only a canonical slash path: one like a/../b could walk past what base
	// holds at b.
	if !filepath.IsLocal(filepath.FromSlash(rel)) || strings.Contains(rel, `\`) || path.Clean(rel) != rel {
		return false
	}
	c := &realmComparison{baseKinds: map[string]*realmkind.Finder{}, headKinds: map[string]*realmkind.Finder{}}
	var err error
	if c.head, err = resolveDir(headDir); err != nil {
		return false
	}
	if ok, err := realmfs.RegularUnder(c.head, rel); err != nil || !ok {
		return false
	}
	existed := false
	if baseDir != "" {
		if c.base, err = resolveDir(baseDir); err != nil {
			return false
		}
		var readable bool
		if existed, readable = baseHolds(c.base, rel); !readable {
			return false
		}
	}
	standard := true
	c.walkRoots(rel, existed, func(_, was, now string) {
		if now != entity.KindStandard || existed && was != entity.KindStandard {
			standard = false
		}
	})
	return standard
}

// baseHolds reports whether the base tree at root holds a regular file at the
// slash path rel through real directories (held), and whether its answer can
// be trusted (readable). A link or a special file at rel or on the way, even a
// dangling one, is something the comparison won't read: not readable. A path
// that stops, meets a regular file where a directory would be, or ends at a
// directory means base doesn't hold the file: not held, as CompareRealms
// reads it.
func baseHolds(root, rel string) (held, readable bool) {
	parts := strings.Split(rel, "/")
	cur := root
	for i, part := range parts {
		cur = filepath.Join(cur, part)
		info, err := os.Lstat(cur)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			return false, true
		case err != nil:
			return false, false
		case i == len(parts)-1:
			// A directory there is no file, as CompareRealms reads it.
			return info.Mode().IsRegular(), info.Mode().IsRegular() || info.IsDir()
		case info.Mode().IsRegular():
			return false, true
		case !info.IsDir():
			return false, false // A link or a special file where a directory would be.
		}
	}
	return false, true
}

// standardFile reports whether the entity file at rel is a Standard Realm's in
// head for every source root, and in base too when it existed there, as
// compareFile found. Only then may its Published rules go to Terminated with
// no successor: a root that sees a code Realm's file keeps RULST-012.
func (c *realmComparison) standardFile(rel string) bool {
	return c.standard[rel]
}

// hasManifest reports whether the directory root of the tree holds a
// manifest in head, or in base when the file existed there, so that its kind
// is compared.
func (c *realmComparison) hasManifest(root string, existed bool) bool {
	if finder(c.headKinds, c.head, ".").HasManifest(filepath.Join(c.head, filepath.FromSlash(root))) {
		return true
	}
	return existed && finder(c.baseKinds, c.base, ".").HasManifest(filepath.Join(c.base, filepath.FromSlash(root)))
}

// whyCode names, for RD028, the manifest that makes the file a code Realm's on
// the side where it is one, when that manifest is invalid: the change that
// repairs it is what changes the file's kind.
func (c *realmComparison) whyCode(root, rel, was, now string) string {
	side, tree, finders := "base", c.base, c.baseKinds
	if now == "" {
		side, tree, finders = "head", c.head, c.headKinds
	} else if was != "" {
		return ""
	}
	path, problem := finder(finders, tree, root).InvalidManifest(filepath.Join(tree, filepath.FromSlash(rel)))
	if path == "" {
		return ""
	}
	if root != "." {
		path = root + "/" + path
	}
	return fmt.Sprintf(", as %s's %s is not a valid manifest (%s), so the files below it are a code Realm's", side, path, problem)
}

// kindIn returns the kind of the file at rel for a source rooted at root, both
// below tree.
func kindIn(finders map[string]*realmkind.Finder, tree, root, rel string) string {
	return finder(finders, tree, root).KindOf(filepath.Join(tree, filepath.FromSlash(rel)))
}

// finder returns the Finder of finders for a source rooted at root below tree.
// They share the manifests they read, so each is read once.
func finder(finders map[string]*realmkind.Finder, tree, root string) *realmkind.Finder {
	f, ok := finders[root]
	if !ok {
		if root == "." {
			f = realmkind.New(tree)
		} else {
			f = finder(finders, tree, ".").At(filepath.Join(tree, filepath.FromSlash(root)))
		}
		finders[root] = f
	}
	return f
}

// forRoot names, in a message, a source root other than the tree's: the one
// for which the file is a Standard Realm's.
func forRoot(root string) string {
	if root == "." {
		return ""
	}
	return fmt.Sprintf(" (the file is a Standard Realm's for a source rooted at %q)", root)
}

func kindName(kind string) string {
	if kind == "" {
		return "code"
	}
	return fmt.Sprintf("%q", kind)
}

// checkSupersession runs RD030 on a file of a Standard Realm, root being the
// first source root for which it is one. A file that doesn't parse is left to
// Compare's RD000.
func (c *realmComparison) checkSupersession(rel string, existed bool, root string) {
	headData, err := c.readIn(c.head, rel)
	if err != nil {
		addReadError(c.res, rel, err)
		return
	}
	var baseData []byte
	if existed {
		if baseData, err = c.readIn(c.base, rel); err != nil {
			addReadError(c.res, rel, err)
			return
		}
		if bytes.Equal(baseData, headData) {
			return
		}
	}
	head, err := decodeEntity(headData)
	if err != nil {
		return
	}
	var base *entity.File
	if existed {
		if parsed, err := decodeEntity(baseData); err == nil {
			base = parsed
		}
	}
	checkSupersedesPublished(base, head, c.res, rel, root)
}

// checkSupersedesPublished runs RD030 on one entity and its sub-entities
// (STDRLM-017: a Draft rule supersedes only a Published rule). A Draft rule
// whose `supersedes` is set or changed must supersede a rule Published after
// the change. A rule that leaves Draft, or is added past it, must supersede a
// rule that was Published before the change: it was a Draft fix of it until
// then, and its target enters Terminated with it (STDRLM-013). A rule past
// Draft that changes `supersedes` is RD024's.
func checkSupersedesPublished(base, head *entity.File, res *result.Result, path, root string) {
	before := map[string]entity.Rule{}
	oldSubs := map[string]*entity.File{}
	if base != nil {
		before = buildRuleMap(base.Rules)
		for i := range base.SubEntities {
			oldSubs[base.SubEntities[i].Entity.ID] = &base.SubEntities[i]
		}
	}
	after := buildRuleMap(head.Rules)

	for _, h := range head.Rules {
		if h.Supersedes == nil || h.State == entity.StateAbandoned {
			continue
		}
		b, existed := before[h.ID]
		leaves := h.State != entity.StateDraft && (!existed || b.State == entity.StateDraft)
		retargets := h.State == entity.StateDraft && (!existed || !sameRef(b.Supersedes, h.Supersedes))
		if !leaves && !retargets {
			continue
		}
		was, inBase := before[*h.Supersedes]
		now, inHead := after[*h.Supersedes]
		if !inBase && !inHead {
			continue // No such rule: RL012 reports it.
		}
		target, when := now, "after this change"
		if leaves {
			target, when = was, "before this change"
			if !inBase {
				target.State = "" // A new rule: it wasn't Published.
			}
		}
		if target.State == entity.StatePublished {
			continue
		}
		res.Add(result.Diagnostic{
			Module:   module,
			Code:     "RD030",
			Severity: result.Error,
			Message:  fmt.Sprintf("rule %s supersedes %s, which was not Published %s%s: a Draft rule of a Standard Realm supersedes only a Published rule (STDRLM-017)", h.ID, *h.Supersedes, when, forRoot(root)),
			Path:     path + "/" + h.ID,
		})
	}
	for i := range head.SubEntities {
		sub := &head.SubEntities[i]
		checkSupersedesPublished(oldSubs[sub.Entity.ID], sub, res, path+" > "+sub.Entity.ID, root)
	}
}

// checkRealmNotes runs the note checks on the Realm Notes of one manifest:
// none is removed (RD014), each change moves the revision by one (RD013), a new
// one starts at 0 with an author (RD015, RD011), an author changes only to
// another identifier of the same contributor (RD037), one added or changed in
// content or type holds at most 800 code points (RD038, NTE-050), and the only
// change of type or ref is an exclusion's withdrawal to reference, which keeps
// ref and content (RD029, NTE-035). RD023 reads contributors and RD037 addedBy.
func checkRealmNotes(baseNotes, headNotes []entity.RealmNote, contributors, addedBy []entity.Contributor, res *result.Result, path string) {
	before := make(map[string]entity.RealmNote, len(baseNotes))
	for _, n := range baseNotes {
		before[n.ID] = n
	}
	kept := make(map[string]bool, len(headNotes))
	for _, h := range headNotes {
		kept[h.ID] = true
		notePath := path + "/notes/" + h.ID
		asNote := entity.Note{ID: h.ID, Type: h.Type, Content: h.Content, AddedBy: h.AddedBy, Revision: h.Revision}
		var msg string
		if b, ok := before[h.ID]; ok {
			checkNoteRevision(entity.Note{Type: b.Type, Content: b.Content, Revision: b.Revision}, asNote, res, notePath)
			checkAddedByChange("Realm Note", b.AddedBy, h.AddedBy, addedBy, res, notePath)
			if h.Content != b.Content || h.Type != b.Type {
				checkNoteLength("Realm Note", h.ID, h.Type, h.Content, res, notePath)
			}
			withdrawn := b.Type == entity.NoteTypeExclusion && h.Type == entity.NoteTypeReference
			switch {
			case h.Ref != b.Ref:
				msg = fmt.Sprintf("ref changed from %q to %q: the ref of a Realm Note never changes", b.Ref, h.Ref)
			case h.Type != b.Type && !withdrawn:
				msg = fmt.Sprintf("type changed from %q to %q: the only change of type is withdrawing an exclusion to reference", b.Type, h.Type)
			case withdrawn && h.Content != b.Content:
				msg = "content changed: withdrawing an exclusion keeps its content"
			}
		} else {
			checkNewNote(asNote, res, notePath)
			checkContributor("Realm Note", h.AddedBy, contributors, res, notePath)
			if h.Type == entity.NoteTypeReference && h.Ref != "" {
				msg = "a new reference has a ref: only a withdrawn exclusion is a reference with a ref"
			}
		}
		if msg != "" {
			res.Add(result.Diagnostic{
				Module:   module,
				Code:     "RD029",
				Severity: result.Error,
				Message:  fmt.Sprintf("Realm Note %s: %s (NTE-035)", h.ID, msg),
				Path:     notePath,
			})
		}
	}
	for _, b := range baseNotes {
		if !kept[b.ID] {
			res.Add(result.Diagnostic{
				Module:   module,
				Code:     "RD014",
				Severity: result.Error,
				Message:  fmt.Sprintf("Realm Note %q (type %q) removed: withdraw or revise it in place instead of deleting (NTE-009)", b.ID, b.Type),
				Path:     path + "/notes/" + b.ID,
			})
		}
	}
}

func addReadError(res *result.Result, path string, err error) {
	res.Add(result.Diagnostic{
		Module:   module,
		Code:     "RD000",
		Severity: result.Error,
		Message:  "failed to read " + path + " to compare Realms: " + err.Error(),
		Path:     path,
	})
}
