//go:build live

package openrouter_test

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/SteerSpec/strspc-manager/src/ruleeval"
	"github.com/SteerSpec/strspc-manager/src/ruleeval/openrouter"
)

// The live test calls OpenRouter with the model named by OPENROUTER_MODEL,
// in vendor/model form. Run with:
//
//	OPENROUTER_API_KEY=... OPENROUTER_MODEL=... go test -tags live ./src/ruleeval/openrouter/ -run TestLive -v
//
// It skips when either is not set.
func TestLive_OpenRouter(t *testing.T) {
	model := os.Getenv("OPENROUTER_MODEL")
	if os.Getenv(openrouter.EnvAPIKey) == "" || model == "" {
		t.Skipf("%s or OPENROUTER_MODEL not set", openrouter.EnvAPIKey)
	}
	p, err := openrouter.New(openrouter.Config{Model: model})
	if err != nil {
		t.Fatal(err)
	}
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
	// A free model (vendor/model:free) costs nothing.
	if u.Cost <= 0 && !strings.HasSuffix(model, ":free") {
		t.Errorf("no cost reported: %+v", u)
	}
}
