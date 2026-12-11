//go:build bench

package claude_test

// TestJevProbeBench measures the Jev probes (src/ruleeval/triage/probes.go),
// the hints triage appends to a violation Claude confirms. It calls the real
// Jev API and never Claude: a stub full evaluator judges the case's rule
// violated, so triage probes it as it would after Claude.
//
// Each case is a diff of several files that violates one rule in one known
// place. The labels are accepted sets, as a violation can often be named
// more than one way. Graded: the file probe, the hunk probe (asked only when
// the file probe's top choice has p >= 0.5 and that file has more than one
// hunk), the kind probe and the new-or-pre-existing probe. The note probe is
// recorded, not graded. Audits are not covered.
//
// Run from the repository root:
//
//	STRSPC_BENCH_DRY=1 go test -tags bench ./src/ruleeval/claude/ -run 'TestJevProbeBench$' -v   # no API call
//	go test -tags bench ./src/ruleeval/claude/ -run 'TestJevProbeBench$' -v -timeout 30m          # needs JEV_API_KEY
//
// Environment: STRSPC_BENCH_DRY, STRSPC_BENCH_OUT, STRSPC_BENCH_WORKERS and
// STRSPC_JEV_BENCH_REPS, as for TestJevBench. It writes
// jev-probe-results.jsonl (one row per run) and jev-probe-report.md.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/SteerSpec/strspc-manager/src/ruleeval"
	"github.com/SteerSpec/strspc-manager/src/ruleeval/jev"
	"github.com/SteerSpec/strspc-manager/src/ruleeval/triage"
)

// probeCase is a diff that violates Rule in a known place.
type probeCase struct {
	// ID names the case.
	ID string
	// Rule is the rule the diff violates.
	Rule string
	// Why says where and how the diff violates it.
	Why string
	// Diff is the change probed.
	Diff string
	// Files are the accepted answers of the file probe: paths, or "none".
	// The first is the file whose hunks are graded.
	Files []string
	// Hunks are the accepted answers of the hunk probe in Files[0]: h1 is
	// its first hunk.
	Hunks []string
	// Kinds are the accepted answers of the kind probe.
	Kinds []string
	// New is whether the violation is in lines the diff adds.
	New bool
}

// probeHunk is one hunk of editFile: where it starts in the file before the
// change, the function git names in its header, and its lines, each
// prefixed with " " (context), "+" (added) or "-" (removed).
type probeHunk struct {
	old   int
	fn    string
	lines []string
}

// editFile renders a unified diff changing path by hs, in order.
func editFile(path string, hs ...probeHunk) string {
	var b strings.Builder
	fmt.Fprintf(&b, "diff --git a/%s b/%s\nindex 2222222..3333333 100644\n--- a/%s\n+++ b/%s\n", path, path, path, path)
	shift := 0
	for _, h := range hs {
		var oldN, newN int
		for _, l := range h.lines {
			switch l[0] {
			case ' ':
				oldN++
				newN++
			case '-':
				oldN++
			case '+':
				newN++
			}
		}
		fmt.Fprintf(&b, "@@ -%d,%d +%d,%d @@", h.old, oldN, h.old+shift, newN)
		if h.fn != "" {
			b.WriteString(" " + h.fn)
		}
		b.WriteString("\n")
		for _, l := range h.lines {
			b.WriteString(l + "\n")
		}
		shift += newN - oldN
	}
	return b.String()
}

// probeCases put the violation in a different file position and hunk from
// case to case, so that a bias towards the first option does not read as
// accuracy.
var probeCases = []probeCase{
	{
		ID: "goconv004-second-hunk", Rule: "GOCONV-004",
		Why: "Checksum formats its cause with %v; Download's change is fine",
		Diff: editFile("docs/REFERENCE.md", probeHunk{old: 40, fn: "", lines: []string{
			" ## Remote sources", "-Sources are downloaded once per run.", "+Sources are downloaded once per run and checked against their checksum.",
		}}) + editFile("src/remote/fetch.go",
			probeHunk{old: 20, fn: "func Download(ctx context.Context, url string) ([]byte, error) {", lines: []string{
				" \treq, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)", " \tif err != nil {",
				"-\t\treturn nil, err", "+\t\treturn nil, fmt.Errorf(\"building request for %s: %w\", url, err)", " \t}",
			}},
			probeHunk{old: 48, fn: "func Checksum(path string) (string, error) {", lines: []string{
				" \tdata, err := os.ReadFile(path)", " \tif err != nil {",
				"-\t\treturn \"\", err", "+\t\treturn \"\", fmt.Errorf(\"hashing %s: %v\", path, err)", " \t}",
			}},
		) + newFile("src/remote/fetch_test.go", "package remote", "", "import \"testing\"", "",
			"func TestChecksumMissing(t *testing.T) {", "\tif _, err := Checksum(\"no-such-file\"); err == nil {",
			"\t\tt.Fatal(\"want an error\")", "\t}", "}"),
		Files: []string{"src/remote/fetch.go"}, Hunks: []string{"h2"}, Kinds: []string{"wrong", "missing"}, New: true,
	},
	{
		ID: "goconv005-first-file", Rule: "GOCONV-005",
		Why: "Fetch does an HTTP request with no context.Context",
		Diff: editFile("src/index/fetch.go",
			probeHunk{old: 12, fn: "", lines: []string{
				" // Fetch downloads the release index at url.", "-func Fetch(ctx context.Context, url string) ([]byte, error) {",
				"-\treq, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)", "-\tif err != nil {", "-\t\treturn nil, err", "-\t}",
				"-\tresp, err := http.DefaultClient.Do(req)", "+func Fetch(url string) ([]byte, error) {", "+\tresp, err := http.Get(url)",
				" \tif err != nil {",
			}},
			probeHunk{old: 40, fn: "func Parse(data []byte) (Index, error) {", lines: []string{
				" \tvar idx Index", "-\terr := json.Unmarshal(data, &idx)", "+\tif err := json.Unmarshal(data, &idx); err != nil {",
				"+\t\treturn Index{}, fmt.Errorf(\"parsing index: %w\", err)", "+\t}", " \treturn idx, nil",
			}},
		) + editFile("src/index/version.go", probeHunk{old: 8, fn: "func Latest(idx Index) string {", lines: []string{
			" \tif len(idx.Versions) == 0 {", "-\t\treturn \"\"", "+\t\treturn \"v0.0.0\"", " \t}",
		}}) + newFile("src/index/version_test.go", "package index", "", "import \"testing\"", "",
			"func TestLatestEmpty(t *testing.T) {", "\tif got := Latest(Index{}); got != \"v0.0.0\" {",
			"\t\tt.Errorf(\"Latest = %q\", got)", "\t}", "}"),
		Files: []string{"src/index/fetch.go"}, Hunks: []string{"h1"}, Kinds: []string{"missing"}, New: true,
	},
	{
		ID: "goconv007-third-hunk", Rule: "GOCONV-007",
		Why: "Kebab is exported with no doc comment; the other additions are documented",
		Diff: editFile("src/entity/doc.go", probeHunk{old: 1, fn: "", lines: []string{
			"-// Package entity reads entity files.", "+// Package entity reads and writes entity files.", " package entity",
		}}) + editFile("src/entity/id.go", probeHunk{old: 30, fn: "", lines: []string{
			" }", "+", "+// IsRuleID reports whether id names a rule, such as ENT-001.", "+func IsRuleID(id string) bool {",
			"+\treturn strings.Contains(id, \"-\")", "+}",
		}}) + editFile("src/entity/slug.go",
			probeHunk{old: 5, fn: "", lines: []string{
				"-// Slug lowercases id.", "+// Slug lowercases id and replaces dots with dashes.", " func Slug(id string) string {",
			}},
			probeHunk{old: 14, fn: "func Slug(id string) string {", lines: []string{
				" }", "+", "+// Snake lowercases id and replaces dots with underscores.", "+func Snake(id string) string {",
				"+\treturn strings.ReplaceAll(strings.ToLower(id), \".\", \"_\")", "+}",
			}},
			probeHunk{old: 22, fn: "func Title(id string) string {", lines: []string{
				" }", "+", "+func Kebab(id string) string {", "+\treturn strings.ReplaceAll(Slug(id), \"_\", \"-\")", "+}",
			}},
		),
		Files: []string{"src/entity/slug.go"}, Hunks: []string{"h3"}, Kinds: []string{"missing", "incomplete"}, New: true,
	},
	{
		ID: "mod001-middle-file", Rule: "MOD-001",
		Why: "checkTitle prints to stderr; its other check adds a Diagnostic",
		Diff: editFile("src/rulelint/rulelint.go", probeHunk{old: 210, fn: "func lintFile(f *entity.File, res *result.Result) {", lines: []string{
			" \tcheckBodies(f, res)", "+\tcheckTitle(f, res)", " }",
		}}) + editFile("src/rulelint/title.go",
			probeHunk{old: 3, fn: "", lines: []string{
				" import (", "+\t\"fmt\"", "+\t\"os\"", "+", " \t\"github.com/SteerSpec/strspc-manager/src/entity\"",
			}},
			probeHunk{old: 12, fn: "func checkTitle(f *entity.File, res *result.Result) {", lines: []string{
				" \tif f.Entity.Title == \"\" {", "-\t\tres.Add(result.Diagnostic{Module: module, Code: \"RL099\", Severity: result.Warning, Message: \"no title\"})",
				"+\t\tres.Add(result.Diagnostic{Module: module, Code: \"RL099\", Severity: result.Warning, Message: \"entity \" + f.Entity.ID + \" has no title\"})", " \t}",
			}},
			probeHunk{old: 16, fn: "func checkTitle(f *entity.File, res *result.Result) {", lines: []string{
				" \t}", "+\tif len(f.Entity.Title) > 80 {", "+\t\tfmt.Fprintf(os.Stderr, \"warning: %s has a long title\\n\", f.Entity.ID)", "+\t}", " }",
			}},
		) + newFile("src/rulelint/title_test.go", "package rulelint", "", "import \"testing\"", "",
			"func TestCheckTitleEmpty(t *testing.T) {", "\tt.Skip(\"todo\")", "}"),
		Files: []string{"src/rulelint/title.go"}, Hunks: []string{"h3"}, Kinds: []string{"forbidden"}, New: true,
	},
	{
		ID: "mod005-last-file", Rule: "MOD-005",
		Why: "theme.go imports strspc-CLI's config package and uses it",
		Diff: editFile("docs/REFERENCE.md", probeHunk{old: 120, fn: "", lines: []string{
			" ## Rendering", "+Themes are named in the renderer's options.",
		}}) + editFile("src/render/color.go", probeHunk{old: 9, fn: "func Color(level string) string {", lines: []string{
			" \tcase \"error\":", "-\t\treturn \"red\"", "+\t\treturn \"bright-red\"",
		}}) + editFile("src/render/theme.go",
			probeHunk{old: 3, fn: "", lines: []string{
				" import (", "+\tclicfg \"github.com/SteerSpec/strspc-CLI/src/config\"", " \t\"github.com/SteerSpec/strspc-manager/src/entity\"",
			}},
			probeHunk{old: 18, fn: "func Theme(o Options) string {", lines: []string{
				" \tif o.Theme != \"\" {", " \t\treturn o.Theme", " \t}", "+\tif c, err := clicfg.Load(); err == nil {", "+\t\treturn c.Render.Theme", "+\t}",
			}},
			probeHunk{old: 30, fn: "func Theme(o Options) string {", lines: []string{
				" \treturn \"default\"", " }", "+", "+// Themes lists the built-in themes.", "+func Themes() []string { return []string{\"default\", \"dark\"} }",
			}},
		),
		Files: []string{"src/render/theme.go"}, Hunks: []string{"h1", "h2"}, Kinds: []string{"forbidden"}, New: true,
	},
	{
		ID: "mod006-spec-touched", Rule: "MOD-006",
		Why: "rulelint.go emits a new code RL099; docs/SPEC.md changes, but not for RL099",
		Diff: editFile("docs/SPEC.md", probeHunk{old: 559, fn: "", lines: []string{
			"-| RL041 | Error | A rule of a Standard Realm that supersedes another is past Draft. |",
			"+| RL041 | Error | A rule of a Standard Realm that supersedes another is past Draft and not Abandoned. |",
		}}) + editFile("src/rulelint/rulelint.go",
			probeHunk{old: 88, fn: "func checkBodies(f *entity.File, res *result.Result) {", lines: []string{
				" \tfor _, r := range f.Rules {", "-\t\tif r.Body == \"\" {", "+\t\tif strings.TrimSpace(r.Body) == \"\" {",
			}},
			probeHunk{old: 140, fn: "func checkEntity(f *entity.File, res *result.Result) {", lines: []string{
				" \t}", "+\tif f.Entity.Title == \"\" {",
				"+\t\tres.Add(result.Diagnostic{Module: module, Code: \"RL099\", Severity: result.Warning, Message: \"entity \" + f.Entity.ID + \" has no title\"})",
				"+\t}", " }",
			}},
		),
		Files: []string{"src/rulelint/rulelint.go", "docs/SPEC.md"}, Hunks: []string{"h2"}, Kinds: []string{"missing"}, New: true,
	},
	{
		ID: "goconv004-pre-existing", Rule: "GOCONV-004",
		Why: "Load's %v was there before; the diff adds a comment above it and a compliant function",
		Diff: editFile("src/manifest/load.go",
			probeHunk{old: 9, fn: "func Load(path string) ([]byte, error) {", lines: []string{
				" \tdata, err := os.ReadFile(path)", "+\t// A missing manifest is an error: callers check for one first.", " \tif err != nil {",
				" \t\treturn nil, fmt.Errorf(\"reading manifest %s: %v\", path, err)", " \t}",
			}},
			probeHunk{old: 20, fn: "func Load(path string) ([]byte, error) {", lines: []string{
				" }", "+", "+// Exists reports whether a manifest is at path.", "+func Exists(path string) (bool, error) {",
				"+\t_, err := os.Stat(path)", "+\tif errors.Is(err, fs.ErrNotExist) {", "+\t\treturn false, nil", "+\t}",
				"+\tif err != nil {", "+\t\treturn false, fmt.Errorf(\"checking manifest %s: %w\", path, err)", "+\t}", "+\treturn true, nil", "+}",
			}},
		) + newFile("src/manifest/load_test.go", "package manifest", "", "import \"testing\"", "",
			"func TestExistsMissing(t *testing.T) {", "\tif ok, err := Exists(\"no-such-file\"); ok || err != nil {",
			"\t\tt.Fatalf(\"Exists = %v, %v\", ok, err)", "\t}", "}"),
		Files: []string{"src/manifest/load.go"}, Hunks: []string{"h1"}, Kinds: []string{"wrong", "missing"}, New: false,
	},
}

// probeRow is one probed run of a case. Error marks a run that gave
// nothing to grade; Warnings are partial failures.
type probeRow struct {
	// Case is the case's ID, and Rep numbers its runs from 0.
	Case string `json:"case"`
	Rep  int    `json:"rep"`
	// Rule is the rule the case violates.
	Rule string `json:"rule"`
	// WantFiles, WantHunks, WantKinds and WantNew are the case's labels.
	WantFiles []string `json:"want_files"`
	WantHunks []string `json:"want_hunks"`
	WantKinds []string `json:"want_kinds"`
	WantNew   bool     `json:"want_new"`
	// Answers are Jev's answers by probe: file, hunk, kind, note and new.
	Answers map[string]jev.Answer `json:"answers,omitempty"`
	// Hint is the text triage appended to the stub's explanation.
	Hint string `json:"hint,omitempty"`
	// InputTokens, OutputTokens and Seconds are the run's usage and time.
	InputTokens  int64   `json:"input_tokens"`
	OutputTokens int64   `json:"output_tokens"`
	Seconds      float64 `json:"seconds"`
	// Error is why the run gave nothing to grade.
	Error string `json:"error,omitempty"`
	// Warnings are partial failures.
	Warnings []string `json:"warnings,omitempty"`
}

// askRecorder is the Fast that triage asks during a probe run: the real
// client, with every response kept.
type askRecorder struct {
	*jev.Client
	mu    sync.Mutex
	resps []*jev.Response
}

// Ask asks the real client and keeps its response.
func (r *askRecorder) Ask(ctx context.Context, state any, qs map[string]jev.Question) (*jev.Response, error) {
	resp, err := r.Client.Ask(ctx, state, qs)
	if resp != nil {
		r.mu.Lock()
		r.resps = append(r.resps, resp)
		r.mu.Unlock()
	}
	return resp, err
}

// judgeViolated is the Full behind triage in a probe run: it judges every
// rule it is sent violated, so that triage probes it.
type judgeViolated struct{}

// Evaluate is not used: triage sends batches.
func (judgeViolated) Evaluate(context.Context, ruleeval.EvalRequest) (*ruleeval.EvalResponse, error) {
	return nil, errors.New("judgeViolated: Evaluate is not used")
}

// EvaluateBatch judges every rule violated.
func (judgeViolated) EvaluateBatch(_ context.Context, req ruleeval.BatchRequest) (*ruleeval.BatchResponse, error) {
	out := &ruleeval.BatchResponse{Verdicts: make(map[string]*ruleeval.EvalResponse, len(req.Inputs))}
	for _, in := range req.Inputs {
		out.Verdicts[in.Rule.ID] = &ruleeval.EvalResponse{Verdict: ruleeval.Violated, Explanation: "Judged violated by the benchmark."}
	}
	return out, nil
}

// Model names the stub.
func (judgeViolated) Model() string { return "judge-violated" }

// PromptVersion names the stub.
func (judgeViolated) PromptVersion() string { return "judge-violated" }

func TestJevProbeBench(t *testing.T) {
	dry := os.Getenv("STRSPC_BENCH_DRY") == "1"
	if !dry && os.Getenv(jev.EnvAPIKey) == "" && os.Getenv(jev.EnvAPIKeyFallback) == "" {
		t.Skipf("%s and %s not set (STRSPC_BENCH_DRY=1 runs without them)", jev.EnvAPIKey, jev.EnvAPIKeyFallback)
	}
	root := repoRoot(t)
	reps, workers := envInt(t, "STRSPC_JEV_BENCH_REPS", 5), max(1, envInt(t, "STRSPC_BENCH_WORKERS", 4))
	out := os.Getenv("STRSPC_BENCH_OUT")
	if out == "" {
		out = filepath.Join(os.TempDir(), "strspc-jev-probe-bench-"+time.Now().Format("20060102-150405"))
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}

	ctx := t.Context()
	inputs, coreSource := ruleInputs(ctx, t, root)
	byRule := make(map[string]ruleeval.RuleInput, len(inputs))
	for _, in := range inputs {
		byRule[in.Rule.ID] = in
	}
	type probeJob struct {
		c   probeCase
		rep int
		in  ruleeval.RuleInput
	}
	var jobs []probeJob
	for _, c := range probeCases {
		in, ok := byRule[c.Rule]
		if !ok {
			t.Fatalf("case %s: rule %s is not a D, P or I rule of the sources", c.ID, c.Rule)
		}
		for rep := range reps {
			jobs = append(jobs, probeJob{c: c, rep: rep, in: in})
		}
	}
	t.Logf("sources: %s and ./rules/: %d cases, %d runs of up to 3 calls; output in %s", coreSource, len(probeCases), len(jobs), out)
	if dry {
		return
	}

	f, err := os.Create(filepath.Join(out, "jev-probe-results.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var (
		mu   sync.Mutex
		rows []probeRow
		wg   sync.WaitGroup
		sem  = make(chan struct{}, workers)
	)
	for _, j := range jobs {
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			r := probeRun(ctx, j.c, j.rep, j.in, jev.Config{})
			line, err := json.Marshal(r)
			mu.Lock()
			defer mu.Unlock()
			rows = append(rows, r)
			if err == nil {
				_, err = f.Write(append(line, '\n'))
			}
			if err != nil {
				t.Errorf("writing %s run %d: %v", j.c.ID, j.rep, err)
			}
		}()
	}
	wg.Wait()

	report := writeProbeReport(rows)
	if err := os.WriteFile(filepath.Join(out, "jev-probe-report.md"), []byte(report), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Log("\n" + report)
	failed := 0
	for _, r := range rows {
		if r.Error != "" {
			failed++
		}
	}
	if len(rows) > 0 && failed == len(rows) {
		t.Errorf("all %d runs failed; first: %s", failed, rows[0].Error)
	}
}

// probeRun sends c's diff and rule through triage, which clears nothing at
// a threshold of 0 and probes the violation the stub reports, and records
// the probes' answers. cfg configures the Jev client.
func probeRun(ctx context.Context, c probeCase, rep int, in ruleeval.RuleInput, cfg jev.Config) probeRow {
	r := probeRow{Case: c.ID, Rep: rep, Rule: c.Rule, WantFiles: c.Files, WantHunks: c.Hunks, WantKinds: c.Kinds, WantNew: c.New}
	cl, err := jev.New(cfg)
	if err != nil {
		r.Error = err.Error()
		return r
	}
	rec := &askRecorder{Client: cl}
	zero := 0.0
	p, err := triage.New(rec, judgeViolated{}, triage.Config{Threshold: &zero})
	if err != nil {
		r.Error = err.Error()
		return r
	}
	start := time.Now()
	resp, err := p.EvaluateBatch(ctx, ruleeval.BatchRequest{EntityID: in.EntityID, Inputs: []ruleeval.RuleInput{in}, Diff: c.Diff})
	r.Seconds = time.Since(start).Seconds()
	u := cl.Usage()
	r.InputTokens, r.OutputTokens = u.InputTokens, u.OutputTokens
	if err != nil {
		r.Error = err.Error()
		return r
	}
	for _, e := range resp.Errors {
		r.Warnings = append(r.Warnings, e.Error())
	}
	if v := resp.Verdicts[c.Rule]; v != nil {
		r.Hint = strings.TrimSpace(strings.TrimPrefix(v.Explanation, "Judged violated by the benchmark."))
	}
	r.Answers = map[string]jev.Answer{}
	for _, resp := range rec.resps {
		for k, a := range resp.Answers {
			if name, ok := strings.CutPrefix(k, c.Rule+":"); ok {
				r.Answers[name] = a
			}
		}
	}
	if _, ok := r.Answers["kind"]; !ok {
		r.Error = "the probes gave no answer for " + c.Rule
	}
	return r
}

// probeCounts tallies the runs that gave probe answers.
type probeCounts struct {
	// Runs counts the runs graded.
	Runs int
	// FileRight counts the runs whose file probe chose an accepted answer.
	FileRight int
	// HunkAsked counts the runs whose hunk probe was asked, and HunkRight
	// those that chose an accepted hunk of the graded file.
	HunkAsked, HunkRight int
	// KindRight counts the runs whose kind probe chose an accepted kind.
	KindRight int
	// NewAsked counts the runs whose new probe was answered, and NewRight
	// those whose p >= 0.5 matched the label.
	NewAsked, NewRight int
}

func (c *probeCounts) add(r probeRow) {
	c.Runs++
	file := ""
	if a, ok := r.Answers["file"]; ok {
		file = strings.TrimPrefix(a.Choice, "file:")
		if slices.Contains(r.WantFiles, file) {
			c.FileRight++
		}
	}
	if a, ok := r.Answers["hunk"]; ok {
		c.HunkAsked++
		if len(r.WantFiles) > 0 && file == r.WantFiles[0] && slices.Contains(r.WantHunks, a.Choice) {
			c.HunkRight++
		}
	}
	if a, ok := r.Answers["kind"]; ok && slices.Contains(r.WantKinds, a.Choice) {
		c.KindRight++
	}
	if a, ok := r.Answers["new"]; ok && a.Noul != nil {
		c.NewAsked++
		if (*a.Noul >= 0.5) == r.WantNew {
			c.NewRight++
		}
	}
}

func probeTally(rows []probeRow) probeCounts {
	var c probeCounts
	for _, r := range rows {
		if r.Error == "" {
			c.add(r)
		}
	}
	return c
}

func writeProbeReport(rows []probeRow) string {
	rows = slices.Clone(rows)
	slices.SortFunc(rows, func(a, b probeRow) int {
		return cmpJoin(strings.Compare(a.Case, b.Case), a.Rep-b.Rep)
	})
	var b strings.Builder
	var failed int
	var in, outTok int64
	for _, r := range rows {
		if r.Error != "" {
			failed++
		}
		in += r.InputTokens
		outTok += r.OutputTokens
	}
	plural := "s"
	if failed == 1 {
		plural = ""
	}
	b.WriteString("# Jev probe benchmark\n\n")
	fmt.Fprintf(&b, "%d runs of up to 3 calls to %s, %d failed run%s. %d input and %d output tokens: about $%.4f at $%.3f per million input tokens.\n\n",
		len(rows), jev.DefaultModel, failed, plural, in, outTok, float64(in)*jevInputUSDPerMTok/1e6, jevInputUSDPerMTok)
	b.WriteString("Each run is one probed violation: triage asks Jev about the rule, a stub judges it violated, and Jev's probes are graded against the case's accepted answers. ")
	b.WriteString("The hunk probe is asked only when the file probe's top choice has p ≥ 0.5 and that file has more than one hunk; it is right only for an accepted hunk of the case's first accepted file. ")
	b.WriteString("The new probe is right when p ≥ 0.5 matches whether the violation is in added lines.\n\n")

	c := probeTally(rows)
	b.WriteString("## Accuracy\n\n| probe | right |\n|---|---|\n")
	fmt.Fprintf(&b, "| file | %d of %d (%s) |\n", c.FileRight, c.Runs, share(c.FileRight, c.Runs))
	fmt.Fprintf(&b, "| hunk | %d of %d (%s) |\n", c.HunkRight, c.HunkAsked, share(c.HunkRight, c.HunkAsked))
	fmt.Fprintf(&b, "| kind | %d of %d (%s) |\n", c.KindRight, c.Runs, share(c.KindRight, c.Runs))
	fmt.Fprintf(&b, "| new or pre-existing | %d of %d (%s) |\n", c.NewRight, c.NewAsked, share(c.NewRight, c.NewAsked))

	b.WriteString("\n## Cases\n\n| case | rule | file right | hunk right | kind right | new right | Jev's kinds by run |\n|---|---|---|---|---|---|---|\n")
	for i := 0; i < len(rows); {
		id, rule := rows[i].Case, rows[i].Rule
		var cc probeCounts
		var kinds []string
		for ; i < len(rows) && rows[i].Case == id; i++ {
			if rows[i].Error != "" {
				continue
			}
			cc.add(rows[i])
			kinds = append(kinds, rows[i].Answers["kind"].Choice)
		}
		fmt.Fprintf(&b, "| %s | %s | %d of %d | %d of %d | %d of %d | %d of %d | %s |\n", id, rule,
			cc.FileRight, cc.Runs, cc.HunkRight, cc.HunkAsked, cc.KindRight, cc.Runs, cc.NewRight, cc.NewAsked, strings.Join(kinds, ", "))
	}

	var hints []string
	for _, r := range rows {
		if r.Error == "" && r.Rep == 0 && r.Hint != "" {
			hints = append(hints, fmt.Sprintf("- %s: %s", r.Case, r.Hint))
		}
	}
	if len(hints) > 0 {
		b.WriteString("\n## Hints\n\nThe hint triage appended in each case's first run.\n\n" + strings.Join(hints, "\n") + "\n")
	}

	var errs []string
	for _, r := range rows {
		if r.Error != "" {
			errs = append(errs, fmt.Sprintf("- %s run %d: %s", r.Case, r.Rep, r.Error))
		}
		for _, w := range r.Warnings {
			errs = append(errs, fmt.Sprintf("- %s run %d (warning): %s", r.Case, r.Rep, w))
		}
	}
	if len(errs) > 0 {
		b.WriteString("\n## Errors\n\n" + strings.Join(errs, "\n") + "\n")
	}
	return b.String()
}
