//go:build live

package openai_test

import (
	"context"
	"os"
	"testing"

	"github.com/SteerSpec/strspc-manager/src/ruleeval"
	"github.com/SteerSpec/strspc-manager/src/ruleeval/openai"
)

// The live smoke test calls the real API with the model OPENAI_MODEL names.
// Run with:
//
//	OPENAI_API_KEY=... OPENAI_MODEL=... go test -tags live ./src/ruleeval/openai/ -run TestLive -v
//
// It skips when either is not set.

func TestLive_OpenAI(t *testing.T) {
	model := os.Getenv("OPENAI_MODEL")
	if os.Getenv(openai.EnvAPIKey) == "" || model == "" {
		t.Skipf("%s or OPENAI_MODEL not set", openai.EnvAPIKey)
	}
	p, err := openai.New(openai.Config{Model: model})
	if err != nil {
		t.Fatal(err)
	}
	liveSmoke(t, p)
	if !p.SchemaEnforced() {
		t.Error("the API refused the response schema: replies were not constrained by it")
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
