package rulelint

import (
	"context"
	"strings"
	"testing"

	"github.com/SteerSpec/strspc-manager/src/result"
)

// RSTHSH-008: a number in an Entity file is written as decimal digits only.
func TestRL050_NonDigitNumber(t *testing.T) {
	file := `{"entity":{"id":"TST","title":"T"},"rule_set":{"version":"1.0.0","timestamp":"2026-01-01T00:00:00Z","hash":null},` +
		`"rules":[{"id":"TST-001","revision":REV,"state":"D","body":"The system MUST log.","added_by":"github:a","added_at":"2026-01-01"}],"notes":[]}`
	for _, tc := range []struct {
		rev  string
		want bool
	}{
		{"10", false},
		{"0", false},
		{"-0", true},
		{"-1", true},
	} {
		t.Run(tc.rev, func(t *testing.T) {
			res := New().LintBytes(context.Background(), []byte(strings.Replace(file, "REV", tc.rev, 1)))
			var got []result.Diagnostic
			for _, d := range res.Diagnostics {
				if d.Code == "RL050" {
					got = append(got, d)
				}
			}
			if (len(got) > 0) != tc.want {
				t.Fatalf("RL050 = %v, want %v: %v", got, tc.want, res.Diagnostics)
			}
			if !tc.want {
				return
			}
			d := got[0]
			if d.Severity != result.Error || d.Path != "TST/rules[0].revision" ||
				!strings.Contains(d.Message, tc.rev) || !strings.Contains(d.Message, "RSTHSH-008") {
				t.Errorf("RL050 = %+v", d)
			}
		})
	}
}
