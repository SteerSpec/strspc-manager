package ruleeval_test

import (
	"context"
	"strings"
	"testing"

	"github.com/SteerSpec/strspc-manager/src/entity"
	"github.com/SteerSpec/strspc-manager/src/ruleeval"
)

// gitFileDiff renders a one-hunk git diff of path.
func gitFileDiff(path string) string {
	return "diff --git a/" + path + " b/" + path + "\n--- a/" + path + "\n+++ b/" + path + "\n@@ -1 +1 @@\n-a\n+b\n"
}

// localInput is a rule of entity entityID from a source with scope local.
func localInput(entityID, ruleID, source string) ruleeval.RuleInput {
	in := entityInput(entityID, ruleID, "I")
	in.Source = source
	in.Scope = "local"
	return in
}

// outOfScope returns the EventOutOfScope events observed, by rule ID.
func outOfScope(obs *recordingObserver) map[string]ruleeval.Event {
	obs.mu.Lock()
	defer obs.mu.Unlock()
	out := map[string]ruleeval.Event{}
	for _, ev := range obs.events {
		if ev.Kind == ruleeval.EventOutOfScope {
			out[ev.RuleID] = ev
		}
	}
	return out
}

// A rule of a local source is not judged on a file outside its source's
// directory (SPCFGSRC-005): when the diff changes none under it, the rule is
// not_applicable without a request, and the rules of the same entity that
// do apply are still sent together.
func TestEvaluate_LocalScopeOutsideIsNotSent(t *testing.T) {
	bp := &batchProvider{responses: map[string]*ruleeval.EvalResponse{
		"BIL-001": {Verdict: ruleeval.Violated, Explanation: "would be wrong"},
		"BIL-002": {Verdict: ruleeval.Compliant},
	}}
	obs := &recordingObserver{}
	e, err := ruleeval.New(bp, ruleeval.WithObserver(obs), ruleeval.WithFailOn([]string{"I"}))
	if err != nil {
		t.Fatal(err)
	}
	global := entityInput("BIL", "BIL-002", "I")
	global.Scope = "global"
	inputs := []ruleeval.RuleInput{localInput("BIL", "BIL-001", "services/billing/"), global}
	diff := gitFileDiff("services/api/handler.go")

	res := e.Evaluate(context.Background(), inputs, diff)
	if len(res.Diagnostics) != 0 {
		t.Fatalf("diagnostics = %v, want none", res.Diagnostics)
	}
	if len(bp.batches) != 1 || len(bp.batches[0].Inputs) != 1 || bp.batches[0].Inputs[0].Rule.ID != "BIL-002" {
		t.Fatalf("batches = %+v, want BIL-002 alone", bp.batches)
	}
	if bp.batches[0].Diff != diff {
		t.Errorf("the global rule got a changed diff: %q", bp.batches[0].Diff)
	}
	ev, ok := outOfScope(obs)["BIL-001"]
	if !ok || len(outOfScope(obs)) != 1 {
		t.Fatalf("EventOutOfScope = %+v, want one for BIL-001", outOfScope(obs))
	}
	if ev.EntityID != "BIL" || ev.Response == nil || ev.Response.Verdict != ruleeval.NotApplicable || ev.Response.Confidence != 1 {
		t.Errorf("event = %+v, response %+v", ev, ev.Response)
	}
	for _, want := range []string{"scope local", "services/billing/", "SPCFGSRC-005", "the diff changes no file"} {
		if !strings.Contains(ev.Response.Explanation, want) {
			t.Errorf("explanation %q lacks %q", ev.Response.Explanation, want)
		}
	}
	if obs.count(ruleeval.EventProviderCall) != 1 {
		t.Errorf("provider calls = %d, want 1", obs.count(ruleeval.EventProviderCall))
	}
}

// When every rule is out of scope nothing is sent, so the run makes no
// request and reports no usage.
func TestEvaluate_LocalScopeAllOutsideMakesNoRequest(t *testing.T) {
	bp := &batchProvider{}
	obs := &recordingObserver{}
	e, err := ruleeval.New(bp, ruleeval.WithObserver(obs))
	if err != nil {
		t.Fatal(err)
	}
	inputs := []ruleeval.RuleInput{localInput("A", "A-001", "alpha/"), localInput("B", "B-001", "beta/")}
	res := e.Evaluate(context.Background(), inputs, gitFileDiff("gamma/x.go"))
	if len(res.Diagnostics) != 0 || len(bp.batches) != 0 || len(bp.single) != 0 {
		t.Fatalf("diagnostics %v, batches %d, single %d; want nothing", res.Diagnostics, len(bp.batches), len(bp.single))
	}
	if obs.count(ruleeval.EventProviderCall) != 0 || obs.count(ruleeval.EventOutOfScope) != 2 {
		t.Errorf("provider calls %d, out of scope %d; want 0 and 2", obs.count(ruleeval.EventProviderCall), obs.count(ruleeval.EventOutOfScope))
	}
	if u := e.Usage(); u.Requests != 0 {
		t.Errorf("usage = %+v, want no request", u)
	}
}

// What "under the source's directory" means for the paths of a diff, and
// when the evaluator leaves the decision to the provider.
func TestEvaluate_LocalScopePaths(t *testing.T) {
	const svc = "services/billing/"
	rename := func(from, to string) string {
		return "diff --git a/" + from + " b/" + to + "\nsimilarity index 100%\nrename from " + from + "\nrename to " + to + "\n"
	}
	deleted := "diff --git a/services/billing/old.go b/services/billing/old.go\ndeleted file mode 100644\n--- a/services/billing/old.go\n+++ /dev/null\n@@ -1 +0,0 @@\n-x\n"
	cases := []struct {
		name   string
		source string
		scope  string
		diff   string
		sent   bool
	}{
		{"file under the directory", svc, "local", gitFileDiff("services/billing/pay.go"), true},
		{"file deep under it", svc, "local", gitFileDiff("services/billing/rules/x/y.json"), true},
		{"file outside", svc, "local", gitFileDiff("services/api/x.go"), false},
		{"sibling sharing a prefix", svc, "local", gitFileDiff("services/billing-old/x.go"), false},
		{"parent directory file", svc, "local", gitFileDiff("services/README.md"), false},
		{"one of several files", svc, "local", gitFileDiff("a.go") + gitFileDiff("services/billing/b.go"), true},
		{"deleted under it", svc, "local", deleted, true},
		{"renamed out of it", svc, "local", rename("services/billing/x.go", "lib/x.go"), true},
		{"renamed into it", svc, "local", rename("lib/x.go", "services/billing/x.go"), true},
		{"renamed elsewhere", svc, "local", rename("lib/x.go", "pkg/x.go"), false},
		{"header-like hunk line", svc, "local", "diff --git a/q.sql b/q.sql\n--- a/q.sql\n+++ b/q.sql\n@@ -1 +1 @@\n--- a/services/billing/x\n+++ b/services/billing/x\n", false},
		{"source with ./ and no slash", "./services/billing", "local", gitFileDiff("services/billing/pay.go"), true},
		{"source with ./, file outside", "./services/billing", "local", gitFileDiff("services/api/x.go"), false},
		{"diff path with ./", svc, "local", "--- ./services/billing/x.go\n+++ ./services/billing/x.go\n@@ -1 +1 @@\n-a\n+b\n", true},
		// A ---/+++ side is read only with git's default a/ and b/ prefixes:
		// another prefix can't be told from a real directory, so the rule is
		// left to the provider.
		{"mnemonic prefixes", svc, "local", "diff --git i/services/billing/x.go w/services/billing/x.go\n--- i/services/billing/x.go\n+++ w/services/billing/x.go\n@@ -1 +1 @@\n-a\n+b\n", true},
		{"mnemonic prefixes, file outside", svc, "local", "diff --git i/services/api/x.go w/services/api/x.go\n--- i/services/api/x.go\n+++ w/services/api/x.go\n@@ -1 +1 @@\n-a\n+b\n", true},
		{"no prefix", svc, "local", "diff --git services/billing/x.go services/billing/x.go\n--- services/billing/x.go\n+++ services/billing/x.go\n@@ -1 +1 @@\n-a\n+b\n", true},
		{"no prefix, top-level a/", "a/services/", "local", "diff --git a/services/x.go a/services/x.go\n--- a/services/x.go\n+++ a/services/x.go\n@@ -1 +1 @@\n-a\n+b\n", true},
		{"default prefixes, top-level a/", "a/", "local", gitFileDiff("x.go"), false},
		{"default prefixes, source b/a/", "b/a/", "local", gitFileDiff("a/x.go"), false},
		{"mnemonic binary", svc, "local", "diff --git i/lib/x.png w/lib/x.png\nBinary files i/lib/x.png and w/lib/x.png differ\n", true},
		{"no prefix binary outside", svc, "local", "diff --git lib/x.png lib/x.png\nBinary files lib/x.png and lib/x.png differ\n", false},
		{"no prefix binary under it", svc, "local", "diff --git services/billing/x.png services/billing/x.png\nBinary files differ\n", true},
		{"header cut short", svc, "local", "diff --git a/services/api/x b/services/api/x\n--- a/services/api/x\n", true},
		{"binary outside", svc, "local", "diff --git a/lib/x.png b/lib/x.png\nBinary files a/lib/x.png and b/lib/x.png differ\n", false},
		// A source the evaluator can't place in the repository is left to the
		// provider, as before: it never decides on a guess.
		{"repository root", "./", "local", gitFileDiff("anything.go"), true},
		{"remote source", "github://acme/rules@v1/rules", "local", gitFileDiff("x.go"), true},
		{"absolute source", "/abs/rules/", "local", gitFileDiff("x.go"), true},
		{"source outside the repository", "../other/rules/", "local", gitFileDiff("x.go"), true},
		{"windows separators", `services\billing\`, "local", gitFileDiff("x.go"), true},
		{"windows volume", "C:/rules/", "local", gitFileDiff("x.go"), true},
		{"no source", "", "local", gitFileDiff("x.go"), true},
		{"unreadable diff", svc, "local", "--- a/x.go\n+++ b/x.go\n@@ nonsense @@\n+a\n", true},
		{"no path at all", svc, "local", "some text\n", true},
		{"global scope", svc, "global", gitFileDiff("x.go"), true},
		{"no scope", svc, "", gitFileDiff("x.go"), true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			mp := &mockProvider{}
			obs := &recordingObserver{}
			e, err := ruleeval.New(mp, ruleeval.WithObserver(obs))
			if err != nil {
				t.Fatal(err)
			}
			in := entityInput("BIL", "BIL-001", "I")
			in.Source, in.Scope = tc.source, tc.scope
			e.Evaluate(context.Background(), []ruleeval.RuleInput{in}, tc.diff)
			if sent := len(mp.calls) == 1; sent != tc.sent {
				t.Errorf("sent = %v, want %v", sent, tc.sent)
			}
			if decided := obs.count(ruleeval.EventOutOfScope) == 1; decided == tc.sent {
				t.Errorf("out-of-scope events = %d, want %v", obs.count(ruleeval.EventOutOfScope), !tc.sent)
			}
			if tc.sent && mp.calls[0].Diff != tc.diff {
				t.Errorf("the rule got a changed diff: %q", mp.calls[0].Diff)
			}
		})
	}
}

// A verdict cached before the scope was enforced, when the provider judged
// the rule on files outside its directory, is never served: the scope is
// decided before the cache is read. The decided verdict is not cached
// either, since it costs nothing to decide again.
func TestEvaluate_LocalScopeBeforeCache(t *testing.T) {
	bp := &batchProvider{}
	cache := newMemCache()
	obs := &recordingObserver{}
	e, err := ruleeval.New(bp, ruleeval.WithCache(cache), ruleeval.WithObserver(obs), ruleeval.WithFailOn([]string{"I"}))
	if err != nil {
		t.Fatal(err)
	}
	in := localInput("BIL", "BIL-001", "services/billing/")
	diff := gitFileDiff("services/api/x.go")
	cache.entries[ruleeval.CacheKey(in, ruleeval.DiffHash(diff), bp.Model(), bp.PromptVersion())] = &ruleeval.EvalResponse{Verdict: ruleeval.Violated, Explanation: "stale"}

	res := e.Evaluate(context.Background(), []ruleeval.RuleInput{in}, diff)
	if len(res.Diagnostics) != 0 {
		t.Fatalf("diagnostics = %v, want none", res.Diagnostics)
	}
	if obs.count(ruleeval.EventCacheHit) != 0 || obs.count(ruleeval.EventCacheMiss) != 0 || cache.puts != 0 {
		t.Errorf("cache hits %d, misses %d, puts %d; want the cache untouched", obs.count(ruleeval.EventCacheHit), obs.count(ruleeval.EventCacheMiss), cache.puts)
	}
	if obs.count(ruleeval.EventOutOfScope) != 1 {
		t.Errorf("out-of-scope events = %d, want 1", obs.count(ruleeval.EventOutOfScope))
	}
}

// A rule left out by evaluate_on, or a rule of a Standard Realm, keeps its
// own event and gets no verdict, out of scope or not.
func TestEvaluate_LocalScopeAfterTheSkips(t *testing.T) {
	obs := &recordingObserver{}
	e, err := ruleeval.New(&mockProvider{}, ruleeval.WithObserver(obs))
	if err != nil {
		t.Fatal(err)
	}
	retired := localInput("A", "A-001", "a/")
	retired.Rule.State = entity.StateRetired
	standard := localInput("A", "A-002", "a/")
	standard.RealmKind = entity.KindStandard
	e.Evaluate(context.Background(), []ruleeval.RuleInput{retired, standard}, gitFileDiff("b/x.go"))
	if obs.count(ruleeval.EventOutOfScope) != 0 || obs.count(ruleeval.EventSkipped) != 1 || obs.count(ruleeval.EventStandardRule) != 1 {
		t.Errorf("out of scope %d, skipped %d, standard %d; want 0, 1, 1",
			obs.count(ruleeval.EventOutOfScope), obs.count(ruleeval.EventSkipped), obs.count(ruleeval.EventStandardRule))
	}
}

// An audit is limited the same way: a local rule whose directory holds no
// file of the set is not_applicable without a request, and a rule that has
// one is sent with the whole set, which stands for the code the rule may
// need to see.
func TestAudit_LocalScope(t *testing.T) {
	bp := &batchProvider{responses: map[string]*ruleeval.EvalResponse{"CMD-001": {Verdict: ruleeval.Compliant}}}
	obs := &recordingObserver{}
	e, err := ruleeval.New(auditProvider{batchProvider: bp, version: "audit-test"}, ruleeval.WithObserver(obs))
	if err != nil {
		t.Fatal(err)
	}
	inputs := []ruleeval.RuleInput{localInput("CMD", "CMD-001", "src/cmd/"), localInput("CMD", "CMD-002", "src/other/")}
	res, err := e.Audit(context.Background(), inputs, auditFiles)
	if err != nil || len(res.Diagnostics) != 0 {
		t.Fatalf("Audit = %v, %v", res, err)
	}
	if len(bp.batches) != 1 || len(bp.batches[0].Inputs) != 1 || bp.batches[0].Inputs[0].Rule.ID != "CMD-001" {
		t.Fatalf("batches = %+v, want CMD-001 alone", bp.batches)
	}
	if len(bp.batches[0].Files) != len(auditFiles) {
		t.Errorf("files sent = %d, want the whole set of %d", len(bp.batches[0].Files), len(auditFiles))
	}
	ev, ok := outOfScope(obs)["CMD-002"]
	if !ok || ev.Response == nil || ev.Response.Verdict != ruleeval.NotApplicable ||
		!strings.Contains(ev.Response.Explanation, "the file set holds no file") {
		t.Errorf("CMD-002 event = %+v", ev)
	}
}
