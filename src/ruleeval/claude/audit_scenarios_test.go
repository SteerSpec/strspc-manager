package claude_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/SteerSpec/strspc-manager/src/internal/replay"
	"github.com/SteerSpec/strspc-manager/src/ruleeval"
	"github.com/SteerSpec/strspc-manager/src/ruleeval/claude"
	"github.com/SteerSpec/strspc-manager/src/ruleeval/prompt"
)

// lintGo is a cobra command that sets Long, on line 9.
const lintGo = `package cmd

import "github.com/spf13/cobra"

func newLintCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "lint",
		Short: "Lint entity files",
		Long:  "Validate entity files against the SteerSpec schema and business rules.",
	}
}
`

// lintGoNoLong is lintGo without its Long description.
var lintGoNoLong = strings.Replace(lintGo, "\t\tLong:  \"Validate entity files against the SteerSpec schema and business rules.\",\n", "", 1)

// generatedGo is a Go file of n numbered declarations.
func generatedGo(n int) string {
	var b strings.Builder
	b.WriteString("package gen\n")
	for i := 2; i <= n; i++ {
		fmt.Fprintf(&b, "var generated%03d = %q\n", i, strings.Repeat("x", 20))
	}
	return b.String()
}

// isAuditRequest reports whether a request carries the audit system prompt.
func isAuditRequest(body string) bool { return strings.Contains(body, "SteerSpec rule auditor") }

func auditScenarios() []scenario {
	cmd := []ruleeval.RuleInput{rule("CMD-001", cobraLongRule)}
	lint := ruleeval.File{Path: "src/cmd/lint.go", Content: lintGo}
	compliant := func(w http.ResponseWriter, _ string, _ int) {
		writeJSON(w, 200, message("end_turn", verdictsText("CMD-001", "compliant"), nil))
	}
	return append([]scenario{
		{
			name:   "audit_compliant",
			inputs: cmd,
			files:  []ruleeval.File{lint},
			script: compliant,
			check: func(t *testing.T, resp *ruleeval.BatchResponse, err error, _ *claude.Provider, rt *replay.Transport) {
				if err != nil {
					t.Fatal(err)
				}
				if v := resp.Verdicts["CMD-001"]; v == nil || v.Verdict != ruleeval.Compliant || rt.Requests() != 1 {
					t.Fatalf("verdict = %+v after %d requests, want compliant after one", v, rt.Requests())
				}
			},
		},
		{
			name:   "audit_missing_violated",
			inputs: cmd,
			files:  []ruleeval.File{{Path: lint.Path, Content: lintGoNoLong}},
			// Something the rule requires is missing: the auditor answers
			// violated and cites the line of the command that lacks it.
			script: func(w http.ResponseWriter, body string, _ int) {
				if isDetailRequest(body) {
					writeJSON(w, 200, message("end_turn", detailText(
						"newLintCmd returns a cobra.Command without Long.", 0.9,
						locationJSON{File: "src/cmd/lint.go", Line: 6, Excerpt: "return &cobra.Command{"}), nil))
					return
				}
				writeJSON(w, 200, message("end_turn", verdictsText("CMD-001", "violated"), nil))
			},
			check: func(t *testing.T, resp *ruleeval.BatchResponse, err error, _ *claude.Provider, rt *replay.Transport) {
				if err != nil {
					t.Fatal(err)
				}
				v := resp.Verdicts["CMD-001"]
				if v == nil || v.Verdict != ruleeval.Violated || len(v.Evidence) != 1 || v.Evidence[0].Line != 6 {
					t.Fatalf("verdict = %+v, want violated at line 6", v)
				}
				if rt.Requests() != 2 {
					t.Errorf("expected a verdict and a detail request, transport saw %d", rt.Requests())
				}
			},
		},
		{
			name:   "audit_compliant_detailed",
			detail: ruleeval.DetailCompliant,
			inputs: cmd,
			files:  []ruleeval.File{lint},
			script: func(w http.ResponseWriter, body string, _ int) {
				if isDetailRequest(body) {
					writeJSON(w, 200, message("end_turn", verdictDetailText("compliant",
						"newLintCmd sets Long.", 0.95,
						locationJSON{File: "src/cmd/lint.go", Line: 9, Excerpt: `Long:  "Validate entity files`}), nil))
					return
				}
				compliant(w, body, 1)
			},
			check: func(t *testing.T, resp *ruleeval.BatchResponse, err error, _ *claude.Provider, rt *replay.Transport) {
				if err != nil {
					t.Fatal(err)
				}
				v := resp.Verdicts["CMD-001"]
				if v == nil || v.Verdict != ruleeval.Compliant || len(v.Evidence) != 1 || v.Evidence[0].Line != 9 || rt.Requests() != 2 {
					t.Fatalf("verdict = %+v after %d requests, want compliant at line 9 after two", v, rt.Requests())
				}
			},
		},
		{
			name:   "audit_single_rule",
			single: true,
			inputs: cmd,
			files:  []ruleeval.File{lint},
			script: compliant,
			check: func(t *testing.T, resp *ruleeval.BatchResponse, err error, _ *claude.Provider, _ *replay.Transport) {
				if err != nil {
					t.Fatal(err)
				}
				if v := resp.Verdicts["CMD-001"]; v == nil || v.Verdict != ruleeval.Compliant {
					t.Fatalf("Evaluate verdict = %+v, want compliant", v)
				}
			},
		},
	}, auditPartsScenarios()...)
}

// TestAudit_RequestShowsNumberedFiles inspects the recorded bodies: an
// audit sends the audit system prompt and numbered lines, never the diff
// prompt, and a detail request uses the audit wording.
func TestAudit_RequestShowsNumberedFiles(t *testing.T) {
	for _, body := range cassetteBodies(t, "audit_missing_violated") {
		if !isAuditRequest(body) || strings.Contains(body, "SteerSpec rule evaluator") {
			t.Error("an audit request must carry the audit system prompt only")
		}
		if !strings.Contains(body, `file path=\"src/cmd/lint.go\" lines=\"1-10 of 10\"`) || !strings.Contains(body, `\n 6\t\treturn `) {
			t.Errorf("the file should be shown whole with numbered lines: %.400s", body)
		}
		if isDetailRequest(body) && (!strings.Contains(body, "against this code") || !strings.Contains(body, "as its file tag names it")) {
			t.Error("the detail request should use the audit instruction and schema")
		}
	}
}

// TestAuditPromptVersion_IsDistinct checks an audit is cached apart from a
// diff evaluation and follows both prompt revisions and the effort.
func TestAuditPromptVersion_IsDistinct(t *testing.T) {
	p, err := claude.New(claude.Config{APIKey: "k", Effort: "high"})
	if err != nil {
		t.Fatal(err)
	}
	got := p.AuditPromptVersion()
	if got == p.PromptVersion() || !strings.Contains(got, prompt.AuditVersion) || !strings.Contains(got, prompt.Version) || !strings.Contains(got, "/effort=high/") {
		t.Errorf("AuditPromptVersion = %q, PromptVersion = %q", got, p.PromptVersion())
	}
	var _ ruleeval.Auditor = p
}

// TestPromptVersions_FollowTheSplit checks that a budget or rules-per-request
// change, which decides whether a request is split into parts, changes both
// cache identities: a verdict judged in parts cannot say what is missing
// across them, so it must not serve a request that fits one.
func TestPromptVersions_FollowTheSplit(t *testing.T) {
	base, err := claude.New(claude.Config{APIKey: "k"})
	if err != nil {
		t.Fatal(err)
	}
	for name, cfg := range map[string]claude.Config{
		"budget":            {APIKey: "k", MaxInputTokens: 30000},
		"rules per request": {APIKey: "k", MaxRulesPerRequest: 5},
	} {
		p, err := claude.New(cfg)
		if err != nil {
			t.Fatal(err)
		}
		if p.PromptVersion() == base.PromptVersion() || p.AuditPromptVersion() == base.AuditPromptVersion() {
			t.Errorf("%s: a split change must change both versions, got %q and %q", name, p.PromptVersion(), p.AuditPromptVersion())
		}
	}
	if !strings.Contains(base.PromptVersion(), fmt.Sprintf("/split=%d,%d,", claude.DefaultMaxInputTokens, claude.DefaultMaxRulesPerRequest)) {
		t.Errorf("PromptVersion = %q, want the default split", base.PromptVersion())
	}
	// A verdict cached by the planner that left the verdict schema out of a
	// diff's budget (plan 1, no suffix, strspc-manager-z7d), the detail
	// request (plan 2, strspc-manager-lggd), that grouped rules on their
	// detail request (plan 3, strspc-manager-i9wo) or that left the tags of
	// the diff or files block out of its budget (plan 4,
	// strspc-manager-vho8) must not be reused: the same configuration may
	// now split the diff or group the rules differently.
	for _, v := range []string{base.PromptVersion(), base.AuditPromptVersion()} {
		if !strings.HasSuffix(v, ",plan=5") {
			t.Errorf("version %q does not name planner 5", v)
		}
	}
	// The audit planner has its own version, so a change to it alone leaves
	// diff verdicts cached. Until it changes, the audit version is the one
	// made before it was counted, so no cached audit is invalidated.
	if got, want := base.AuditPromptVersion(), "audit-"+prompt.AuditVersion+"+"+base.PromptVersion(); got != want {
		t.Errorf("AuditPromptVersion = %q, want %q", got, want)
	}
}
