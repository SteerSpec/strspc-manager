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

// Diff splits diff into chunks that fit budgetTokens and returns them with
// the function that renders a chunk as its diff block, and the recoverable
// errors: a file list too long to give whole, hunks too large to send.
func Diff(diff string, budgetTokens int) (chunks []string, block func(string) string, errs []error) {
	chunks, oversize := ChunkDiff(diff, BytesForTokens(budgetTokens))
	block = prompt.DiffBlock
	if len(chunks) > 1 || len(oversize) > 0 {
		files, unlisted := CapFiles(ChangedFiles(diff), BytesForTokens(budgetTokens)/FileListShare)
		if unlisted > 0 {
			// Without the full list a rule spanning files cannot be judged on
			// what a part leaves out, so the result must not pass as complete.
			errs = append(errs, fmt.Errorf(
				"diff too large to list every file: %d of %d files left off, so rules spanning files were judged on less",
				unlisted, len(files)+unlisted))
		}
		block = func(chunk string) string { return prompt.PartialDiffBlock(chunk, files, unlisted) }
		budgetTokens -= EstimateTokens(block("")) - EstimateTokens(prompt.DiffBlock(""))
		chunks, oversize = ChunkDiff(diff, BytesForTokens(budgetTokens))
	}
	for _, o := range oversize {
		errs = append(errs, fmt.Errorf(
			"hunk in %s (%d bytes, ~%d tokens) exceeds the input budget of ~%d tokens and was not evaluated",
			o.File, o.Bytes, EstimateTokensForBytes(o.Bytes), budgetTokens))
	}
	return chunks, block, errs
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
