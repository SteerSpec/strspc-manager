package result_test

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/SteerSpec/strspc-manager/src/result"
)

// CodeInfo.Rules names the core rules a module decides, so that a caller can
// leave them out of AI evaluation. docs/SPEC.md repeats the mapping in a table
// keyed by rule, which CI's refs job checks against the core pin: an ID that
// core doesn't hold, or holds in a state other than D, P or I, fails it.

var (
	// decidedHeadingRe locates the table of the rules the static checks decide.
	decidedHeadingRe = regexp.MustCompile(`(?m)^#### Rules the static checks decide\s*$`)

	// anyHeadingRe ends that table's section.
	anyHeadingRe = regexp.MustCompile(`(?m)^#{2,4} `)

	// decidedRowRe matches one row: a rule ID, then the codes that decide it.
	decidedRowRe = regexp.MustCompile(`(?m)^\|\s*([A-Z][A-Z0-9]{2,17}-[0-9]{3})\s*\|\s*(.*?)\s*\|\s*$`)

	// ruleIDRe is the stored form of a core rule ID, unqualified.
	ruleIDRe = regexp.MustCompile(`^[A-Z][A-Z0-9]{2,17}-[0-9]{3}$`)
)

// decidedBy returns, for each rule some code lists, the codes that list it, in
// code order.
func decidedBy(codes []result.CodeInfo) map[string][]string {
	out := make(map[string][]string)
	for _, info := range codes {
		for _, id := range info.Rules {
			out[id] = append(out[id], info.Code)
		}
	}
	return out
}

// specDecided parses the table of docs/SPEC.md into the same shape, in row
// order. A rule listed twice is an error.
func specDecided(t *testing.T, spec string) (map[string][]string, []string) {
	t.Helper()
	loc := decidedHeadingRe.FindStringIndex(spec)
	if loc == nil {
		t.Fatal(`docs/SPEC.md has no "#### Rules the static checks decide" section`)
	}
	section := spec[loc[1]:]
	if end := anyHeadingRe.FindStringIndex(section); end != nil {
		section = section[:end[0]]
	}
	out := make(map[string][]string)
	var order []string
	for _, m := range decidedRowRe.FindAllStringSubmatch(section, -1) {
		if _, dup := out[m[1]]; dup {
			t.Errorf("docs/SPEC.md lists %s twice", m[1])
		}
		var codes []string
		for c := range strings.SplitSeq(m[2], ",") {
			codes = append(codes, strings.TrimSpace(c))
		}
		out[m[1]] = codes
		order = append(order, m[1])
	}
	return out, order
}

func TestDecidedRulesMatchSpec(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "docs", "SPEC.md"))
	if err != nil {
		t.Fatal(err)
	}
	spec, order := specDecided(t, string(data))
	if len(spec) < 40 {
		t.Fatalf("parsed only %d rules from the table; expected at least 40 (regexp broken?)", len(spec))
	}
	if !slices.IsSorted(order) {
		t.Error("the rows of the table are not sorted by rule ID")
	}
	registry := decidedBy(result.Codes())
	for id, codes := range registry {
		if got := spec[id]; !slices.Equal(got, codes) {
			t.Errorf("%s: the registry lists codes %v, docs/SPEC.md %v", id, codes, got)
		}
	}
	for id, codes := range spec {
		if _, ok := registry[id]; !ok {
			t.Errorf("%s: docs/SPEC.md lists codes %v, the registry none", id, codes)
		}
	}
}

func TestDecidedRulesAreWellFormed(t *testing.T) {
	for _, info := range result.Codes() {
		if len(info.Rules) == 0 {
			continue
		}
		if info.Retired {
			t.Errorf("%s is retired but lists rules %v", info.Code, info.Rules)
		}
		// A Warning or Info never fails a run under its default severity, so
		// a skipped evaluation would leave the rule unenforced.
		if info.Severity != "Error" {
			t.Errorf("%s is %q but lists rules %v: only an Error decides a rule", info.Code, info.Severity, info.Rules)
		}
		if !slices.IsSorted(info.Rules) || len(slices.Compact(slices.Clone(info.Rules))) != len(info.Rules) {
			t.Errorf("%s: rules %v are not sorted and unique", info.Code, info.Rules)
		}
		for _, id := range info.Rules {
			if !ruleIDRe.MatchString(id) {
				t.Errorf("%s: %q is not a rule ID <EUID>-NNN", info.Code, id)
			}
		}
	}
}

// The checks the static path must cover first (strspc-cli-p0up): a rule
// added, then promoted, read from a folded diff.
func TestDecidedRulesLifecycle(t *testing.T) {
	for code, want := range map[string][]string{
		"RD003": {"RULST-002", "RULST-012", "RULST-016", "RULST-017", "RULST-018", "RULST-019", "RULST-020"},
		"RD004": {"RULST-003", "RULST-016"},
	} {
		info, ok := result.LookupCode(code)
		if !ok {
			t.Fatalf("%s is not registered", code)
		}
		for _, id := range want {
			if !slices.Contains(info.Rules, id) {
				t.Errorf("%s.Rules = %v, want it to hold %s", code, info.Rules, id)
			}
		}
	}
}

func TestCodesCopiesRules(t *testing.T) {
	i := slices.IndexFunc(result.Codes(), func(c result.CodeInfo) bool { return len(c.Rules) > 0 })
	if i < 0 {
		t.Fatal("no code lists a rule")
	}
	codes := result.Codes()
	want := codes[i].Rules[0]
	codes[i].Rules[0] = "XXX-999"
	if got := result.Codes()[i].Rules[0]; got != want {
		t.Errorf("changing Rules in the result of Codes() reached the registry: got %q, want %q", got, want)
	}
	info, _ := result.LookupCode(codes[i].Code)
	info.Rules[0] = "XXX-999"
	if again, _ := result.LookupCode(codes[i].Code); again.Rules[0] != want {
		t.Errorf("changing Rules in the result of LookupCode reached the registry: got %q, want %q", again.Rules[0], want)
	}
}
