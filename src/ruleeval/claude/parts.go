package claude

import (
	"context"

	"github.com/anthropics/anthropic-sdk-go"

	"github.com/SteerSpec/strspc-manager/src/ruleeval"
	"github.com/SteerSpec/strspc-manager/src/ruleeval/internal/audit"
)

// auditInParts audits a file set too large for one request, a map-reduce
// shared with the other providers (audit.InParts): every part collects the
// findings its files hold for each rule, then one request per group of
// rules judges every rule on the findings of all parts.
func (p *Provider) auditInParts(ctx context.Context, req ruleeval.BatchRequest, out *ruleeval.BatchResponse) (*ruleeval.BatchResponse, error) {
	return audit.InParts(ctx, p.auditConfig(), req, out)
}

// auditConfig is what an audit in parts takes from p.
func (p *Provider) auditConfig() audit.Config {
	return audit.Config{
		Name:                  "claude",
		Model:                 p.cfg.Model,
		Version:               p.AuditPromptVersion(),
		MaxTokens:             p.cfg.MaxTokens,
		MaxInputTokens:        p.cfg.MaxInputTokens,
		MaxRulesPerRequest:    p.cfg.MaxRulesPerRequest,
		RequestOverheadTokens: requestOverheadTokens,
		// send carries the schema once, as the output format.
		SchemaCopies: 1,
		Send: func(ctx context.Context, system, shared, rules string, schema map[string]any, parse func(string) error) error {
			text, err := p.send(ctx, system, shared, []anthropic.ContentBlockParamUnion{anthropic.NewTextBlock(rules)}, schema)
			if err != nil {
				return err
			}
			return parse(text)
		},
		PlanRules: func(system string, schema func(ids []string) map[string]any, inputs []ruleeval.RuleInput) audit.RulePlan {
			// An audit in parts sends no detail request.
			rp := p.planRules(system, schema, nil, inputs)
			return audit.RulePlan{Groups: rp.groups, Budget: rp.budget, Errs: rp.errs}
		},
		RunAll:            p.runAll,
		ErrMalformed:      ErrMalformed,
		ErrTruncated:      ErrTruncated,
		ErrSchemaTooLarge: ErrSchemaTooLarge,
	}
}

// ruleIDs returns the rule id of every input, in order.
func ruleIDs(group []ruleeval.RuleInput) []string {
	ids := make([]string, len(group))
	for i, in := range group {
		ids[i] = in.Rule.ID
	}
	return ids
}
