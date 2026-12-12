package openai_test

import (
	"fmt"
	"sort"
	"testing"

	"github.com/SteerSpec/strspc-manager/src/ruleeval/prompt"
)

// strictErrors lists where schema breaks OpenAI's strict structured outputs:
// every object must forbid additional properties and require all of its
// properties. OpenAI refuses such a schema with a 400 naming response_format,
// which must never be taken for an endpoint without structured outputs.
func strictErrors(path string, schema map[string]any) []string {
	var errs []string
	if schema["type"] == "object" {
		if schema["additionalProperties"] != false {
			errs = append(errs, path+": additionalProperties is not false")
		}
		props, _ := schema["properties"].(map[string]any)
		required := map[string]bool{}
		switch r := schema["required"].(type) {
		case []string:
			for _, k := range r {
				required[k] = true
			}
		case []any:
			for _, k := range r {
				required[fmt.Sprint(k)] = true
			}
		}
		keys := make([]string, 0, len(props))
		for k := range props {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			if !required[k] {
				errs = append(errs, path+": property "+k+" is not required")
			}
			if sub, ok := props[k].(map[string]any); ok {
				errs = append(errs, strictErrors(path+"."+k, sub)...)
			}
		}
	}
	if items, ok := schema["items"].(map[string]any); ok {
		errs = append(errs, strictErrors(path+"[]", items)...)
	}
	return errs
}

// TestSchemas_Strict checks every schema the provider sends.
func TestSchemas_Strict(t *testing.T) {
	for name, s := range map[string]map[string]any{
		"verdicts": prompt.VerdictSchema([]string{"CMD-001", "CMD-002"}),
		"detail":   prompt.DetailSchema(),
		"conflict": prompt.ConflictSchema(),
		"audit":    prompt.AuditDetailSchema(),
		"findings": prompt.ExtractSchema([]string{"CMD-001", "CMD-002"}),
		"judge":    prompt.JudgeSchema([]string{"CMD-001", "CMD-002"}),
	} {
		for _, e := range strictErrors(name, s) {
			t.Error(e)
		}
	}
}

// The check itself catches both faults, nested.
func TestStrictErrors_Catches(t *testing.T) {
	bad := map[string]any{"type": "object", "additionalProperties": false, "required": []string{"a"},
		"properties": map[string]any{
			"a": map[string]any{"type": "array", "items": map[string]any{"type": "object",
				"properties": map[string]any{"x": map[string]any{"type": "string"}}, "required": []string{}}},
		}}
	got := strictErrors("s", bad)
	want := []string{"s.a[]: additionalProperties is not false", "s.a[]: property x is not required"}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("got %q, want %q", got, want)
	}
}
