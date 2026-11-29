package entityops

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/SteerSpec/strspc-manager/src/entity"
	"github.com/SteerSpec/strspc-manager/src/result"
	"github.com/SteerSpec/strspc-manager/src/rulediff"
	"github.com/SteerSpec/strspc-manager/src/rulelint"
)

// PromoteRuleWith in a Standard Realm refuses Implemented (STDRLM-010) and
// terminates the rule a fix supersedes when the fix enters Published
// (STDRLM-013). Elsewhere it is PromoteRule.
func TestPromoteRuleWith(t *testing.T) {
	code := &entity.RealmMeta{ID: "dev.test.code", Title: "C", Version: "1.0.0"}
	// fixed returns a file whose V01S01-001 is in state old and whose
	// V01S01-002, a Draft, supersedes it.
	fixed := func(t *testing.T, old string) *entity.File {
		t.Helper()
		f := publishedWith(t)
		id, err := SupersedeRuleWith(f, "V01S01-001", "The system MUST encode all output.", "github:alice", SupersedeOptions{Realm: asvs()})
		if err != nil {
			t.Fatal(err)
		}
		if id != "V01S01-002" {
			t.Fatalf("successor %s", id)
		}
		f.Rules[0].State = old
		return f
	}
	tests := []struct {
		name      string
		file      func(t *testing.T) *entity.File
		rule      string
		realm     *entity.RealmMeta
		wantErr   string            // a substring; empty for success
		wantState map[string]string // states after the call, by rule ID
	}{
		{
			name: "Standard Realm: Published does not enter Implemented",
			file: publishedWith, rule: "V01S01-001", realm: asvs(),
			wantErr:   "STDRLM-010",
			wantState: map[string]string{"V01S01-001": entity.StatePublished},
		},
		{
			name: "code Realm: Published enters Implemented",
			file: publishedWith, rule: "V01S01-001", realm: code,
			wantState: map[string]string{"V01S01-001": entity.StateImplemented},
		},
		{
			name: "no Realm: as PromoteRule",
			file: publishedWith, rule: "V01S01-001",
			wantState: map[string]string{"V01S01-001": entity.StateImplemented},
		},
		{
			name: "Standard Realm: a fix entering Published terminates the rule it supersedes",
			file: func(t *testing.T) *entity.File { return fixed(t, entity.StatePublished) }, rule: "V01S01-002", realm: asvs(),
			wantState: map[string]string{"V01S01-001": entity.StateTerminated, "V01S01-002": entity.StatePublished},
		},
		{
			name: "Standard Realm: a Retired superseded rule is terminated",
			file: func(t *testing.T) *entity.File { return fixed(t, entity.StateRetired) }, rule: "V01S01-002", realm: asvs(),
			wantState: map[string]string{"V01S01-001": entity.StateTerminated, "V01S01-002": entity.StatePublished},
		},
		{
			name: "Standard Realm: a Terminated superseded rule stays so",
			file: func(t *testing.T) *entity.File { return fixed(t, entity.StateTerminated) }, rule: "V01S01-002", realm: asvs(),
			wantState: map[string]string{"V01S01-001": entity.StateTerminated, "V01S01-002": entity.StatePublished},
		},
		{
			name: "Standard Realm: an Implemented superseded rule can't enter Terminated, so nothing changes",
			file: func(t *testing.T) *entity.File { return fixed(t, entity.StateImplemented) }, rule: "V01S01-002", realm: asvs(),
			wantErr:   "STDRLM-013",
			wantState: map[string]string{"V01S01-001": entity.StateImplemented, "V01S01-002": entity.StateDraft},
		},
		{
			name: "code Realm: the superseded rule is left as it is",
			file: func(t *testing.T) *entity.File { return fixed(t, entity.StatePublished) }, rule: "V01S01-002", realm: code,
			wantState: map[string]string{"V01S01-001": entity.StatePublished, "V01S01-002": entity.StatePublished},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f := tc.file(t)
			version := f.RuleSet.Version
			err := PromoteRuleWith(f, tc.rule, PromoteOptions{Realm: tc.realm})
			switch {
			case tc.wantErr == "" && err != nil:
				t.Fatalf("unexpected error: %v", err)
			case tc.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tc.wantErr)):
				t.Fatalf("error %v, want one citing %s", err, tc.wantErr)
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
			if bumped := f.RuleSet.Version != version; bumped != (err == nil) {
				t.Errorf("version %s to %s, with error %v: a promotion bumps it once, a refusal leaves it", version, f.RuleSet.Version, err)
			}
		})
	}
}

// The change PromoteRuleWith makes in a Standard Realm passes rule-diff, and
// leaves no RL041 or RL037 for rule-lint: the fix enters Published with its
// target Terminated (STDRLM-013, RULST-012).
func TestPromoteRuleWith_ChangePasses(t *testing.T) {
	f := publishedWith(t)
	if _, err := SupersedeRuleWith(f, "V01S01-001", "The system MUST encode all output.", "github:alice", SupersedeOptions{Realm: asvs()}); err != nil {
		t.Fatal(err)
	}
	base := cloneFile(t, f)
	base.RuleSet.Timestamp = "2000-01-01T00:00:00Z" // RD009 wants it to move
	if err := PromoteRuleWith(f, "V01S01-002", PromoteOptions{Realm: asvs()}); err != nil {
		t.Fatal(err)
	}
	for _, d := range rulediff.New().Diff(base, f).Diagnostics {
		if d.Severity == result.Error {
			t.Errorf("rule-diff: %v", d)
		}
	}
	for _, d := range rulelint.New(rulelint.WithRealmKind(entity.KindStandard)).LintFile(f).Diagnostics {
		if d.Code == "RL041" || d.Code == "RL037" {
			t.Errorf("rule-lint: %v", d)
		}
	}
}

// cloneFile deep-copies f through JSON.
func cloneFile(t *testing.T, f *entity.File) *entity.File {
	t.Helper()
	data, err := json.Marshal(f)
	if err != nil {
		t.Fatal(err)
	}
	var out entity.File
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatal(err)
	}
	return &out
}
