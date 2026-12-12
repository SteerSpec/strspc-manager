package rulelint

import (
	"slices"
	"strings"
	"testing"

	"github.com/SteerSpec/strspc-manager/src/entity"
	"github.com/SteerSpec/strspc-manager/src/result"
)

// TestLintFile_SupersededImplemented checks RULST-015: an Implemented rule
// that is superseded, named in supersedes by a Published, Implemented, Retired
// or Terminated rule (RUL-032), needs a successor (RUL-042: named in
// supersedes, directly or through other rules) that is Draft or Published. An
// Abandoned successor is not waited for, nor are the rules that supersede it
// (RULST-015/01).
func TestLintFile_SupersededImplemented(t *testing.T) {
	type rl struct{ id, state, supersedes string }
	tests := []struct {
		name  string
		rules []rl
		want  []string // rules reported by RL051, in order
	}{
		{"successor Published", []rl{{"ABC-001", "I", ""}, {"ABC-002", "P", "ABC-001"}}, nil},
		{"successor Draft", []rl{{"ABC-001", "I", ""}, {"ABC-002", "D", "ABC-001"}}, nil},
		{"successor Implemented", []rl{{"ABC-001", "I", ""}, {"ABC-002", "I", "ABC-001"}}, []string{"ABC-001"}},
		{"named only by an Abandoned rule", []rl{{"ABC-001", "I", ""}, {"ABC-002", "A", "ABC-001"}}, nil},
		{"successors Implemented and Abandoned", []rl{{"ABC-001", "I", ""}, {"ABC-002", "I", "ABC-001"}, {"ABC-003", "A", "ABC-001"}}, []string{"ABC-001"}},
		{"successor Terminated, its successor Published", []rl{{"ABC-001", "I", ""}, {"ABC-002", "T", "ABC-001"}, {"ABC-003", "P", "ABC-002"}}, nil},
		{"one of two successors Published", []rl{{"ABC-001", "I", ""}, {"ABC-002", "A", "ABC-001"}, {"ABC-003", "P", "ABC-001"}}, nil},
		{"Published successor through another", []rl{{"ABC-001", "I", ""}, {"ABC-002", "I", "ABC-001"}, {"ABC-003", "P", "ABC-002"}}, nil},
		{"no live successor down the chain", []rl{{"ABC-001", "I", ""}, {"ABC-002", "I", "ABC-001"}, {"ABC-003", "R", "ABC-002"}}, []string{"ABC-001", "ABC-002"}},
		{"Published rule through an Abandoned one", []rl{{"ABC-001", "I", ""}, {"ABC-002", "A", "ABC-001"}, {"ABC-003", "P", "ABC-002"}}, nil},
		{"Published rule through an Abandoned one, beside an Implemented successor", []rl{{"ABC-001", "I", ""}, {"ABC-002", "I", "ABC-001"}, {"ABC-003", "A", "ABC-001"}, {"ABC-004", "P", "ABC-003"}}, []string{"ABC-001"}},
		{"superseded rule Retired", []rl{{"ABC-001", "R", ""}, {"ABC-002", "I", "ABC-001"}}, nil},
		{"not superseded", []rl{{"ABC-001", "I", ""}}, nil},
		{"names itself", []rl{{"ABC-001", "I", "ABC-001"}}, nil},
		{"cycle", []rl{{"ABC-001", "I", "ABC-002"}, {"ABC-002", "I", "ABC-001"}}, []string{"ABC-001", "ABC-002"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			file := &entity.File{Entity: entity.Entity{ID: "ABC", Title: "ABC"}}
			for _, r := range tt.rules {
				rule := entity.Rule{ID: r.id, State: r.state, Body: "MUST hold."}
				if r.supersedes != "" {
					s := r.supersedes
					rule.Supersedes = &s
				}
				file.Rules = append(file.Rules, rule)
			}
			var got []string
			for _, d := range New().LintFile(file).Diagnostics {
				if d.Code != "RL051" {
					continue
				}
				if d.Severity != result.Error || !strings.Contains(d.Message, "RULST-015") {
					t.Errorf("RL051 = %v, want an Error citing RULST-015", d)
				}
				got = append(got, d.Path[strings.LastIndex(d.Path, "/")+1:])
			}
			if !slices.Equal(got, tt.want) {
				t.Errorf("RL051 on %v, want %v", got, tt.want)
			}
		})
	}
}
