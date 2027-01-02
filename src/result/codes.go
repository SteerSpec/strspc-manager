package result

import (
	"slices"
	"strings"
)

// CodeInfo describes one diagnostic code for the people who read it. Module,
// Severity and Summary repeat the code's row in the Diagnostic Codes section
// of docs/SPEC.md; Title and Fix exist only here. The JSON form is published
// as docs/diagnostic-codes.json.
type CodeInfo struct {
	// Code is the diagnostic code: "RL001", "RD003", etc.
	Code string `json:"code"`
	// Module is the module that emits the code, spelled as in
	// Diagnostic.Module: "rule-lint", "rule-diff", etc.
	Module string `json:"module"`
	// Severity is the spec's text. It is not a Severity value because a code
	// can have two, as in "Info / Error".
	Severity string `json:"severity"`
	// Title names the problem in a few words.
	Title string `json:"title"`
	// Summary is the spec's "When it fires" cell, Markdown included.
	Summary string `json:"summary"`
	// Fix tells the reader how to resolve the finding.
	Fix string `json:"fix"`
	// Rules lists, sorted, the core rules whose violations this code reports.
	// No code decides a rule alone: the codes that list it decide it together,
	// each reporting part of its violations. A rule is decided
	// when rule-lint (LintRealm) and realm-lint ran over the whole Realm tree,
	// so did the module of every other code that lists it (realm-resolve over
	// the tree it resolved, rule-diff through CompareDir), and none of them
	// reported an Error: the files checked then comply with it, and a caller
	// may leave it out of AI evaluation. The two lints always count, because
	// the other checks rely on what they report, such as a manifest that
	// doesn't load or an ID used twice. rule-diff's codes decide the change it
	// compared, not the state the files were in before it. Only Error codes
	// list rules, each only for a part of its check that needs no fetcher: a
	// Warning, or a check skipped for want of a fetcher, would leave the rule
	// unenforced. docs/SPEC.md repeats the
	// mapping under "Rules the static checks decide".
	Rules []string `json:"rules,omitempty"`
	// Retired reports that the check was removed and the code stays reserved.
	Retired bool `json:"retired"`
}

// Codes returns every diagnostic code, sorted by code. The slice and each
// entry's Rules are copies, so callers may modify them.
func Codes() []CodeInfo {
	codes := slices.Clone(codeTable)
	for i := range codes {
		codes[i].Rules = slices.Clone(codes[i].Rules)
	}
	slices.SortFunc(codes, func(a, b CodeInfo) int {
		return strings.Compare(a.Code, b.Code)
	})
	return codes
}

// LookupCode returns the entry for code, with a copy of its Rules. The match
// is exact: "RL001", not "rl001".
func LookupCode(code string) (CodeInfo, bool) {
	for _, info := range codeTable {
		if info.Code == code {
			info.Rules = slices.Clone(info.Rules)
			return info, true
		}
	}
	return CodeInfo{}, false
}
