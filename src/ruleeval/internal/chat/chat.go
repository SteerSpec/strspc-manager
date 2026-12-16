// Package chat is the evaluation engine of the providers that talk to a
// chat-completion API, such as openai and the OpenAI-compatible endpoints.
// It follows the contract of the claude
// provider: each request asks for the verdicts of a group of rules as a JSON
// object keyed by rule id, and a second, per-rule request collects the
// explanation and evidence of every rule judged violated, and with
// ruleeval.DetailCompliant of every rule judged compliant; it may withdraw
// the verdict. Diffs larger than the input budget are split as claude
// splits them (see package plan).
//
// A Transport sends one conversation to the API and returns the reply text.
// The response schema goes with the request, for the APIs that constrain
// their output to it, and its text is also given in the last user turn with
// a strict JSON instruction, for those that do not. A reply that is not the
// JSON asked for is asked again once, with the reason; a second bad reply
// fails the request with ErrMalformed.
//
// A request whose Files are set audits the code as it stands instead
// (ruleeval.Auditor), as claude does: a file set that fits one request is
// judged like a diff under the audit prompt, and a larger one is audited in
// parts by package audit, with the same requests and re-asks.
package chat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/SteerSpec/strspc-manager/src/ruleeval"
	"github.com/SteerSpec/strspc-manager/src/ruleeval/internal/audit"
	"github.com/SteerSpec/strspc-manager/src/ruleeval/internal/plan"
	"github.com/SteerSpec/strspc-manager/src/ruleeval/prompt"
)

// Version counts the revisions of how the engine renders a request beyond
// the shared prompt (the JSON instruction, the re-ask). Prompt versions mix
// it in so that a verdict obtained the old way is not reused.
const Version = "1"

// requestOverheadTokens reserves room for message framing and the JSON
// instruction when computing the diff budget.
const requestOverheadTokens = 256

// joinTokens is what the newlines that join the blocks of a user turn cost:
// three at most, in a detail request (the diff, the rule, its instruction
// and the JSON instruction). The planner counts them with the framing; ask
// sends them as text.
const joinTokens = 2

// Sentinel errors, wrapped with context; test with errors.Is.
var (
	// ErrRefused is returned when the model declines to answer.
	ErrRefused = errors.New("model refused to evaluate the request")
	// ErrTruncated is returned when the reply hit the output token cap
	// before the JSON was complete.
	ErrTruncated = errors.New("response truncated by the output token cap")
	// ErrMalformed is returned when a reply, asked again once, is still not
	// the JSON asked for.
	ErrMalformed = errors.New("malformed JSON response")
	// ErrContextExceeded is returned when the request did not fit the
	// model's context window despite chunking.
	ErrContextExceeded = errors.New("request exceeded the model context window")
	// ErrRequestRejected, wrapped by a Transport's error (see Rejected),
	// says the server refused this request's input, as a moderation flag
	// does, while other requests may still succeed. EvaluateBatch then
	// fails the rules of that verdict request only, instead of the batch.
	ErrRequestRejected = errors.New("request rejected")
)

// Rejected marks err as ErrRequestRejected, keeping its message.
func Rejected(err error) error { return rejected{err} }

type rejected struct{ err error }

func (r rejected) Error() string   { return r.err.Error() }
func (r rejected) Unwrap() []error { return []error{r.err, ErrRequestRejected} }

// Message is one turn of a conversation.
type Message struct {
	// Role is "system", "user" or "assistant".
	Role string `json:"role"`
	// Content is the text of the turn.
	Content string `json:"content"`
}

// Request is one call to the API.
type Request struct {
	// Messages is the conversation, system turn first.
	Messages []Message
	// SchemaName names the response schema, for the APIs that ask for one
	// (letters, digits, '_' and '-').
	SchemaName string
	// Schema is the JSON Schema the reply must conform to.
	Schema map[string]any
}

// Reply is the API's answer to a Request.
type Reply struct {
	// Text is the reply's content.
	Text string
	// Usage is what the call cost; Requests is left to the engine.
	Usage ruleeval.Usage
}

// Transport sends requests to one API. Send returns a non-nil Reply for
// every response the API completed, also when it returns an error for it
// (a truncated reply, a refusal), so that its usage is counted. Errors are
// classified: credentials, a missing model or an unreachable local server
// wrap ruleeval.ErrUnavailable; a refusal, a truncated reply or a context
// overflow wrap the sentinels of this package; an input the server refused
// is marked with Rejected.
type Transport interface {
	Send(ctx context.Context, req Request) (*Reply, error)
}

// Config configures the engine. Every field must be set.
type Config struct {
	// Name is the provider name, which prefixes the errors.
	Name string
	// Model is the model the transport calls.
	Model string
	// Identity qualifies the prompt versions with the settings that change
	// how the model judges the same prompt, e.g. "/effort=medium".
	Identity string
	// MaxInputTokens is the input budget of a request; it drives diff
	// chunking.
	MaxInputTokens int
	// MaxRulesPerRequest bounds how many rules share one request.
	MaxRulesPerRequest int
	// MaxTokens is the transport's response cap, named in the errors of an
	// audit in parts whose reply it cut short.
	MaxTokens int64
	// Concurrency is the number of concurrent requests within one batch.
	Concurrency int
}

// Provider evaluates rules over a Transport. It is safe for concurrent use.
type Provider struct {
	cfg       Config
	transport Transport

	mu    sync.Mutex
	usage ruleeval.Usage
}

// Compile-time capability checks.
var (
	_ ruleeval.Provider        = (*Provider)(nil)
	_ ruleeval.BatchProvider   = (*Provider)(nil)
	_ ruleeval.UsageReporter   = (*Provider)(nil)
	_ ruleeval.Describer       = (*Provider)(nil)
	_ ruleeval.RuleGrouper     = (*Provider)(nil)
	_ ruleeval.ConflictChecker = (*Provider)(nil)
	_ ruleeval.Auditor         = (*Provider)(nil)
)

// New returns a Provider sending its requests over t.
func New(cfg Config, t Transport) *Provider {
	return &Provider{cfg: cfg, transport: t}
}

// Model returns the configured model id.
func (p *Provider) Model() string { return p.cfg.Model }

// MaxRulesPerRequest returns the most rules one request carries
// (ruleeval.RuleGrouper).
func (p *Provider) MaxRulesPerRequest() int { return p.cfg.MaxRulesPerRequest }

// PromptVersion returns the prompt revision qualified by the engine version,
// the identity and the split configuration, e.g.
// "v10/chat=1/effort=medium/split=100000,40,2/1,plan=5". As for claude, a
// verdict judged in parts must not be reused where the diff fits one
// request.
func (p *Provider) PromptVersion() string {
	return p.promptVersion(0)
}

// promptVersion is PromptVersion with auditPlan, auditPlanVersion for an
// audit and 0 otherwise, as the version of the audit planner.
func (p *Provider) promptVersion(auditPlan int) string {
	return prompt.Version + "/chat=" + Version + p.cfg.Identity +
		plan.Identity(p.cfg.MaxInputTokens, p.cfg.MaxRulesPerRequest, planVersion, auditPlan)
}

// planVersion counts changes to how planRules, which audits use too, split
// the same configuration, and, up to 4, to the judge plan of an audit in
// parts. 2 budgets each rule's detail request too; 3 counts the judgement
// schema of an audit in parts twice, as a request carries it; 4 groups rules
// on their verdict request alone and checks each rule's detail request on
// its own; 5 counts the tags of the diff or files block against its budget,
// which changes how an audit is planned too, and the newlines that join a
// request's blocks (joinTokens), and leaves room to ask a rule's detail
// request again when its reply comes back empty.
const planVersion = 5

// auditPlanVersion counts changes to how an audit alone is planned, such as
// the judge plan of an audit in parts, which only AuditPromptVersion names,
// so that such a change leaves diff verdicts cached. A change to planRules
// bumps planVersion instead. At 0 it is not rendered, so the audit version
// is the one made before it was counted.
const auditPlanVersion = 0

// AuditPromptVersion returns the audit prompt revision with the prompt
// version, e.g. "audit-a3+v10/chat=1/effort=medium/split=100000,40,2/1,plan=5"
// (ruleeval.Auditor). The split configuration matters even more to an
// audit, where a file set too large for one request is audited in parts.
func (p *Provider) AuditPromptVersion() string {
	return "audit-" + prompt.AuditVersion + "+" + p.promptVersion(auditPlanVersion)
}

// ConflictPromptVersion returns the conflict prompt revision qualified by
// the engine version and the identity (ruleeval.ConflictChecker).
func (p *Provider) ConflictPromptVersion() string {
	return "conflict-" + prompt.ConflictVersion + "/chat=" + Version + p.cfg.Identity
}

// Usage returns the tokens and completed requests accumulated so far.
// Retries of a failed call are not counted; a re-ask is.
func (p *Provider) Usage() ruleeval.Usage {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.usage
}

// errorf prefixes an error with the provider name.
func (p *Provider) errorf(format string, a ...any) error {
	return fmt.Errorf(p.cfg.Name+": "+format, a...)
}

// CheckConflict asks whether req.Rule, a Draft override, conflicts with the
// inherited rule it overrides (RUL-023), in one request.
func (p *Provider) CheckConflict(ctx context.Context, req ruleeval.ConflictRequest) (*ruleeval.ConflictResponse, error) {
	if req.Rule.Overridden == nil {
		return nil, p.errorf("conflict check of rule %s without the rule it overrides", req.Rule.Rule.ID)
	}
	var resp ruleeval.ConflictResponse
	err := p.ask(ctx, prompt.ConflictSystem(), prompt.ConflictBlock(req.Rule)+"\n"+prompt.ConflictInstruction(req.Rule),
		"conflict", prompt.ConflictSchema(), func(text string, _ bool) error {
			// Conflicts is read through a pointer: decoded into a bool, a
			// reply without it would pass for "no conflict".
			var got struct {
				Conflicts   *bool  `json:"conflicts"`
				Explanation string `json:"explanation"`
			}
			if err := decode(text, &got); err != nil {
				return err
			}
			if got.Conflicts == nil {
				return fmt.Errorf("%w: the conflict check has no conflicts field", ErrMalformed)
			}
			resp = ruleeval.ConflictResponse{Conflicts: *got.Conflicts, Explanation: got.Explanation}
			if strings.TrimSpace(resp.Explanation) == "" {
				return fmt.Errorf("%w: the conflict check has no explanation", ErrMalformed)
			}
			return nil
		})
	if err != nil {
		return nil, err
	}
	return &resp, nil
}

// Evaluate evaluates a single rule by delegating to EvaluateBatch.
func (p *Provider) Evaluate(ctx context.Context, req ruleeval.EvalRequest) (*ruleeval.EvalResponse, error) {
	resp, err := p.EvaluateBatch(ctx, ruleeval.BatchRequest{
		EntityID: req.EntityID,
		Inputs:   []ruleeval.RuleInput{req.Input()},
		Diff:     req.Diff,
		Edited:   req.Edited,
		Files:    req.Files,
		Detail:   req.Detail,
	})
	if err != nil {
		return nil, err
	}
	if len(resp.Errors) > 0 {
		return nil, p.errorf("evaluation incomplete: %w", errors.Join(resp.Errors...))
	}
	v, ok := resp.Verdicts[req.Rule.ID]
	if !ok {
		return nil, p.errorf("no verdict returned for rule %s", req.Rule.ID)
	}
	return v, nil
}

// work is one request: one diff chunk against one group of rules.
type work struct {
	chunk int
	group int
}

// mode is what tells a diff evaluation from an audit of a file set: the
// system prompt, the detail request and the name of a part in errors.
type mode struct {
	audit        bool
	system       string
	detailSchema func() map[string]any
	instruction  func(ruleID string, v ruleeval.Verdict) string
	part         string
}

// detailTokens estimates what a detail request of in costs beside the diff
// or files: the rule, the longer of its instructions and the detail schema,
// which counts twice as the verdict schema does.
func (m mode) detailTokens(in ruleeval.RuleInput) int {
	instruction := max(plan.EstimateTokens(m.instruction(in.Rule.ID, ruleeval.Violated)),
		plan.EstimateTokens(m.instruction(in.Rule.ID, ruleeval.Compliant)))
	return plan.EstimateTokens(prompt.RulesBlock([]ruleeval.RuleInput{in})) + instruction + 2*schemaTokens(m.detailSchema())
}

// modeFor returns the mode of req: an audit when it carries files.
func modeFor(req ruleeval.BatchRequest) mode {
	if req.Files != nil {
		return mode{audit: true, system: prompt.AuditSystem(), detailSchema: prompt.AuditDetailSchema,
			instruction: prompt.AuditDetailInstruction, part: "part of the file set"}
	}
	return mode{system: prompt.System(), detailSchema: prompt.DetailSchema,
		instruction: prompt.DetailInstructionFor, part: "diff chunk"}
}

// EvaluateBatch evaluates all rules in req against req.Diff, or when
// req.Files is set audits them against those files. Rules are split into
// groups of MaxRulesPerRequest and the diff into chunks that fit the input
// budget; every chunk×group pair is one request. A request failure aborts
// the batch (the evaluator reports it per rule), except a verdict request
// the server rejected (ErrRequestRejected): the rules of that request get
// no verdict, from any chunk, and an error in BatchResponse.Errors, while
// the other rules keep theirs. A rejected detail request fails as any
// detail request does: the verdict stands without its explanation, so a
// violation is not turned into a warning. A multi-part audit
// (audit.InParts) aborts on any failure. Hunks too large to send are
// skipped and reported in BatchResponse.Errors. A file set too large for
// one request is audited in parts (audit.InParts).
func (p *Provider) EvaluateBatch(ctx context.Context, req ruleeval.BatchRequest) (*ruleeval.BatchResponse, error) {
	out := &ruleeval.BatchResponse{Verdicts: map[string]*ruleeval.EvalResponse{}}
	if len(req.Inputs) == 0 {
		return out, nil
	}
	m := modeFor(req)
	groups, blocks, budget, errs := p.planRules(m.system, prompt.VerdictSchema, m.detailTokens, reasks{verdict: verdictReaskTokens, detail: detailReaskTokens}, req.Inputs)
	var (
		chunks   []string
		block    func(string) string
		planErrs []error
	)
	if m.audit {
		var unread []prompt.Unread
		chunks, block, unread, planErrs = audit.Plan(req.Files, budget)
		if len(chunks) != 1 || len(unread) > 0 {
			// As claude: the parts are planned again under the audit's own
			// prompts, and a single request always shows every file whole.
			return audit.InParts(ctx, p.auditConfig(), req, out)
		}
	} else {
		chunks, block, planErrs = plan.Diff(req.Diff, req.Edited, budget)
	}
	out.Errors = append(out.Errors, errs...)
	if len(groups) == 0 {
		return out, nil
	}
	out.Errors = append(out.Errors, planErrs...)
	if len(chunks) == 0 {
		return out, nil
	}

	var items []work
	for c := range chunks {
		for g := range groups {
			items = append(items, work{chunk: c, group: g})
		}
	}
	results := make([]*groupResult, len(items))
	if err := plan.RunAll(ctx, p.cfg.Concurrency, len(items), func(ctx context.Context, i int) error {
		var err error
		it := items[i]
		results[i], err = p.call(ctx, m, block(chunks[it.chunk]), groups[it.group], blocks[it.group], req.Detail)
		if err != nil && errors.Is(err, ErrRequestRejected) && !errors.Is(err, ruleeval.ErrUnavailable) && ctx.Err() == nil {
			results[i], err = &groupResult{rejected: err}, nil
		}
		return err
	}); err != nil {
		return nil, err
	}

	// A rule whose request was rejected in any chunk was not judged on that
	// chunk, so what the other chunks found does not stand.
	rejected := map[string]bool{}
	for i, it := range items {
		if r := results[i].rejected; r != nil {
			ids := ruleIDs(groups[it.group])
			for _, id := range ids {
				rejected[id] = true
			}
			out.Errors = append(out.Errors, fmt.Errorf("rules %s got no verdict: the request for %s %d of %d failed: %w",
				strings.Join(ids, ", "), m.part, it.chunk+1, len(chunks), r))
			continue
		}
		out.Errors = append(out.Errors, results[i].errors...)
		requested := map[string]bool{}
		for _, in := range groups[it.group] {
			requested[in.Rule.ID] = true
		}
		seen := map[string]bool{}
		for _, v := range results[i].verdicts {
			if !requested[v.ruleID] {
				out.Errors = append(out.Errors, fmt.Errorf("provider returned a verdict for unrequested rule %q (ignored)", v.ruleID))
				continue
			}
			seen[v.ruleID] = true
			plan.MergeVerdict(out.Verdicts, v.ruleID, v.resp)
		}
		// Every chunk must answer for every rule it was asked about: an
		// omission means part of the diff was never judged.
		for _, in := range groups[it.group] {
			if !seen[in.Rule.ID] {
				out.Errors = append(out.Errors, fmt.Errorf(
					"provider returned no verdict for rule %s in %s %d of %d", in.Rule.ID, m.part, it.chunk+1, len(chunks)))
			}
		}
	}
	for id := range rejected {
		delete(out.Verdicts, id)
	}
	return out, nil
}

// planRules groups inputs for requests under the given system prompt and
// response schema, and returns the rules block of each group, the token
// budget left per request for the diff or files, and the rules too large to
// send. Rules are grouped on what they cost in the verdict request, and a
// group gets at most half of what the system prompt and framing leave; the
// response schema of a rule counts twice, as it is sent with the request
// and quoted in the JSON instruction. detail, when set, is what a rule's
// detail request costs beside the diff or files. A detail request carries
// one rule, so it does not count against its group; a rule whose detail
// request would leave the code less than one part in plan.DetailShare of
// the tokens is not sent. again is what asking a request again adds to it.
// The budget leaves room for the larger of a group's request and its rules'
// detail requests, each asked again, so that a diff or file set that fits
// the one fits the others too.
func (p *Provider) planRules(system string, schema func(ids []string) map[string]any, detail func(ruleeval.RuleInput) int, again reasks, inputs []ruleeval.RuleInput) (groups [][]ruleeval.RuleInput, blocks []string, budget int, errs []error) {
	available := p.cfg.MaxInputTokens - plan.EstimateTokens(system) - requestOverheadTokens - joinTokens
	verdictCost := func(in ruleeval.RuleInput) int {
		return plan.EstimateTokens(prompt.RulesBlock([]ruleeval.RuleInput{in})) + 2*schemaTokens(schema([]string{in.Rule.ID}))
	}
	groups, errs = plan.GroupRulesWithDetail(inputs, p.cfg.MaxRulesPerRequest, available, verdictCost, detail)
	maxRulesTokens := 0
	blocks = make([]string, len(groups))
	for i, g := range groups {
		blocks[i] = prompt.RulesBlock(g)
		ids := ruleIDs(g)
		n := plan.EstimateTokens(blocks[i]) + 2*schemaTokens(schema(ids))
		if again.verdict != nil {
			n += again.verdict(ids)
		}
		maxRulesTokens = max(maxRulesTokens, n)
		for _, in := range g {
			if detail == nil {
				continue
			}
			n := detail(in)
			if again.detail != nil {
				n += again.detail(in.Rule.ID)
			}
			maxRulesTokens = max(maxRulesTokens, n)
		}
	}
	return groups, blocks, available - maxRulesTokens, errs
}

// reasks is what asking a request again adds to it, for the replies whose
// size is bounded and so can be budgeted: verdict for the verdict request
// of a group, detail for the detail request of a rule. A nil one reserves
// nothing. A reply that carries text, such as an explanation, evidence or
// findings, is bounded only by MaxTokens; ask does not send its re-ask
// when that would exceed MaxInputTokens.
type reasks struct {
	verdict func(ids []string) int
	detail  func(ruleID string) int
}

// missingVerdicts is the check failure of a verdict reply that leaves out
// the rules named by ids.
func missingVerdicts(ids []string) error {
	return fmt.Errorf("%w: no verdict for rule(s) %s", ErrMalformed, strings.Join(ids, ", "))
}

// verdictReaskTokens estimates what asking a verdict request for ids again
// adds to it: the reply, with the longest verdict for every rule, and the
// re-ask naming every rule as left out.
func verdictReaskTokens(ids []string) int {
	reply := make(map[string]ruleeval.Verdict, len(ids))
	for _, id := range ids {
		reply[id] = ruleeval.NotApplicable
	}
	b, err := json.Marshal(reply)
	if err != nil {
		// A map of strings always marshals.
		return 0
	}
	return plan.EstimateTokens(string(b)) + plan.EstimateTokens(reask(missingVerdicts(ids)))
}

// emptyDetail is the check failure of a detail reply for ruleID that says
// neither why nor how surely (strspc-manager#338).
func emptyDetail(ruleID string) error {
	return fmt.Errorf("%w: detail for rule %s has no explanation or no confidence", ErrMalformed, ruleID)
}

// detailReaskTokens estimates what asking the detail request of ruleID
// again adds to it when its reply came back empty: the reply, with the
// longest verdict and no explanation, confidence or evidence, and the
// re-ask. An empty reply that still cites evidence is as unbounded as any
// reply that carries text: it is not reserved for, and ask does not send
// its re-ask when that would exceed MaxInputTokens.
func detailReaskTokens(ruleID string) int {
	b, err := json.Marshal(map[string]any{"verdict": ruleeval.NotApplicable, "explanation": "", "confidence": 0, "evidence": []any{}})
	if err != nil {
		// A map of strings, a number and an empty slice always marshals.
		return 0
	}
	return plan.EstimateTokens(string(b)) + plan.EstimateTokens(reask(emptyDetail(ruleID)))
}

func ruleIDs(group []ruleeval.RuleInput) []string {
	ids := make([]string, len(group))
	for i, in := range group {
		ids[i] = in.Rule.ID
	}
	return ids
}

// schemaTokens estimates the prompt cost of a response schema, sent as
// JSON.
func schemaTokens(schema map[string]any) int {
	return plan.EstimateTokens(schemaJSON(schema))
}

// schemaJSON renders a schema. The schemas are plain maps of strings,
// slices and maps, which always marshal.
func schemaJSON(schema map[string]any) string {
	b, _ := json.Marshal(schema)
	return string(b)
}

// verdict is one rule's verdict from one request.
type verdict struct {
	ruleID string
	resp   *ruleeval.EvalResponse
}

// groupResult is the result of one chunk×group request: a verdict per
// rule, with details for the detailed ones, and the recoverable detail
// failures, whose verdicts are kept.
type groupResult struct {
	verdicts []verdict
	errors   []error
	// rejected is the error of a verdict request the server rejected
	// (ErrRequestRejected); verdicts and errors are then empty.
	rejected error
}

// call evaluates one rendered diff or files block against one group of
// rules: a verdict request keyed by rule id, then one detail request per
// rule whose verdict level covers.
func (p *Provider) call(ctx context.Context, m mode, diffBlock string, group []ruleeval.RuleInput, rulesBlock string, level ruleeval.Detail) (*groupResult, error) {
	ids := ruleIDs(group)
	byID := make(map[string]ruleeval.RuleInput, len(group))
	for _, in := range group {
		byID[in.Rule.ID] = in
	}
	var verdicts map[string]string
	err := p.ask(ctx, m.system, diffBlock+"\n"+rulesBlock, "verdicts", prompt.VerdictSchema(ids), func(text string, final bool) error {
		verdicts = nil
		if err := decode(text, &verdicts); err != nil {
			return err
		}
		for id, v := range verdicts {
			if !valid(v) {
				return fmt.Errorf("%w: rule %s has unknown verdict %q", ErrMalformed, id, v)
			}
		}
		// A reply that leaves rules out is asked again once; what the
		// second leaves out is reported by EvaluateBatch.
		if !final {
			var missing []string
			for _, id := range ids {
				if _, ok := verdicts[id]; !ok {
					missing = append(missing, id)
				}
			}
			if len(missing) > 0 {
				return missingVerdicts(missing)
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	out := &groupResult{}
	seen := map[string]bool{}
	for _, id := range ids { // requested ids first, in order
		v, ok := verdicts[id]
		if !ok {
			continue
		}
		seen[id] = true
		resp := &ruleeval.EvalResponse{Verdict: ruleeval.Verdict(v)}
		if given := resp.Verdict; level.Covers(given) {
			d, err := p.detail(ctx, m, diffBlock, byID[id], given)
			switch {
			case err == nil:
				resp = d.response()
				// The detail step may withdraw the verdict. A verdict
				// withdrawn to compliant or not_applicable keeps its
				// explanation but no evidence: the lines cited for a
				// withdrawn violation broke nothing.
				if resp.Verdict != given {
					if resp.Verdict != ruleeval.Violated {
						resp.Evidence = nil
					}
					p.mu.Lock()
					p.usage.Withdrawn++
					p.mu.Unlock()
				}
			case errors.Is(err, ruleeval.ErrUnavailable) || ctx.Err() != nil:
				return nil, err
			default:
				// The verdict stands without its explanation; the error
				// keeps the batch out of the cache.
				out.errors = append(out.errors, fmt.Errorf("rule %s was judged %s but its details could not be retrieved: %w", id, given, err))
			}
		}
		out.verdicts = append(out.verdicts, verdict{ruleID: id, resp: resp})
	}
	for id, v := range verdicts { // then anything unrequested, for reporting
		if !seen[id] {
			out.verdicts = append(out.verdicts, verdict{ruleID: id, resp: &ruleeval.EvalResponse{Verdict: ruleeval.Verdict(v)}})
		}
	}
	return out, nil
}

// detailReply is the detail response (see prompt.DetailSchema).
type detailReply struct {
	Verdict     string  `json:"verdict"`
	Explanation string  `json:"explanation"`
	Confidence  float64 `json:"confidence"`
	Evidence    []struct {
		File    string `json:"file"`
		Line    int    `json:"line"`
		Excerpt string `json:"excerpt"`
	} `json:"evidence"`
}

func (d detailReply) response() *ruleeval.EvalResponse {
	r := &ruleeval.EvalResponse{Verdict: ruleeval.Verdict(d.Verdict), Explanation: d.Explanation, Confidence: d.Confidence}
	for _, e := range d.Evidence {
		r.Evidence = append(r.Evidence, ruleeval.Location{File: e.File, Line: e.Line, Excerpt: e.Excerpt})
	}
	return r
}

// detail asks for the explanation, confidence and evidence of a rule the
// verdict request judged given. The diff block is the verdict request's, so
// an API that caches prompt prefixes reuses it.
func (p *Provider) detail(ctx context.Context, m mode, diffBlock string, in ruleeval.RuleInput, given ruleeval.Verdict) (*detailReply, error) {
	var d detailReply
	user := diffBlock + "\n" + prompt.RulesBlock([]ruleeval.RuleInput{in}) + "\n" + m.instruction(in.Rule.ID, given)
	err := p.ask(ctx, m.system, user, "detail", m.detailSchema(), func(text string, _ bool) error {
		d = detailReply{}
		if err := decode(text, &d); err != nil {
			return err
		}
		if !valid(d.Verdict) {
			return fmt.Errorf("%w: detail for rule %s has unknown verdict %q", ErrMalformed, in.Rule.ID, d.Verdict)
		}
		// An empty detail must not confirm a verdict, nor withdraw one
		// (strspc-manager#338).
		if strings.TrimSpace(d.Explanation) == "" || d.Confidence <= 0 {
			return emptyDetail(in.Rule.ID)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &d, nil
}

// auditConfig is what an audit in parts takes from p. Its requests go
// through ask, so a reply that is not the JSON asked for is asked again
// once, as in a diff evaluation.
func (p *Provider) auditConfig() audit.Config {
	return audit.Config{
		Name:                  p.cfg.Name,
		Model:                 p.cfg.Model,
		Version:               p.AuditPromptVersion(),
		MaxTokens:             p.cfg.MaxTokens,
		MaxInputTokens:        p.cfg.MaxInputTokens,
		MaxRulesPerRequest:    p.cfg.MaxRulesPerRequest,
		RequestOverheadTokens: requestOverheadTokens + joinTokens,
		// ask sends the schema as the request's and quotes it in the JSON
		// instruction.
		SchemaCopies: 2,
		Send: func(ctx context.Context, system, shared, rules string, schema map[string]any, parse func(string) error) error {
			name := "judgement"
			if system == prompt.AuditExtractSystem() {
				name = "findings"
			}
			return p.ask(ctx, system, shared+"\n"+rules, name, schema, func(text string, _ bool) error { return parse(unfence(text)) })
		},
		PlanRules: func(system string, schema func(ids []string) map[string]any, inputs []ruleeval.RuleInput) audit.RulePlan {
			groups, _, budget, errs := p.planRules(system, schema, nil, reasks{}, inputs)
			return audit.RulePlan{Groups: groups, Budget: budget, Errs: errs}
		},
		RunAll: func(ctx context.Context, n int, fn func(ctx context.Context, i int) error) error {
			return plan.RunAll(ctx, p.cfg.Concurrency, n, fn)
		},
		ErrMalformed: ErrMalformed,
		ErrTruncated: ErrTruncated,
	}
}

func valid(v string) bool {
	switch ruleeval.Verdict(v) {
	case ruleeval.Compliant, ruleeval.Violated, ruleeval.NotApplicable:
		return true
	}
	return false
}

// ask sends one request and checks its reply with check. A reply that
// fails the check is asked again once, with the reason, and the second
// reply is checked with final set; check stores what it decodes. The
// re-ask carries the reply: when that would take it over MaxInputTokens,
// it is not sent and the first reply is checked with final set instead.
func (p *Provider) ask(ctx context.Context, system, user, schemaName string, schema map[string]any, check func(text string, final bool) error) error {
	req := Request{
		Messages: []Message{
			{Role: "system", Content: system},
			{Role: "user", Content: user + "\n" + jsonInstruction(schema)},
		},
		SchemaName: schemaName,
		Schema:     schema,
	}
	text, err := p.send(ctx, req)
	if err != nil {
		return err
	}
	cerr := check(text, false)
	if cerr == nil {
		return nil
	}
	req.Messages = append(req.Messages,
		Message{Role: "assistant", Content: text},
		Message{Role: "user", Content: reask(cerr)})
	if n := requestTokens(req); n > p.cfg.MaxInputTokens {
		if cerr := check(text, true); cerr != nil {
			return p.errorf("%w (not asked again: the re-ask, ~%d tokens, would exceed MaxInputTokens %d)", cerr, n, p.cfg.MaxInputTokens)
		}
		return nil
	}
	if text, err = p.send(ctx, req); err != nil {
		return err
	}
	if cerr := check(text, true); cerr != nil {
		return p.errorf("%w (asked twice)", cerr)
	}
	return nil
}

// send performs one request and accumulates the usage of every completed
// response.
func (p *Provider) send(ctx context.Context, req Request) (string, error) {
	reply, err := p.transport.Send(ctx, req)
	if reply != nil {
		u := reply.Usage
		u.Requests = 1
		p.mu.Lock()
		p.usage.Add(u)
		p.mu.Unlock()
	}
	if err != nil {
		return "", err
	}
	return reply.Text, nil
}

// jsonInstruction is the strict JSON instruction that ends every request,
// for a model or endpoint that does not constrain its output to the schema.
func jsonInstruction(schema map[string]any) string {
	return jsonInstructionText + schemaJSON(schema)
}

// jsonInstructionText is the text of the JSON instruction before the
// schema it quotes.
const jsonInstructionText = "Reply with one JSON object and nothing else: no prose before or after it, no Markdown code fence. It must conform to this JSON Schema:\n"

// requestTokens estimates req as the planner counts a request: its
// messages, its schema, sent as the request's, and requestOverheadTokens
// for the framing, which already covers the JSON instruction's own text.
func requestTokens(req Request) int {
	n := schemaTokens(req.Schema) + requestOverheadTokens - plan.EstimateTokens(jsonInstructionText)
	for _, m := range req.Messages {
		n += plan.EstimateTokens(m.Content)
	}
	return n
}

// reask is the user turn that asks again after a reply failed its check.
func reask(err error) string {
	return "Your reply could not be used: " + err.Error() + ". Reply again with only the JSON object, conforming to the JSON Schema given above."
}

// decode unmarshals a reply into v, after unfence.
func decode(text string, v any) error {
	if err := json.Unmarshal([]byte(unfence(text)), v); err != nil {
		return fmt.Errorf("%w: %w", ErrMalformed, err)
	}
	return nil
}

// unfence strips whitespace and a Markdown code fence around a reply, which
// models without constrained output add despite the instruction.
func unfence(text string) string {
	s := strings.TrimSpace(text)
	if strings.HasPrefix(s, "```") {
		s = strings.TrimPrefix(s, "```")
		if i := strings.IndexByte(s, '\n'); i >= 0 {
			s = s[i+1:] // drop the language tag
		}
		s = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(s), "```"))
	}
	return s
}
