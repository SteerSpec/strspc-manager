package plan

import "fmt"

// Identity renders the configuration that decides how a request is split into
// parts, and the versions of the planners applying it, as a provider puts it
// in its prompt version: "/split=<max input tokens>,<max rules per request>,
// <bytes per token>,plan=<planVersion>". planVersion counts changes to the
// planner that diff evaluations and audits share; auditPlanVersion counts
// changes to how an audit alone is planned, and is given only for an audit.
// It shows as ".<auditPlanVersion>" once above 0, so a version made before it
// was counted keeps its bytes, and each pair renders its own identity.
func Identity(maxInputTokens, maxRulesPerRequest, planVersion, auditPlanVersion int) string {
	s := fmt.Sprintf("/split=%d,%d,%d/%d,plan=%d", maxInputTokens, maxRulesPerRequest, BytesPerTokenNum, BytesPerTokenDen, planVersion)
	if auditPlanVersion > 0 {
		s += fmt.Sprintf(".%d", auditPlanVersion)
	}
	return s
}
