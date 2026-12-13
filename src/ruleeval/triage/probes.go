package triage

import (
	"context"
	"fmt"
	"path"
	"regexp"
	"strconv"
	"strings"

	"github.com/SteerSpec/strspc-manager/src/ruleeval"
	"github.com/SteerSpec/strspc-manager/src/ruleeval/internal/plan"
	"github.com/SteerSpec/strspc-manager/src/ruleeval/jev"
)

// Probes: Jev cannot explain a violation, but it can answer narrower
// questions about one. A rule the full evaluator judges violated gets a
// fixed set of them, whose top answers are appended to its explanation as
// hints, never as evidence.
const (
	// probeVersion identifies the probe set and wording; cache keys mix it
	// in through PromptVersion.
	probeVersion = "p1"
	// maxOptions is the most options a Jev choice question accepts.
	maxOptions = 255
	// hunkThreshold is the file probe's probability above which the hunks
	// (or line ranges) of that file are probed.
	hunkThreshold = 0.5
	// auditRangeLines is the size of the line ranges an audit's file is
	// split into for the hunk probe.
	auditRangeLines = 40
	// maxNoteChars bounds a note's text in the note probe's options.
	maxNoteChars = 200

	optNone = "none"
	optBody = "body"

	// File probe options are a path behind one of these prefixes, which
	// keeps a file named "none" apart from optNone.
	optFile = "file:"
	optDir  = "dir:"
)

// The kinds of violation the kind probe offers.
var kinds = map[string]string{
	"missing":    "Something the rule requires is absent.",
	"forbidden":  "Something the rule prohibits is present.",
	"wrong":      "Something the rule governs is present but wrong in value or form.",
	"incomplete": "The rule is applied in some places but not all.",
}

var kindNames = map[string]string{
	"missing":    "something required is absent",
	"forbidden":  "something prohibited is present",
	"wrong":      "present but wrong in value or form",
	"incomplete": "applied in some places but not all",
}

// target is one option of the hunk probe: where it starts and its label.
type target struct {
	line  int
	label string
}

// subject is what the probes point into: the files of the diff or file
// set, as file probe options, and each file's hunks or line ranges.
type subject struct {
	audit   bool
	options map[string]string   // file probe options (no "none"), optFile or optDir + path
	grouped bool                // options are directories, not files
	targets map[string][]target // per file
}

func newSubject(req ruleeval.BatchRequest) subject {
	s := subject{audit: req.Files != nil, targets: map[string][]target{}}
	var paths []string
	if s.audit {
		for _, f := range req.Files {
			paths = append(paths, f.Path)
			s.targets[f.Path] = lineRanges(f.Content)
		}
	} else {
		for _, f := range plan.SplitDiff(req.Diff) {
			paths = append(paths, f.Path)
			s.targets[f.Path] = hunkTargets(f.Hunks)
		}
	}
	s.options = map[string]string{}
	if len(paths) < maxOptions {
		for _, p := range paths {
			s.options[optFile+p] = "The file " + p + "."
		}
		return s
	}
	s.grouped = true
	s.options = dirOptions(paths)
	return s
}

// dirOptions groups paths by directory, cutting the directories to fewer
// levels until the groups, with "none", fit in one question. At depth 0
// every file is under "./", which always fits.
func dirOptions(paths []string) map[string]string {
	depth := 0
	for _, p := range paths {
		depth = max(depth, len(dirParts(p)))
	}
	for ; ; depth-- {
		opts := map[string]string{}
		for _, p := range paths {
			parts := dirParts(p)
			d := "./"
			if len(parts) > 0 && depth > 0 {
				d = strings.Join(parts[:min(depth, len(parts))], "/") + "/"
			}
			opts[optDir+d] = "A file under " + d + "."
		}
		if len(opts) < maxOptions || depth == 0 {
			return opts
		}
	}
}

// dirParts returns the directories of p, outermost first; none for a file
// at the root.
func dirParts(p string) []string {
	d := path.Dir(p)
	if d == "." || d == "/" {
		return nil
	}
	return strings.Split(strings.TrimPrefix(d, "/"), "/")
}

var hunkStart = regexp.MustCompile(`^@@ -\d+(?:,\d+)? \+(\d+)`)

func hunkTargets(hunks []string) []target {
	var out []target
	for _, h := range hunks {
		first, _, _ := strings.Cut(h, "\n")
		line := 0
		if m := hunkStart.FindStringSubmatch(first); m != nil {
			line, _ = strconv.Atoi(m[1])
		}
		out = append(out, target{line: line, label: strings.TrimSpace(first)})
	}
	return out
}

func lineRanges(content string) []target {
	n := strings.Count(content, "\n")
	if content != "" && !strings.HasSuffix(content, "\n") {
		n++
	}
	var out []target
	for start := 1; start <= n; start += auditRangeLines {
		end := min(start+auditRangeLines-1, n)
		out = append(out, target{line: start, label: fmt.Sprintf("lines %d to %d", start, end)})
	}
	return out
}

// probe asks the probes of every rule of ids, the rules judged violated,
// and returns the hints to append to each explanation.
func (p *Provider) probe(ctx context.Context, req ruleeval.BatchRequest, inputs map[string]ruleeval.RuleInput, ids []string) (map[string]string, error) {
	sub := newSubject(req)
	st := state(req)

	first := map[string]jev.Question{}
	for _, id := range ids {
		in := inputs[id]
		ask := func(name, q string, crit any, typ string) {
			first[id+":"+name] = jev.Question{Type: typ, Instructions: probeInstructions(in, sub.audit, q), Criteria: crit}
		}
		if len(sub.options) > 0 {
			crit := map[string]string{optNone: "No single file or place can be named."}
			for k, v := range sub.options {
				crit[k] = v
			}
			ask("file", "Where is the violation?", crit, jev.TypeChoice)
		}
		ask("kind", "What kind of violation is it?", kinds, jev.TypeChoice)
		if len(in.Notes) > 0 && len(in.Notes) < maxOptions {
			crit := map[string]string{optBody: "The rule's own statement."}
			for _, n := range in.Notes {
				crit[n.ID] = "The " + n.Type + " note: " + truncate(strings.TrimSpace(n.Content), maxNoteChars)
			}
			ask("note", "Which part of the rule does the code break most directly?", crit, jev.TypeChoice)
		}
		if !sub.audit {
			ask("new", "Is the violation in lines the diff adds, rather than in code it leaves unchanged?", nil, jev.TypeNoul)
		}
	}
	resp, err := p.fast.Ask(ctx, st, first)
	if err != nil {
		return nil, err
	}

	// The hunk round: a file with one hunk or range needs no question.
	second := map[string]jev.Question{}
	files := map[string]string{}
	only := map[string]target{}
	for _, id := range ids {
		a, ok := resp.Answers[id+":file"]
		if !ok || sub.grouped || !strings.HasPrefix(a.Choice, optFile) || a.Probabilities[a.Choice] < hunkThreshold {
			continue
		}
		file := strings.TrimPrefix(a.Choice, optFile)
		ts := sub.targets[file]
		if len(ts) == 1 {
			only[id] = ts[0]
			continue
		}
		if len(ts) == 0 || len(ts) > maxOptions {
			continue
		}
		prefix := "h"
		if sub.audit {
			prefix = "r"
		}
		crit := map[string]string{}
		for i, t := range ts {
			crit[prefix+strconv.Itoa(i+1)] = t.label
		}
		where := "Which hunk of " + file + " holds the violation?"
		if sub.audit {
			where = "Which lines of " + file + " hold the violation?"
		}
		second[id+":hunk"] = jev.Question{Type: jev.TypeChoice, Instructions: probeInstructions(inputs[id], sub.audit, where), Criteria: crit}
		files[id] = file
	}
	var hunks *jev.Response
	if len(second) > 0 {
		if hunks, err = p.fast.Ask(ctx, st, second); err != nil {
			return nil, err
		}
	}

	out := map[string]string{}
	for _, id := range ids {
		var parts []string
		if a, ok := resp.Answers[id+":file"]; ok && a.Choice != optNone {
			where := strings.TrimPrefix(strings.TrimPrefix(a.Choice, optFile), optDir)
			part := fmt.Sprintf("in %s (p=%.2f)", where, a.Probabilities[a.Choice])
			if t, ok := only[id]; ok {
				part += fmt.Sprintf(", near line %d, %s", t.line, quoteLabel(t.label, sub.audit))
			} else if hunks != nil {
				if h, ok := hunks.Answers[id+":hunk"]; ok {
					if t, ok := pick(sub.targets[files[id]], h.Choice); ok {
						part += fmt.Sprintf(", near line %d, %s (p=%.2f)", t.line, quoteLabel(t.label, sub.audit), h.Probabilities[h.Choice])
					}
				}
			}
			parts = append(parts, part)
		}
		if a, ok := resp.Answers[id+":kind"]; ok {
			parts = append(parts, fmt.Sprintf("kind: %s, %s (p=%.2f)", a.Choice, kindNames[a.Choice], a.Probabilities[a.Choice]))
		}
		if a, ok := resp.Answers[id+":note"]; ok {
			what := a.Choice
			if what == optBody {
				what = "the rule's statement"
			}
			parts = append(parts, fmt.Sprintf("breaks %s (p=%.2f)", what, a.Probabilities[a.Choice]))
		}
		if a, ok := resp.Answers[id+":new"]; ok && a.Noul != nil {
			parts = append(parts, fmt.Sprintf("in lines the diff adds: p=%.2f", *a.Noul))
		}
		if len(parts) > 0 {
			out[id] = "\n\nJev hints (probabilities from triage, not evidence): " + strings.Join(parts, "; ") + "."
		}
	}
	return out, nil
}

// pick returns the target an option of the hunk probe names (h1.., r1..).
func pick(ts []target, opt string) (target, bool) {
	if len(opt) < 2 {
		return target{}, false
	}
	i, err := strconv.Atoi(opt[1:])
	if err != nil || i < 1 || i > len(ts) {
		return target{}, false
	}
	return ts[i-1], true
}

func quoteLabel(label string, audit bool) string {
	if audit {
		return label
	}
	return "hunk " + strconv.Quote(label)
}

// probeInstructions is the triage question's text, which ends with the
// rule, followed by the probe's own question.
func probeInstructions(in ruleeval.RuleInput, audit bool, q string) string {
	return instructions(in, audit) + "\nThe code has been judged to violate this rule. " + q
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}

// violatedIDs returns the IDs of the violated verdicts, in input order.
func violatedIDs(inputs []ruleeval.RuleInput, verdicts map[string]*ruleeval.EvalResponse) []string {
	var ids []string
	for _, in := range inputs {
		if v := verdicts[in.Rule.ID]; v != nil && v.Verdict == ruleeval.Violated {
			ids = append(ids, in.Rule.ID)
		}
	}
	return ids
}
