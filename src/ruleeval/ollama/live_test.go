//go:build live

package ollama_test

import (
	"context"
	"net/http"
	"os"
	"testing"
	"time"

	"github.com/SteerSpec/strspc-manager/src/ruleeval"
	"github.com/SteerSpec/strspc-manager/src/ruleeval/ollama"
)

// The live test calls a running Ollama server with the model named by
// OLLAMA_MODEL, which the server must have pulled, at OLLAMA_ENDPOINT or
// ollama.DefaultEndpoint. Run with:
//
//	OLLAMA_MODEL=... go test -tags live ./src/ruleeval/ollama/ -run TestLive -v
//
// It skips when OLLAMA_MODEL is not set or no server answers.
func TestLive_Ollama(t *testing.T) {
	model := os.Getenv("OLLAMA_MODEL")
	if model == "" {
		t.Skip("OLLAMA_MODEL not set")
	}
	endpoint := os.Getenv("OLLAMA_ENDPOINT")
	if endpoint == "" {
		endpoint = ollama.DefaultEndpoint
	}
	probe := &http.Client{Timeout: 2 * time.Second}
	resp, err := probe.Get(endpoint + "/api/version")
	if err != nil {
		t.Skipf("no Ollama server at %s: %v", endpoint, err)
	}
	_ = resp.Body.Close()

	p, err := ollama.New(ollama.Config{Model: model, Endpoint: endpoint})
	if err != nil {
		t.Fatal(err)
	}
	out, err := p.EvaluateBatch(context.Background(), ruleeval.BatchRequest{
		EntityID: "CMD",
		Inputs:   []ruleeval.RuleInput{rule("CMD-001", cobraLongRule)},
		Diff:     diffMissingLong,
	})
	if err != nil {
		t.Fatal(err)
	}
	v := out.Verdicts["CMD-001"]
	if v == nil {
		t.Fatalf("no verdict returned: %+v", out)
	}
	t.Logf("model=%s verdict=%s confidence=%.2f explanation=%q evidence=%+v", p.Model(), v.Verdict, v.Confidence, v.Explanation, v.Evidence)
	if v.Verdict != ruleeval.Violated {
		t.Errorf("expected the missing Long description to be flagged, got %s", v.Verdict)
	}
	u := p.Usage()
	t.Logf("usage=%+v", u)
	if u.Requests < 2 || u.InputTokens == 0 {
		t.Errorf("usage not accumulated: %+v", u)
	}
}
