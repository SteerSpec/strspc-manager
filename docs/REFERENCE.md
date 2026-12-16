# Reference

Platform context, packages, evaluation providers, rule sources and Realms of
[strspc-manager](../README.md). The specification is [`SPEC.md`](SPEC.md).

## Architecture

The manager is the middle tier of the SteerSpec platform:

```mermaid
flowchart LR
	R["<b>strspc-rules</b><br/>rule format and schemas"]
	M["<b>strspc-manager</b><br/>enforcement engine"]
	C["<b>strspc-CLI</b><br/>command line"]
	K["<b>strspc-cloud</b><br/>hosted service, planned"]

	R -->|consumed by| M
	M -->|imported by| C
	M -.->|imported by| K

	classDef here fill:#161B22,stroke:#3FB950,color:#3FB950
	classDef shipped fill:#161B22,stroke:#A0A8B1,color:#E6EDF3
	classDef planned fill:#0D1117,stroke:#6E7681,color:#A0A8B1,stroke-dasharray:4 3
	class M here
	class R,C shipped
	class K planned
	linkStyle default stroke:#A0A8B1
```

Validation and evaluation logic lives here. [strspc-CLI](https://github.com/SteerSpec/strspc-CLI)
imports the manager's public Go packages and presents the results.

## Packages

Public packages live under `src/`, for example
`github.com/SteerSpec/strspc-manager/src/rulelint`. Section numbers (§) refer to
[`SPEC.md`](SPEC.md).

### Foundation

| Package | Description |
| ------- | ----------- |
| `entity` | Shared domain types: `File`, `Entity`, `RuleSet`, `Rule`, `Note`, `RealmFile`. Includes `Parse([]byte)` and `Load(path)` for both file and HTTP consumers, the rule state machine, and the closed note-type enum (`NoteTypes`, `IsAppendOnlyNoteType`). |
| `entityops` | Mutations of an entity file that keep it valid: create an entity, add, edit, promote, retire, terminate, abandon and supersede rules, add and revise notes, check an `added_by` against the contributor format and a Realm's contributor list (`CheckAddedBy`), and rewrite `added_by` values across a file and its sub-entities to migrate them (`RewriteAddedBy`, or `RewriteAddedByReport`, which also lists the `override_ack` notes it leaves as they are under NTE-044). `NewFile` starts a file at `rule_set.version` 0.1.0; every other operation changes an existing file and bumps that version (minor on promote/retire/terminate, patch otherwise). `TerminateRule` takes a Retired rule to Terminated, or a Published rule once a rule of the same entity that supersedes it is Published or later (RULST-012, `entity.ValidateSupersededTermination`); it refuses a Published rule with no such successor. All of them refresh the timestamp and hash (§2.4). Operations act on the `File` they are given; callers bump the ancestors of a sub-entity, except for `RewriteAddedBy`, which bumps every file whose subtree it changed. |
| `result` | Shared `Diagnostic`, `Severity`, and `Result` types returned by all modules. `Codes` and `LookupCode` export the diagnostic code registry, each code with a title and a fix; [`diagnostic-codes.json`](diagnostic-codes.json) is the same data as JSON. |
| `schema` | Fetches and caches JSON schemas from `steerspec.dev` at runtime. `ForRealm` selects the core version a Realm pins, so a schema change reaches it through its pin. A test keeps embedded copies out of the binary. |
| `remote` | Fetches `github://` rule directories through the GitHub REST tarball endpoint and caches them locally (§6.4). Shared by `ruleresolve` and `realmresolve`, and limits which repository owners receive the GitHub token. |
| `render` | Renders entity files to human-readable formats; Markdown today, with an optional custom template (`WithTemplate`). Rule IDs are displayed in the RLIFRMT default format unless a Realm's `rule_identifier_format` is passed through `NewRuleIDFormatter` and `WithRuleIDFormatter`. `WithInheritance` adds an "Inherited rules" section. |
| `inherit` | Computes the effective rule set of an entity from a resolved inheritance chain. |

### Modules

| Package | Type | Description |
| ------- | ---- | ----------- |
| `rulelint` | stateless | Validates entity files against schema and business rules (§7.1) |
| `rulediff` | stateful | Validates rule lifecycle transitions across PR diffs (§7.2) |
| `rulehistory` | stateless | Derives an entity's or rule's change history from successive versions of its file, one before/after pair per commit, without reading git itself (§6.2) |
| `ruleeval` | AI, pluggable providers | Evaluates code compliance against rules (§8.3). Batches rules per entity, caches verdicts, and degrades to static-only mode when no provider is configured. See [Evaluation providers](#evaluation-providers). |
| `evalcache` | stateful (cache) | Persists `ruleeval` verdicts in an embedded key-value store at `.strspc/cache.db` with TTL expiry (§8.4) |
| `ruleresolve` | stateful (cache) | Fetches, caches, and resolves rules from configured sources (§8.2) |
| `rulerefs` | stateful (in memory, per `Checker`) | Validates the rule identifiers that text files cite against a set of known rules, and reports copied rule bodies (§6.2). A `Checker` records the rules each text cites, and `Coverage` reports the rules of chosen entities that none cites (RF008) |
| `realmlint` | stateless | Validates Realm structure, `realm.json` manifests including sub-realms, EUID uniqueness, and, with `WithDependencyFetcher`, the Realm against its pinned dependencies |
| `realmresolve` | stateful (cache) | Resolves Realm dependencies declared in `realm.json`, fetches remote Realms, and resolves inheritance chains across Realms |

## Evaluation providers

`ruleeval/providers.New(name, opts)` builds a provider from the `evaluator.provider`
value in `.strspc/config.yaml`:

| Provider | Status | Notes |
| -------- | ------ | ----- |
| `claude` | available | Anthropic Messages API via `ruleeval/claude`. Default model `claude-haiku-5-5`, effort `medium`; structured outputs (verdicts keyed by rule id, then one detail request per violated rule that confirms or withdraws it); prompt caching on the system prompt and diff; API key from `ANTHROPIC_API_KEY` (workspace-scoped). Source: [`provider.go`](https://github.com/SteerSpec/strspc-manager/blob/main/src/ruleeval/claude/provider.go). |
| `static-only` (or null) | available | No AI calls; `ruleeval` emits `RE003` and only structural checks run. The strings `static` and `null` are unknown providers (SPCFG-014). |
| `openai` | experimental | OpenAI Chat Completions API via `ruleeval/openai`, on the shared chat engine (`ruleeval/internal/chat`) with the same contract as `claude`, audits included. Default model `gpt-6-luna`; no effort sent unless set. Each request carries its JSON Schema as a strict `response_format` and quotes it in its instructions; an endpoint that rejects `response_format` as unsupported gets the request again without it, and none from then on, so its replies are no longer constrained by the schema (`SchemaEnforced` reports false) and a reply that is not the JSON asked for is asked again once. `endpoint` may name an endpoint with the same contract (`POST {endpoint}/chat/completions`, Bearer key); Azure OpenAI is not supported. API key from `OPENAI_API_KEY`. Source: [`provider.go`](https://github.com/SteerSpec/strspc-manager/blob/main/src/ruleeval/openai/provider.go). |
| `openrouter` | experimental | [OpenRouter](https://openrouter.ai) via `ruleeval/openrouter`, one key for many vendors' models, on the same chat engine and contract as `openai`, audits included. No default model: `model` is required, in OpenRouter's `vendor/model` form. Each request carries its JSON Schema as a strict `response_format` and asks to be routed only to backends that honour every parameter (`provider.require_parameters`) and do not store prompts (`provider.data_collection: deny`; `openrouter.Config.AllowDataCollection` lifts it for a caller that builds the provider with `openrouter.New`, while `providers.New`, which has no config key for it, always denies); a model no such backend serves is unavailable. `effort` is sent as `reasoning.effort` when set. The cost OpenRouter reports, in US dollars, is added to `Usage.Cost`. A 401, a 402 (no credits), a 404 and a 403 that refuses the key or account are `ErrUnavailable`; a 403 that flags the input (moderation, a guardrail's content check), or of a kind not recognised, fails that request's rules only: they get no verdict and `RE002`, from whichever diff chunk was flagged, while the batch's other rules keep their verdicts (in an audit too large for one request, the batch fails). A flagged detail request leaves the verdict it explains standing, without its explanation. API key from `OPENROUTER_API_KEY`. Source: [`provider.go`](https://github.com/SteerSpec/strspc-manager/blob/main/src/ruleeval/openrouter/provider.go). |
| `ollama` | experimental | A local [Ollama](https://ollama.com) server via `ruleeval/ollama` (`POST /api/chat`), on the same chat engine and contract, audits included; no API key. `endpoint` defaults to `http://localhost:11434` and must be https or http to a loopback host. No default model: `model` is required, as `ollama list` names it. Each request passes its JSON Schema as Ollama's `format` and sets `num_ctx` to the input budget (24,576 tokens) plus the output cap (8,192); before the first, `/api/show` is asked for the model's context window, and a model whose window is smaller, or not reported, is unavailable, as Ollama would cut the prompts. A reply whose prompt and output filled the window fails with `ErrContextExceeded`, even when Ollama reports it stopped at the output cap. A thinking model is sent `think: false` unless `effort` is set. A refused connection or a model the server lacks is `ErrUnavailable`, naming the endpoint. Source: [`provider.go`](https://github.com/SteerSpec/strspc-manager/blob/main/src/ruleeval/ollama/provider.go). |

Provider tests replay synthetic HTTP cassettes (scripted responses, not recordings of the live API) from [`src/ruleeval/claude/testdata/cassettes/`](https://github.com/SteerSpec/strspc-manager/tree/v1.42.0/src/ruleeval/claude/testdata/cassettes)
and never call the network in CI. Set `STRSPC_RECORD=1` with an API key to re-record the
scenarios marked recordable, or run the live smoke test with `go test -tags live ./src/ruleeval/claude/`.
The `openai`, `openrouter` and `ollama` cassettes, in each package's `testdata/cassettes/` (for example
[`src/ruleeval/openai/testdata/cassettes/`](https://github.com/SteerSpec/strspc-manager/tree/main/src/ruleeval/openai/testdata/cassettes)),
are synthetic too (`STRSPC_SYNTHESIZE=1` regenerates them). The `openai` live tests run on demand from the
**Live provider tests** workflow, on `develop` or `main` only, with the model to test. The `openrouter` and
`ollama` live tests run by hand only: `go test -tags live ./src/ruleeval/openrouter/` with `OPENROUTER_API_KEY`
and `OPENROUTER_MODEL`, and `go test -tags live ./src/ruleeval/ollama/` with `OLLAMA_MODEL` (and `OLLAMA_ENDPOINT`
for another server); each skips without them.

A GitHub Models provider is proposed in [#79](https://github.com/SteerSpec/strspc-manager/issues/79).

## Rule sources

The manager consumes rules and schemas published at
[steerspec.dev](https://steerspec.dev) from
[strspc-rules](https://github.com/SteerSpec/strspc-rules):

| Resource | URL |
| -------- | --- |
| Entity schema | `https://steerspec.dev/schemas/entity/v1.json` |
| Realm schema | `https://steerspec.dev/schemas/realm/v1.json` |
| Bootstrap schema | `https://steerspec.dev/schemas/entity/bootstrap.json` |
| Rules manifest | `https://steerspec.dev/rules/latest/index.json` |
| Versioned rules | `https://steerspec.dev/rules/v<version>/` |
| Versioned schemas | `https://steerspec.dev/rules/v<version>/_schema/` |

## Realms

Rules are organized into **Realms** — namespaces where Entity Unique Identifiers
(EUIDs) are unique. A Realm is any directory containing entity files and a
`realm.json` manifest:

- `strspc-rules/rules/core/` — the **core** Realm (ships with SteerSpec)
- An org spec repo — an **organizational** Realm
- `./rules/` in a consumer project — a **local** Realm
- `rules/` in this repository — `dev.steerspec.manager`, the engine's own rules,
	validated and evaluated in CI with the released CLI ([`ci.yml`](https://github.com/SteerSpec/strspc-manager/blob/v1.42.0/.github/workflows/ci.yml))

## References

- [`docs/SPEC.md`](SPEC.md) — canonical Rule Manager specification
- [strspc-spec](https://github.com/SteerSpec/strspc-spec) — the cross-cutting platform rules
- [strspc-rules#17](https://github.com/SteerSpec/strspc-rules/issues/17) — 3-tier platform architecture decision
- [strspc-rules#19](https://github.com/SteerSpec/strspc-rules/issues/19) — Realm formalization decision
