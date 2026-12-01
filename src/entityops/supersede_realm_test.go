package entityops

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/SteerSpec/strspc-manager/src/entity"
)

// publishedWith returns an entity file whose rule V01S01-001 is Published with
// the clause V1.1.1 and the profiles L1 and L2.
func publishedWith(t *testing.T) *entity.File {
	t.Helper()
	f := standardFile(t)
	id, err := AddRuleWith(f, "The system MUST encode output.", "github:alice", AddRuleOptions{Clause: "V1.1.1", Profiles: []string{"L1", "L2"}, Realm: asvs()})
	if err != nil {
		t.Fatal(err)
	}
	if err := PromoteRule(f, id); err != nil {
		t.Fatal(err)
	}
	return f
}

// SupersedeRuleWith keeps the clause and profiles in a Standard Realm
// (STDRLM-009, STDRLM-012) and drops them elsewhere, so the successor of a
// code Realm's rule that has them, which RUL-017 forbids, has neither.
func TestSupersedeRuleWith(t *testing.T) {
	code := &entity.RealmMeta{ID: "dev.test.code", Title: "C", Version: "1.0.0"}
	tests := []struct {
		name     string
		realm    *entity.RealmMeta
		clause   string
		profiles []string
	}{
		{"Standard Realm", asvs(), "V1.1.1", []string{"L1", "L2"}},
		{"code Realm", code, "", nil},
		{"no Realm", nil, "", nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f := publishedWith(t)
			id, err := SupersedeRuleWith(f, "V01S01-001", "The system MUST encode all output.", "github:alice", SupersedeOptions{Realm: tc.realm})
			if err != nil {
				t.Fatal(err)
			}
			r, err := findRule(f, id)
			if err != nil {
				t.Fatal(err)
			}
			if r.Clause != tc.clause || !reflect.DeepEqual(r.Profiles, tc.profiles) {
				t.Errorf("successor clause %q, profiles %q; want %q, %q", r.Clause, r.Profiles, tc.clause, tc.profiles)
			}
			if r.State != entity.StateDraft || r.Supersedes == nil || *r.Supersedes != "V01S01-001" {
				t.Errorf("successor = %+v", r)
			}
			if old := f.Rules[0]; old.Clause != "V1.1.1" || len(old.Profiles) != 2 {
				t.Errorf("the superseded rule lost its clause or profiles: %+v", old)
			}
		})
	}
	// STDRLM-017 r2: a Draft rule of a Standard Realm supersedes only a
	// Published rule. A code Realm still supersedes an Implemented or a
	// Retired one.
	for _, state := range []string{entity.StateImplemented, entity.StateRetired} {
		t.Run("Standard Realm refuses a "+state+" rule", func(t *testing.T) {
			f := publishedWith(t)
			f.Rules[0].State = state
			version := f.RuleSet.Version
			_, err := SupersedeRuleWith(f, "V01S01-001", "x", "github:alice", SupersedeOptions{Realm: asvs()})
			if err == nil || !strings.Contains(err.Error(), "STDRLM-017") {
				t.Fatalf("error %v, want one citing STDRLM-017", err)
			}
			if len(f.Rules) != 1 || f.RuleSet.Version != version {
				t.Errorf("a refusal changed the file: %d rules, version %s", len(f.Rules), f.RuleSet.Version)
			}
		})
		t.Run("code Realm supersedes a "+state+" rule", func(t *testing.T) {
			f := publishedWith(t)
			f.Rules[0].State = state
			if _, err := SupersedeRuleWith(f, "V01S01-001", "x", "github:alice", SupersedeOptions{Realm: code}); err != nil {
				t.Fatal(err)
			}
		})
	}
	t.Run("errors as SupersedeRule", func(t *testing.T) {
		f := publishedWith(t)
		if _, err := SupersedeRuleWith(f, "V01S01-009", "x", "github:alice", SupersedeOptions{}); err == nil {
			t.Error("superseding a missing rule passed")
		}
	})
}

// SupersedeRuleWith records Overrides on the successor outside a Standard
// Realm, and refuses it in one (STDRLM-022), leaving the file as it was. An
// empty Overrides declares none. The successor that cures a Standard Realm
// rule declaring overrides is one without them.
func TestSupersedeRuleWith_Overrides(t *testing.T) {
	code := &entity.RealmMeta{ID: "dev.test.code", Title: "C", Version: "1.0.0"}
	published := func(t *testing.T) *entity.File {
		t.Helper()
		f := standardFile(t)
		if _, err := AddRule(f, "The system MUST encode output.", "github:alice"); err != nil {
			t.Fatal(err)
		}
		if err := PromoteRule(f, "V01S01-001"); err != nil {
			t.Fatal(err)
		}
		return f
	}
	t.Run("code Realm", func(t *testing.T) {
		f := published(t)
		id, err := SupersedeRuleWith(f, "V01S01-001", "x", "github:alice", SupersedeOptions{Overrides: "dev.other:BASE-001", Realm: code})
		if err != nil {
			t.Fatal(err)
		}
		r, err := findRule(f, id)
		if err != nil {
			t.Fatal(err)
		}
		if r.Overrides == nil || *r.Overrides != "dev.other:BASE-001" {
			t.Errorf("overrides = %v, want dev.other:BASE-001", r.Overrides)
		}
	})
	t.Run("empty declares none", func(t *testing.T) {
		f := publishedWith(t)
		overrides := "dev.other:BASE-001"
		f.Rules[0].Overrides = &overrides
		id, err := SupersedeRuleWith(f, "V01S01-001", "x", "github:alice", SupersedeOptions{Realm: asvs()})
		if err != nil {
			t.Fatal(err)
		}
		r, err := findRule(f, id)
		if err != nil {
			t.Fatal(err)
		}
		if r.Overrides != nil {
			t.Errorf("overrides = %q, want none", *r.Overrides)
		}
	})
	tests := []struct {
		name string
		f    func(*testing.T) *entity.File
		opts SupersedeOptions
		want string
	}{
		{"Standard Realm", publishedWith, SupersedeOptions{Overrides: "BASE-001", Realm: asvs()}, "STDRLM-022"},
		{"not a rule ID", published, SupersedeOptions{Overrides: "dev.other:base-1", Realm: code}, "<EUID>-NNN"},
	}
	for _, tt := range tests {
		t.Run("refused: "+tt.name, func(t *testing.T) {
			f := tt.f(t)
			before, err := json.Marshal(f)
			if err != nil {
				t.Fatal(err)
			}
			_, err = SupersedeRuleWith(f, "V01S01-001", "x", "github:alice", tt.opts)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("err = %v, want one citing %s", err, tt.want)
			}
			if after, _ := json.Marshal(f); string(after) != string(before) {
				t.Error("the file changed")
			}
		})
	}
}
