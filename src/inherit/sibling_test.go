package inherit

import (
	"testing"

	"github.com/SteerSpec/strspc-manager/src/entity"
)

// TestEnforcedState_ImplementedSibling follows the table of #441 for RUL-021
// r2: a Published override of an Implemented R is enforced as Implemented only
// when no Implemented rule of its Entity replaces R. No row leaves B with
// neither rule enforced as Implemented.
func TestEnforcedState_ImplementedSibling(t *testing.T) {
	a := hop("core", "A", rule("A-001", "I", nil))
	for _, tt := range []struct {
		name         string
		s, s2        string
		s2Supersedes bool
		sSupersedes  bool
		want         map[string]string // enforced state of each rule present
	}{
		{"S Published", "P", "", false, false, map[string]string{"lib:B-001": "I"}},
		{"S Implemented, S2 Published", "I", "P", true, false, map[string]string{"lib:B-001": "I", "lib:B-002": "P"}},
		{"S Retired, S2 Published", "R", "P", true, false, map[string]string{"lib:B-002": "I"}},
		{"S and S2 Published", "P", "P", true, false, map[string]string{"lib:B-001": "I", "lib:B-002": "I"}},
		{"S Published, S2 Implemented", "P", "I", true, false, map[string]string{"lib:B-001": "P", "lib:B-002": "I"}},
		{"S and S2 Published, each superseding the other", "P", "P", true, true, map[string]string{"lib:B-001": "I", "lib:B-002": "I"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			s := rule("B-001", tt.s, ptr("core:A-001"))
			if tt.sSupersedes {
				s.Supersedes = ptr("B-002")
			}
			rules := []entity.Rule{s}
			if tt.s2 != "" {
				s2 := rule("B-002", tt.s2, ptr("core:A-001"))
				if tt.s2Supersedes {
					s2.Supersedes = ptr("B-001")
				}
				rules = append(rules, s2)
			}
			b := hop("lib", "B", rules...)
			got := Effective(b, []Hop{a}, nil)
			for id, want := range tt.want {
				if st := find(t, got, id).EnforcedState(); st != want {
					t.Errorf("%s enforced state = %q, want %q", id, st, want)
				}
			}
			// C inherits B: the inherited set agrees with B's own.
			inh := Inherited([]Hop{b, a})
			for id, want := range tt.want {
				if st := find(t, inh, id).EnforcedState(); st != want {
					t.Errorf("inherited %s enforced state = %q, want %q", id, st, want)
				}
			}
		})
	}
}
