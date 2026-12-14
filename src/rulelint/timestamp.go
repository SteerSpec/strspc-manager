package rulelint

import (
	"fmt"
	"regexp"
	"time"

	"github.com/SteerSpec/strspc-manager/src/entity"
	"github.com/SteerSpec/strspc-manager/src/result"
)

// timestampLayout is YYYY-MM-DDThh:mm:ssZ (RSTVRS-006) as a time layout; the
// Z is literal.
const timestampLayout = "2006-01-02T15:04:05Z"

// timestampRe holds a timestamp to the exact shape of timestampLayout:
// time.Parse alone would accept a fraction of a second after the seconds.
var timestampRe = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}Z$`)

// checkTimestamp runs RL053: the rule set's timestamp is written as
// YYYY-MM-DDThh:mm:ssZ (RSTVRS-006) and names a real UTC time (RSTVRS-003).
// The entity schema anchors only the start of the value, so an offset or
// text after the seconds passes RL002.
func checkTimestamp(ef *entity.File, res *result.Result, path string) {
	ts := ef.RuleSet.Timestamp
	if timestampRe.MatchString(ts) {
		if _, err := time.Parse(timestampLayout, ts); err == nil {
			return
		}
	}
	res.Add(result.Diagnostic{
		Module:   module,
		Code:     "RL053",
		Severity: result.Error,
		Message:  fmt.Sprintf("rule_set.timestamp %q is not a UTC time written as YYYY-MM-DDThh:mm:ssZ (RSTVRS-006)", ts),
		Path:     path + "/rule_set.timestamp",
	})
}
