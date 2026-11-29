package rulediff

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SteerSpec/strspc-manager/src/entity"
	"github.com/SteerSpec/strspc-manager/src/result"
)

// entityJSON returns f as JSON.
func entityJSON(t *testing.T, f *entity.File) string {
	t.Helper()
	data, err := json.Marshal(f)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// CompareDir compares the entity files of the whole tree, sub-realms and
// other directories included, as `strspc diff` and its Realm checks do.
func TestCompareDir_ComparesFilesInSubdirectories(t *testing.T) {
	base := makeBase()
	head := makeHead(base)
	head.Rules[1].Body = "Edited published body" // RD002
	for _, dir := range []string{"app", "app/deeper", "notarealm"} {
		t.Run(dir, func(t *testing.T) {
			b := tree{"realm.json": codeParent, "app/realm.json": codeChild, dir + "/TSTENT.json": entityJSON(t, base)}
			h := tree{"realm.json": codeParent, "app/realm.json": codeChild, dir + "/TSTENT.json": entityJSON(t, head)}
			assertCodeSeverity(t, CompareDir(b.write(t), h.write(t)), "RD002", result.Error)
		})
	}
}

func TestCompareDir_NewFileInSubdirectory(t *testing.T) {
	head := makeBase() // its rules are past Draft: RD004 for a new file
	res := CompareDir(tree{"realm.json": codeParent}.write(t),
		tree{"realm.json": codeParent, "app/realm.json": codeChild, "app/TSTENT.json": entityJSON(t, head)}.write(t))
	assertHasCode(t, res, "RD004")
}

func TestCompareDir_DeletedFileInSubdirectory(t *testing.T) {
	baseDir := tree{"realm.json": codeParent, "app/realm.json": codeChild, "app/TSTENT.json": entityJSON(t, makeBase())}.write(t)
	res := CompareDir(baseDir, tree{"realm.json": codeParent, "app/realm.json": codeChild}.write(t))
	var found bool
	for _, d := range res.Diagnostics {
		if d.Code == "RD005" {
			found = true
			if !strings.HasSuffix(d.Message, "app/TSTENT.json") || d.Path != filepath.Join(baseDir, "app", "TSTENT.json") {
				t.Errorf("RD005 names %q at %q", d.Message, d.Path)
			}
		}
	}
	if !found {
		t.Errorf("no RD005: %v", res.Diagnostics)
	}
}

// Files are matched by their path, so a file moved to another directory is a
// deletion and a new file, as in `strspc diff`.
func TestCompareDir_MovedFileIsDeletedAndNew(t *testing.T) {
	data := entityJSON(t, makeBase())
	res := CompareDir(tree{"realm.json": codeParent, "app/realm.json": codeChild, "TSTENT.json": data}.write(t),
		tree{"realm.json": codeParent, "app/realm.json": codeChild, "app/TSTENT.json": data}.write(t))
	assertHasCode(t, res, "RD005")
	assertHasCode(t, res, "RD004")
}

// _schema directories hold no entity files, at any depth.
func TestCompareDir_SkipsSchemaDirectories(t *testing.T) {
	base, head := makeBase(), makeHead(makeBase())
	head.Rules[1].Body = "Edited published body"
	for _, dir := range []string{"_schema", "app/_schema"} {
		t.Run(dir, func(t *testing.T) {
			res := CompareDir(tree{"realm.json": codeParent, "app/realm.json": codeChild, dir + "/TSTENT.json": entityJSON(t, base)}.write(t),
				tree{"realm.json": codeParent, "app/realm.json": codeChild, dir + "/TSTENT.json": entityJSON(t, head)}.write(t))
			if !res.OK() {
				t.Errorf("a file under %s was compared: %v", dir, res.Diagnostics)
			}
		})
	}
}

// A base index.json holding rules in a subdirectory is compared too.
func TestCompareDir_BaseIndexHoldingRulesInSubdirectory(t *testing.T) {
	const acc = `{"entity":{"id":"ACC"},"rule_set":{"version":"1.0.0","timestamp":"2026-01-01T00:00:00Z","hash":null},"rules":[{"id":"ACC-001","revision":0,"state":"I","body":"MUST hold","added_by":"github:a","added_at":"2026-01-01"}]}`
	res := CompareDir(tree{"realm.json": codeParent, "app/realm.json": codeChild, "app/index.json": acc}.write(t),
		tree{"realm.json": codeParent, "app/realm.json": codeChild}.write(t))
	assertHasCode(t, res, "RD005")
}

// A link in head below the root is refused once.
func TestCompareDir_NestedLinkIsOneRD000(t *testing.T) {
	headDir := tree{"realm.json": codeParent, "app/realm.json": codeChild}.write(t)
	link(t, headDir, "app/TSTENT.json", filepath.Join(headDir, "realm.json"))
	res := CompareDir(tree{"realm.json": codeParent, "app/realm.json": codeChild}.write(t), headDir)
	if n := countCode(res, "RD000"); n != 1 {
		t.Errorf("got %d RD000, want 1: %v", n, res.Diagnostics)
	}
}

// The list is base's: a change can't list its own author to pass RD023, as
// for Realm Notes.
func TestCompareDir_ContributorsComeFromBase(t *testing.T) {
	base := makeBase()
	head := makeHead(base)
	head.Rules = append(head.Rules, entity.Rule{ID: "TSTENT-009", State: "D", Body: "New rule", AddedBy: "github:intruder", AddedAt: "2026-03-24"})
	given := WithContributors([]entity.Contributor{{ID: "github:given"}})
	b := tree{"realm.json": codeRealm, "app/realm.json": `{"realm":{"id":"x.y","contributors":[{"id":"github:own"}]}}`, "app/TSTENT.json": entityJSON(t, base)}
	for name, manifest := range map[string]string{
		"author added":   `{"realm":{"id":"x.y","contributors":[{"id":"github:own"},{"id":"github:intruder"}]}}`,
		"list removed":   `{"realm":{"id":"x.y"}}`,
		"manifest moved": "",
	} {
		t.Run(name, func(t *testing.T) {
			h := tree{"realm.json": codeRealm, "app/TSTENT.json": entityJSON(t, head)}
			if manifest != "" {
				h["app/realm.json"] = manifest
			}
			assertHasCode(t, CompareDir(b.write(t), h.write(t), given), "RD023")
		})
	}
}

// RD023 checks a nested Realm's new rules against its own contributors, or
// its parent's for a sub-realm (CTRB-006), and the WithContributors list for a
// Realm that declares none.
func TestCompareDir_ContributorsOfEachFilesRealm(t *testing.T) {
	newRule := func(addedBy string) string {
		base := makeBase()
		head := makeHead(base)
		head.Rules = append(head.Rules, entity.Rule{ID: "TSTENT-009", State: "D", Body: "New rule", AddedBy: addedBy, AddedAt: "2026-03-24"})
		return entityJSON(t, head)
	}
	baseData := entityJSON(t, makeBase())
	given := WithContributors([]entity.Contributor{{ID: "github:given"}})
	for _, tc := range []struct {
		name, parent, child, addedBy string
		want                         bool
	}{
		{"own list, listed", codeRealm, `{"realm":{"id":"x.y","contributors":[{"id":"github:own"}]}}`, "github:own", false},
		{"own list, not listed", codeRealm, `{"realm":{"id":"x.y","contributors":[{"id":"github:own"}]}}`, "github:given", true},
		{"sub-realm uses the parent's", `{"realm":{"id":"a.b","contributors":[{"id":"github:parent"}]},"sub_realms":["app"]}`, `{"realm":{"id":"a.b.app","contributors":[{"id":"github:own"}]}}`, "github:parent", false},
		{"none declared uses the given list", codeRealm, `{"realm":{"id":"x.y"}}`, "github:given", false},
		{"none declared, not in the given list", codeRealm, `{"realm":{"id":"x.y"}}`, "github:other", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := tree{"realm.json": tc.parent, "app/realm.json": tc.child, "app/TSTENT.json": baseData}
			h := tree{"realm.json": tc.parent, "app/realm.json": tc.child, "app/TSTENT.json": newRule(tc.addedBy)}
			res := CompareDir(b.write(t), h.write(t), given)
			if got := countCode(res, "RD023") > 0; got != tc.want {
				t.Errorf("RD023 = %v, want %v: %v", got, tc.want, res.Diagnostics)
			}
		})
	}
}

// A root that is a link is walked as the directory it names, as before.
func TestCompareDir_LinkedRoots(t *testing.T) {
	base, head := makeBase(), makeHead(makeBase())
	head.Rules[1].Body = "Edited published body" // RD002
	b := tree{"realm.json": codeParent, "TSTENT.json": entityJSON(t, base), "app/realm.json": codeChild, "app/APP.json": entityJSON(t, base)}.write(t)
	h := tree{"realm.json": codeParent, "TSTENT.json": entityJSON(t, head), "app/realm.json": codeChild, "app/APP.json": entityJSON(t, head)}.write(t)
	links := t.TempDir()
	link(t, links, "base", b)
	link(t, links, "head", h)
	if n := countCode(CompareDir(filepath.Join(links, "base"), filepath.Join(links, "head")), "RD002"); n != 2 {
		t.Errorf("got %d RD002 through linked roots, want 2", n)
	}
}

// The root Realm's contributors in base apply to the files it holds, at the
// top and in directories that are no Realm, as for its Realm Notes.
func TestCompareDir_RootRealmContributors(t *testing.T) {
	base := makeBase()
	head := makeHead(base)
	head.Rules = append(head.Rules, entity.Rule{ID: "TSTENT-004", State: "D", Body: "New rule", AddedBy: "github:other", AddedAt: "2026-03-24"})
	root := `{"realm":{"id":"a.b","contributors":[{"id":"github:own"}]}}`
	for _, rel := range []string{"TSTENT.json", "other/TSTENT.json"} {
		t.Run(rel, func(t *testing.T) {
			res := CompareDir(tree{"realm.json": root, rel: entityJSON(t, base)}.write(t), tree{"realm.json": root, rel: entityJSON(t, head)}.write(t))
			assertHasCode(t, res, "RD023")
		})
	}
}

// A Realm the change adds is no Realm of base, so the list of the base Realm
// above it doesn't apply, unless its ID makes it that Realm's sub-realm
// (CTRB-006), as for Realm Notes. A file a change moves into another Realm
// must have its author listed for both.
func TestCompareDir_ContributorsOfAddedOrChangedRealms(t *testing.T) {
	base := makeBase()
	head := makeHead(base)
	head.Rules = append(head.Rules, entity.Rule{ID: "TSTENT-004", State: "D", Body: "New rule", AddedBy: "github:own", AddedAt: "2026-03-24"})
	given := WithContributors([]entity.Contributor{{ID: "github:given"}})
	root := `{"realm":{"id":"a.b","contributors":[{"id":"github:own"}]}}`
	for _, tc := range []struct {
		name       string
		base, head tree
		want       bool
	}{
		{"added Realm", tree{"realm.json": root, "app/TSTENT.json": entityJSON(t, base)},
			tree{"realm.json": root, "app/realm.json": `{"realm":{"id":"x.y"}}`, "app/TSTENT.json": entityJSON(t, head)}, true},
		{"added sub-realm", tree{"realm.json": root, "app/TSTENT.json": entityJSON(t, base)},
			tree{"realm.json": root, "app/realm.json": codeChild, "app/TSTENT.json": entityJSON(t, head)}, false},
		{"manifest removed", tree{"realm.json": root, "app/realm.json": `{"realm":{"id":"x.y","contributors":[{"id":"github:given"}]}}`, "app/TSTENT.json": entityJSON(t, base)},
			tree{"realm.json": root, "app/TSTENT.json": entityJSON(t, head)}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			res := CompareDir(tc.base.write(t), tc.head.write(t), given)
			if got := countCode(res, "RD023") > 0; got != tc.want {
				t.Errorf("RD023 = %v, want %v: %v", got, tc.want, res.Diagnostics)
			}
		})
	}
}

// A manifest that can't be parsed doesn't turn RD023 off, and with no Realm
// above the file in base, the ID a head manifest sets doesn't choose the list
// alone: the caller's applies too.
func TestCompareDir_ContributorsFailClosed(t *testing.T) {
	base := makeBase()
	head := makeHead(base)
	head.Rules = append(head.Rules, entity.Rule{ID: "TSTENT-004", State: "D", Body: "New rule", AddedBy: "github:own", AddedAt: "2026-03-24"})
	given := WithContributors([]entity.Contributor{{ID: "github:given"}})
	other := `{"realm":{"id":"o.p","contributors":[{"id":"github:own"}]}}`
	for _, tc := range []struct {
		name       string
		base, head tree
	}{
		{"broken head manifest", tree{"app/TSTENT.json": entityJSON(t, base)},
			tree{"app/realm.json": `{`, "app/TSTENT.json": entityJSON(t, head)}},
		{"head names another base Realm", tree{"other/realm.json": other, "app/TSTENT.json": entityJSON(t, base)},
			tree{"other/realm.json": other, "app/realm.json": `{"realm":{"id":"o.p"}}`, "app/TSTENT.json": entityJSON(t, head)}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			assertHasCode(t, CompareDir(tc.base.write(t), tc.head.write(t), given), "RD023")
		})
	}
}

// A file a change takes out of every Realm is checked against the caller's
// list too, not only its base Realm's.
func TestCompareDir_FileLeavingAllRealms(t *testing.T) {
	base := makeBase()
	head := makeHead(base)
	head.Rules = append(head.Rules, entity.Rule{ID: "TSTENT-004", State: "D", Body: "New rule", AddedBy: "github:own", AddedAt: "2026-03-24"})
	given := WithContributors([]entity.Contributor{{ID: "github:given"}})
	app := `{"realm":{"id":"x.y","contributors":[{"id":"github:own"}]}}`
	res := CompareDir(tree{"app/realm.json": app, "app/TSTENT.json": entityJSON(t, base)}.write(t),
		tree{"app/TSTENT.json": entityJSON(t, head)}.write(t), given)
	assertHasCode(t, res, "RD023")
}
