package entityops

import (
	"testing"

	"github.com/SteerSpec/strspc-manager/src/entity"
)

// TerminateRuleWith in a Standard Realm takes a Published rule to Terminated
// with no successor, as its rules never become Implemented (GH #453 4.5).
// Elsewhere, or with no Realm, it is TerminateRule.
func TestTerminateRuleWith(t *testing.T) {
	code := &entity.RealmMeta{ID: "dev.test.code", Title: "C", Version: "1.0.0"}
	for _, tc := range []struct {
		name  string
		state string
		realm *entity.RealmMeta
		want  string // "" for success
	}{
		{"standard P→T, no successor", entity.StatePublished, asvs(), ""},
		{"standard R→T", entity.StateRetired, asvs(), ""},
		{"standard D→T", entity.StateDraft, asvs(),
			`rule "TST-001" is in state "D": only a Published rule that is superseded, a Published rule of a Standard Realm, or a Retired rule can be terminated`},
		{"code P→T, no successor", entity.StatePublished, code,
			`rule "TST-001" is Published and no Published rule supersedes it (RULST-012)`},
		{"no Realm P→T, no successor", entity.StatePublished, nil,
			`rule "TST-001" is Published and no Published rule supersedes it (RULST-012)`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := makeFileWithRule(t, tc.state)
			version := f.RuleSet.Version
			err := TerminateRuleWith(f, "TST-001", TerminateOptions{Realm: tc.realm})
			if tc.want != "" {
				if err == nil || err.Error() != tc.want {
					t.Fatalf("error = %v, want %q", err, tc.want)
				}
				if f.Rules[0].State != tc.state || f.RuleSet.Version != version {
					t.Errorf("file changed on a refused termination: %q, %q", f.Rules[0].State, f.RuleSet.Version)
				}
				return
			}
			if err != nil {
				t.Fatalf("TerminateRuleWith: %v", err)
			}
			if f.Rules[0].State != entity.StateTerminated {
				t.Errorf("State = %q, want T", f.Rules[0].State)
			}
			if want, _ := BumpMinor(version); f.RuleSet.Version != want {
				t.Errorf("Version = %q, want %q", f.RuleSet.Version, want)
			}
			assertHashCurrent(t, f)
		})
	}
}
