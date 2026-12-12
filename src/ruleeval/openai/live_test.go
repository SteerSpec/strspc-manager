//go:build live

package openai_test

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/SteerSpec/strspc-manager/src/ruleeval"
	"github.com/SteerSpec/strspc-manager/src/ruleeval/openai"
)

// The live tests call the real API with the model OPENAI_MODEL names. Run
// with:
//
//	OPENAI_API_KEY=... OPENAI_MODEL=... go test -tags live ./src/ruleeval/openai/ -run TestLive -v
//
// They skip when either is not set. Each also checks that the API took
// every response schema it was sent in strict mode (SchemaEnforced).

// liveProvider returns a provider for the live API, or skips.
func liveProvider(t *testing.T, cfg openai.Config) *openai.Provider {
	t.Helper()
	cfg.Model = os.Getenv("OPENAI_MODEL")
	if os.Getenv(openai.EnvAPIKey) == "" || cfg.Model == "" {
		t.Skipf("%s or OPENAI_MODEL not set", openai.EnvAPIKey)
	}
	p, err := openai.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		t.Logf("model=%s usage=%+v", p.Model(), p.Usage())
		if !p.SchemaEnforced() {
			t.Error("the API refused a response schema: replies were not constrained by it")
		}
	})
	return p
}

func TestLive_OpenAI(t *testing.T) {
	liveSmoke(t, liveProvider(t, openai.Config{}))
}

// commandFile is a Go file of n filler functions and a cobra command, with
// a Long description or without.
func commandFile(name string, n int, long bool) ruleeval.File {
	var b strings.Builder
	b.WriteString("package cmd\n\nimport \"github.com/spf13/cobra\"\n\n")
	for i := range n {
		fmt.Fprintf(&b, "func %sHelper%d() int { return %d }\n", name, i, i)
	}
	fields := fmt.Sprintf("Use: %q, Short: \"Run %s.\"", name, name)
	if long {
		fields += fmt.Sprintf(", Long: \"Run %s over every rule of the realm.\"", name)
	}
	fmt.Fprintf(&b, "\nfunc new%sCmd() *cobra.Command {\n\treturn &cobra.Command{%s}\n}\n", strings.ToUpper(name[:1])+name[1:], fields)
	return ruleeval.File{Path: "src/cmd/" + name + ".go", Content: b.String()}
}

// liveAudit audits files against the Long description rule, as rule verify
// does, and checks that the command without one is found.
func liveAudit(t *testing.T, p *openai.Provider, files []ruleeval.File) {
	t.Helper()
	resp, err := p.EvaluateBatch(context.Background(), ruleeval.BatchRequest{
		EntityID: "CMD", Inputs: []ruleeval.RuleInput{rule("CMD-001", cobraLongRule)}, Files: files, Detail: ruleeval.DetailCompliant,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(resp.Errors) > 0 {
		t.Errorf("errors: %v", resp.Errors)
	}
	v := resp.Verdicts["CMD-001"]
	if v == nil {
		t.Fatalf("no verdict: %+v", resp)
	}
	t.Logf("verdict=%s confidence=%.2f explanation=%q evidence=%+v", v.Verdict, v.Confidence, v.Explanation, v.Evidence)
	if v.Verdict != ruleeval.Violated || v.Explanation == "" {
		t.Errorf("expected the lint command without Long to be flagged, got %s", v.Verdict)
	}
	cited := false
	for _, e := range v.Evidence {
		cited = cited || e.File == "src/cmd/lint.go"
	}
	if !cited {
		t.Errorf("no evidence in src/cmd/lint.go: %+v", v.Evidence)
	}
}

// An audit that fits one request: the verdict, then its detail, under the
// audit prompt.
func TestLive_Audit(t *testing.T) {
	liveAudit(t, liveProvider(t, openai.Config{}), []ruleeval.File{commandFile("lint", 5, false), commandFile("sync", 5, true)})
}

// An audit in parts, forced by a small input budget: findings from each
// part, then a judgement, which use schemas of their own.
func TestLive_AuditInParts(t *testing.T) {
	p := liveProvider(t, openai.Config{MaxInputTokens: 12000})
	liveAudit(t, p, []ruleeval.File{commandFile("lint", 400, false), commandFile("sync", 400, true)})
	if n := p.Usage().Requests; n < 3 {
		t.Errorf("%d requests: the audit was not split into parts", n)
	}
}

// liveSmoke checks that the missing Long description is flagged, with its
// details, in two requests.
func liveSmoke(t *testing.T, p *openai.Provider) {
	t.Helper()
	resp, err := p.EvaluateBatch(context.Background(), ruleeval.BatchRequest{
		EntityID: "CMD",
		Inputs:   []ruleeval.RuleInput{rule("CMD-001", cobraLongRule)},
		Diff:     diffMissingLong,
	})
	if err != nil {
		t.Fatal(err)
	}
	v := resp.Verdicts["CMD-001"]
	if v == nil {
		t.Fatalf("no verdict returned: %+v", resp)
	}
	t.Logf("model=%s verdict=%s confidence=%.2f explanation=%q evidence=%+v", p.Model(), v.Verdict, v.Confidence, v.Explanation, v.Evidence)
	if v.Verdict != ruleeval.Violated {
		t.Errorf("expected the missing Long description to be flagged, got %s", v.Verdict)
	}
	u := p.Usage()
	t.Logf("usage=%+v", u)
	// Two requests, or more when a reply had to be asked again.
	if u.Requests < 2 || u.InputTokens+u.CacheReadTokens == 0 {
		t.Errorf("usage not accumulated: %+v", u)
	}
}
