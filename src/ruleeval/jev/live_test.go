//go:build live

package jev_test

import (
	"context"
	"os"
	"testing"

	"github.com/SteerSpec/strspc-manager/src/ruleeval/jev"
)

// TestLive_Smoke calls the real System One API. Run with:
//
//	JEV_API_KEY=... go test -tags live ./src/ruleeval/jev/ -run TestLive -v
func TestLive_Smoke(t *testing.T) {
	if os.Getenv(jev.EnvAPIKey) == "" && os.Getenv(jev.EnvAPIKeyFallback) == "" {
		t.Skipf("%s and %s not set", jev.EnvAPIKey, jev.EnvAPIKeyFallback)
	}
	c, err := jev.New(jev.Config{})
	if err != nil {
		t.Fatal(err)
	}
	resp, err := c.Ask(context.Background(), map[string]string{
		"diff": "+func Add(a, b int) int { return a - b }",
	}, map[string]jev.Question{
		"R": {
			Type:         jev.TypeChoice,
			Instructions: "Rule: a function named Add MUST return the sum of its arguments. Does the diff comply?",
			Criteria: map[string]string{
				"compliant":      "The diff satisfies the rule.",
				"violated":       "The diff breaks the rule.",
				"not_applicable": "The diff does not touch what the rule governs.",
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	a := resp.Answers["R"]
	t.Logf("model %s: %s (confidence %.2f) %v; usage %+v", resp.Model, a.Choice, a.Confidence, a.Probabilities, resp.Usage)
	if a.Choice != "violated" {
		t.Errorf("choice = %q, want violated", a.Choice)
	}
}
