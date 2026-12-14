package rulelint

import (
	"slices"
	"strings"
	"testing"

	"github.com/SteerSpec/strspc-manager/src/entity"
	"github.com/SteerSpec/strspc-manager/src/result"
)

// TestLintFile_TimestampFormat checks RSTVRS-006: the timestamp of a rule
// set is written as YYYY-MM-DDThh:mm:ssZ, a UTC time (RSTVRS-003).
func TestLintFile_TimestampFormat(t *testing.T) {
	tests := []struct {
		name string
		ts   string
		ok   bool
	}{
		{"UTC", "2026-01-01T00:00:00Z", true},
		{"last second of a leap day", "2028-02-29T23:59:59Z", true},
		{"offset", "2026-01-01T00:00:00+05:00", false},
		{"zero offset", "2026-01-01T00:00:00+00:00", false},
		{"text after the seconds", "2026-01-01T00:00:00Zjunk", false},
		{"text after the seconds without Z", "2026-01-01T00:00:00 build 7", false},
		{"trailing newline", "2026-01-01T00:00:00Z\n", false},
		{"leading space", " 2026-01-01T00:00:00Z", false},
		{"fraction of a second", "2026-01-01T00:00:00.5Z", false},
		{"no Z", "2026-01-01T00:00:00", false},
		{"lowercase t", "2026-01-01t00:00:00Z", false},
		{"lowercase z", "2026-01-01T00:00:00z", false},
		{"space for T", "2026-01-01 00:00:00Z", false},
		{"no seconds", "2026-01-01T00:00Z", false},
		{"date only", "2026-01-01", false},
		{"empty", "", false},
		{"February 30", "2026-02-30T00:00:00Z", false},
		{"February 29 of a common year", "2026-02-29T00:00:00Z", false},
		{"month 13", "2026-13-01T00:00:00Z", false},
		{"hour 24", "2026-01-01T24:00:00Z", false},
		{"minute 60", "2026-01-01T00:60:00Z", false},
		{"second 60", "2026-01-01T00:00:60Z", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			file := &entity.File{
				Entity:  entity.Entity{ID: "ABC", Title: "ABC"},
				RuleSet: entity.RuleSet{Version: "1.0.0", Timestamp: tt.ts},
			}
			var want []string
			if !tt.ok {
				want = []string{"ABC/rule_set.timestamp"}
			}
			if got := rl053Paths(t, New().LintFile(file)); !slices.Equal(got, want) {
				t.Errorf("RL053 on %q, want %q", got, want)
			}
		})
	}
}

// A contained Entity's timestamp is checked too, at any depth.
func TestLintFile_TimestampFormatContained(t *testing.T) {
	const good, bad = "2026-01-01T00:00:00Z", "2026-01-01T00:00:00+01:00"
	nested := func(top, mid, leaf string) *entity.File {
		return &entity.File{
			Entity:  entity.Entity{ID: "TOP", Title: "T"},
			RuleSet: entity.RuleSet{Version: "1.0.0", Timestamp: top},
			SubEntities: []entity.File{{
				Entity:  entity.Entity{ID: "MID", Title: "M", Parent: "TOP"},
				RuleSet: entity.RuleSet{Version: "1.0.0", Timestamp: mid},
				SubEntities: []entity.File{{
					Entity:  entity.Entity{ID: "LEAF", Title: "L", Parent: "MID"},
					RuleSet: entity.RuleSet{Version: "1.0.0", Timestamp: leaf},
				}},
			}},
		}
	}
	tests := []struct {
		name string
		file *entity.File
		want []string
	}{
		{"all UTC", nested(good, good, good), nil},
		{"leaf with an offset", nested(good, good, bad), []string{"TOP > MID > LEAF/rule_set.timestamp"}},
		{"every one with an offset", nested(bad, bad, bad), []string{
			"TOP/rule_set.timestamp", "TOP > MID/rule_set.timestamp", "TOP > MID > LEAF/rule_set.timestamp",
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := rl053Paths(t, New().LintFile(tt.file)); !slices.Equal(got, tt.want) {
				t.Errorf("RL053 on %q, want %q", got, tt.want)
			}
		})
	}
}

// rl053Paths returns the paths of res's RL053 diagnostics, checking each is
// an Error that cites RSTVRS-006.
func rl053Paths(t *testing.T, res *result.Result) []string {
	t.Helper()
	var got []string
	for _, d := range res.Diagnostics {
		if d.Code != "RL053" {
			continue
		}
		if d.Severity != result.Error || !strings.Contains(d.Message, "RSTVRS-006") {
			t.Errorf("RL053 = %v, want an Error citing RSTVRS-006", d)
		}
		got = append(got, d.Path)
	}
	return got
}
