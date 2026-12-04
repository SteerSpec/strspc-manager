package rulelint

import (
	"context"
	"strings"
	"testing"
)

// ENTUQID-004: an Entity Unique Identifier holds only the upper-case letters
// A to Z and the digits 0 to 9, so a lower-case letter is RL003.
func TestRL003_LowerCaseEUID(t *testing.T) {
	for _, id := range []string{"Abc", "abc", "TSt"} {
		t.Run(id, func(t *testing.T) {
			data := []byte(`{"entity":{"id":"` + id + `","title":"T"},"rule_set":{"version":"1.0.0","timestamp":"2026-01-01T00:00:00Z"},"rules":[],"notes":[]}`)
			res := New().LintBytes(context.Background(), data)
			found := false
			for _, d := range res.Diagnostics {
				if d.Code == "RL003" {
					found = true
					if !strings.Contains(d.Message, "ENTUQID-004") {
						t.Errorf("RL003 message = %q, want it to cite ENTUQID-004", d.Message)
					}
				}
			}
			if !found {
				t.Fatalf("no RL003 for %q: %v", id, res.Diagnostics)
			}
		})
	}
}
