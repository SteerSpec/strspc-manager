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
