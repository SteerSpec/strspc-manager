package plan

import "testing"

// The audit planner's version shows only once it is counted, so prompt
// versions made before it was split from the planner's keep their bytes, and
// each pair of versions renders its own identity.
func TestIdentity(t *testing.T) {
	for _, tc := range []struct {
		plan, audit int
		want        string
	}{
		{4, 0, "/split=100000,40,2/1,plan=4"},
		{4, 1, "/split=100000,40,2/1,plan=4.1"},
		{5, 1, "/split=100000,40,2/1,plan=5.1"},
	} {
		if got := Identity(100000, 40, tc.plan, tc.audit); got != tc.want {
			t.Errorf("Identity(plan %d, audit %d) = %q, want %q", tc.plan, tc.audit, got, tc.want)
		}
	}
}
