package claude

import (
	"github.com/SteerSpec/strspc-manager/src/ruleeval"
	"github.com/SteerSpec/strspc-manager/src/ruleeval/internal/plan"
	"github.com/SteerSpec/strspc-manager/src/ruleeval/prompt"
)

// mode is what tells a diff evaluation from an audit of a file set: the
// system prompt, the detail request and the name of a part in errors.
type mode struct {
	audit        bool
	system       string
	detailSchema func() map[string]any
	instruction  func(ruleID string, v ruleeval.Verdict) string
	part         string
}

// detailTokens estimates what a detail request of in costs beside the diff
// or files: the rule, the longer of its instructions and the detail schema,
// sent once, as the output format.
func (m mode) detailTokens(in ruleeval.RuleInput) int {
	instruction := max(plan.EstimateTokens(m.instruction(in.Rule.ID, ruleeval.Violated)),
		plan.EstimateTokens(m.instruction(in.Rule.ID, ruleeval.Compliant)))
	return ruleTokens(in) + instruction + schemaTokens(m.detailSchema())
}

// modeFor returns the mode of req: an audit when it carries files.
func modeFor(req ruleeval.BatchRequest) mode {
	if req.Files != nil {
		return mode{audit: true, system: prompt.AuditSystem(), detailSchema: prompt.AuditDetailSchema,
			instruction: prompt.AuditDetailInstruction, part: "part of the file set"}
	}
	return mode{system: prompt.System(), detailSchema: prompt.DetailSchema,
		instruction: prompt.DetailInstructionFor, part: "diff chunk"}
}
