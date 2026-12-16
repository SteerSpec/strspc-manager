// Package plan holds the request planning the AI providers share: the token
// estimate, the split of a diff into chunks that fit a request, the grouping
// of rules into requests, the merge of the verdicts of every chunk and the
// concurrent run of the requests of a batch.
package plan

import (
	"strings"

	"github.com/SteerSpec/strspc-manager/src/ruleeval"
	"github.com/SteerSpec/strspc-manager/src/ruleeval/internal/gitdiff"
	"github.com/SteerSpec/strspc-manager/src/ruleeval/prompt"
)

// BytesPerTokenNum/BytesPerTokenDen is the ratio the estimate assumes, as the fraction
// BytesPerTokenNum/BytesPerTokenDen. Request sizing and the inverse
// conversion both read it, so it is the one place to tune.
//
// Measured with the count_tokens endpoint on claude-sonnet-5-5 (#318): a Go
// diff of this repository ran 2.07 bytes per token, whole Go files sent as
// an all-added diff 2.16, a Markdown diff 2.57 and English prose 3.17. Two
// bytes per token stays at or under every sample, so the estimate errs high,
// most for prose. The former 3 underestimated Go code by about a third.
const (
	// BytesPerTokenNum is the numerator of the bytes-per-token ratio.
	BytesPerTokenNum = 2
	// BytesPerTokenDen is the denominator of the bytes-per-token ratio.
	BytesPerTokenDen = 1
)

// EstimateTokens approximates the input tokens that s costs, as the
// provider counts them when it sizes requests and splits a diff. A caller
// estimating a run ahead of time (a dry run, say) uses it to match the
// provider.
func EstimateTokens(s string) int {
	return EstimateTokensForBytes(len(s))
}

// EstimateTokensForBytes is EstimateTokens for a known byte count, rounded
// up.
func EstimateTokensForBytes(n int) int {
	return (n*BytesPerTokenDen + BytesPerTokenNum - 1) / BytesPerTokenNum
}

// BytesForTokens is the inverse of EstimateTokensForBytes: the most bytes
// that n tokens are assumed to hold, rounded down.
func BytesForTokens(n int) int {
	return n * BytesPerTokenNum / BytesPerTokenDen
}

// OversizeHunk describes a hunk that cannot fit in a single request.
type OversizeHunk struct {
	// File is the path of the file the hunk belongs to, taken from the diff
	// header.
	File string
	// Bytes is the size of the hunk, including its file header, in bytes.
	Bytes int
}

// splitHunks separates a single file's diff into its header (everything
// before the first "@@") and its hunks.
func splitHunks(file string) (header string, hunks []string) {
	var cur strings.Builder
	inHunk := false
	for _, line := range strings.SplitAfter(file, "\n") {
		if strings.HasPrefix(line, "@@") {
			if inHunk {
				hunks = append(hunks, cur.String())
			} else {
				header = cur.String()
				inHunk = true
			}
			cur.Reset()
		}
		cur.WriteString(line)
	}
	if inHunk {
		hunks = append(hunks, cur.String())
	} else {
		header = cur.String()
	}
	return header, hunks
}

// ChangedFiles returns the path of every file in a diff, in diff order.
func ChangedFiles(diff string) []string {
	var files []string
	for _, f := range gitdiff.SplitFiles(diff) {
		if p := gitdiff.Path(f); p != gitdiff.Unknown {
			files = append(files, p)
		}
	}
	return files
}

// CapFiles keeps the leading files whose rendered list entries fit in budget
// bytes and counts the rest.
func CapFiles(files []string, budget int) (kept []string, unlisted int) {
	for i, f := range files {
		budget -= len(prompt.FileEntry(f))
		if budget < 0 {
			return kept, len(files) - i
		}
		kept = append(kept, f)
	}
	return kept, 0
}

// ChunkDiff packs the diff into chunks of at most budget bytes. Whole
// files are kept together when they fit; larger files are split on hunk
// boundaries with the file header repeated once per chunk. A single hunk
// larger than the budget is reported in oversize and left out.
func ChunkDiff(diff string, budget int) (chunks []string, oversize []OversizeHunk) {
	var cur strings.Builder
	curHeader := "" // header of the split file whose hunks are being appended
	flush := func() {
		if cur.Len() > 0 {
			chunks = append(chunks, cur.String())
			cur.Reset()
		}
		curHeader = ""
	}
	add := func(piece string) {
		if cur.Len() > 0 && cur.Len()+len(piece) > budget {
			flush()
		}
		cur.WriteString(piece)
	}

	for _, f := range gitdiff.SplitFiles(diff) {
		if len(f) <= budget {
			add(f)
			curHeader = ""
			continue
		}
		header, hunks := splitHunks(f)
		if len(hunks) == 0 {
			oversize = append(oversize, OversizeHunk{File: gitdiff.Path(f), Bytes: len(f)})
			continue
		}
		for _, h := range hunks {
			if len(header)+len(h) > budget {
				oversize = append(oversize, OversizeHunk{File: gitdiff.Path(f), Bytes: len(header) + len(h)})
				continue
			}
			if curHeader == header && cur.Len()+len(h) <= budget {
				cur.WriteString(h) // same file continues in this chunk
				continue
			}
			add(header + h)
			curHeader = header
		}
	}
	flush()
	return chunks, oversize
}

// precedence orders verdicts for merging across chunks: a violation
// anywhere wins, then compliance, then not applicable.
func precedence(v ruleeval.Verdict) int {
	switch v {
	case ruleeval.Violated:
		return 3
	case ruleeval.Compliant:
		return 2
	case ruleeval.NotApplicable:
		return 1
	default:
		return 0
	}
}

// MergeVerdict folds v into dst[id] using precedence. Equal-precedence
// violated or compliant verdicts accumulate their evidence, so the
// locations cover every part of the diff, not one.
func MergeVerdict(dst map[string]*ruleeval.EvalResponse, id string, v *ruleeval.EvalResponse) {
	cur, ok := dst[id]
	if !ok {
		dst[id] = cloneResponse(v)
		return
	}
	switch {
	case precedence(v.Verdict) > precedence(cur.Verdict):
		dst[id] = cloneResponse(v)
	case precedence(v.Verdict) == precedence(cur.Verdict) && (v.Verdict == ruleeval.Violated || v.Verdict == ruleeval.Compliant):
		cur.Evidence = append(cur.Evidence, v.Evidence...)
		if v.Confidence > cur.Confidence {
			cur.Confidence = v.Confidence
		}
		// A chunk whose detail request failed, or a compliant chunk that
		// was not detailed, carries no explanation; a later chunk's
		// explanation fills it rather than being dropped.
		if cur.Explanation == "" {
			cur.Explanation = v.Explanation
		}
	case precedence(v.Verdict) == precedence(cur.Verdict):
		// Equal not_applicable verdicts: a chunk whose detail step withdrew
		// a verdict carries an explanation and a confidence that a plain
		// verdict-only chunk lacks; keep them rather than the empty ones.
		if cur.Explanation == "" && v.Explanation != "" {
			cur.Explanation, cur.Confidence = v.Explanation, v.Confidence
		}
	}
}

func cloneResponse(v *ruleeval.EvalResponse) *ruleeval.EvalResponse {
	c := *v
	c.Evidence = append([]ruleeval.Location(nil), v.Evidence...)
	return &c
}

// DiffFile is one file of a unified diff: its path, as diagnostics cite it,
// and its hunks, each starting with its "@@" line.
type DiffFile struct {
	// Path is the file's path, the new one for a rename.
	Path string
	// Hunks lists the file's hunks in order.
	Hunks []string
}

// SplitDiff splits a git diff into its files and their hunks, as the
// provider chunks it: a file starts at its "diff --git" header, so a diff
// without those headers is one file. A preamble before the first file
// header is dropped.
func SplitDiff(diff string) []DiffFile {
	var out []DiffFile
	for _, f := range gitdiff.SplitFiles(diff) {
		if !strings.HasPrefix(f, "diff --git ") && !strings.Contains(f, "\n+++ ") && !strings.HasPrefix(f, "--- ") {
			continue
		}
		_, hunks := splitHunks(f)
		out = append(out, DiffFile{Path: gitdiff.Path(f), Hunks: hunks})
	}
	return out
}
