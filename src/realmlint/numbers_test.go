package realmlint

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SteerSpec/strspc-manager/src/result"
)

// RSTHSH-008: a number in a Realm manifest, a sub-realm's included, is
// written as decimal digits only.
func TestRM033_NonDigitNumber(t *testing.T) {
	manifest := func(id, rev, extra string) string {
		return `{"realm":{"id":"` + id + `","title":"T","version":"1.0.0"},` + extra +
			`"notes":[{"id":"1","type":"reference","content":"x","revision":` + rev + `,"added_by":"github:a","added_at":"2026-01-01"}]}`
	}
	for _, tc := range []struct {
		name, root, sub string
		want            []string
	}{
		{"digits", manifest("dev.t", "0", ""), "", nil},
		{"negative zero", manifest("dev.t", "-0", ""), "", []string{"realm.json"}},
		{"sub-realm", manifest("dev.t", "0", `"sub_realms":["s"],`), manifest("dev.t.s", "-1", ""), []string{"s/realm.json"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, "realm.json"), []byte(tc.root), 0o600); err != nil {
				t.Fatal(err)
			}
			if tc.sub != "" {
				if err := os.MkdirAll(filepath.Join(dir, "s"), 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(dir, "s", "realm.json"), []byte(tc.sub), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			res := New().Lint(context.Background(), dir)
			var got []string
			for _, d := range res.Diagnostics {
				if d.Code != "RM033" {
					continue
				}
				if d.Severity != result.Error || !strings.Contains(d.Message, "notes[0].revision") || !strings.Contains(d.Message, "RSTHSH-008") {
					t.Errorf("RM033 = %+v", d)
				}
				rel, _ := filepath.Rel(dir, d.Path)
				got = append(got, filepath.ToSlash(rel))
			}
			if strings.Join(got, "|") != strings.Join(tc.want, "|") {
				t.Fatalf("RM033 at %q, want %q: %v", got, tc.want, res.Diagnostics)
			}
		})
	}
}
