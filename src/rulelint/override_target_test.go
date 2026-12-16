package rulelint

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SteerSpec/strspc-manager/src/entity"
	"github.com/SteerSpec/strspc-manager/src/result"
)

// overrideKid returns entity KID, which inherits BASE, with one rule per
// target in targets, KID-001 first. A target "~" makes a rule without
// overrides; a target prefixed ">" makes a rule that supersedes the rule
// before it.
func overrideKid(targets ...string) *entity.File {
	ef := &entity.File{
		Entity:  entity.Entity{ID: "KID", Title: "Kid", Inherits: "BASE"},
		RuleSet: entity.RuleSet{Version: "1.0.0", Timestamp: "2026-10-29"},
	}
	for i, target := range targets {
		r := entity.Rule{ID: ruleID("KID", i+1), State: entity.StateDraft, Body: "b", AddedBy: "t", AddedAt: "2026-10-29"}
		if strings.HasPrefix(target, ">") {
			prev := ruleID("KID", i)
			r.Supersedes = &prev
			target = target[1:]
		}
		if target != "~" {
			r.Overrides = &target
		}
		ef.Rules = append(ef.Rules, r)
	}
	return ef
}

func ruleID(euid string, n int) string {
	return fmt.Sprintf("%s-%03d", euid, n)
}

// overrideCase is an RL017 case for override targets written in different
// forms. realms nil means dev.app and its sub-realm dev.app.auth.
type overrideCase struct {
	name    string
	realms  []string
	ef      *entity.File
	want    int
	written []string
}

// overrideTargetCases are the RL017 cases for a rule ID written bare and
// qualified with a Realm of the tree.
var overrideTargetCases = []overrideCase{
	{"own realm qualified then bare", nil, overrideKid("dev.app:BASE-001", "BASE-001"), 1, []string{`"dev.app:BASE-001"`, `"BASE-001"`}},
	{"bare then own realm qualified", nil, overrideKid("BASE-001", "dev.app:BASE-001"), 1, []string{`"BASE-001"`, `"dev.app:BASE-001"`}},
	{"sub-realm qualified then bare", nil, overrideKid("dev.app.auth:BASE-001", "BASE-001"), 1, []string{`"dev.app.auth:BASE-001"`, `"BASE-001"`}},
	{"two tree realms", nil, overrideKid("dev.app.auth:BASE-001", "dev.app:BASE-001"), 1, []string{`"dev.app.auth:BASE-001"`, `"dev.app:BASE-001"`}},
	{"same spelling keeps one target in the message", nil, overrideKid("dev.app:BASE-001", "dev.app:BASE-001"), 1, []string{`both override "dev.app:BASE-001" and`}},
	{"other realm qualified", nil, overrideKid("dev.lib:BASE-001", "BASE-001"), 0, nil},
	{"realm that merely starts with the tree's ID", nil, overrideKid("dev.application:BASE-001", "BASE-001"), 0, nil},
	{"different rules", nil, overrideKid("dev.app:BASE-001", "BASE-002"), 0, nil},
	{"mixed forms in one line of supersession", nil, overrideKid("dev.app:BASE-001", ">BASE-001"), 0, nil},
	{"no realm known", []string{}, overrideKid("dev.app:BASE-001", "BASE-001"), 0, nil},
	{"empty realm ID matches nothing", []string{""}, overrideKid(":BASE-001", "BASE-001"), 0, nil},
	{"three spellings", nil, overrideKid("BASE-001", "dev.app:BASE-001", "dev.app.auth:BASE-001"), 2, nil},
}

func (tc overrideCase) linter() *Linter {
	if tc.realms != nil {
		return New(WithRealmIDs(tc.realms...))
	}
	return New(WithRealmIDs("dev.app", "dev.app.auth"))
}

func checkRL017(t *testing.T, entry string, res *result.Result, want int, written []string) {
	t.Helper()
	got := diagsWithCode(res, "RL017")
	if len(got) != want {
		t.Fatalf("%s: RL017 count = %d, want %d: %v", entry, len(got), want, got)
	}
	for _, w := range written {
		if !strings.Contains(got[0].Message, w) {
			t.Errorf("%s: RL017 message %q does not name %s", entry, got[0].Message, w)
		}
	}
}

func TestRL017_QualifiedTarget_LintFile(t *testing.T) {
	for _, tc := range overrideTargetCases {
		t.Run(tc.name, func(t *testing.T) {
			checkRL017(t, "LintFile", tc.linter().LintFile(tc.ef), tc.want, tc.written)
		})
	}
}

func TestRL017_QualifiedTarget_LintBytes(t *testing.T) {
	for _, tc := range overrideTargetCases {
		t.Run(tc.name, func(t *testing.T) {
			data, err := json.Marshal(tc.ef)
			if err != nil {
				t.Fatalf("marshal: %v", err)
			}
			checkRL017(t, "LintBytes", tc.linter().LintBytes(t.Context(), data), tc.want, tc.written)
		})
	}
}

func TestRL017_QualifiedTarget_LintFiles(t *testing.T) {
	for _, tc := range overrideTargetCases {
		t.Run(tc.name, func(t *testing.T) {
			data, err := json.Marshal(tc.ef)
			if err != nil {
				t.Fatalf("marshal: %v", err)
			}
			in := []FileInput{{Data: data, File: tc.ef}}
			l := tc.linter()
			checkRL017(t, "LintFiles", l.LintFiles(t.Context(), in)[0], tc.want, tc.written)
			checkRL017(t, "LintRealmFiles", l.LintRealmFiles(t.Context(), "", in)[0], tc.want, tc.written)
			// LintRealmFilesIn takes the realm IDs in place of the configured ones.
			realms := tc.realms
			if realms == nil {
				realms = []string{"dev.app", "dev.app.auth"}
			}
			checkRL017(t, "LintRealmFilesIn", New().LintRealmFilesIn(t.Context(), "", realms, in)[0], tc.want, tc.written)
		})
	}
}

// TestRL017_QualifiedTarget_SubEntity checks that a sub-entity's overrides
// are read against the same Realm as its file's.
func TestRL017_QualifiedTarget_SubEntity(t *testing.T) {
	sub := overrideKid("dev.app:BASE-001", "BASE-001")
	sub.Entity.ID, sub.Entity.Parent = "SUB", "TOP"
	for i := range sub.Rules {
		sub.Rules[i].ID = ruleID("SUB", i+1)
	}
	ef := &entity.File{
		Entity:      entity.Entity{ID: "TOP", Title: "Top"},
		RuleSet:     entity.RuleSet{Version: "1.0.0", Timestamp: "2026-10-29"},
		SubEntities: []entity.File{*sub},
	}
	checkRL017(t, "LintFile", New(WithRealmIDs("dev.app")).LintFile(ef), 1, []string{"SUB-001 and SUB-002"})
}

// writeRealm writes a manifest for id in dir, listing subs, and the entity
// files efs.
func writeRealm(t *testing.T, dir, id string, subs []string, efs ...*entity.File) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	manifest := map[string]any{
		"$schema":                "./_schema/realm.v1.schema.json",
		"realm":                  map[string]any{"id": id, "title": id, "version": "0.1.0"},
		"dependencies":           []any{},
		"rule_identifier_format": nil,
	}
	if len(subs) > 0 {
		manifest["sub_realms"] = subs
	}
	files := map[string]any{"realm.json": manifest}
	for _, ef := range efs {
		files[ef.Entity.ID+".json"] = ef
	}
	for name, v := range files {
		data, err := json.MarshalIndent(v, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// baseEntity is entity BASE with rules BASE-001 and BASE-002.
func baseEntity() *entity.File {
	ef := &entity.File{
		Entity:  entity.Entity{ID: "BASE", Title: "Base"},
		RuleSet: entity.RuleSet{Version: "1.0.0", Timestamp: "2026-10-29"},
	}
	for n := 1; n <= 2; n++ {
		ef.Rules = append(ef.Rules, entity.Rule{ID: ruleID("BASE", n), State: entity.StateImplemented, Body: "b", AddedBy: "t", AddedAt: "2026-10-29"})
	}
	return ef
}

func TestRL017_QualifiedTarget_LintDir(t *testing.T) {
	dir := t.TempDir()
	writeRealm(t, dir, "dev.app", nil, baseEntity(), overrideKid("dev.app:BASE-001", "BASE-001"))
	checkRL017(t, "LintDir", New().LintDir(context.Background(), dir), 1, []string{`"dev.app:BASE-001"`, `"BASE-001"`})
	checkRL017(t, "LintRealm", New().LintRealm(context.Background(), dir), 1, []string{`"dev.app:BASE-001"`, `"BASE-001"`})
}

// TestRL017_QualifiedTarget_LintDirNoManifest checks that a directory
// without a manifest uses the configured realm IDs, and none by default.
func TestRL017_QualifiedTarget_LintDirNoManifest(t *testing.T) {
	dir := t.TempDir()
	writeRealm(t, dir, "dev.app", nil, baseEntity(), overrideKid("dev.app:BASE-001", "BASE-001"))
	if err := os.Remove(filepath.Join(dir, "realm.json")); err != nil {
		t.Fatal(err)
	}
	checkRL017(t, "LintDir", New().LintDir(context.Background(), dir), 0, nil)
	checkRL017(t, "LintDir configured", New(WithRealmIDs("dev.app")).LintDir(context.Background(), dir), 1, nil)
	checkRL017(t, "LintRealm configured", New(WithRealmIDs("dev.app")).LintRealm(context.Background(), dir), 1, nil)
}

func TestRL017_QualifiedTarget_LintRealmSubRealm(t *testing.T) {
	dir := t.TempDir()
	writeRealm(t, dir, "dev.app", []string{"auth"}, baseEntity())
	kid := overrideKid("dev.app.auth:BASE-001", "dev.app:BASE-001", "BASE-002", "dev.lib:BASE-002")
	writeRealm(t, filepath.Join(dir, "auth"), "dev.app.auth", nil, kid)
	checkRL017(t, "LintRealm", New().LintRealm(context.Background(), dir), 1, []string{"KID-001 and KID-002", `"dev.app.auth:BASE-001"`, `"dev.app:BASE-001"`})
}

// TestRL016_QualifiedOwnRealmTarget checks that an overrides target
// qualified with a Realm the run scans is looked up as the bare ID, while one
// qualified with any other Realm is left to realm-resolve.
func TestRL016_QualifiedOwnRealmTarget(t *testing.T) {
	dir := t.TempDir()
	writeRealm(t, dir, "dev.app", nil, baseEntity(), overrideKid("dev.app:BASE-009", "dev.app:BASE-002", "dev.lib:BASE-009"))
	for name, res := range map[string]*result.Result{
		"LintDir":   New().LintDir(context.Background(), dir),
		"LintRealm": New().LintRealm(context.Background(), dir),
	} {
		got := diagsWithCode(res, "RL016")
		if len(got) != 1 || !strings.Contains(got[0].Message, `rule KID-001 overrides "dev.app:BASE-009"`) {
			t.Errorf("%s: RL016 = %v, want one for KID-001", name, got)
		}
	}
}

// inheritor returns entity id, which inherits target, with one rule.
func inheritor(id, target string) *entity.File {
	return &entity.File{
		Entity:  entity.Entity{ID: id, Title: id, Inherits: target},
		RuleSet: entity.RuleSet{Version: "1.0.0", Timestamp: "2026-10-29"},
		Rules:   []entity.Rule{{ID: ruleID(id, 1), State: entity.StateDraft, Body: "b", AddedBy: "t", AddedAt: "2026-10-29"}},
	}
}

// TestRL016_QualifiedOwnRealmInherits checks that an inherits target
// qualified with a Realm the run scans is looked up as the bare EUID, as an
// overrides target is, while one qualified with any other Realm is left to
// realm-resolve.
func TestRL016_QualifiedOwnRealmInherits(t *testing.T) {
	dir := t.TempDir()
	writeRealm(t, dir, "dev.app", nil, baseEntity(),
		inheritor("ONE", "dev.app:GONE"), inheritor("TWO", "dev.app:BASE"), inheritor("THREE", "dev.lib:GONE"), inheritor("FOUR", "GONE"))
	for name, res := range map[string]*result.Result{
		"LintDir":   New().LintDir(context.Background(), dir),
		"LintRealm": New().LintRealm(context.Background(), dir),
	} {
		got := diagsWithCode(res, "RL016")
		if len(got) != 2 {
			t.Fatalf("%s: RL016 = %v, want two, for ONE and FOUR", name, got)
		}
		msgs := got[0].Message + "\n" + got[1].Message
		for _, w := range []string{`entity ONE inherits "dev.app:GONE"`, `entity FOUR inherits "GONE"`} {
			if !strings.Contains(msgs, w) {
				t.Errorf("%s: RL016 %q does not hold %s", name, msgs, w)
			}
		}
	}
}

// TestRL018_QualifiedOwnRealmChain checks that RL018 follows an inherits
// target qualified with a Realm the run scans, in both forms of a cycle.
func TestRL018_QualifiedOwnRealmChain(t *testing.T) {
	for _, tc := range []struct{ name, a, b string }{
		{"qualified then bare", "dev.app:BBB", "AAA"},
		{"bare then qualified", "BBB", "dev.app:AAA"},
		{"both qualified", "dev.app:BBB", "dev.app:AAA"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			writeRealm(t, dir, "dev.app", nil, inheritor("AAA", tc.a), inheritor("BBB", tc.b))
			for name, res := range map[string]*result.Result{
				"LintDir":   New().LintDir(context.Background(), dir),
				"LintRealm": New().LintRealm(context.Background(), dir),
			} {
				got := diagsWithCode(res, "RL018")
				if len(got) == 0 || !strings.Contains(got[0].Message, "is cyclic") {
					t.Errorf("%s: RL018 = %v, want a cycle", name, got)
				}
			}
		})
	}
	// Another Realm's entity is not followed, even with the same EUID.
	dir := t.TempDir()
	writeRealm(t, dir, "dev.app", nil, inheritor("AAA", "dev.lib:BBB"), inheritor("BBB", "AAA"))
	if got := diagsWithCode(New().LintRealm(context.Background(), dir), "RL018"); len(got) != 0 {
		t.Errorf("other realm: RL018 = %v, want none", got)
	}
}

// TestRL018_QualifiedOwnRealmChain_LintFile checks the single-file paths,
// LintFile and LintBytes: a sub-entity that inherits its parent qualified
// with the configured Realm.
func TestRL018_QualifiedOwnRealmChain_LintFile(t *testing.T) {
	ef := inheritor("AAA", "dev.app:BBB")
	ef.SubEntities = []entity.File{*inheritor("BBB", "dev.app:AAA")}
	data, err := json.Marshal(ef)
	if err != nil {
		t.Fatal(err)
	}
	l := New(WithRealmIDs("dev.app"))
	for name, res := range map[string]*result.Result{
		"LintFile":  l.LintFile(ef),
		"LintBytes": l.LintBytes(context.Background(), data),
	} {
		got := diagsWithCode(res, "RL018")
		if len(got) == 0 || !strings.Contains(got[0].Message, "is cyclic") {
			t.Errorf("%s: RL018 = %v, want a cycle", name, got)
		}
	}
	// Without the Realm IDs, the qualified target is left to realm-resolve.
	if got := diagsWithCode(New().LintFile(ef), "RL018"); len(got) != 0 {
		t.Errorf("no realm IDs: RL018 = %v, want none", got)
	}
}
