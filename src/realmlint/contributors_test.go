package realmlint

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SteerSpec/strspc-manager/src/result"
)

// contributorRealm copies the parent and `sync` sub-realm fixture, leaves out
// the sub-realm's language (RM017), and sets the contributors of each
// manifest; nil leaves the key out, and json.RawMessage("null") writes null.
func contributorRealm(t *testing.T, parent, sub any) string {
	t.Helper()
	dir := t.TempDir()
	src := filepath.Join(testdataPath(t), "invalid", "sub_realm_language")
	if err := os.CopyFS(dir, os.DirFS(src)); err != nil {
		t.Fatal(err)
	}
	set := func(path string, contributors any) {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var m map[string]any
		if err := json.Unmarshal(data, &m); err != nil {
			t.Fatal(err)
		}
		realm := m["realm"].(map[string]any)
		delete(realm, "language")
		if contributors != nil {
			realm["contributors"] = contributors
		}
		if data, err = json.Marshal(m); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	set(filepath.Join(dir, "realm.json"), parent)
	set(filepath.Join(dir, "sync", "realm.json"), sub)
	return dir
}

func codeDiags(res *result.Result, code string) []result.Diagnostic {
	var out []result.Diagnostic
	for _, d := range res.Diagnostics {
		if d.Code == code {
			out = append(out, d)
		}
	}
	return out
}

func TestRM019_Contributors(t *testing.T) {
	tests := []struct {
		name    string
		list    []map[string]any
		wantMsg []string
	}{
		{"valid", []map[string]any{{"id": "github:pleberre", "email": "dev@example.com", "github_id": 1}, {"id": "github:steerspec-sync[bot]"}}, nil},
		{"handle", []map[string]any{{"id": "@pleberre"}}, []string{"contributors[0]", "CTRB-001"}},
		{"unlisted provider", []map[string]any{{"id": "gitlab:pleberre"}}, []string{"contributors[0]", "CTRB-002"}},
		{"repeated", []map[string]any{{"id": "github:pleberre"}, {"id": "github:PLeberre"}}, []string{"contributors[1]", `repeats "github:pleberre"`}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res := New().Lint(context.Background(), contributorRealm(t, tt.list, nil))
			got := codeDiags(res, "RM019")
			if tt.wantMsg == nil {
				if len(got) != 0 {
					t.Fatalf("RM019: %v", got)
				}
				if !res.OK() {
					t.Fatalf("not OK: %v", res.Diagnostics)
				}
				return
			}
			if len(got) != 1 || got[0].Severity != result.Error {
				t.Fatalf("RM019: %v", got)
			}
			for _, w := range tt.wantMsg {
				if !strings.Contains(got[0].Message, w) {
					t.Errorf("message %q lacks %q", got[0].Message, w)
				}
			}
			if filepath.Base(got[0].Path) != "realm.json" || strings.Contains(got[0].Path, "sync") {
				t.Errorf("path = %q, want the parent manifest", got[0].Path)
			}
		})
	}
}

// RM019 runs on a sub-realm's manifest too, and RM020 reports that it
// declares contributors at all.
func TestRM020_SubRealmContributors(t *testing.T) {
	res := New().Lint(context.Background(), contributorRealm(t,
		[]map[string]any{{"id": "github:pleberre"}},
		[]map[string]any{{"id": "pleberre"}}))
	for _, code := range []string{"RM019", "RM020"} {
		got := codeDiags(res, code)
		if len(got) != 1 || got[0].Severity != result.Error || !strings.HasSuffix(got[0].Path, filepath.Join("sync", "realm.json")) {
			t.Errorf("%s: %v", code, got)
		}
	}
	if got := codeDiags(res, "RM020"); len(got) == 1 {
		for _, id := range []string{"CTRB-006", "CTRB-010"} {
			if !strings.Contains(got[0].Message, id) {
				t.Errorf("RM020 message %q does not cite %s", got[0].Message, id)
			}
		}
	}

	// The key counts whatever its value, as for RM017.
	for name, sub := range map[string]any{"empty": []map[string]any{}, "null": json.RawMessage("null")} {
		res := New().Lint(context.Background(), contributorRealm(t, []map[string]any{{"id": "github:pleberre"}}, sub))
		if got := codeDiags(res, "RM020"); len(got) != 1 {
			t.Errorf("RM020 with %s contributors: %v", name, got)
		}
	}

	res = New().Lint(context.Background(), contributorRealm(t, []map[string]any{{"id": "github:pleberre"}}, nil))
	if got := codeDiags(res, "RM020"); len(got) != 0 {
		t.Errorf("RM020 without sub-realm contributors: %v", got)
	}
}

func TestRM036_SharedGitHubID(t *testing.T) {
	tests := []struct {
		name string
		list []map[string]any
		want [][]string // one entry per warning, the strings its message holds
	}{
		{"distinct ids", []map[string]any{{"id": "github:alice", "github_id": 1}, {"id": "github:bob", "github_id": 2}}, nil},
		{"no ids", []map[string]any{{"id": "github:alice"}, {"id": "github:bob"}}, nil},
		{"renamed", []map[string]any{{"id": "github:alice", "github_id": 7}, {"id": "github:alice-b", "github_id": 7}},
			[][]string{{"contributors[1]", `"github:alice-b"`, `"github:alice"`, "github_id 7", "CTRB-008", "CTRB-011"}}},
		{"three share one", []map[string]any{{"id": "github:a", "github_id": 7}, {"id": "github:b", "github_id": 7}, {"id": "github:c", "github_id": 7}},
			[][]string{{"contributors[1]", `"github:b"`, `"github:a"`}, {"contributors[2]", `"github:c"`, `"github:a"`}}},
		// A repeated login is one contributor, which RM019 reports.
		{"repeated login", []map[string]any{{"id": "github:alice", "github_id": 7}, {"id": "github:Alice", "github_id": 7}}, nil},
		// An id that is no contributor identifier is RM019's.
		{"invalid id", []map[string]any{{"id": "alice", "github_id": 7}, {"id": "github:alice", "github_id": 7}}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res := New().Lint(context.Background(), contributorRealm(t, tt.list, nil))
			got := codeDiags(res, "RM036")
			if len(got) != len(tt.want) {
				t.Fatalf("RM036: %v", got)
			}
			for i, d := range got {
				if d.Severity != result.Info {
					t.Errorf("severity = %v, want Info", d.Severity)
				}
				if filepath.Base(d.Path) != "realm.json" || strings.Contains(d.Path, "sync") {
					t.Errorf("path = %q, want the parent manifest", d.Path)
				}
				for _, w := range tt.want[i] {
					if !strings.Contains(d.Message, w) {
						t.Errorf("message %q lacks %q", d.Message, w)
					}
				}
			}
			if tt.want != nil && len(codeDiags(res, "RM019")) == 0 && !res.OK() {
				t.Errorf("a shared github_id alone fails the lint: %v", res.Diagnostics)
			}
			// A rename lists both logins for a while, so strict mode, which
			// promotes warnings, must not fail it either.
			strict := New(WithStrict(true)).Lint(context.Background(), contributorRealm(t, tt.list, nil))
			for _, d := range codeDiags(strict, "RM036") {
				if d.Severity != result.Info {
					t.Errorf("strict severity = %v, want Info", d.Severity)
				}
			}
		})
	}
}

// RM036 runs on a sub-realm's manifest too, beside RM020.
func TestRM036_SubRealm(t *testing.T) {
	res := New().Lint(context.Background(), contributorRealm(t,
		[]map[string]any{{"id": "github:pleberre"}},
		[]map[string]any{{"id": "github:alice", "github_id": 7}, {"id": "github:alice-b", "github_id": 7}}))
	got := codeDiags(res, "RM036")
	if len(got) != 1 || got[0].Severity != result.Info || !strings.HasSuffix(got[0].Path, filepath.Join("sync", "realm.json")) {
		t.Fatalf("RM036: %v", got)
	}
	if !strings.Contains(got[0].Message, `"github:alice-b"`) || !strings.Contains(got[0].Message, `"github:alice"`) {
		t.Errorf("message %q does not name both entries", got[0].Message)
	}
	if len(codeDiags(res, "RM020")) != 1 {
		t.Errorf("RM020: %v", codeDiags(res, "RM020"))
	}
}
