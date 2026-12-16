package plan

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/SteerSpec/strspc-manager/src/ruleeval"
	"github.com/SteerSpec/strspc-manager/src/ruleeval/prompt"
)

// FileListShare is the fraction of the diff budget, as a divisor, that the
// list of changed files may take from a partial diff.
const FileListShare = 4

// EditedShare is the fraction of the diff budget, as a divisor, that the
// Rules a diff edits may take as context.
const EditedShare = 4

// Diff splits diff into chunks that fit budgetTokens and returns them with
// the function that renders a chunk as its diff block, and the recoverable
// errors: a file list too long to give whole, hunks too large to send,
// edited Rules left out. A chunk fits once its block is rendered: the
// block's own tags, a partial diff's list of files and the Rules of edited
// that the chunk's files hold, sent after it as context, take part of
// budgetTokens. The edited Rules may take a share of it, EditedShare; those
// that do not fit are left out and reported.
func Diff(diff string, edited []ruleeval.EditedRule, budgetTokens int) (chunks []string, block func(string) string, errs []error) {
	budgetTokens -= EstimateTokens(prompt.DiffBlock(""))
	kept, left := CapEdited(edited, BytesForTokens(budgetTokens)/EditedShare)
	if left > 0 {
		// The change to such a Rule is judged without the rest of it.
		errs = append(errs, fmt.Errorf(
			"%d of %d rules the diff edits are too large to send with it as context, so a change to them was judged without the rest of the Rule",
			left, len(edited)))
	}
	budgetTokens -= EstimateTokens(prompt.EditedRulesBlock(kept))
	chunks, oversize := ChunkDiff(diff, BytesForTokens(budgetTokens))
	diffBlock := prompt.DiffBlock
	if len(chunks) > 1 || len(oversize) > 0 {
		files, unlisted := CapFiles(ChangedFiles(diff), BytesForTokens(budgetTokens)/FileListShare)
		if unlisted > 0 {
			// Without the full list a rule spanning files cannot be judged on
			// what a part leaves out, so the result must not pass as complete.
			errs = append(errs, fmt.Errorf(
				"diff too large to list every file: %d of %d files left off, so rules spanning files were judged on less",
				unlisted, len(files)+unlisted))
		}
		diffBlock = func(chunk string) string { return prompt.PartialDiffBlock(chunk, files, unlisted) }
		budgetTokens -= EstimateTokens(diffBlock("")) - EstimateTokens(prompt.DiffBlock(""))
		chunks, oversize = ChunkDiff(diff, BytesForTokens(budgetTokens))
	}
	for _, o := range oversize {
		errs = append(errs, fmt.Errorf(
			"hunk in %s (%d bytes, ~%d tokens) exceeds the input budget of ~%d tokens and was not evaluated",
			o.File, o.Bytes, EstimateTokensForBytes(o.Bytes), budgetTokens))
	}
	block = diffBlock
	if len(kept) > 0 {
		block = func(chunk string) string { return diffBlock(chunk) + prompt.EditedRulesBlock(editedIn(kept, chunk)) }
	}
	return chunks, block, errs
}

// CapEdited keeps the Rules of edited, in order, whose block still fits in
// budget bytes as each is added, and counts the rest.
func CapEdited(edited []ruleeval.EditedRule, budget int) (kept []ruleeval.EditedRule, left int) {
	for _, e := range edited {
		if len(prompt.EditedRulesBlock(append(kept[:len(kept):len(kept)], e))) > budget {
			left++
			continue
		}
		kept = append(kept, e)
	}
	return kept, left
}

// editedIn returns the Rules of edited held by a file that chunk shows.
func editedIn(edited []ruleeval.EditedRule, chunk string) []ruleeval.EditedRule {
	shown := map[string]bool{}
	for _, f := range ChangedFiles(chunk) {
		shown[f] = true
	}
	var out []ruleeval.EditedRule
	for _, e := range edited {
		if shown[e.Path] {
			out = append(out, e)
		}
	}
	return out
}

// GroupRules packs inputs, in order, into groups of at most maxCount rules
// whose estimated prompt size, cost per rule, stays within tokenBudget. A
// single rule that exceeds the budget on its own cannot be sent and is
// returned in tooLarge.
func GroupRules(inputs []ruleeval.RuleInput, maxCount, tokenBudget int, cost func(ruleeval.RuleInput) int) (groups [][]ruleeval.RuleInput, tooLarge []ruleeval.RuleInput) {
	var cur []ruleeval.RuleInput
	curTokens := 0
	flush := func() {
		if len(cur) > 0 {
			groups = append(groups, cur)
			cur, curTokens = nil, 0
		}
	}
	for _, in := range inputs {
		n := cost(in)
		if n > tokenBudget {
			tooLarge = append(tooLarge, in)
			continue
		}
		if len(cur) >= maxCount || curTokens+n > tokenBudget {
			flush()
		}
		cur = append(cur, in)
		curTokens += n
	}
	flush()
	return groups, tooLarge
}

// DetailShare is the fraction of a request's tokens, as a divisor, that a
// rule's detail request always leaves to the diff or files: it reserves at
// least a quarter of the request for the code. A rule whose detail request
// would take more is not sent.
const DetailShare = 4

// GroupRulesWithDetail plans the rules of an evaluation whose requests have
// available tokens left once the system prompt and framing are paid for.
// Rules are grouped by GroupRules on verdict, what each costs in its
// group's request, within half of available, so that a token-heavy group
// can never starve the code of its budget. detail, when set, is what a
// rule's detail request costs beside the diff or files. That request
// carries the rule alone, so it does not count against the group, but a
// rule whose detail request would leave the code less than
// available/DetailShare is not sent. errs reports every rule not sent,
// with the cost that kept it out.
func GroupRulesWithDetail(inputs []ruleeval.RuleInput, maxCount, available int, verdict, detail func(ruleeval.RuleInput) int) (groups [][]ruleeval.RuleInput, errs []error) {
	rulesBudget := available / 2
	detailBudget := available * (DetailShare - 1) / DetailShare
	fit := make([]ruleeval.RuleInput, 0, len(inputs))
	for _, in := range inputs {
		if n := verdict(in); n > rulesBudget {
			errs = append(errs, fmt.Errorf(
				"rule %s (~%d tokens with notes) exceeds the rules budget of ~%d tokens and was not evaluated",
				in.Rule.ID, n, rulesBudget))
			continue
		}
		if detail != nil {
			if n := detail(in); n > detailBudget {
				errs = append(errs, fmt.Errorf(
					"rule %s (~%d tokens in its detail request) exceeds the rules budget of ~%d tokens for a detail request and was not evaluated",
					in.Rule.ID, n, detailBudget))
				continue
			}
		}
		fit = append(fit, in)
	}
	// Every rule left fits rulesBudget on its own, so none is too large.
	groups, _ = GroupRules(fit, maxCount, rulesBudget, verdict)
	return groups, errs
}

// FirstError picks the error to report for a batch: ErrUnavailable first
// so the caller can stop early, then the first real failure, and only as a
// last resort a cancellation (siblings of a failed request are cancelled
// and would otherwise mask the cause).
func FirstError(errs []error) error {
	var first, cancelled error
	for _, err := range errs {
		switch {
		case err == nil:
		case errors.Is(err, ruleeval.ErrUnavailable):
			return err
		case errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded):
			if cancelled == nil {
				cancelled = err
			}
		case first == nil:
			first = err
		}
	}
	if first != nil {
		return first
	}
	return cancelled
}

// RunAll calls fn for every index below n, at most concurrency at a time.
// The first failure cancels the calls still running and stops scheduling
// new ones; the error returned is picked by FirstError, or is the context's
// own when it was cancelled from outside.
func RunAll(ctx context.Context, concurrency, n int, fn func(ctx context.Context, i int) error) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	errs := make([]error, n)
	var wg sync.WaitGroup
	sem := make(chan struct{}, max(concurrency, 1))
	for i := range n {
		select {
		case <-ctx.Done():
		case sem <- struct{}{}:
		}
		// A call that failed while this one waited for its slot cancelled
		// before freeing the slot: check again once the slot is held.
		if ctx.Err() != nil {
			break
		}
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			defer func() { <-sem }()
			if errs[i] = fn(ctx, i); errs[i] != nil {
				cancel() // no point finishing the batch; the evaluator reports it
			}
		}(i)
	}
	wg.Wait()
	if err := FirstError(errs); err != nil {
		return err
	}
	return ctx.Err()
}
