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

// supersedesFile builds an entity ABC holding rules given as id, state and
// the rule each names in supersedes ("" for none).
func supersedesFile(rules [][3]string) *entity.File {
	file := &entity.File{Entity: entity.Entity{ID: "ABC", Title: "ABC"}}
	for _, r := range rules {
		rule := entity.Rule{ID: r[0], State: r[1], Body: "MUST hold."}
		if r[2] != "" {
			s := r[2]
			rule.Supersedes = &s
		}
		file.Rules = append(file.Rules, rule)
	}
	return file
}

// reportedBy returns the rules code reports on file, in order, and checks
// each is an Error citing cite.
func reportedBy(t *testing.T, file *entity.File, code, cite string) []string {
	t.Helper()
	var got []string
	for _, d := range New().LintFile(file).Diagnostics {
		if d.Code != code {
			continue
		}
		if d.Severity != result.Error || !strings.Contains(d.Message, cite) {
			t.Errorf("%s = %v, want an Error citing %s", code, d, cite)
		}
		got = append(got, d.Path[strings.LastIndex(d.Path, "/")+1:])
	}
	return got
}

// TestLintFile_SupersedesDraftOrAbandoned checks RUL-033: the supersedes of a
// rule, in any state, names no Draft or Abandoned rule. A rule naming itself
// is RL055's; a target outside the entity is RL012's and RL025's.
func TestLintFile_SupersedesDraftOrAbandoned(t *testing.T) {
	tests := []struct {
		name  string
		rules [][3]string
		want  []string // rules reported by RL054, in order
	}{
		{"Draft names Draft", [][3]string{{"ABC-001", "D", ""}, {"ABC-002", "D", "ABC-001"}}, []string{"ABC-002"}},
		{"Draft names Abandoned", [][3]string{{"ABC-001", "A", ""}, {"ABC-002", "D", "ABC-001"}}, []string{"ABC-002"}},
		{"Published names Draft", [][3]string{{"ABC-001", "D", ""}, {"ABC-002", "P", "ABC-001"}}, []string{"ABC-002"}},
		{"Abandoned names Draft", [][3]string{{"ABC-001", "D", ""}, {"ABC-002", "A", "ABC-001"}}, []string{"ABC-002"}},
		{"Terminated names Abandoned", [][3]string{{"ABC-001", "A", ""}, {"ABC-002", "T", "ABC-001"}}, []string{"ABC-002"}},
		{"Draft names Published", [][3]string{{"ABC-001", "P", ""}, {"ABC-002", "D", "ABC-001"}}, nil},
		{"Draft names Implemented", [][3]string{{"ABC-001", "I", ""}, {"ABC-002", "D", "ABC-001"}}, nil},
		{"Implemented names Retired", [][3]string{{"ABC-001", "R", ""}, {"ABC-002", "I", "ABC-001"}}, nil},
		{"Published names Terminated", [][3]string{{"ABC-001", "T", ""}, {"ABC-002", "P", "ABC-001"}}, nil},
		{"Draft names itself", [][3]string{{"ABC-001", "D", "ABC-001"}}, nil},
		{"target not in the entity", [][3]string{{"ABC-001", "D", "ABC-009"}}, nil},
		{"no supersedes", [][3]string{{"ABC-001", "D", ""}}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := reportedBy(t, supersedesFile(tt.rules), "RL054", "RUL-033")
			if !slices.Equal(got, tt.want) {
				t.Errorf("RL054 on %v, want %v", got, tt.want)
			}
		})
	}
}

// TestLintFile_SupersedesItself checks RUL-034: no rule, in any state,
// supersedes itself, directly or through other rules. A rule that leads into
// a cycle without being on it does not supersede itself.
func TestLintFile_SupersedesItself(t *testing.T) {
	tests := []struct {
		name  string
		rules [][3]string
		want  []string // rules reported by RL055, in order
	}{
		{"Draft names itself", [][3]string{{"ABC-001", "D", "ABC-001"}}, []string{"ABC-001"}},
		{"Terminated names itself", [][3]string{{"ABC-001", "T", "ABC-001"}}, []string{"ABC-001"}},
		{"two Published name each other", [][3]string{{"ABC-001", "P", "ABC-002"}, {"ABC-002", "P", "ABC-001"}}, []string{"ABC-001", "ABC-002"}},
		{"cycle of three", [][3]string{{"ABC-001", "R", "ABC-003"}, {"ABC-002", "A", "ABC-001"}, {"ABC-003", "I", "ABC-002"}}, []string{"ABC-001", "ABC-002", "ABC-003"}},
		{"leads into a cycle", [][3]string{{"ABC-001", "D", "ABC-002"}, {"ABC-002", "D", "ABC-003"}, {"ABC-003", "D", "ABC-002"}}, []string{"ABC-002", "ABC-003"}},
		{"leads into a self-loop", [][3]string{{"ABC-001", "D", "ABC-002"}, {"ABC-002", "D", "ABC-002"}}, []string{"ABC-002"}},
		{"chain", [][3]string{{"ABC-001", "R", ""}, {"ABC-002", "I", "ABC-001"}, {"ABC-003", "P", "ABC-002"}}, nil},
		{"chain to a missing rule", [][3]string{{"ABC-001", "D", "ABC-009"}}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := reportedBy(t, supersedesFile(tt.rules), "RL055", "RUL-034")
			if !slices.Equal(got, tt.want) {
				t.Errorf("RL055 on %v, want %v", got, tt.want)
			}
		})
	}
}

// TestLintFile_SupersededPublished checks RULST-014: a superseded rule, one
// that a Published, Implemented, Retired or Terminated rule names in
// supersedes (RUL-032), is not Published. A Draft or Abandoned rule naming it
// does not supersede it, and a rule naming itself is RL055's.
func TestLintFile_SupersededPublished(t *testing.T) {
	tests := []struct {
		name  string
		rules [][3]string
		want  []string // rules reported by RL056, in order
	}{
		{"Published superseded by Published", [][3]string{{"ABC-001", "P", ""}, {"ABC-002", "P", "ABC-001"}}, []string{"ABC-001"}},
		{"Published superseded by Implemented", [][3]string{{"ABC-001", "P", ""}, {"ABC-002", "I", "ABC-001"}}, []string{"ABC-001"}},
		{"Published superseded by Retired", [][3]string{{"ABC-001", "P", ""}, {"ABC-002", "R", "ABC-001"}}, []string{"ABC-001"}},
		{"Published superseded by Terminated", [][3]string{{"ABC-001", "P", ""}, {"ABC-002", "T", "ABC-001"}}, []string{"ABC-001"}},
		{"Published named by Draft", [][3]string{{"ABC-001", "P", ""}, {"ABC-002", "D", "ABC-001"}}, nil},
		{"Published named by Abandoned", [][3]string{{"ABC-001", "P", ""}, {"ABC-002", "A", "ABC-001"}}, nil},
		{"Terminated superseded by Published", [][3]string{{"ABC-001", "T", ""}, {"ABC-002", "P", "ABC-001"}}, nil},
		{"Implemented superseded by Published", [][3]string{{"ABC-001", "I", ""}, {"ABC-002", "P", "ABC-001"}}, nil},
		{"Published names itself", [][3]string{{"ABC-001", "P", "ABC-001"}}, nil},
		{"two Published name each other", [][3]string{{"ABC-001", "P", "ABC-002"}, {"ABC-002", "P", "ABC-001"}}, []string{"ABC-001", "ABC-002"}},
		{"not superseded", [][3]string{{"ABC-001", "P", ""}}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := reportedBy(t, supersedesFile(tt.rules), "RL056", "RULST-014")
			if !slices.Equal(got, tt.want) {
				t.Errorf("RL056 on %v, want %v", got, tt.want)
			}
		})
	}
}
