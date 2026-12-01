package rulediff

import (
	"strings"
	"testing"

	"github.com/SteerSpec/strspc-manager/src/entity"
)

// Each diagnostic cites the core rule it enforces: RUL-031 for a field changed
// in the change in which a rule leaves Draft, RUL-007 for one changed after,
// and RUL-027 for a revision that moves other than by one with an edit.
func TestDiff_DiagnosticsCiteTheirRule(t *testing.T) {
	leave := func(edit func(*entity.Rule)) func(*entity.Rule) {
		return func(r *entity.Rule) { edit(r); r.State = entity.StatePublished }
	}
	for _, tc := range []struct {
		name  string
		base  func(*entity.Rule)
		head  func(*entity.Rule)
		code  string
		cites string
	}{
		{"body as it leaves Draft", nil, leave(func(r *entity.Rule) { r.Body = "Changed body"; r.Revision = 1 }), "RD001", "(RUL-031)"},
		{"overrides as it leaves Draft", nil, leave(func(r *entity.Rule) { r.Overrides = ptr("OTHER-001"); r.Revision = 1 }), "RD001", "(RUL-031)"},
		{"supersedes as it leaves Draft", nil, leave(func(r *entity.Rule) { r.Supersedes = ptr("TSTENT-002"); r.Revision = 1 }), "RD024", "(RUL-031)"},
		{"clause as it leaves Draft", nil, leave(func(r *entity.Rule) { r.Clause = "1.1"; r.Revision = 1 }), "RD026", "(RUL-031)"},
		{"profiles as it leaves Draft", nil, leave(func(r *entity.Rule) { r.Profiles = []string{"L1"}; r.Revision = 1 }), "RD027", "(RUL-031)"},
		{"abandoned with a clause edit", nil, func(r *entity.Rule) { r.Clause, r.Revision, r.State = "1.1", 1, entity.StateAbandoned }, "RD026", "(RUL-031)"},
		{"supersedes after Draft", func(r *entity.Rule) { r.State = entity.StatePublished }, func(r *entity.Rule) { r.Supersedes = ptr("TSTENT-002") }, "RD024", "(RUL-007)"},
		{"clause after Draft", func(r *entity.Rule) { r.State = entity.StatePublished }, func(r *entity.Rule) { r.Clause = "1.1" }, "RD026", "(RUL-007)"},
		{"profiles after Draft", func(r *entity.Rule) { r.State = entity.StatePublished }, func(r *entity.Rule) { r.Profiles = []string{"L1"} }, "RD027", "(RUL-007)"},
		{"Draft edit, revision kept", nil, func(r *entity.Rule) { r.Body = "Changed body" }, "RD001", "(RUL-027)"},
		{"revision moved with no edit", nil, func(r *entity.Rule) { r.Revision = 1 }, "RD021", "(RUL-027)"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			base := makeBase()
			if tc.base != nil {
				tc.base(&base.Rules[0])
			}
			head := makeHead(base)
			tc.head(&head.Rules[0])
			var msgs []string
			for _, d := range New().Diff(base, head).Diagnostics {
				if d.Code == tc.code {
					msgs = append(msgs, d.Message)
				}
			}
			if len(msgs) == 0 {
				t.Fatalf("no %s", tc.code)
			}
			for _, m := range msgs {
				if !strings.HasSuffix(m, tc.cites) {
					t.Errorf("%s %q doesn't end with %s", tc.code, m, tc.cites)
				}
			}
		})
	}
}
