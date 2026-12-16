package entityops

import (
	"strings"
	"testing"

	"github.com/SteerSpec/strspc-manager/src/entity"
	"github.com/SteerSpec/strspc-manager/src/rulelint"
)

// supersededFile returns a code Realm's file whose TST-001 is in state old and
// whose TST-002, a Draft, supersedes it.
func supersededFile(t *testing.T, old string) *entity.File {
	t.Helper()
	f := makeFileWithRule(t, entity.StatePublished)
	id, err := SupersedeRule(f, "TST-001", "The system MUST log every request.", "github:alice")
	if err != nil {
		t.Fatal(err)
	}
	if id != "TST-002" {
		t.Fatalf("successor %s", id)
	}
	f.Rules[0].State = old
	return f
}

// hasRL056 reports whether rule-lint reports RL056 (RULST-014) on f.
func hasRL056(t *testing.T, f *entity.File) bool {
	t.Helper()
	for _, d := range rulelint.New().LintFile(f).Diagnostics {
		if d.Code == "RL056" {
			return true
		}
	}
	return false
}

// PromoteOptions.TerminateSuperseded terminates, outside a Standard Realm,
// the Published rule the promoted rule supersedes in the same change
// (RULST-012), so the change leaves no superseded rule Published (RULST-014).
func TestPromoteRuleWith_TerminateSuperseded(t *testing.T) {
	code := &entity.RealmMeta{ID: "dev.test.code", Title: "C", Version: "1.0.0"}
	tests := []struct {
		name      string
		file      func(t *testing.T) *entity.File
		rule      string
		realm     *entity.RealmMeta
		wantErr   string            // a substring; empty for success
		wantState map[string]string // states after the call, by rule ID
	}{
		{
			name: "code Realm: D→P terminates the Published rule it supersedes",
			file: func(t *testing.T) *entity.File { return supersededFile(t, entity.StatePublished) },
			rule: "TST-002", realm: code,
			wantState: map[string]string{"TST-001": entity.StateTerminated, "TST-002": entity.StatePublished},
		},
		{
			name:      "no Realm: D→P terminates the Published rule it supersedes",
			file:      func(t *testing.T) *entity.File { return supersededFile(t, entity.StatePublished) },
			rule:      "TST-002",
			wantState: map[string]string{"TST-001": entity.StateTerminated, "TST-002": entity.StatePublished},
		},
		{
			name: "P→I terminates a Published rule it supersedes, after the change that published it",
			file: func(t *testing.T) *entity.File {
				f := supersededFile(t, entity.StatePublished)
				f.Rules[1].State = entity.StatePublished
				return f
			},
			rule:      "TST-002",
			wantState: map[string]string{"TST-001": entity.StateTerminated, "TST-002": entity.StateImplemented},
		},
		{
			name: "a rule that supersedes none is refused, and nothing changes",
			file: func(t *testing.T) *entity.File { return makeFileWithRule(t, entity.StateDraft) },
			rule: "TST-001", realm: code,
			wantErr:   "supersedes no rule",
			wantState: map[string]string{"TST-001": entity.StateDraft},
		},
		{
			name: "a superseded rule not in the file is refused, and nothing changes",
			file: func(t *testing.T) *entity.File {
				f := supersededFile(t, entity.StatePublished)
				missing := "TST-009"
				f.Rules[1].Supersedes = &missing
				return f
			},
			rule:      "TST-002",
			wantErr:   `"TST-009" not found`,
			wantState: map[string]string{"TST-001": entity.StatePublished, "TST-002": entity.StateDraft},
		},
		{
			name: "a rule that supersedes itself is refused, and nothing changes",
			file: func(t *testing.T) *entity.File {
				f := makeFileWithRule(t, entity.StatePublished)
				self := "TST-001"
				f.Rules[0].Supersedes = &self
				return f
			},
			rule:      "TST-001",
			wantErr:   "RUL-034",
			wantState: map[string]string{"TST-001": entity.StatePublished},
		},
		{
			name: "a rule that supersedes itself through another is refused, and nothing changes",
			file: func(t *testing.T) *entity.File {
				f := supersededFile(t, entity.StatePublished)
				back := "TST-002"
				f.Rules[0].Supersedes = &back // TST-001 → TST-002 → TST-001
				return f
			},
			rule:      "TST-002",
			wantErr:   "RUL-034",
			wantState: map[string]string{"TST-001": entity.StatePublished, "TST-002": entity.StateDraft},
		},
		{
			name: "a loop further down the chain is refused, and nothing changes",
			file: func(t *testing.T) *entity.File {
				f := supersededFile(t, entity.StatePublished)
				self := "TST-001"
				f.Rules[0].Supersedes = &self // TST-002 → TST-001 → TST-001
				return f
			},
			rule:      "TST-002",
			wantErr:   "RUL-034",
			wantState: map[string]string{"TST-001": entity.StatePublished, "TST-002": entity.StateDraft},
		},
		{
			name: "an Implemented superseded rule is refused, and nothing changes",
			file: func(t *testing.T) *entity.File { return supersededFile(t, entity.StateImplemented) },
			rule: "TST-002", realm: code,
			wantErr:   "RULST-012",
			wantState: map[string]string{"TST-001": entity.StateImplemented, "TST-002": entity.StateDraft},
		},
		{
			name: "a Retired superseded rule is refused, and nothing changes",
			file: func(t *testing.T) *entity.File { return supersededFile(t, entity.StateRetired) },
			rule: "TST-002", realm: code,
			wantErr:   "RULST-012",
			wantState: map[string]string{"TST-001": entity.StateRetired, "TST-002": entity.StateDraft},
		},
		{
			name: "a Terminated superseded rule is refused, and nothing changes",
			file: func(t *testing.T) *entity.File { return supersededFile(t, entity.StateTerminated) },
			rule: "TST-002", realm: code,
			wantErr:   "RULST-012",
			wantState: map[string]string{"TST-001": entity.StateTerminated, "TST-002": entity.StateDraft},
		},
		{
			name: "an override with no acknowledgement is refused, and the superseded rule stays Published",
			file: func(t *testing.T) *entity.File {
				f := supersededFile(t, entity.StatePublished)
				target := "dev.example.lib:BASE-001"
				f.Entity.Inherits = "dev.example.lib:BASE"
				f.Rules[1].Overrides = &target
				return f
			},
			rule:      "TST-002",
			wantErr:   "RUL-022",
			wantState: map[string]string{"TST-001": entity.StatePublished, "TST-002": entity.StateDraft},
		},
		{
			name: "Standard Realm: a rule that supersedes none is refused, and nothing changes",
			file: func(t *testing.T) *entity.File {
				f := publishedWith(t)
				f.Rules[0].State = entity.StateDraft
				return f
			},
			rule: "V01S01-001", realm: asvs(),
			wantErr:   "supersedes no rule",
			wantState: map[string]string{"V01S01-001": entity.StateDraft},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f := tc.file(t)
			base := cloneFile(t, f)
			base.RuleSet.Timestamp = "2000-01-01T00:00:00Z" // RD009 wants it to move
			before := cloneFile(t, f)
			err := PromoteRuleWith(f, tc.rule, PromoteOptions{Realm: tc.realm, TerminateSuperseded: true})
			switch {
			case tc.wantErr == "" && err != nil:
				t.Fatalf("unexpected error: %v", err)
			case tc.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tc.wantErr)):
				t.Fatalf("error %v, want one containing %s", err, tc.wantErr)
			}
			for id, want := range tc.wantState {
				r, ferr := findRule(f, id)
				if ferr != nil {
					t.Fatal(ferr)
				}
				if r.State != want {
					t.Errorf("%s state %q, want %q", id, r.State, want)
				}
			}
			if err != nil {
				if f.RuleSet.Version != before.RuleSet.Version || f.RuleSet.Timestamp != before.RuleSet.Timestamp {
					t.Errorf("a refusal changed the rule set: %s %s, was %s %s",
						f.RuleSet.Version, f.RuleSet.Timestamp, before.RuleSet.Version, before.RuleSet.Timestamp)
				}
				return
			}
			// One change, one minor bump: the promotion and the termination
			// are both minor (§2 version bumping).
			if want, _ := BumpMinor(before.RuleSet.Version); f.RuleSet.Version != want {
				t.Errorf("Version = %q, want %q", f.RuleSet.Version, want)
			}
			assertHashCurrent(t, f)
			checkChangePasses(t, base, f, tc.realm)
			if hasRL056(t, f) {
				t.Error("rule-lint reports RL056: a superseded rule is left Published")
			}
		})
	}
}

// Without TerminateSuperseded, a code Realm's promotion leaves the rule it
// supersedes Published, as before, and rule-lint reports RL056.
func TestPromoteRuleWith_TerminateSupersededOff(t *testing.T) {
	code := &entity.RealmMeta{ID: "dev.test.code", Title: "C", Version: "1.0.0"}
	for _, promote := range map[string]func(*entity.File) error{
		"PromoteRule":     func(f *entity.File) error { return PromoteRule(f, "TST-002") },
		"PromoteRuleWith": func(f *entity.File) error { return PromoteRuleWith(f, "TST-002", PromoteOptions{Realm: code}) },
	} {
		f := supersededFile(t, entity.StatePublished)
		if err := promote(f); err != nil {
			t.Fatal(err)
		}
		if f.Rules[0].State != entity.StatePublished || f.Rules[1].State != entity.StatePublished {
			t.Errorf("states %q, %q, want P, P", f.Rules[0].State, f.Rules[1].State)
		}
		if !hasRL056(t, f) {
			t.Error("rule-lint does not report RL056 on a Published superseded rule")
		}
	}
}

// In a Standard Realm TerminateSuperseded changes nothing for a fix: one
// entering Published terminates the rule it supersedes either way
// (STDRLM-013), and any other state of that rule is refused with the same
// error (STDRLM-017). A rule that supersedes none, or whose chain loops, is
// refused with the option, as elsewhere (TestPromoteRuleWith_TerminateSuperseded).
func TestPromoteRuleWith_TerminateSupersededStandard(t *testing.T) {
	for _, old := range []string{entity.StatePublished, entity.StateImplemented, entity.StateRetired, entity.StateTerminated} {
		t.Run(old, func(t *testing.T) {
			var errs [2]error
			var files [2]*entity.File
			for i, terminate := range []bool{false, true} {
				f := publishedWith(t)
				if _, err := SupersedeRuleWith(f, "V01S01-001", "The system MUST encode all output.", "github:alice", SupersedeOptions{Realm: asvs()}); err != nil {
					t.Fatal(err)
				}
				f.Rules[0].State = old
				errs[i] = PromoteRuleWith(f, "V01S01-002", PromoteOptions{Realm: asvs(), TerminateSuperseded: terminate})
				files[i] = f
			}
			if (errs[0] == nil) != (errs[1] == nil) || (errs[0] != nil && errs[0].Error() != errs[1].Error()) {
				t.Fatalf("errors differ: %v, %v", errs[0], errs[1])
			}
			for i := range files[0].Rules {
				if a, b := files[0].Rules[i].State, files[1].Rules[i].State; a != b {
					t.Errorf("%s state %q without the option, %q with it", files[0].Rules[i].ID, a, b)
				}
			}
			if a, b := files[0].RuleSet.Version, files[1].RuleSet.Version; a != b {
				t.Errorf("version %q without the option, %q with it", a, b)
			}
		})
	}
}

// The option refuses a `supersedes` loop in a Standard Realm too (RUL-034):
// a fix whose Published predecessor supersedes it back is not promoted.
func TestPromoteRuleWith_TerminateSupersededStandardLoop(t *testing.T) {
	f := publishedWith(t)
	if _, err := SupersedeRuleWith(f, "V01S01-001", "The system MUST encode all output.", "github:alice", SupersedeOptions{Realm: asvs()}); err != nil {
		t.Fatal(err)
	}
	back := "V01S01-002"
	f.Rules[0].Supersedes = &back
	err := PromoteRuleWith(f, "V01S01-002", PromoteOptions{Realm: asvs(), TerminateSuperseded: true})
	if err == nil || !strings.Contains(err.Error(), "RUL-034") {
		t.Fatalf("err = %v, want a RUL-034 refusal", err)
	}
	if f.Rules[0].State != entity.StatePublished || f.Rules[1].State != entity.StateDraft {
		t.Errorf("states %q, %q, want P, D", f.Rules[0].State, f.Rules[1].State)
	}
}
