package rulelint

import (
	"slices"
	"strings"
	"testing"

	"github.com/SteerSpec/strspc-manager/src/entity"
	"github.com/SteerSpec/strspc-manager/src/result"
)

// TestLintFile_OneAppliesToNote checks NTE-047: a rule holds at most one
// note of type applies_to, in the file's own entity and in a contained one.
func TestLintFile_OneAppliesToNote(t *testing.T) {
	type nt struct{ id, ruleRef, typ string }
	tests := []struct {
		name  string
		notes []nt
		sub   []nt     // notes of the contained entity SUB
		want  []string // paths reported by RL052, in order
	}{
		{"no notes", nil, nil, nil},
		{"one applies_to note", []nt{{"ABC-001/01", "ABC-001", "applies_to"}}, nil, nil},
		{"one applies_to note per rule", []nt{
			{"ABC-001/01", "ABC-001", "applies_to"},
			{"ABC-002/01", "ABC-002", "applies_to"},
		}, nil, nil},
		{"applies_to beside other types", []nt{
			{"ABC-001/01", "ABC-001", "applies_to"},
			{"ABC-001/02", "ABC-001", "rationale"},
			{"ABC-001/03", "ABC-001", "example"},
		}, nil, nil},
		{"two applies_to notes", []nt{
			{"ABC-001/01", "ABC-001", "applies_to"},
			{"ABC-001/02", "ABC-001", "applies_to"},
		}, nil, []string{"ABC/rules/ABC-001"}},
		{"three applies_to notes reported once", []nt{
			{"ABC-002/01", "ABC-002", "applies_to"},
			{"ABC-002/02", "ABC-002", "rationale"},
			{"ABC-002/03", "ABC-002", "applies_to"},
			{"ABC-002/04", "ABC-002", "applies_to"},
		}, nil, []string{"ABC/rules/ABC-002"}},
		{"two rules each with two", []nt{
			{"ABC-002/01", "ABC-002", "applies_to"},
			{"ABC-001/01", "ABC-001", "applies_to"},
			{"ABC-002/02", "ABC-002", "applies_to"},
			{"ABC-001/02", "ABC-001", "applies_to"},
		}, nil, []string{"ABC/rules/ABC-001", "ABC/rules/ABC-002"}},
		{"contained entity", nil, []nt{
			{"SUB-001/01", "SUB-001", "applies_to"},
			{"SUB-001/02", "SUB-001", "applies_to"},
		}, []string{"ABC > SUB/rules/SUB-001"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			file := &entity.File{
				Entity: entity.Entity{ID: "ABC", Title: "ABC"},
				Rules: []entity.Rule{
					{ID: "ABC-001", State: "D", Body: "MUST hold."},
					{ID: "ABC-002", State: "P", Body: "MUST hold."},
				},
				SubEntities: []entity.File{{
					Entity: entity.Entity{ID: "SUB", Title: "SUB", Parent: "ABC"},
					Rules:  []entity.Rule{{ID: "SUB-001", State: "I", Body: "MUST hold."}},
				}},
			}
			for _, n := range tt.notes {
				file.Notes = append(file.Notes, entity.Note{ID: n.id, RuleRef: n.ruleRef, Type: n.typ, Content: "x"})
			}
			for _, n := range tt.sub {
				file.SubEntities[0].Notes = append(file.SubEntities[0].Notes, entity.Note{ID: n.id, RuleRef: n.ruleRef, Type: n.typ, Content: "x"})
			}
			var got []string
			for _, d := range New().LintFile(file).Diagnostics {
				if d.Code != "RL052" {
					continue
				}
				if d.Severity != result.Error || !strings.Contains(d.Message, "NTE-047") {
					t.Errorf("RL052 = %v, want an Error citing NTE-047", d)
				}
				got = append(got, d.Path)
			}
			if !slices.Equal(got, tt.want) {
				t.Errorf("RL052 on %q, want %q", got, tt.want)
			}
		})
	}
}
