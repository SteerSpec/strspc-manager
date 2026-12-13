package audit

import "testing"

// TestDetail_Empty checks each way a detail can say nothing on its
// own: a blank explanation, or a confidence of 0 or less, whatever the
// other field holds (strspc-manager#338).
func TestDetail_Empty(t *testing.T) {
	for _, tc := range []struct {
		name string
		d    Detail
		want bool
	}{
		{"filled", Detail{Verdict: "violated", Explanation: "No test file.", Confidence: 0.6}, false},
		{"blank explanation", Detail{Verdict: "violated", Explanation: "", Confidence: 0.6}, true},
		{"whitespace explanation", Detail{Verdict: "violated", Explanation: " \n\t", Confidence: 0.6}, true},
		{"zero confidence", Detail{Verdict: "violated", Explanation: "No test file.", Confidence: 0}, true},
		{"negative confidence", Detail{Verdict: "violated", Explanation: "No test file.", Confidence: -0.1}, true},
		{"both", Detail{Verdict: "violated"}, true},
	} {
		if got := tc.d.Empty(); got != tc.want {
			t.Errorf("%s: Empty() = %v, want %v", tc.name, got, tc.want)
		}
	}
}
