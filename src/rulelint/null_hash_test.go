package rulelint

import (
	"context"
	"strings"
	"testing"

	"github.com/SteerSpec/strspc-manager/src/entity"
	"github.com/SteerSpec/strspc-manager/src/result"
)

// RSTHSH-007: the hash of a Rule Set must be the Rule Set Hash of its Entity,
// so a null one is reported, for the file's own Entity and for each contained
// Entity at any depth.
func TestRL049_NullHash(t *testing.T) {
	tests := []struct {
		name string
		edit func(top *entity.File)
		want []string
	}{
		{"all hashes set", nil, nil},
		{"own hash null", func(top *entity.File) {
			top.RuleSet.Hash = nil
		}, []string{"TOP/rule_set.hash"}},
		{"contained hash null", func(top *entity.File) {
			top.SubEntities[0].SubEntities[0].RuleSet.Hash = nil
		}, []string{"TOP > MID > LEAF/rule_set.hash"}},
		{"every hash null", func(top *entity.File) {
			top.RuleSet.Hash = nil
			top.SubEntities[0].RuleSet.Hash = nil
			top.SubEntities[0].SubEntities[0].RuleSet.Hash = nil
		}, []string{"TOP/rule_set.hash", "TOP > MID/rule_set.hash", "TOP > MID > LEAF/rule_set.hash"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res := New().LintBytes(context.Background(), nestedHashedFile(t, tt.edit))
			if got := rl049Paths(t, res); strings.Join(got, "|") != strings.Join(tt.want, "|") {
				t.Fatalf("RL049 paths:\n got %q\nwant %q\n%v", got, tt.want, res.Diagnostics)
			}
		})
	}
}

// A hash left out of the file is reported as a null one is.
func TestRL049_MissingHash(t *testing.T) {
	data := []byte(`{"entity":{"id":"TST","title":"T"},"rule_set":{"version":"1.0.0","timestamp":"2026-01-01T00:00:00Z"},"rules":[],"notes":[]}`)
	res := New().LintBytes(context.Background(), data)
	if got := rl049Paths(t, res); strings.Join(got, "|") != "TST/rule_set.hash" {
		t.Fatalf("RL049 paths = %q: %v", got, res.Diagnostics)
	}
}

// rl049Paths returns the paths of res's RL049 diagnostics, checking each is
// an Error that cites RSTHSH-007.
func rl049Paths(t *testing.T, res *result.Result) []string {
	t.Helper()
	var got []string
	for _, d := range res.Diagnostics {
		if d.Code != "RL049" {
			continue
		}
		if d.Severity != result.Error {
			t.Errorf("RL049 severity = %s, want Error", d.Severity)
		}
		if !strings.Contains(d.Message, "missing or null") || !strings.Contains(d.Message, "RSTHSH-007") {
			t.Errorf("RL049 message = %q", d.Message)
		}
		got = append(got, d.Path)
	}
	return got
}
