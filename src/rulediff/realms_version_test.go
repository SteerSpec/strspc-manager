package rulediff

import (
	"fmt"
	"strings"
	"testing"

	"github.com/SteerSpec/strspc-manager/src/result"
)

func versioned(id, version string) string {
	return fmt.Sprintf(`{"realm":{"id":%q,"version":%q}}`, id, version)
}

func versionedParent(version string) string {
	return fmt.Sprintf(`{"realm":{"id":"a.b","version":%q},"sub_realms":["app"]}`, version)
}

// A change MUST NOT lower a Realm's version, by semver precedence
// (RLMMNFST-019), wherever its manifest is.
func TestCompareRealms_VersionLowered(t *testing.T) {
	for _, tc := range []struct {
		name       string
		base, head tree
		path       string
		from, to   string
	}{
		{"patch", tree{"realm.json": versioned("a.b", "1.2.3")}, tree{"realm.json": versioned("a.b", "1.2.2")}, "realm.json", "1.2.3", "1.2.2"},
		{"to 0.0.1", tree{"realm.json": versioned("a.b", "1.28.0")}, tree{"realm.json": versioned("a.b", "0.0.1")}, "realm.json", "1.28.0", "0.0.1"},
		{"numeric not lexical", tree{"realm.json": versioned("a.b", "1.10.0")}, tree{"realm.json": versioned("a.b", "1.9.0")}, "realm.json", "1.10.0", "1.9.0"},
		{"to a pre-release", tree{"realm.json": versioned("a.b", "2.0.0")}, tree{"realm.json": versioned("a.b", "2.0.0-rc.1")}, "realm.json", "2.0.0", "2.0.0-rc.1"},
		{"sub-realm", tree{"realm.json": versionedParent("1.0.0"), childManifest: versioned("a.b.app", "1.1.0")}, tree{"realm.json": versionedParent("1.0.0"), childManifest: versioned("a.b.app", "1.0.0")}, childManifest, "1.1.0", "1.0.0"},
		{"manifest moved", tree{"realm.json": versioned("a.b", "2.0.0")}, tree{"rules/realm.json": versioned("a.b", "1.0.0")}, "rules/realm.json", "2.0.0", "1.0.0"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			res := compareTrees(t, tc.base, tc.head)
			var got []result.Diagnostic
			for _, d := range res.Diagnostics {
				if d.Code == "RD035" {
					got = append(got, d)
				}
			}
			if len(got) != 1 {
				t.Fatalf("RD035: %v (all: %v)", got, res.Diagnostics)
			}
			d := got[0]
			if d.Severity != result.Error || d.Path != tc.path {
				t.Errorf("got %+v, want an Error at %s", d, tc.path)
			}
			for _, w := range []string{tc.from, tc.to, "RLMMNFST-019"} {
				if !strings.Contains(d.Message, w) {
					t.Errorf("message %q lacks %q", d.Message, w)
				}
			}
		})
	}
}

func TestCompareRealms_VersionNotLowered(t *testing.T) {
	for _, tc := range []struct {
		name       string
		base, head tree
	}{
		{"same", tree{"realm.json": versioned("a.b", "1.0.0")}, tree{"realm.json": versioned("a.b", "1.0.0")}},
		{"raised", tree{"realm.json": versioned("a.b", "1.0.0")}, tree{"realm.json": versioned("a.b", "1.0.1")}},
		{"pre-release released", tree{"realm.json": versioned("a.b", "2.0.0-rc.1")}, tree{"realm.json": versioned("a.b", "2.0.0")}},
		{"build part ignored", tree{"realm.json": versioned("a.b", "1.0.0+b2")}, tree{"realm.json": versioned("a.b", "1.0.0+b1")}},
		{"new Realm", tree{}, tree{"realm.json": versioned("a.b", "0.1.0")}},
		{"deleted", tree{"realm.json": versioned("a.b", "1.0.0")}, tree{}},
		{"another Realm", tree{"realm.json": versioned("a.b", "2.0.0")}, tree{"realm.json": versioned("a.c", "1.0.0")}},
		// RM007 and the schema report a version that isn't semver.
		{"base not semver", tree{"realm.json": versioned("a.b", "v2")}, tree{"realm.json": versioned("a.b", "1.0.0")}},
		{"head not semver", tree{"realm.json": versioned("a.b", "2.0.0")}, tree{"realm.json": versioned("a.b", "1.0")}},
		{"no version", tree{"realm.json": versioned("a.b", "2.0.0")}, tree{"realm.json": `{"realm":{"id":"a.b"}}`}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, d := range compareTrees(t, tc.base, tc.head).Diagnostics {
				if d.Code == "RD035" {
					t.Errorf("unexpected %+v", d)
				}
			}
		})
	}
}

// rd035 returns the RD035 diagnostics of res.
func rd035(res *result.Result) []result.Diagnostic {
	var got []result.Diagnostic
	for _, d := range res.Diagnostics {
		if d.Code == "RD035" {
			got = append(got, d)
		}
	}
	return got
}

// Two manifests of a tree may declare one realm ID, as a fixture copy does.
// Each is held to its own base version at its path, so the lower one isn't
// reported in every diff (bead strspc-manager-2m3j). A manifest at a path base
// held for no manifest of its ID is held to the highest version of those
// manifests of the ID that head no longer holds at their path, as it may have
// moved from any of them, or to the highest of all when none moved.
func TestCompareRealms_VersionSameRealmID(t *testing.T) {
	pair := tree{"realm.json": versioned("a.b", "1.2.0"), "sub/realm.json": versioned("a.b", "1.0.0")}
	for _, tc := range []struct {
		name       string
		base, head tree
		path, from string // the RD035 expected, if any
	}{
		{"unchanged", pair, pair, "", ""},
		{"root raised", pair, pair.with(tree{"realm.json": versioned("a.b", "1.3.0")}), "", ""},
		{"copy raised", pair, pair.with(tree{"sub/realm.json": versioned("a.b", "1.1.0")}), "", ""},
		{"copy lowered", pair, pair.with(tree{"sub/realm.json": versioned("a.b", "0.9.0")}), "sub/realm.json", "1.0.0"},
		{"root lowered to the copy's", pair, pair.with(tree{"realm.json": versioned("a.b", "1.0.0")}), "realm.json", "1.2.0"},
		{"copy moved", pair, tree{"realm.json": versioned("a.b", "1.2.0"), "new/realm.json": versioned("a.b", "1.0.0")}, "", ""},
		{"copy moved and lowered", pair, tree{"realm.json": versioned("a.b", "1.2.0"), "new/realm.json": versioned("a.b", "0.9.0")}, "new/realm.json", "1.0.0"},
		{"both moved into one", pair, tree{"new/realm.json": versioned("a.b", "1.0.0")}, "new/realm.json", "1.2.0"},
		{"lower copy added", tree{"realm.json": versioned("a.b", "1.2.0")}, pair, "sub/realm.json", "1.2.0"},
		{"ID changed in place to a lower copy", tree{"realm.json": versioned("a.b", "2.0.0"), "sub/realm.json": versioned("a.c", "1.0.0")}, tree{"realm.json": versioned("a.b", "2.0.0"), "sub/realm.json": versioned("a.b", "1.0.0")}, "sub/realm.json", "2.0.0"},
		// RM007 and the schema report it: a repair isn't held to the copy's.
		{"own base not semver", tree{"realm.json": versioned("a.b", "1.2.0"), "sub/realm.json": versioned("a.b", "v2")}, pair, "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := rd035(compareTrees(t, tc.base, tc.head))
			if tc.path == "" {
				if len(got) != 0 {
					t.Fatalf("unexpected RD035: %v", got)
				}
				return
			}
			if len(got) != 1 || got[0].Path != tc.path || !strings.Contains(got[0].Message, "from "+tc.from+" ") {
				t.Fatalf("RD035 = %v, want one at %s from %s", got, tc.path, tc.from)
			}
		})
	}
}

// A tree compared with itself is read once, as head: nothing changed.
func TestCompareRealms_VersionSameRealmIDSelf(t *testing.T) {
	dir := tree{"realm.json": versioned("a.b", "1.2.0"), "sub/realm.json": versioned("a.b", "1.0.0")}.write(t)
	if got := rd035(CompareRealms(dir, dir)); len(got) != 0 {
		t.Fatalf("unexpected RD035: %v", got)
	}
}

// The highest version a Realm's manifests declare must not go down either,
// whatever each manifest does: it is reported on the head manifest that
// declares the highest, unless that manifest is reported already.
func TestCompareRealms_VersionHighestOfID(t *testing.T) {
	pair := tree{"realm.json": versioned("a.b", "1.2.0"), "sub/realm.json": versioned("a.b", "1.0.0")}
	type want struct{ path, from string }
	for _, tc := range []struct {
		name       string
		base, head tree
		want       []want
	}{
		{"unchanged", pair, pair, nil},
		{"root deleted", pair, tree{"sub/realm.json": versioned("a.b", "1.0.0")}, []want{{"sub/realm.json", "1.2.0"}}},
		{"root lowered below the copy's", pair, pair.with(tree{"realm.json": versioned("a.b", "0.9.0")}), []want{{"realm.json", "1.2.0"}, {"sub/realm.json", "1.2.0"}}},
		{"root deleted, copy lowered", pair, tree{"sub/realm.json": versioned("a.b", "0.9.0")}, []want{{"sub/realm.json", "1.0.0"}}},
		{"copy moved and lowered", pair, tree{"realm.json": versioned("a.b", "1.2.0"), "new/realm.json": versioned("a.b", "0.9.0")}, []want{{"new/realm.json", "1.0.0"}}},
		{"root deleted, copy raised to it", pair, tree{"sub/realm.json": versioned("a.b", "1.2.0")}, nil},
		// RM007 and the schema report a version that isn't semver.
		{"highest not semver", pair, pair.with(tree{"realm.json": versioned("a.b", "v2")}), []want{{"sub/realm.json", "1.2.0"}}},
		{"none semver", pair, tree{"realm.json": versioned("a.b", "v2")}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := rd035(compareTrees(t, tc.base, tc.head))
			if len(got) != len(tc.want) {
				t.Fatalf("RD035 = %v, want %v", got, tc.want)
			}
			for i, w := range tc.want {
				if got[i].Path != w.path || !strings.Contains(got[i].Message, "from "+w.from+" ") {
					t.Errorf("RD035 %d = %+v, want one at %s from %s", i, got[i], w.path, w.from)
				}
			}
		})
	}
}
