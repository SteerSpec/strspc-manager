package coverage

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/SteerSpec/strspc-manager/src/entity"
	"github.com/SteerSpec/strspc-manager/src/realmresolve"
)

// A sub-realm MUST NOT repeat a dependency its parent declares (RLM-027), so
// when it pins another transcription of the parent's Standard Realm, the
// tree realm-resolve builds keeps the parent's, and a reference the sub-realm
// declares itself reads the parent's clause list.
func TestLinked_SubRealmRepeatingParentPin(t *testing.T) {
	base := t.TempDir()
	writeStandardRealm(t, filepath.Join(base, "std")) // V1, V2, V3 and V5.
	next := &entity.RealmFile{Realm: entity.RealmMeta{ID: stdID, Title: "S", Version: "2.0.0", Kind: entity.KindStandard, Edition: "5.0.0"}}
	writeJSON(t, filepath.Join(base, "std-next", "realm.json"), next)
	writeJSON(t, filepath.Join(base, "std-next", "V.json"), &entity.File{Entity: entity.Entity{ID: "V", Title: "V"}, Rules: []entity.Rule{clauseRule("V-001", entity.StatePublished, "V1")}})

	dir := filepath.Join(base, "app")
	rf := &entity.RealmFile{
		Realm:        entity.RealmMeta{ID: "dev.test.app", Title: "A", Version: "1.0.0"},
		Dependencies: []entity.RealmDep{{RealmID: stdID, Version: "1.0.0", Source: "../std/"}},
		SubRealms:    []string{"team"},
	}
	writeJSON(t, filepath.Join(dir, "realm.json"), rf)
	team := &entity.RealmFile{
		Realm:        entity.RealmMeta{ID: "dev.test.app.team", Title: "T", Version: "1.0.0", Standards: []entity.StandardRef{linkedASVS}},
		Dependencies: []entity.RealmDep{{RealmID: stdID, Version: "2.0.0", Source: "../../std-next/"}},
	}
	writeJSON(t, filepath.Join(dir, "team", "realm.json"), team)

	res, diags := realmresolve.New(realmresolve.WithSourceRoot(base)).Resolve(context.Background(), rf, dir)
	if !diags.OK() {
		t.Fatalf("resolve: %v", diags.Diagnostics)
	}
	links := NewLinks()
	if err := links.AddTree(dir, rf, res); err != nil {
		t.Fatal(err)
	}
	app := file("APP", nil,
		[]entity.Rule{rule("APP-001", entity.StateImplemented), rule("APP-002", entity.StateDraft), rule("APP-003", entity.StateImplemented)},
		map[string][]string{"APP-001": {"owasp.asvs:V1"}, "APP-002": {"owasp.asvs:V2"}, "APP-003": {"owasp.asvs:V3"}})
	r := Compute([]*realmresolve.Inheritance{entityIn(filepath.Join(dir, "team"), app, team.Realm.Standards)}, WithLinks(links))
	// The parent's list: V1 and V3 covered of V1, V2, V3 and V5, not V1 of
	// the sub-realm's V1 alone.
	checkFigures(t, r, "- owasp.asvs/ 2/4", "APP owasp.asvs/ 2/4")
}
