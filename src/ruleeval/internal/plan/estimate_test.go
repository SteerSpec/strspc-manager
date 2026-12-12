package plan

import (
	"strings"
	"testing"
)

// TestEstimateTokens_Ratio checks the estimate against the ratio it
// assumes: rounded up, so a byte never costs nothing, and BytesForTokens its
// inverse, so a part sized in bytes from a token budget stays within that
// budget. It holds whatever ratio is set.
func TestEstimateTokens_Ratio(t *testing.T) {
	for _, n := range []int{0, 1, 2, 3, 4, 5, 6, 3907, 1 << 20} {
		got := EstimateTokensForBytes(n)
		if want := EstimateTokens(strings.Repeat("x", n)); got != want {
			t.Errorf("EstimateTokensForBytes(%d) = %d, EstimateTokens = %d", n, got, want)
		}
		if exact := float64(n) * BytesPerTokenDen / BytesPerTokenNum; float64(got) < exact || float64(got) >= exact+1 {
			t.Errorf("EstimateTokensForBytes(%d) = %d, want %v rounded up", n, got, exact)
		}
		if b := BytesForTokens(n); EstimateTokensForBytes(b) > n || EstimateTokensForBytes(b+1) <= n {
			t.Errorf("BytesForTokens(%d) = %d is not the most bytes that %d tokens hold", n, b, n)
		}
	}
}
