// Package audit audits a file set too large for one request, in parts, for
// the providers that judge rules over an LLM API (claude, and the chat
// engine's). It was the claude provider's own: see InParts for how it works.
// A provider supplies what differs, how a request is sent and how rules are
// grouped, through Config.
package audit

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/SteerSpec/strspc-manager/src/ruleeval"
	"github.com/SteerSpec/strspc-manager/src/ruleeval/internal/plan"
	"github.com/SteerSpec/strspc-manager/src/ruleeval/prompt"
)

// Config is what an audit in parts takes from the provider running it.
type Config struct {
	// Name prefixes the keys of what the audit keeps in a BlobStore, e.g.
	// "claude".
	Name string
	// Model and Version, the provider's model and AuditPromptVersion, key
	// what the audit keeps.
	Model   string
	Version string
	// MaxTokens is the provider's response cap, named in errors.
	MaxTokens int64
	// MaxInputTokens and MaxRulesPerRequest bound a judgement request;
	// RequestOverheadTokens is what a request costs besides its text.
	MaxInputTokens        int
	MaxRulesPerRequest    int
	RequestOverheadTokens int
	// SchemaCopies is how many times a request carries its response
	// schema, each copy counted against MaxInputTokens: claude sends it
	// once, as the output format; the chat engine also quotes it in the
	// JSON instruction, so twice. Zero or less counts as one.
	SchemaCopies int
	// Send sends one request: the system prompt, the shared block (files,
	// or the scope and findings) and the rules block, the reply held to
	// schema, and hands the reply's text to parse. It returns parse's
	// error, or the request's. A provider may ask again once when parse
	// fails.
	Send func(ctx context.Context, system, shared, rules string, schema map[string]any, parse func(text string) error) error
	// PlanRules groups rules for requests under a system prompt and
	// response schema, as the provider's diff requests do.
	PlanRules func(system string, schema func(ids []string) map[string]any, inputs []ruleeval.RuleInput) RulePlan
	// RunAll runs fn for every index below n, as plan.RunAll does.
	RunAll func(ctx context.Context, n int, fn func(ctx context.Context, i int) error) error
	// ErrMalformed is wrapped by the errors of a reply that cannot be
	// used. ErrTruncated and ErrSchemaTooLarge are the provider's errors
	// for a reply cut short by MaxTokens and a schema the API refuses as
	// too large: either has the group asked again in halves. A nil one
	// never matches.
	ErrMalformed      error
	ErrTruncated      error
	ErrSchemaTooLarge error
}

// RulePlan is how the rules of a request are grouped: the groups, the
// input tokens left for the files and the rules too large to send.
type RulePlan struct {
	Groups [][]ruleeval.RuleInput
	Budget int
	Errs   []error
}

// engine runs an audit in parts under its Config.
type engine struct {
	cfg Config
}

// work is one request: one part of the file set against one group of rules.
type work struct {
	chunk int
	group int
}

// split reports whether err asks for the group in halves.
func (p *engine) split(err error) bool {
	return is(err, p.cfg.ErrTruncated) || p.schemaTooLarge(err)
}

// schemaCopies returns Config.SchemaCopies, at least 1.
func (p *engine) schemaCopies() int { return max(p.cfg.SchemaCopies, 1) }

func (p *engine) schemaTooLarge(err error) bool { return is(err, p.cfg.ErrSchemaTooLarge) }

func is(err, target error) bool { return err != nil && target != nil && errors.Is(err, target) }

// ruleTokens estimates the prompt cost of one rule with its notes.
func ruleTokens(in ruleeval.RuleInput) int {
	return plan.EstimateTokens(prompt.RulesBlock([]ruleeval.RuleInput{in}))
}

// schemaTokens estimates the prompt cost of a response schema, sent as
// JSON.
func schemaTokens(schema map[string]any) int {
	b, err := json.Marshal(schema)
	if err != nil {
		// The schemas are plain maps of strings, slices and maps, which
		// always marshal.
		return 0
	}
	return plan.EstimateTokens(string(b))
}

// Detail is the structured detail response, and the judgement of a rule
// in an audit in parts (see prompt.DetailSchema).
type Detail struct {
	// Verdict is the verdict the model holds after re-reading the diff.
	Verdict string `json:"verdict"`
	// Explanation is the model's reasoning for the verdict.
	Explanation string `json:"explanation"`
	// Confidence is the model's certainty from 0 (guess) to 1 (certain).
	Confidence float64 `json:"confidence"`
	// Evidence lists the diff locations supporting the verdict.
	Evidence []Location `json:"evidence"`
}

// Empty reports whether d says neither why nor how surely: a blank
// explanation or a confidence of 0 or less. The schema requires both
// fields but cannot require them filled, and such a detail cannot be
// checked by anyone, so it is not taken for a judgement
// (strspc-manager#338).
func (d Detail) Empty() bool {
	return strings.TrimSpace(d.Explanation) == "" || d.Confidence <= 0
}

// Location is a place a Detail cites.
type Location struct {
	// File is the file path from the diff header.
	File string `json:"file"`
	// Line is the line number in the new version of the file.
	Line int `json:"line"`
	// Excerpt is a short quote of the line cited.
	Excerpt string `json:"excerpt"`
}

// ToResponse converts a judgement or a detail to the evaluator's shape.
func (d Detail) ToResponse() *ruleeval.EvalResponse {
	r := &ruleeval.EvalResponse{
		Verdict:     ruleeval.Verdict(d.Verdict),
		Explanation: d.Explanation,
		Confidence:  d.Confidence,
	}
	for _, e := range d.Evidence {
		r.Evidence = append(r.Evidence, ruleeval.Location{File: e.File, Line: e.Line, Excerpt: e.Excerpt})
	}
	return r
}

// Plan splits files into parts of rendered FileSlices whose files block
// fits budgetTokens, and returns them with the function that renders a
// part as its files block, what no part shows (lines too large to send)
// and the recoverable errors that report it. A set that needs more than one part is
// audited in parts (InParts), where a part collects findings and
// judges nothing, so it is shown alone, without the list of the whole set.
func Plan(files []ruleeval.File, budgetTokens int) (parts []string, block func(string) string, unread []prompt.Unread, errs []error) {
	budgetTokens = slicesBudget(budgetTokens)
	parts, oversize := chunkFiles(files, plan.BytesForTokens(budgetTokens))
	for _, o := range oversize {
		unread = append(unread, prompt.Unread{File: o.File, Line: o.Line})
		what := fmt.Sprintf("line %d of %s", o.Line, o.File)
		if o.Line == 0 {
			what = "file " + o.File
		}
		errs = append(errs, fmt.Errorf(
			"%s (%d bytes, ~%d tokens) exceeds the input budget of ~%d tokens and was not audited",
			what, o.Bytes, plan.EstimateTokensForBytes(o.Bytes), budgetTokens))
	}
	return parts, prompt.FilesBlock, unread, errs
}

// slicesBudget is what is left of budgetTokens, the tokens a request
// leaves its files block, for the file slices inside it once the block's
// own tags are paid for.
func slicesBudget(budgetTokens int) int {
	return budgetTokens - plan.EstimateTokens(prompt.FilesBlock(""))
}

// FilePaths returns the path of every file, in order.
func FilePaths(files []ruleeval.File) []string {
	paths := make([]string, len(files))
	for i, f := range files {
		paths[i] = f.Path
	}
	return paths
}

// oversizeLine describes a line of an audited file that cannot fit in a
// single request, or with Line 0 a file whose path alone cannot.
type oversizeLine struct {
	// File is the path of the file.
	File string
	// Line is the line number, from 1; 0 for the whole file.
	Line int
	// Bytes is the size of the line rendered in its block.
	Bytes int
}

// splitLines splits content into lines; a final newline ends the last line
// rather than opening an empty one.
func splitLines(content string) []string {
	if content == "" {
		return nil
	}
	return strings.Split(strings.TrimSuffix(content, "\n"), "\n")
}

// chunkFiles packs files, in order, into parts of at most budget bytes of
// rendered FileSlices. A file is kept whole when it fits; a larger one is
// split into line ranges, each a block of its own. A line too large for a
// part on its own is reported in oversize and left out.
func chunkFiles(files []ruleeval.File, budget int) (parts []string, oversize []oversizeLine) {
	parts, _, oversize = chunkFileParts(files, budget)
	return parts, oversize
}

// chunkFileParts is chunkFiles that also returns, for each part, the paths
// of the files it shows, whole or in part, in order.
func chunkFileParts(files []ruleeval.File, budget int) (parts []string, shown [][]string, oversize []oversizeLine) {
	var (
		cur      strings.Builder
		curPaths []string
	)
	add := func(path, piece string) {
		if cur.Len() > 0 && cur.Len()+len(piece) > budget {
			parts = append(parts, cur.String())
			shown = append(shown, curPaths)
			cur.Reset()
			curPaths = nil
		}
		cur.WriteString(piece)
		if len(curPaths) == 0 || curPaths[len(curPaths)-1] != path {
			curPaths = append(curPaths, path)
		}
	}
	for _, f := range files {
		lines := splitLines(f.Content)
		total := len(lines)
		if whole := prompt.FileSlice(f.Path, 1, total, lines); len(whole) <= budget {
			add(f.Path, whole)
			continue
		}
		// The widest tag a slice of this file can have, and its closing tag.
		frame := len(prompt.FileSliceHeader(f.Path, total, total, total)) + len("</file>\n")
		if frame >= budget {
			oversize = append(oversize, oversizeLine{File: f.Path, Bytes: frame})
			continue
		}
		for start := 0; start < total; {
			size, end := frame, start
			for end < total && size+prompt.FileLineBytes(lines[end], total) <= budget {
				size += prompt.FileLineBytes(lines[end], total)
				end++
			}
			if end == start {
				oversize = append(oversize, oversizeLine{File: f.Path, Line: start + 1, Bytes: frame + prompt.FileLineBytes(lines[start], total)})
				start++
				continue
			}
			add(f.Path, prompt.FileSlice(f.Path, start+1, total, lines[start:end]))
			start = end
		}
	}
	if cur.Len() > 0 {
		parts = append(parts, cur.String())
		shown = append(shown, curPaths)
	}
	return parts, shown, oversize
}
