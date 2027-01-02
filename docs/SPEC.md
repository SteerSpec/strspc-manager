# SteerSpec Rule Manager — Specification

**Version:** 0.2.0-draft
**Date:** 2026-03-23
**Status:** Draft

---

## 1. Overview

The SteerSpec Rule Manager is the system that governs how rules are defined, validated, versioned, and enforced across software projects. It operates at two levels: **rule authoring** (creating and maintaining rules) and **rule enforcement** (validating code against rules).

This document specifies the data model, lifecycle, tooling architecture, and CI/CD workflows that together form the Rule Manager.

### 1.1 Design Principles

- **JSON is the source of truth.** Rules are structured data. Markdown is a rendered view, never the authoritative format.
- **The system is self-recursive.** The schema that defines valid rules is itself expressed as rules within the Core Rule Set. The Rule Identifier Format, the Rule lifecycle states, the Note format — all are entities governed by their own rules.
- **Rules are immutable after Draft.** Once a rule leaves Draft state, its body cannot be changed. Modifications require supersession: a new rule that explicitly replaces the old one.
- **Enforcement is AI by default.** Rules describe behavioral contracts in natural language. Compliance is evaluated by an LLM that reads the rule and the code diff. Static checks are an optimization, not the baseline.
- **Severity belongs to the consumer, not the rule.** A rule defines what must be true. How critical that is depends on the project consuming it.

---

## 2. Data Model

### 2.1 Core Concepts

The system has four first-class concepts, all expressed through a single object type — the **Entity**.

| Concept | Description |
|---------|-------------|
| **Entity** | An object with a unique identity and lifecycle. The unit of organization. |
| **Rule** | A single-phrase behavioral constraint or property definition attached to an entity. |
| **Rule Set** | The collection of all rules for a given entity, versioned as a unit. |
| **Note** | A supplemental annotation attached to a specific rule. |

An **Entity file** is the atomic unit of storage. It contains one top-level entity, its rules, its sub-entities (nested), and its notes. One file per top-level entity.

### 2.2 Entity

An Entity is what rules are written about (ENT-001 to ENT-004).

Each entity carries its **Entity Unique Identifier** (EUID, ENT-005):

- 3 to 18 characters in length.
- Upper-case letters A to Z and digits 0 to 9 only (ENTUQID-004).
- Unique within the Realm.

An entity MAY declare `inherits`, the EUID of one other entity whose effective rule set it inherits (ENT-006): the short EUID in the same Realm, or `<realm-id>:<EUID>` for an entity in a declared dependency (ENT-007). Chains MUST NOT cycle or exceed three hops (ENT-008). The field is omitted when the entity inherits nothing.

**Effective rule set.** An inheriting entity's effective rule set is computed by the `inherit` package from its resolved chain. Starting from the root-most ancestor, each ancestor contributes its Published and Implemented rules after removing the inherited rules its own Published and Implemented rules override (ENT-020). Then the entity's own Published and Implemented rules remove the rules they override (RUL-019), and its own rules whose enforced state passes the consumer's evaluate states (default `D`, `P`, `I`) are added. A Draft override replaces nothing (RUL-018): the rule it overrides stays in force and is evaluated beside it, and a Draft override is not passed down to an inheriting entity. A Published override whose successor is in Draft keeps replacing. An inherited rule reappears once the rule overriding it is Retired or Terminated. Which rules are replaced does not depend on the evaluate states.

**Enforced state.** The enforced state of a rule is Implemented when it is a Published override replacing a rule whose enforced state is Implemented, unless an Implemented rule of its own entity replaces that rule too, and its State otherwise (RUL-021 r2, RUL-024); `inherit.Rule.EnforcedState` derives it each time the chain is resolved, and nothing stores it. `evaluate_on` and `fail_on` match against it (SPCFG-010), as do the evaluate states `inherit.Effective` keeps an entity's own rules by, so an Implemented rule is never replaced only by rules enforced below it. Every overriding rule whose target is in its inherited set carries that rule as `inherit.Rule.Overridden`, for a Draft override too, so that its evaluation can receive it as context (RUL-020). Inherited rules stay owned by their entity (ENT-009) and never count towards the inheriting entity's hash (ENT-010). Given an entity's resolved chain (`render.WithInheritance`), the Markdown renderer adds an "Inherited rules" section listing each inherited rule with its owner, Realm and state, and marking those the entity's own Published or Implemented rules replace, and those its Draft rules propose to override; the rules are listed, never copied into the entity.

**Visibility.** An entity MAY declare `visibility`, which limits who may build on it (ENT-011). When it is absent, the entity takes the narrower of the visibility of the entity containing it and that of the entity it inherits, and is `public` when it has neither. Either can itself declare none, so the default is the narrowest `visibility` declared by any entity reached through `parent` and `inherits` links, and `public` when none declares one (ENT-011/02). An undeclared entity is therefore never wider than the entity it inherits (ENT-015).

| Visibility | Same Realm | Same Realm tree | Any other Realm |
|------------|------------|-----------------|-----------------|
| `public` | inherit, override | inherit, override | inherit, override |
| `protected` | inherit, override | inherit, override | inherit |
| `private` | inherit, override | inherit | nothing |

**Standards.** An entity MAY declare a `standards` array of Standard References (ENT-017), and so MAY a Realm (RLMMNFST-007). Each holds `id`, `relation` (`implements` or `derived_from`) and optional `version` and `url`, though one with the relation `implements` needs a `version` (STDREF-032), and from Core 1.21.0 an optional `realm`, the Standard Realm the reference links to (STDREF-017), with an optional `profile` of that Realm, allowed only with `realm` (STDREF-019). A rule maps to a clause through a `standard` note (§2.6), whose `id` resolves in the entity owning the rule, its containing entities nearest first, its Realm, then that Realm's parent (NTE-016). `inherits` passes on no references (STDREF-009).

**Coverage.** The `coverage` package measures each entity of a Realm tree over its coverage rule set (STDREF-010): `inherit.Effective` with its default states. A clause, identified by its text with the `id` and `version` its note resolves to (STDREF-011), is `covered`, `mapped` or `lapsed`, or `cited` when its reference is `derived_from`. Only a rule whose enforced state is Implemented covers (STDREF-012), so a Published override of an Implemented rule covers through its own mappings. A rule that overrides or supersedes another has only its own mappings (STDREF-016), and a clause it drops shows as `lapsed`, built from the old rule's note. A Draft override replaces nothing, so it removes no coverage and lapses nothing (STDREF-010, STDREF-015). SteerSpec holds no clause lists, so for a reference without a `realm` a clause nothing maps can't be reported.

A reference with a `realm` and the relation `implements` has a clause list: that of the linked Standard Realm, narrowed when it has a `profile` to the clauses whose rules declare it (STDREF-020). `coverage.Links` provides it from the trees `realm-resolve` resolved: a reference resolves its `realm` against the dependencies of the Realm whose manifest declares it, where a sub-realm inherits its parent's pins (RLM-014) and the parent's wins over a repeat, which RLM-027 forbids (RM032), so every entity measured against it reads one clause list. A reference an entity declares resolves against the entity's Realm. Figures go to the references in the entity's own scopes. A reference that only the owner of an inherited rule declares, possibly in another Realm tree, still gets the rule's mapping rows but no figure. A mapping counts toward any reference with the same `id` and `version`, the clause identity of STDREF-011. With `coverage.WithLinks`, `Compute` then reports two more statuses:
- `excluded`: a clause of the list that the manifest declaring the reference excludes with an `exclusion` Realm Note (STDREF-022), whatever maps it; its mappings are kept. Its `Exclusion` names the note: the manifest's `realm_id`, the note's ID and its content. When two notes exclude the clause, it names the first in the manifest.
- `unmapped`: a clause of the list that is none of the other statuses (STDREF-023).

Exclusions belong to the declaring manifest only. An entity of a sub-realm measured against the root's reference takes the root's exclusions. A reference that a sub-realm declares with the same `id` is a reference of its own, with its own exclusions and figure, and a reference an entity declares excludes nothing. A sub-realm resolved on its own still finds its parent's references and their exclusions, but its `realm` resolves only against the dependencies the sub-realm declares, since realm-resolve doesn't resolve the parent's.

`Compute` also gives a figure for each such reference, as counts (`Covered` of `Total`, plus `Excluded`), not a ratio. `Mapped`, `Lapsed` and `Unmapped` count the other clauses of the list that aren't excluded, so that with `Covered` they add up to `Total`. `DeclaredBy` is the `realm_id` of the manifest that declares the reference, empty when an entity declares it, so the figures of two sub-realms that each declare the same `id` can be told apart.
- **Entity figure:** the clauses covered and not excluded, of the clause list less those excluded (STDREF-024).
- **Realm figure** (`Entity` empty): the same, with a clause counted covered when any entity of the tree measured against the reference covers it (STDREF-025). A clause that no entity covers counts as mapped when any entity maps it, else as lapsed when any has it lapsed, else as unmapped.
- **Undefined:** a figure whose `Total` is 0 has `Defined` false (STDREF-028) and is never read as 0 % or 100 %.
- **No figure:** a `derived_from` reference has none (STDREF-026).

A clause none of whose live rules declares a profile is in no profile's list; a Draft rule in strspc-rules#177, that every live rule of a Standard Realm declaring profiles declares profiles, will make that impossible in a valid one. A linked Standard Realm whose clause list can't be read gives a warning in `Report.Warnings`, and its references get no figure.

Each clause also carries `Realm`, the ID of the Realm tree holding the entity (`Hop.RealmID`), so that entities of two trees sharing an EUID give two clauses. A `Report` has JSON tags. Its `declared`, `clauses` and `unresolved` have the shape `strspc standards coverage --json` prints, with `realm` added to each clause, so a report the command saves decodes into one.

**Regressions.** `coverage.Compare(base, head)` returns the ways head's coverage is worse than base's, for a gate that fails a change making it worse. It reads `Declared`, `Clauses` and `Unresolved`, and matches a clause on standard, version, clause, realm and entity:
- `downgraded`: covered in base and mapped or lapsed in head, or mapped in base and lapsed in head.
- `lost`: covered or mapped in base, and in head gone, or only `unmapped` or `cited`.
- `excluded`: covered or mapped in base, and excluded in head (STDREF-022). The exclusion states a reason, so a caller may allow this kind.
- `dropped`: a `(id, version)` declared `implements` in base that head doesn't declare `implements`, whether it is gone or now `derived_from`. A changed `url` is the same reference.
- `rebased`: a clause that would be `lost`, or a reference that would be `dropped`, when head declares no `implements` reference to the base edition and one to another edition of the same `id`. Editions are different clauses (STDREF-011), and SteerSpec has no crosswalk between them yet (strspc-rules#144), so `Compare` can't tell what carried forward. A caller may allow this kind, so that a gate doesn't block every edition upgrade.
- `unresolved`: a `standard` note, by rule and note ID, that backs a covered or mapped clause in base and is in head's `Unresolved`. A note new in head, already unresolved, or that backed only cited, lapsed or excluded clauses isn't one: the report's own `Unresolved` is that debt.

A `cited` clause never regresses (STDREF-006), nor does one lapsed, excluded or unmapped in base. An improvement isn't reported, and two identical reports give none. Which kinds fail is the caller's policy.

A Realm tree is a top-level Realm and its declared sub-realms, so a parent, a sub-realm and its siblings are in the same tree but are different Realms (RLM-016, RLM-020). `inherits` needs the permission of the inherited entity (ENT-016). `overrides` needs that of every entity from the inherited entity up to the owner of the rule, measured from the declaring Realm, so a `protected` entity shields the rules it inherits from a `public` one (ENT-019). An entity MUST NOT be wider than the entity it inherits (ENT-015) or the entity containing it (ENT-018): it would otherwise re-expose what those entities hold back. An `extends` note follows the inherit column, and its target's entity MUST NOT be narrower than the note's, since whoever inherits the note reads the target in evaluation (NTE-012). `related` notes and bodies are citations and aren't limited. Rules that are Abandoned, Retired or Terminated are exempt, because their `overrides` and `extends` notes can't change; a superseded rule isn't, because it stays in force until it is Retired.

`realm-resolve` enforces these (RR022 to RR026), so they run where it runs: in `strspc check` and `strspc render`, and in `strspc realm validate` for a directory holding a `realm.json` (strspc-CLI 1.42.0 and later), but not in `strspc lint`. Each chain is checked hop by hop, a dependency's hops included, so a dependency that breaks ENT-015, ENT-016 or ENT-019 fails its consumers too. `rule-lint` checks the value and the limit from the containing entity (RL023, RL024), with the containing entity's visibility taken from `parent` links alone; where the containing entity takes a narrower one from what it inherits, `realm-resolve` reports the sub-entity instead (RR026), for the entities of the resolved Realm tree only, as rule-lint does. `rule-diff` cannot see the chain either, so RD020 names no version bump for a change from an absent `visibility` whose default came from an inherited entity. Tree checks hold from a top-level Realm: a sub-realm's manifest doesn't list its siblings, so a sub-realm used as a source or a dependency on its own sees them as other Realms. Realm identity is the Realm ID at any version, and the ID in a manifest is trusted (RLM-023). Visibility is a reference contract, not secrecy.

**Chain resolution.** `realm-resolve` resolves the chain of every entity of a Realm and its sub-realms. Each hop resolves its target against the Realm holding that hop's entity: a short EUID, or one qualified with that Realm or a sub-realm of it, names an entity of the same Realm tree; any other qualifier must be a declared dependency of that Realm, with that Realm's version pin. Dependencies of dependencies are therefore loaded on demand when a chain reaches them, relative to the dependency's own directory (rebased onto its repository when it was fetched), and cached by `realm_id@version`. Entities inside a dependency's sub-realm directories resolve their targets against the dependency's root `dependencies`.

### 2.3 Rule

A Rule is the unit of the model (RUL-013). Rules are expressed as single phrases and are uniquely identified using the Rule Identifier Format.

Each rule carries:

| Field | Type | Description |
|-------|------|-------------|
| `id` | string | The rule identifier, prefixed with the entity ID (e.g., `ENT-001`). |
| `revision` | integer | Monotonically incrementing edit counter. Starts at `0`. |
| `state` | enum | One of `D`, `A`, `P`, `I`, `R`, `T` (see §3 Lifecycle). |
| `body` | string | The rule statement — a single phrase. |
| `added_by` | string | Contributor identifier of the author (`github:<login>`, CTRB-001). |
| `added_at` | string | ISO date when the rule was created. |
| `supersedes` | string or null | ID of the rule this one replaces, if any. |
| `overrides` | string (optional) | ID of the inherited rule this one replaces within the inheriting entity's effective rule set (RUL-009), short or `<realm-id>:<EUID>-<NNN>`. The replacement starts once the rule is Published (RUL-018, RUL-019), and publishing it needs an `override_ack` note (RUL-022). Omitted when the rule overrides none. |
| `clause` | string (optional) | The clause of an external standard the rule transcribes (RUL-015). Only a Standard Realm's rules have one, though an Abandoned, Retired or Terminated rule elsewhere may keep it (RUL-017). Omitted when empty. Core 1.21.0 or later. |
| `profiles` | array of strings (optional) | Unique names of the profiles of its Standard Realm the rule belongs to (RUL-016). Only a Standard Realm's rules have them, though an Abandoned, Retired or Terminated rule elsewhere may keep them (RUL-017). Omitted when empty. Core 1.21.0 or later. |

Both fields are part of the file the Rule Set Hash covers.

**Immutability constraint:** Once a rule is in any state other than Draft (`D`), it is immutable. Modifications must be introduced by superseding it with a new rule.

**No ID reuse:** Rule identifiers must not be reused, even if the rule is deprecated, terminated, or abandoned.

### 2.4 Rule Set

A Rule Set groups all rules applicable to a specific entity. Every entity has exactly one Rule Set. A rule belongs to exactly one Rule Set (the one for its entity).

| Field | Type | Description |
|-------|------|-------------|
| `version` | string | Semantic versioning format. |
| `timestamp` | string | UTC ISO timestamp of the last change. |
| `hash` | string or null | `blake3:<hex>` hash of the canonical JSON content. The schema admits null, but the hash must be the Rule Set Hash of the Entity (RSTHSH-007), so rule-lint reports a missing or null one (RL049). |

**Version bumping:** The Rule Set version must bump (to a strictly higher semver value) whenever any rule or note in the set changes — whether a revision increment, a state transition, a new rule, or a note added or revised. The system only enforces that `new_version > old_version`. The `entityops` operations follow this convention: minor on a state transition that promotes, retires or terminates a rule (D→P, P→I, I→R, R→T, and P→T for a superseded rule), once for a promotion that also terminates the rule the promoted rule supersedes; patch on everything else (rule add, body update, abandon, supersede, note add, note update, `added_by` rewrite). Rule add, note add and supersede refuse an `added_by` that is not a contributor identifier (CTRB-003). The `added_by` rewrite refuses to move an `added_by` from one contributor identifier to one that isn't the same contributor's (CTRB-011), as RD037 does. The Realm Note operations change the manifest, not a Rule Set, and bump no version (§2 Realm Manifest).

**Visibility and `realm.version`:** narrowing an entity's `visibility` can break Realms that inherit it, so it needs a MAJOR bump of `realm.version`; widening needs a MINOR one. `strspc diff` says which (RD020); it can't enforce it, because it doesn't read `realm.json`. Changing what an entity that declares no `visibility` inherits can change its visibility too (ENT-011); `strspc diff` reports that as well, but can't say which bump it needs. A dependency that narrows an entity you inherit narrows your undeclared entities with it when you bump its pin, which `strspc diff` cannot tell from the manifest. So declare `visibility` explicitly on entities others build on, and treat a MAJOR bump of a dependency you inherit from as possibly narrowing your own undeclared entities.

**Hash computation:** The Blake3 hash is computed over the entire entity file's canonical JSON (sorted keys, minified). Any change to any part of the file — rules, sub-entities, notes — changes the hash.

### 2.5 Note

A Note is a supplemental explanation attached to a specific rule. Notes provide clarification, context, or elaboration and must not modify the rule they supplement.

| Field | Type | Description |
|-------|------|-------------|
| `id` | string | Format: `<rule_id>/<incremental>` (e.g., `RUL-013/01`). |
| `rule_ref` | string | The rule identifier this note is attached to. |
| `type` | enum | One of the closed note types (see §2.6). |
| `content` | string | The note body. |
| `added_by` | string | Contributor identifier (`github:<login>`). |
| `added_at` | string | ISO date. |
| `revision` | integer | Starts at `0` when the note is added and increments by one on each change to its content or type. |

Notes are stored in the same entity file as the rules they reference and are edited in place, never deleted:

- A note is never removed once added. A note that no longer applies is revised in place.
- Notes of type `changelog`, `supersedes`, `extends`, `related` and `override_ack` are immutable: neither their content nor their type may change once added.
- Any other note may be revised; each change to its content or type increments its `revision` by exactly one.
- A `standard` note changes type only to or from `reference`. A withdrawal to `reference` keeps the content (NTE-017, NTE-019).
- A note, Realm Notes included, that a change adds or whose content or type it changes holds at most 800 Unicode code points after it, unless it is `structured` (NTE-050). A longer note the change leaves as it is passes. rule-diff reports a longer one as RD038.
- Note IDs under a rule are sequential from `01`. Since no note is ever removed, an ID is never reused.

The evaluator receives the note types listed in `ruleeval.PromptNoteTypes`, every note of those types; there is no latest-wins selection. The other types are bookkeeping: they stay out of the rules block and out of the cache key of the rule judged. A Rule that the diff under review edits is also sent as context, with every Note of any type, since a rule about Notes is judged on all of them (§8.3 step 5). A `reference` or `structured` Note among them is context only: the evaluator does not judge code against it (NTE-019/01, NTE-039/01). Those Notes, bookkeeping types included, are part of the diff hash in the cache key of every rule judged against that diff.

### 2.6 Note Types (Closed Enum)

| Type | Purpose | Applies to |
|------|---------|------------|
| `rationale` | Why this rule exists. | Rules, Rule Sets |
| `example` | Code or scenario demonstrating compliance. | Rules |
| `counter_example` | Code or scenario demonstrating violation. | Rules |
| `reference` | Link to external specification, RFC, or documentation. | Rules, Rule Sets |
| `applies_to` | A statement of where its rule applies (NTE-046), such as a language, module or API surface, and so a limit on it: the AI evaluator returns `not_applicable` for a rule when the code it judges falls outside that scope. At most one per rule (NTE-047), frozen in and after the change in which the rule leaves Draft (NTE-048): rule-diff reports a change as RD036. | Rules |
| `changelog` | What changed at this revision. | Rules, Rule Sets |
| `clarification` | Interpretive guidance added after initial authoring. | Rules |
| `deprecation_notice` | Explanation of why a rule is being retired. | Rules, Rule Sets |
| `supersedes` | Declares that this rule replaces another rule (content is the superseded rule ID). | Rules |
| `extends` | Declares that this rule builds on another rule. The AI evaluator reads the body of each live rule it names alongside this rule, one hop only. | Rules |
| `related` | Declares a relationship to another rule or entity. | Rules, Rule Sets |
| `standard` | Maps the rule to one clause of an external standard, as `<id>:<clause>` split at the first colon (NTE-013, NTE-014). Can be added, revised or withdrawn in any rule state, and never moves the rule's revision (NTE-017, NTE-018). | Rules |
| `structured` | Holds the machine-readable form of the rule as `<format>:<payload>` split at the first colon, the payload being opaque to SteerSpec (NTE-036, NTE-037, NTE-039). At most one per rule, and frozen once the rule leaves Draft (NTE-040, NTE-041). | Rules |
| `override_ack` | Acknowledges, by a contributor of its Realm, that its rule is to replace the inherited rule it overrides; the content is the revision acknowledged (NTE-042). Only on a rule that declares `overrides`, and frozen in every field once added (NTE-043, NTE-044): rule-diff reports a change as RD033, and `RewriteAddedBy` leaves it as it is. A rule that overrides enters Published only with one acknowledging its current revision (RUL-022): `PromoteRule` refuses otherwise, and rule-diff reports RD032. Core 1.26.0 or later; freezing every field is NTE-044 r1, in Core 1.27.0, and rule-diff and `RewriteAddedBy` apply it whatever core a Realm pins. | Rules |
| `exclusion` | Declares one clause not applicable to its Realm, with `ref` `<id>:<clause>` and the justification as content (NTE-032 to NTE-034). Withdrawn only by retyping it to `reference` (NTE-035). Core 1.21.0 or later. | Realms (Realm Notes) |

Realm Notes, stored in the `notes` array of `realm.json` (§2.8, Realm Manifest), take only `exclusion`, `rationale`, `clarification` and `reference` (NTE-029, NTE-031).

### 2.7 Sub-Entities

Entities may contain sub-entities. A sub-entity has its own EUID, its own rules, its own Rule Set, and its own notes — but it is nested within its parent entity's file to maintain coherency.

Each sub-entity declares a `parent` field referencing the containing entity's ID.

Sub-entities follow the same schema as top-level entities. The nesting can be arbitrarily deep (e.g., Entity → Sub-Entity → Sub-Sub-Entity), though in practice one or two levels suffice.

### 2.8 Realm

A **Realm** is the namespace of Entity Unique Identifiers (RLM-001). It is the organizational boundary for rule authoring — every entity file resides in exactly one Realm's directory tree (RLM-007).

**Realm Identifier:** Each Realm has an identifier that follows reverse domain notation (e.g., `dev.steerspec.core`, `com.acme.security`) to ensure global uniqueness across organizations (RLM-023). The identifier pattern is `^[a-z][a-z0-9]*(\.[a-z][a-z0-9]*)*$`.

**Structure:** A Realm directory holds:

- Its `_schema/` directory (RLM-003).
- Its `realm.json` manifest (RLM-004).
- One or more entity JSON files.

**Rule Identifier Format:** Each Realm carries a Rule Identifier Format (RLM-002) that determines how rule identifiers are rendered. If not overridden, the Realm inherits the RLIFRMT defaults (see §4). A sub-realm inherits its parent Realm's format (RLM-015) and leaves `rule_identifier_format` null (RM013); a Realm never inherits the format of a Realm it depends on.

**Dependencies:** A Realm can import the rules of other Realms read-only (RLM-005), and its EUIDs stay clear of theirs (RLM-006). A Realm that is neither `dev.steerspec.core` nor a sub-realm declares a dependency on `dev.steerspec.core`, whose version says which schemas its files are validated against (RLM-031, RM034).

**Cross-Realm References:** Entity references across Realm boundaries MUST use the qualified form `<realm-id>:<EUID>` (e.g., `dev.steerspec.core:ENT`; RLM-024). Within the same Realm, the short form (EUID only) is sufficient (RLM-025).

#### Realm Manifest

The Realm Manifest is `realm.json` (RLMMNFST-001). It declares the Realm's identity and configuration:

| Field | Type | Description |
|-------|------|-------------|
| `realm.id` | string | Reverse domain notation identifier. |
| `realm.title` | string | Human-readable name. |
| `realm.version` | string | Semantic version of the Realm. |
| `realm.language` | string | Natural language of the Realm (RLMMNFST-006); `en` is the only accepted value (RLMMNFST-017). Absent means `en` for a top-level Realm (RLM-017, RLM-021). A sub-realm leaves it out and inherits its parent's language (RLM-018, RLM-022, RM017). |
| `realm.standards` | array | Standard References the Realm cites, as `{ id, relation, version, url, realm, profile }` (RLMMNFST-007, STDREF-001 to STDREF-008). The optional `realm` names the Standard Realm the reference links to (STDREF-017), and `profile`, allowed only with `realm`, claims one of its profiles (STDREF-019); both Core 1.21.0 or later. Omitted when empty. |
| `realm.kind` | string | `standard` for a Standard Realm (RLMMNFST-008, RLMMNFST-015); absent for a code Realm (RLMMNFST-009). Core 1.21.0 or later. |
| `realm.license` | string | License of the Realm's content (RLMMNFST-010): an SPDX license identifier, or `LicenseRef-` followed by letters, digits, dots and hyphens (RLMMNFST-016, RM031). Core 1.21.0 or later. |
| `realm.attribution` | object | `{ text, url }` crediting the source of the Realm's content (RLMMNFST-011). Core 1.21.0 or later. |
| `realm.edition` | string | The edition of the standard a Standard Realm transcribes (STDRLM-002). Core 1.21.0 or later. |
| `realm.profiles` | array of strings | Profile names a Standard Realm's rules may declare, in order (STDRLM-004). Core 1.21.0 or later. |
| `realm.contributors` | array | Contributors of the Realm (CTRB-004), each `{ id, email, github_id }`: `id` is the contributor identifier `<idp>:<subject>` (CTRB-001); `email` (CTRB-007) and the numeric `github_id` of a `github` contributor (CTRB-008) are optional. A sub-realm uses its parent's list (CTRB-006). Omitted when empty. Core 1.16.0 or later. |
| `dependencies` | array | Array of `{ realm_id, version, source }` objects referencing other Realms (RLMMNFST-003). `source` is a path relative to the manifest's directory (`../core/`) or a remote reference (`github://SteerSpec/strspc-rules@v1.37.0/rules/core`, see §6.4). |
| `sub_realms` | array of strings or null | Subdirectory names of child Realms (RLMMNFST-005). Null or absent if none. |
| `rule_identifier_format` | object or null | Override RLIFRMT defaults (RLMMNFST-004): optional `brackets`, `euid_position`, `id_splitter`, `revision_splitter` and `state_splitter` (§4); an absent field keeps its default. `null` keeps all defaults, or for a sub-realm the parent's format. |
| `notes` | array | Realm Notes (RLMMNFST-012, NTE-029), each `{ id, type, ref, content, added_by, added_at, revision }`: `id` is `REALM/NNN` (NTE-030), `type` is `exclusion`, `rationale`, `clarification` or `reference` (NTE-031), and `ref`, the `<id>:<clause>` an exclusion excludes, appears only on an exclusion or on the `reference` it becomes when withdrawn (NTE-034, NTE-035). Omitted when empty. Core 1.21.0 or later. |
| `hash` | string | Blake3 hash of the manifest without its `hash` field (RLMMNFST-013), recomputed on every change (RLMMNFST-014). Core 1.21.0 or later. |

The core 1.21.0 fields are modeled and kept on every rewrite. The checks their Draft rules describe that need only the Realm itself are in `rule-lint` (RL033 to RL041, RL045, RL047) and `realm-lint` (RM021 to RM025): Standard Realm fields and rules, Realm Note identifiers and refs, and the manifest hash. The checks that read the Standard Realm a reference links through `realm` are in `realm-lint` (RM026 to RM029 and RM035, STDREF-017, STDREF-018, STDREF-021, STDREF-027, STDREF-031), and `entity.LoadStandardRealm` reads its edition, profiles and clause list. Coverage measures against a linked clause list (STDREF-020, STDREF-022 to STDREF-028, §2 Coverage). `rule-eval` never evaluates a Standard Realm's rules against code (STDRLM-011, §8.3). The checks that compare a change with the history are in `rule-diff` (RD026 to RD030, §7.2). Promoting in a Standard Realm is `entityops.PromoteRuleWith` (STDRLM-010, STDRLM-013). A manifest without a `hash` is RM037, Info until the CLI writes one on every write (RLMMNFST-013).

`entity.ComputeRealmHash` gives the manifest hash, and `realm-lint` checks a declared one with it (RM025) and reports a manifest without one (RM037). `entityops.MarshalRealmManifest` writes a manifest, in the layout of the CLI's `realm init`, with the hash of what it writes, so a writer that goes through it recomputes the hash on every change (RLMMNFST-014). `entityops.AddRealmNoteAt` (which supersedes `entityops.AddRealmNote`) and `entityops.UpdateRealmNote` change Realm Notes. They leave the Realm's version and hash to the caller, which writes the manifest through `entityops.MarshalRealmManifest`.
- **Add:** a note gets the next `REALM/NNN` (NTE-030) at revision 0. An exclusion has a `ref` that passes `entity.CheckExclusionRef`, the same check as RM023 (NTE-034), and no other note may be given a `ref`. `added_by` must name one of the contributors the caller passes, when it passes any (CTRB-005). Those are the ones `entity.RealmContributors` returns, which for a sub-realm are its parent's (CTRB-006).
- **Update:** the revision goes up once per change (NTE-008). The only change of type is withdrawing an exclusion to `reference`, which keeps its `ref` and content (NTE-035). No operation changes a `ref` or removes a note (NTE-009).

`entityops.AddRuleWith` adds a rule with a `clause`, `profiles` and `overrides` (`AddRuleOptions`, where an empty `Overrides` declares none), given the manifest of the Realm holding the entity: a sub-realm's own, as each Realm's kind is its own manifest's. `AddRule` is `AddRuleWith` with none of them. It refuses:
- a `clause` or `profiles` unless that Realm is a Standard Realm (RUL-017);
- a blank `clause` or profile, a `clause` with leading or trailing spaces, which would be another clause, a profile listed twice (RUL-015, RUL-016), or one the Realm doesn't declare (STDRLM-008);
- in a Standard Realm, a rule without a `clause` (STDRLM-005), or without `profiles` when the Realm declares some (STDRLM-018, RL045), as a new Draft rule is live (STDRLM-014);
- a `clause` that a live rule of the same entity carries with another set of profiles (STDRLM-009). Rules of the clause in its sub-entities and in other files are left to RL036;
- an `overrides` that is not a rule ID the entity schema accepts (`<EUID>-NNN` or `<realm-id>:<EUID>-NNN`), or any `overrides` in a Standard Realm (STDRLM-022, RL047), whatever it names. Whether the target is inherited, and whether it declares `overrides` itself, is left to `realm-resolve` (RR015, RR016, RR027 to RR029), as is whether a bare target is a rule of the Realm tree (RUL-043, RR031), and, for a target in the scanned files, to `rule-lint` (RL057).

`entityops.SupersedeRule` gives the new rule the `clause` and `profiles` of the rule it supersedes (STDRLM-012, STDRLM-009). `entityops.SupersedeRuleWith` takes the Realm's manifest (`SupersedeOptions`) and copies them only in a Standard Realm, where it supersedes only a Published rule (STDRLM-017) and refuses any other. Outside one, a rule that has them breaks RUL-017 and is repaired by superseding it: the new rule has neither, and the old one keeps them, as RUL-017 allows once it is Retired or Terminated. A new rule enters as Draft (RD004), so a Published rule takes two changes, and RL034 reports it until the second: add the successor, then publish it and terminate the old rule (RULST-012), which `PromoteRuleWith` with `PromoteOptions.TerminateSuperseded` does in one call. An Implemented rule is retired in the change that adds its successor. `SupersedeOptions.Overrides` gives the new rule an `overrides`, checked as by `AddRuleWith`; the new rule never inherits the old one's. A Standard Realm refuses it (STDRLM-022), so a rule there that declares `overrides` is cured by a successor without one, and enters Terminated when that successor enters Published (STDRLM-013).

`entityops.PromoteRuleWith` takes the Realm's manifest (`PromoteOptions`) the same way. In a Standard Realm, a rule doesn't enter Implemented (STDRLM-010, which rule-lint reports as RL037), and a rule that supersedes another enters Published with the rule it supersedes entering Terminated in the same change (STDRLM-013, RULST-012), so the change passes RL041. The superseded rule must be Published (STDRLM-017): in any other state the promotion is refused and nothing changes, as rule-diff's RD030 would refuse the change. Outside a Standard Realm, and with no Realm, it is `PromoteRule`, which keeps its signature and leaves the superseded rule as it is. `PromoteOptions.TerminateSuperseded` makes it move the rule the promoted rule supersedes from Published to Terminated in the same change (RULST-012), so the change passes RL056 (RULST-014), with one minor bump for both moves. The promoted rule enters Published or later, which meets RULST-012's condition. The option refuses the promotion, and nothing changes, when the promoted rule supersedes no rule, its `supersedes` chain loops, directly or through other rules of the entity (RUL-034), or it names a rule of its entity that is missing or isn't Published: an Implemented one goes through Retired. It applies to D→P and to P→I alike, as RULST-012 allows the move in or after the change that publishes the successor. It is off by default, as the superseded rule may instead enter Implemented in that change (§3.3). In a Standard Realm a superseding fix terminates the rule it supersedes with or without the option, and the option still refuses a rule that supersedes none or whose `supersedes` chain loops.

RLMMNFST-002 sets the required fields. Dependencies use pinned version references (RLMMNFST-003): `realm-resolve` loads the dependency's own `realm.json` from its `source` and requires `realm.id` and `realm.version` to match the declared `realm_id` and `version` exactly (RR003, RR004). A dependency's `source` MUST be relative or remote; absolute paths are rejected (RR001). A local source must stay inside its root (RR030): the innermost git repository holding the declaring realm (a `.git` directory holding `HEAD`, or a `.git` file naming a gitdir that exists), searched no higher than below the home directory, or, with none, the realm's own directory. A caller names another root with `WithSourceRoot`, wider or narrower, which must hold the realm. A sub-realm, or a dependency reached inside a root, holds its own sources to the innermost repository holding it inside that root, or to that root, so a root only narrows; a dependency's parent manifest is read only inside its root. A Realm with an origin (`WithOrigin`) is held to the subtree fetched, whose sources that leave it are rebased on the repository (§6.4).

The `realm.v1.schema.json` schema validates this manifest format. It is a hand-maintained axiom — the same bootstrap pattern as `bootstrap.schema.json`.

> See #19 for the Realm architecture discussion and phased implementation plan.

#### Sub-Realms

A Realm MAY contain child Realms (sub-realms) declared via the `sub_realms` field in its manifest (RLM-010, RLMMNFST-005). Each entry names a subdirectory that contains its own `realm.json`.

**Directory structure:**

```
platform/
  realm.json          # id: dev.steerspec.platform, sub_realms: ["sync"]
  ENT.json
  sync/
    realm.json        # id: dev.steerspec.platform.sync
    SYNC.json
```

**ID convention:** A sub-realm's identifier MUST equal `<parent-realm-id>.<subdirectory-name>` (RLM-011). For example, directory `sync/` under realm `dev.steerspec.platform` must have ID `dev.steerspec.platform.sync`.

**Nesting depth:** Sub-realms are limited to one level — a sub-realm MUST NOT declare its own `sub_realms` (RLM-012).

**EUID uniqueness:** RLM-013 extends RLM-001 to a Realm tree. No EUID may appear in both the parent and a sub-realm, or in two sibling sub-realms.

**Dependency inheritance:** A sub-realm inherits its parent's dependencies (RLM-014). It MAY declare additional dependencies of its own, but none its parent declares, at any version (RLM-027, RM032). The parent's entry wins over such a repeat when the tree is resolved or linted from the parent: in the effective list, the linked-standards checks and the choice of schemas. RM014–RM016 still check the repeated entry itself. A sub-realm resolved or linted on its own is judged as written, as its parent's dependencies aren't fetched there. `realm-resolve` resolves this effective list for each sub-realm — inherited entries reuse the parent's resolution, own entries are resolved relative to the sub-realm directory — checks sub-realm EUIDs against the effective dependency set (RR011), and checks each own dependency's EUIDs against the dependencies already in that set (RR005).

### 2.9 Configuration

The **Configuration** is the consumer-side complement to a Realm. Where a Realm defines rules, the Configuration declares which rules a project subscribes to and how they are enforced.

A Configuration is the `.strspc/` directory of a project (SPCFG-001), with its `config.yaml` (SPCFG-002) and an optional local cache (SPCFG-003).

A project may have both a Configuration (consuming rules) and a local Realm (authoring rules). They are complementary — the Configuration MAY reference a local Realm as a rule source (SPCFG-005).

**Severity principle:** Severity belongs to the consumer, not the rule (SPCFG-008). A rule defines what must be true; how critical a violation is depends on the consuming project's context.

#### Rule Sources

The Configuration lists its rule sources (SPCFG-004), each one in the `rules` array of `config.yaml` (SPCFGSRC-001) with:

| Field | Type | Description |
|-------|------|-------------|
| `source` | string | Where rules are fetched from (remote URL or local path). A local path must name a local directory: a Windows network share or device path (`\\host\share`, `\\?\…`, `\\.\…`) is refused when the resolver is built. |
| `scope` | string | Applicability: `global` (all files) or `local` (source's own directory tree). |

Source formats include remote references (`github://SteerSpec/strspc-rules@v1/rules/core`) and local Realm directories (`./rules/`).

#### Evaluator

The optional `evaluator` object (SPCFG-006) declares:

| Field | Type | Description |
|-------|------|-------------|
| `provider` | string or null | The AI provider, or `static-only` or null for no evaluator (SPCFG-014). Required. Implemented: `claude` (key in `ANTHROPIC_API_KEY`), and, experimental, `openai` (`OPENAI_API_KEY`), `openrouter` (`OPENROUTER_API_KEY`) and `ollama` (a local Ollama server, no key). The strings `static` and `null` are unknown providers. |
| `endpoint` | string or null | Custom endpoint URL, or `null` for provider default (`http://localhost:11434` for `ollama`). It must be https, or http to a loopback host. Optional. |
| `model` | string | Model identifier passed to the provider (default `claude-haiku-5-5` for `claude`, `gpt-6-luna` for `openai`). `openrouter` (in its `vendor/model` form) and `ollama` (as `ollama list` names it) have no default and require it. Optional for the others. |
| `effort` | string | Reasoning effort hint: `low`, `medium`, `high`, `xhigh` or `max`. Optional; `claude` defaults to `medium`; `openai` and `openrouter` send none, leaving it to the model; for `ollama` any effort turns a thinking model's thinking on, which is off without one, and is refused for a model that does not think. |
| `triage` | object | A cheap evaluator in front of the provider (SPCFGTRIAGE, Draft); §8.3. Optional; left out, every rule goes to the provider. |

The `triage` object declares:

| Field | Type | Description |
|-------|------|-------------|
| `provider` | string | The triage evaluator. Required. Only `jev` (TypeSafe's Jev, key in `JEV_API_KEY`, else `TYPESAFE_API_KEY`) is known. |
| `model` | string | A versioned model (default `jev-1.14.0`); an alias such as `jev-latest` is refused, so verdicts cannot change under the same cache key. Optional. |
| `threshold` | number | The probability of violation under which triage clears a rule, in [0, 1) (default 0.05). Core's schema allows 1; strspc-manager refuses it, as it would clear almost every rule. `0` clears nothing and leaves triage the hints only. Optional. |

Triage with a static-only `provider` is refused: there is no evaluator to put it in front of.

#### Cache

The `cache` object MAY declare a `ttl` property (time-to-live string) controlling how long resolved rules and evaluation results are kept locally.

#### Evaluation States

The Configuration MAY declare which rule lifecycle states are sent to the evaluator. The `evaluate_on` array contains state codes; an absent `evaluate_on` is `[D, P, I]` (Draft, Published, Implemented; SPCFG-012), while an empty one evaluates nothing. Rules in other states are not evaluated. The state codes match a rule's enforced state (SPCFG-010, §2): a Published override of an Implemented rule is evaluated as Implemented.

#### Fail Conditions

The optional `fail_on` array (SPCFG-007) contains state codes (`D`, `A`, `P`, `I`, `R`, `T`) — when a rule in one of these states is violated, enforcement fails. Violations of evaluated rules whose state is not listed in `fail_on` are reported as warnings. Each state of `fail_on` MUST be a state of `evaluate_on` (SPCFG-013, Draft): a violation is found only by evaluating the rule, so a state left out could never fail a run. `ruleeval.New` refuses such a configuration, after applying the default `evaluate_on`, also in static-only mode. SPCFGFAIL-004 ties a non-empty `fail_on` to an evaluator, as SPCFG-014 defines it (`providers.HasEvaluator`). The reader of the configuration applies it, not `ruleeval.New`, since a run may skip AI evaluation on request (strspc-CLI's `--static-only`) while the configuration it reads has an evaluator. As for `evaluate_on`, the codes match the enforced state (SPCFG-010), so a Published override of an Implemented rule fails where its Implemented target would.

**Schema:** The `config.v1.schema.json` schema validates this configuration format. Unlike hand-maintained axioms (`bootstrap.schema.json`, `realm.v1.schema.json`), the config schema is **generated** from SPCFG entity rules by `tools/build-schema.py`. This follows the same self-referential pattern as `entity.v1.schema.json` — the rules define the schema that validates the artifact.

---

## 3. Rule Lifecycle

### 3.1 States

| Code | Name | Description |
|------|------|-------------|
| `D` | Draft | Initial state. The only state in which a rule's body can be edited. |
| `A` | Abandoned | Terminal state for rules that never left Draft. |
| `P` | Published | Validated and approved, but not yet enforced. |
| `I` | Implemented | In force. The rule is actively enforced. |
| `R` | Retired | Reached from Implemented, and due to be removed (RULST-010, RULST-021). It replaces nothing it overrides (RUL-025), and override checks leave it out (RUL-035, RUL-037). Whether a run evaluates it or fails on it is up to the consumer's `evaluate_on` and `fail_on` (SPCFG-008). |
| `T` | Terminated | No longer in force. Terminal state. |

### 3.2 State Machine

```
D (Draft) ──────→ P (Published) ──→ I (Implemented) ──→ R (Retired) ──→ T (Terminated)
   │                  │                                                 ↑
   │                  └──── superseded by a Published rule (RULST-012) ─┘
   └─────────────→ A (Abandoned)
```

Transitions are forward-only. No backward transitions. Each state is applied at most once to a given rule. No state may be skipped, with one exception: a Published rule MAY go to Terminated in or after the change in which a rule that supersedes it enters Published (RULST-012). The superseding rule must be of the same entity (RUL-012) and Published or later; a Draft successor may still change or be abandoned, so it does not count. A Published rule was never in force, so it skips Retired, which follows Implemented. A Retired rule is due to be removed (RULST-010, and RULST-021, which supersedes it). A Retired override replaces nothing (RUL-025), and RL017, RL057, RR015, RR016, RR027 to RR029 and RR031 leave it out (RUL-026, RUL-035, RUL-037). What a run evaluates or fails on stays with the consumer configuration (SPCFG-008), so `fail_on: [R]` still fails a run on a violated Retired rule that `evaluate_on` sends. `rule-diff` checks the condition (RD003) and `entityops.TerminateRule` applies the move, or `entityops.PromoteRuleWith` with `TerminateSuperseded` in the change that promotes the successor (§2.8). In a Standard Realm, whose rules never become Implemented (STDRLM-010), a Published rule MAY go to Terminated with no successor, as it could not end otherwise: `entityops.TerminateRuleWith` takes the Realm's manifest (`TerminateOptions`) and allows it there, and `rule-diff` allows it under `WithStandardRealm`, which `CompareDir` sets for a file that is a Standard Realm's for every source root, in head and, when it existed, in base. A file that is one for some roots only keeps the condition.

### 3.3 Supersession

When an Implemented rule needs to change, the author creates a new rule with a `supersedes` field pointing to the original. The new rule enters Draft and follows the normal lifecycle. When the new rule reaches Implemented, the superseded rule transitions to Retired.

When the superseded rule is still Published, a Published text being fixed before it was ever in force, it goes straight to Terminated (§3.2, RULST-012), or to Implemented, in the change in which the new rule enters Published: a superseded rule can't stay Published (RULST-014, RL056). `entityops.PromoteRuleWith` with `TerminateSuperseded` makes both moves at once. The new rule is superseding only once it is Published (RUL-032), so a Draft successor leaves the old rule Published.

The PR validator enforces consistency: if a rule declares `supersedes` and reaches `I`, the superseded rule must be in `R` or `T` by then, or move there in the same PR or a subsequent linked PR (RD006). So the new rule can't reach `I` while the rule it supersedes is still Published.

### 3.4 Revision Semantics

- **Revision** is a simple integer starting at `0`.
- An edit to the body, `overrides`, `supersedes`, `clause` or `profiles` increments it by exactly `+1`, once per change however many of them it edits (RD001, RUL-027): an `override_ack` note names the revision it acknowledges (RUL-022).
- It moves only with one of these edits, and never by more than `+1` (RD021, RUL-027).
- Revisions only change while the rule is in Draft state (since non-Draft rules are immutable); an edit to the body, `overrides`, `supersedes`, `clause` or `profiles` and the change in which the rule leaves Draft are separate changes (RD001, RD024, RD026, RD027; RUL-031).
- State transitions do not increment the revision — they change the `state` field only.
- Nothing else moves it: a `standard` note leaves it unchanged (NTE-018).
- Notes carry their own revision counter with the same semantics, independent of the rule's (§2.5).

---

## 4. Rule Identifier Format

The displayed form of a rule identifier (e.g., `[ENT-001.0/D]`) is governed by the `RLIFRMT` entity in the Core Rule Set. This entity defines:

- The bracket pair: `()`, `{}`, or `[]` (default: `[]`). Manifest field `brackets`: `"(,)"`, `"{,}"` or `"[,]"`.
- The position of the Entity Unique Identifier (opening or closing, default: opening). Field `euid_position`: `"opening"` or `"closing"`.
- The position of the Rule Set Unique Number (opposing the EUID).
- The split character between EUID and number: `-` or `_` (default: `-`). Field `id_splitter`.
- The revision splitter: `.` or `#` (default: `.`). Field `revision_splitter`.
- The state splitter: `/`, `\`, or `|` (default: `/`). Field `state_splitter`.

The JSON stores `id`, `revision`, and `state` as separate fields. The rendered identifier is assembled by the rendering layer according to `RLIFRMT` rules. Different Realms may define different formatting without changing the underlying data: the format affects only the rendered identifier, never the stored `<EUID>-<NNN>` form that entity files, note references and cross-realm references carry (RLIFRMT-008). For example, `{"brackets": "{,}", "euid_position": "closing", "revision_splitter": "#"}` renders rule `ENT-001` at revision 2 in state `I` as `{001-ENT#2/I}`.

`render.NewRuleIDFormatter` builds the formatter from a Realm's `rule_identifier_format`, and `render.WithRuleIDFormatter` passes it to the renderer. The caller resolves the Realm: for an entity of a sub-realm, it passes the parent Realm's format.

---

## 5. File Structure

### 5.1 Repository Layout

```
rules/core/
├── ENT.json              ← Entity + Entity Unique Identifier (nested)
├── KWRD.json             ← Key Word definitions (RFC-2119 derived)
├── NTE.json              ← Note entity
├── RLIFRMT.json          ← Rule Identifier Format
├── RLM.json              ← Realm entity + Realm Manifest (nested)
├── RST.json              ← Rule Set + Rule Set Version + Rule Set Hash (nested)
├── RUL.json              ← Rule + Rule State (nested)
├── SPCFG.json            ← Configuration entity + sub-entities (nested)
├── realm.json            ← Realm manifest (dev.steerspec.core)
└── _schema/
    ├── bootstrap.schema.json     ← Minimal schema for CI validation (hand-maintained axiom)
    ├── config.v1.schema.json     ← Config schema (generated from SPCFG rules)
    ├── entity.v1.schema.json     ← Full entity schema (generated from entity rules)
    └── realm.v1.schema.json      ← Realm manifest schema (hand-maintained axiom)
```

Each `.json` file is one top-level entity with its sub-entities nested. The `_schema/` directory holds the JSON Schemas — which are themselves governed by the Core rules (self-recursive validation). The `realm.json` file is the Realm manifest for the core namespace (`dev.steerspec.core`), not an entity file. The only other file skipped for its content is a published `index.json`: one with a `realm` key, `rules` that each name a `file`, and no entity content (`entity`, `rule_set`, `sub_entities`, or a rule's `id`, `state` or `body`). The name is reserved: any other `index.json` is an Error. Any other file with a `realm` key is reported where entity files are read (RL001, RSV003, RR002). With entity content it doesn't parse either, so it is RD000 as the head of a comparison. As the base, or in history, it is still decoded, so that it can be repaired.

**Links.** No reader follows a link below the root of a Realm tree. A link or special file whose name ends in `.json`, in any case, stands where an entity file or manifest would be read, so it is an Error: RD000 in `rule-diff`, in head and in base whether the change keeps, deletes, replaces or renames it (what it held can't be compared); RL000 or RM codes in the linters (RM001, RM003, RM008, RM009); RSV002 or RR002/RR007 in resolution. Any other link, to a file or a directory, holds nothing a reader follows and is left alone. A sub-realm directory, a local dependency source or a manifest reached through a linked directory is an Error. A JSON file name in another case, such as `x.JSON` or `realm.JSON`, is an Error, as a case-insensitive file system would open it. The path naming a tree's root is resolved, links included, and must name a local directory (no network share or device path); on Windows a link anywhere in that path is an Error instead, as following it could reach a network share. A `github://` fetch fails on a link or special file named `*.json` and skips other links (§6.4).

### 5.2 Entity File Structure

```json
{
  "$schema": "https://steerspec.dev/schemas/entity/v1.json",
  "entity": {
    "id": "<EUID>",
    "title": "<human-readable name>",
    "description": "<short description>"
  },
  "rule_set": {
    "version": "<semver>",
    "timestamp": "<UTC ISO timestamp>",
    "hash": "<blake3:hex or null>"
  },
  "rules": [
    {
      "id": "<EUID>-<NNN>",
      "revision": 0,
      "state": "D",
      "body": "<single-phrase rule statement>",
      "added_by": "github:<login>",
      "added_at": "<ISO date>",
      "supersedes": null
    }
  ],
  "sub_entities": [
    {
      "$schema": "https://steerspec.dev/schemas/entity/v1.json",
      "entity": {
        "id": "<SUB_EUID>",
        "title": "<name>",
        "parent": "<EUID>"
      },
      "rule_set": { "..." : "..." },
      "rules": [ "..." ],
      "sub_entities": [],
      "notes": []
    }
  ],
  "notes": [
    {
      "id": "<rule_id>/<NN>",
      "rule_ref": "<rule_id>",
      "type": "<note_type>",
      "content": "<note body>",
      "added_by": "github:<login>",
      "added_at": "<ISO date>",
      "revision": 0
    }
  ]
}
```

---

## 6. Tooling Architecture

### 6.1 Conceptual Layers

| Layer | Concern | Consumers |
|-------|---------|-----------|
| **Rule Schema** | What a valid entity file looks like. JSON Schema. | Linter, PR validator, CLI, AI evaluator. |
| **Rule Lifecycle** | Which state transitions are legal, revision semantics, supersession logic. | PR validator, CLI. |
| **Rule Evaluation** | Does a code change comply with applicable rules? | Pre-commit hook, CI action, IDE plugin. |

### 6.2 Module Breakdown

| Module | Stateful? | Description |
|--------|-----------|-------------|
| `rule-schema` | No | The JSON Schema definition. Consumed by all other modules. |
| `rule-lint` | No | Stateless validator. Takes a single entity file, validates against schema + business rules. Accepts Realm context for cross-entity EUID checks. |
| `rule-diff` | Yes | Stateful validator. Compares before/after of an entity file. Enforces lifecycle, versioning, immutability. |
| `rule-history` | No | Derives the change history of an entity file from its successive versions: for each commit the caller passes the file before and after it, and gets back each rule's changes (added, body changed, metadata changed, promoted, retired, terminated, abandoned, any other state change, superseded, removed) with the rule set version, revision, commit and pull request. Reads no version-control system itself and stores nothing in the entity file. |
| `rule-render` | No | Generates markdown (or other formats) from entity JSON. The display layer. |
| `realm-resolve` | Yes (cache) | Resolves Realm dependencies (local or `github://`) and cross-realm references. Validates EUID uniqueness across dependent Realms. Every file it parses is read through one reader, `WithReadFile` (see below). |
| `realm-lint` | No | Validates `realm.json` manifests against `realm.v1.schema.json`. Checks structural compliance with RLM rules. |
| `rule-resolve` | Yes (cache) | Fetches the rule sources declared in a Configuration (local directories or `github://` references), verifies entity hashes, and detects EUID collisions across sources. Every file it parses is read through one reader, `WithReadFile` (see below). |
| `remote` | Yes (cache) | Downloads `github://` references into the local cache, and reports what it holds without the network. Shared by `rule-resolve` and `realm-resolve`. |
| `rule-refs` | Yes (in memory) | Finds rule identifiers cited in text, such as prompts and READMEs, and judges each one against a set of known rules. Also reports text that copies a rule's body, and, for a coverage set, the rules that none of its texts cites. Takes the text from its caller. |

**Reading files.** `realm-resolve` and `rule-resolve` take a reader, `WithReadFile(func(path string) ([]byte, error))`, and parse exactly the bytes it returns for each file they would read, so a caller that validates each file in it and returns what it validated knows nothing else is resolved. For `realm-resolve` that is every entity file and `realm.json` it parses: of the Realm's tree, of its dependencies and of theirs loaded on demand for inheritance chains and qualified references in notes and bodies, `extends` targets included, sub-realm and parent manifests, and the manifests read for a Realm's kind; the root manifest is the one the caller passes to `Resolve`. For `rule-resolve` it is every entity file of each source and the manifests read for the kind of its Realm. Files of a `github://` source are read through it too, from the directory the fetcher extracted them to; the fetcher's download, extraction and `latest.json` are not. Directories are still listed and checked on disk, so the reader supplies content, not layout. It gets the path the resolver opens: `rule-resolve` gives an absolute one; `realm-resolve` gives the entity files below the directory passed to `Resolve`, outside its sub-realms, joined to that directory as given, so relative when it is, and every other file an absolute one, so a caller that keys on paths normalises them with `filepath.Abs`. It may be asked for one path more than once, a manifest especially. An error from it is treated as a read error from disk would be: reported where one is (RR002, RR008, RSV002), and silent where one is, which leaves out what the file would have given: an `extends` target in a dependency first loaded for it, the manifest of a dependency's sub-realm, a parent manifest, and a manifest read for a Realm's kind, which then counts as a code Realm's. Nil bytes with no error are read as an empty file: a parse error (RR002, RSV003), not a read error. A caller that must fail on every refusal records them in its reader. Without one, the resolvers read with `entity.ReadFile`, which refuses links (§5.1); a reader that wraps it keeps that refusal.

### 6.3 Diagnostic Codes

Every diagnostic code a module emits is listed below (MOD-006). The test `src/result/codes_doc_test.go`
scans the module sources and fails when a code is missing from these tables, or listed here but no longer
emitted. Severities are those assigned at emission: `rule-lint`, `rule-diff`, `realm-lint` and `rule-refs` promote
every Warning to Error when run with `WithStrict`.

Each module emits codes only from the prefix named in its heading (MOD-008), and a code that has shipped is
never reused or renumbered (MOD-003). The registry `src/result/testdata/reserved_codes.txt` lists every
shipped code as `active` or `retired` with a stable meaning slug; `src/result/codes_lifecycle_test.go`
enforces both rules against it and compares the registry with the one shipped by the latest release tag, so
a shipped line can neither be deleted nor change meaning. A retired check keeps its row below, marked
retired, and its code is never emitted again.

`result.Codes()` and `result.LookupCode()` in `src/result/codes.go` export every code below to consumers, with
a short title and a fix (MOD-009). `docs/diagnostic-codes.json` is the same data for consumers without a Go
toolchain; regenerate it with `go test ./src/result -run TestCodesJSONIsCurrent -update`. `Severity` and
`Summary` repeat the cells below word for word, and `src/result/codes_doc_test.go` fails when the registry
differs from these tables, from `reserved_codes.txt`, or from the JSON file.

The test-only package `src/qa` implements MOD-010. It runs a clean Realm and a set of deliberately broken ones
through every module and compares the exact diagnostics with each scenario's `expected.json`; what no file can
provoke, such as a cancelled context or a failed provider, is a table of Go cases. `TestEveryCodeIsCovered` fails when a code in `result.Codes()` has no scenario, no Go case and no
exception with a stated reason, so a new code needs a scenario in the change that adds it.
`src/qa/testdata/README.md` says how to add one.

#### `rule-lint` (RL)

RL031, RL033–RL041, RL045 and RL047 need the Realm's manifest, so they run in `LintRealm`, or in `realm-lint` when it is given a rule linter, and not on a file or directory linted without one. RL033–RL041, RL045 and RL047 judge each Realm of the tree by the `kind` its own manifest declares: a sub-realm without one is a code Realm (RLMMNFST-009). A live rule of a Standard Realm is one that is not Abandoned, Retired or Terminated, and is not a Draft rule that supersedes another (STDRLM-014).

| Code | Severity | When it fires |
|------|----------|---------------|
| RL000 | Error | The entity file is nil, or a file or directory cannot be read while scanning. |
| RL001 | Error | The file is not valid JSON or does not parse into the entity structure. |
| RL002 | Info / Error | Info if no schema fetcher is set; Error if the schema fails to load or validation fails. |
| RL003 | Error | The EUID is not 3–18 upper-case letters A to Z and digits (ENTUQID-001, ENTUQID-004). |
| RL004 | Error | A rule ID is not `<EUID>-<NNN>`, or its prefix differs from the entity ID. |
| RL005 | Error | Rule numbers are duplicated or not sequential from 001. |
| RL006 | Error | A rule state is outside `D`, `A`, `P`, `I`, `R`, `T`. |
| RL007 | Error | A sub-entity `parent` differs from the containing entity ID. |
| RL008 | Error | A note `rule_ref` names a rule that does not exist in the same entity. |
| RL009 | Error | A note ID is not `<rule_id>/<NN>`, or its prefix differs from `rule_ref`. |
| RL010 | Error | A note type is outside the closed enum. |
| RL011 | Error | A `rule_set.hash`, of the file's Entity or of a contained Entity at any depth, is malformed, cannot be computed, or differs from the Blake3 hash of that Entity's JSON. |
| RL012 | Warning | A rule's `supersedes` names a rule ID not found in the scanned files. |
| RL013 | Error | `rule_set.version` is not valid semver. |
| RL014 | Warning | A `supersedes`/`extends`/`related` note references an unqualified rule ID that was not found. |
| RL015 | Error | Note numbers under a rule are duplicated or not sequential from 01. |
| RL016 | Warning | An `inherits` target is not an entity in the scanned files, or an `overrides` target not a rule in them, where the target is bare or qualified with a Realm of those files. |
| RL017 | Error | Two rules of one entity that are not `A`, `R` or `T` override the same target, and neither supersedes the other, directly or through other rules (RUL-035). A superseded rule still counts. A target qualified with a Realm of the tree is read as the bare ID, as realm-resolve reads it. |
| RL018 | Error | An `inherits` chain followed through the scanned files (or, for a single file, through its own entities), reading a target qualified with a Realm of those files as its bare EUID, is cyclic or longer than three hops. |
| RL019 | Warning | The body of a `D`, `P` or `I` rule references an unqualified rule ID that was not found. Text in backticks is ignored. |
| RL020 | Warning | The body of a `D`, `P` or `I` rule, or an `extends`/`related` note on one, references an unqualified rule ID in state `A`. Text in backticks is ignored in bodies. |
| RL021 | Warning | A `D` rule's body has no key word from KWRD-002 to KWRD-006, or `DEFINES`. Text in backticks and rule IDs are ignored. Not checked in a Standard Realm, whose bodies are the standard's wording and may hold no key word (a Draft rule in strspc-rules#186). |
| RL022 | Warning | A `D` rule's body has more than one sentence (RUL-004). Text in backticks is ignored, and so is the full stop of an abbreviation such as `e.g.`, `e. g.`, `eg.`, `etc.` or `vs.`. |
| RL023 | Error | An entity declares a `visibility` other than `private`, `protected` or `public` (ENT-011). |
| RL024 | Error | A sub-entity declares a `visibility` wider than the effective visibility of the entity containing it (ENT-018). |
| RL025 | Error | A rule's `supersedes` names a rule of another entity (RUL-012). |
| RL026 | Warning | A `D` rule's body, or a note on one of a type other than `example`, `counter_example` and `structured`, holds `such as`, `e.g.`, `for example` or `cf.` (NTE-020). Text in backticks is ignored. Not checked in a Standard Realm, whose bodies keep the standard's examples (a Draft rule in strspc-rules#186). |
| RL027 | Info | A `D` rule's body has more than one key word, so it may hold two statements (RUL-004). Text in backticks and rule IDs are ignored. |
| RL028 | Error | An entry of `entity.standards` has a bad `id`, an unknown `relation`, a `url` that is not http or https, a `profile` without a `realm`, or the relation `implements` with neither a `version` nor a `realm`, or repeats an `id` (STDREF-002 to STDREF-004, STDREF-008, STDREF-019, STDREF-032). An `implements` reference with a `realm` and no `version` is left to RM027 (STDREF-018). |
| RL029 | Error | The content of a `standard` note is not `<id>:<clause>`, where the clause is printable with no space around it (NTE-014). |
| RL030 | Error | A rule holds two `standard` notes with the same content (NTE-015). |
| RL031 | Error | The `<id>` of a `standard` note matches no reference declared by the entity, an entity containing it, its Realm or that Realm's parent (NTE-016). |
| RL032 | Error | The `added_by` of a rule or note is not a contributor identifier `<idp>:<subject>` with an identity provider that core lists (CTRB-003, CTRB-001, CTRB-002). An `@handle` or an email address is an Error. |
| RL033 | Error | A live rule of a Standard Realm has no `clause` (STDRLM-005). |
| RL034 | Error | A rule of a Realm that is not a Standard Realm has a `clause` or `profiles` and is not Abandoned, Retired or Terminated (RUL-017). |
| RL035 | Error | An entry of a rule's `profiles` is not in the `profiles` of its Standard Realm's manifest (STDRLM-008). |
| RL036 | Error | Live rules of a Standard Realm that carry the same `clause` declare different `profiles`, compared as sets (STDRLM-009). The set most of the clause's rules declare is the clause's, the first one found on a tie, and each rule that declares another is reported. |
| RL037 | Error | A rule of a Standard Realm is Implemented (STDRLM-010). |
| RL038 | Error | A rule of a Standard Realm that supersedes another and is not Abandoned has a `clause` other than that rule's (STDRLM-012). |
| RL039 | Error | More than one rule that is not Abandoned supersedes the same rule of a Standard Realm (STDRLM-016). |
| RL040 | Error | A Draft rule of a Standard Realm supersedes a rule that is not Published (STDRLM-017). Whether the target was Published when a fix that is now past Draft left Draft is not checked here. |
| RL041 | Error | A rule of a Standard Realm that supersedes another is past Draft and not Abandoned, while the rule it supersedes is not Terminated (STDRLM-013). |
| RL042 | Error | The content of a `structured` note is not `<format>:<payload>` with neither part blank (NTE-037). |
| RL043 | Error | A rule holds more than one `structured` note (NTE-040). |
| RL044 | Error | An `override_ack` note is on a rule that declares no `overrides` (NTE-043). |
| RL045 | Error | A live rule of a Standard Realm whose manifest declares `profiles` declares no `profiles` (STDRLM-018). |
| RL046 | Error | The body of a Published or Implemented rule cites, in the stored form `<EUID>-<NNN>`, a Draft rule of its Realm tree (RULST-013). Text in backticks, the rule's own ID and citations qualified with a Realm outside the tree, such as a dependency, are ignored. Qualified citations resolve only in `LintRealm`, which knows the tree. |
| RL047 | Error | A rule of a Standard Realm that is not Abandoned, Retired or Terminated declares `overrides` (STDRLM-022), whatever Rule it names, a Rule of another Standard Realm included. A Draft fix that supersedes a live rule is not exempt. |
| RL048 | Info | A note on a Published or Implemented rule cites, in the stored form `<EUID>-<NNN>`, a Draft rule of its Realm tree (NTE-045). Text in backticks counts (RUL-029); citations qualified with a Realm outside the tree, such as a dependency, are ignored. Qualified citations resolve only in `LintRealm`, which knows the tree. Info while NTE-045 is Draft in the pinned core, also under `--strict`. |
| RL049 | Error | The `rule_set.hash` of the file's Entity, or of a contained Entity at any depth, is missing or null; it must be the Rule Set Hash of its Entity (RSTHSH-007). |
| RL050 | Error | A number in the Entity file is written with a sign, a fraction or an exponent, such as `-0` or `-1`; a number must be decimal digits only (RSTHSH-008). In a field typed as an integer, a fraction or an exponent (`10.0`, `1e1`) fails the parse instead (RL001). |
| RL051 | Error | An Implemented rule is superseded, named in `supersedes` by a Published, Implemented, Retired or Terminated rule (RUL-032), but none of its successors, the rules that name it in `supersedes` directly or through other rules that are not Abandoned, is Draft or Published (RULST-015). |
| RL052 | Error | A rule holds two or more notes of type `applies_to`; a rule holds at most one (NTE-047). |
| RL053 | Error | The `rule_set.timestamp` of the file's Entity, or of a contained Entity at any depth, is not a valid UTC time written as `YYYY-MM-DDThh:mm:ssZ` (RSTVRS-006), such as one with an offset, a fraction of a second or text after the seconds. |
| RL054 | Error | A rule's `supersedes`, whatever the rule's state, names a Draft or Abandoned rule of its entity (RUL-033). A rule naming itself is RL055. |
| RL055 | Error | A rule, whatever its state, supersedes itself: following `supersedes` from it, directly or through other rules of its entity, leads back to it (RUL-034). A rule that only leads into such a loop is not reported. |
| RL056 | Error | A Published rule is superseded (RULST-014): a Published, Implemented, Retired or Terminated rule names it in `supersedes` (RUL-032). A Published rule named only by a Draft or Abandoned rule is not superseded. |
| RL057 | Error | A rule that is not `A`, `R` or `T` overrides a rule of the scanned files that itself declares `overrides`, whatever its state (RUL-026). The target is looked up bare or qualified with a Realm of the scanned files, as RL016 does; one in a dependency is left to `realm-resolve` (RR029). |

#### `rule-diff` (RD)

| Code | Severity | When it fires |
|------|----------|---------------|
| RD000 | Error | The base or head entity file is nil, cannot be read, or cannot be parsed, or a Realm comparison cannot read a directory or manifest it compares. |
| RD001 | Error | A Draft rule's body, `overrides`, `supersedes`, `clause` or `profiles` was edited without incrementing the revision by exactly 1, however many of them changed (RUL-027), or its body or `overrides` changed in the change in which it leaves Draft (RUL-031). An `override_ack` note names the revision it acknowledges (RUL-022), so the target can't change under it. |
| RD002 | Error | The body of a rule that has left Draft was edited. |
| RD003 | Error | A state transition is not allowed by the state machine (§3.2), or a Published rule went to `T` while no rule that supersedes it is Published or later (RULST-012), outside a Standard Realm (§3.2). |
| RD004 | Error | A new rule has revision ≠ 0 or state ≠ `D`, or new rule numbers are not consecutive. |
| RD005 | Error | A rule, sub-entity or entity file present in the base version was deleted. A file with a top-level `realm` key and no entity content holds no rules, so deleting it is not RD005. |
| RD006 | Warning | A superseding rule reached `I` but the superseded rule is missing or in neither state `R` nor `T` (RULST-012 lets a superseded Published rule go to `T`). |
| RD007 | Error | `rule_set.version` is not valid semver or not strictly higher than the base version (RSTVRS-005). Checked for the file's Entity whenever the file changed, and for each contained Entity, matched by its path of IDs, whose Rule Set Hash changed, with RD009 for its timestamp: the hash covers the Entities it contains, so an edit raises each Entity above it too. |
| RD008 | Error | A `rule_set.hash` in the head file, of its Entity or of a contained Entity at any depth, cannot be computed or differs from the Blake3 hash of that Entity's JSON. |
| RD009 | Error | `rule_set.timestamp` is unchanged from the base version, or `rule_set.version` rises and the timestamp is not a later time than the base's, compared as instants (RSTVRS-007). When either timestamp is not an RFC 3339 time, only the change is checked. |
| RD010 | Error | A new rule reuses a rule number present in the base version. |
| RD011 | Error | A new rule or new note has an empty `added_by`. |
| RD012 | Error | An append-only note (`changelog`, `supersedes`, `extends`, `related`, `override_ack`) was removed or retyped. |
| RD013 | Error | A note's content or type changed without its revision incrementing by exactly 1, or its revision changed without a content or type change. |
| RD014 | Error | A note that is not append-only and is present in the base version was removed. |
| RD015 | Error | A new note has revision ≠ 0. |
| RD016 | Error | The content of an append-only note changed. |
| RD017 | Error | `inherits` changed on an entity whose base version has a rule beyond Draft, or was removed on one whose base version has a Published or Implemented rule. |
| RD018 | Error | `overrides` was added, removed or retargeted on a rule that has left Draft. |
| RD019 | Error | Retired. A new rule or new note had an `added_by` that was not a contributor identifier (`github:<login>`), an email address or an `@handle`. RL032 reports the format now; RD011 still reports a missing `added_by`. |
| RD020 | Info / Error | `visibility` changed. Info for a new or changed value, naming the `realm.version` bump a narrowing or widening needs unless the absent value came from an inherited entity; Error when the key is removed. Also Info when `inherits` is added, changed or removed on an entity that declares no `visibility`, whose visibility follows the inherited entity (ENT-011). |
| RD021 | Error | A rule's `revision` changed with no edit to it: an edit is a change to the body, or one to the `overrides`, `supersedes`, `clause` or `profiles` of a Draft rule, by one revision (RUL-027). A note never moves it (NTE-018). |
| RD022 | Error | A note changed to or from type `standard` other than through `reference`, or a withdrawal to `reference` changed its content (NTE-017, NTE-019). |
| RD023 | Error | The Realm declares `contributors` and the `added_by` of a new rule, new note or new Realm Note names none of them (CTRB-005). A sub-realm uses its parent's list (CTRB-006). A value that is not a contributor identifier is left to RL032 or RM030. For Realm Notes, `CompareRealms` takes the lists from base only, and `CompareDir` does the same for entity files, by realm ID: the ID base declares at the manifest's path, or head's for a new manifest; a sub-realm is one its parent lists in base, or a Realm base doesn't hold, which takes the list of its nearest ancestor base holds, however many new Realms lie between; a Realm that declares none, or whose base manifest doesn't parse, uses the `WithContributors` list; when the change sets another ID, the author must be listed for both Realms. |
| RD024 | Error | `supersedes` was added, removed or retargeted on a rule that has left Draft (RUL-007) or in the change in which it leaves Draft (RUL-031). |
| RD025 | Error | A `structured` note was added, changed or retyped on a rule that has left Draft (NTE-041). |
| RD026 | Error | `clause` was added, removed or changed on a rule that has left Draft (RUL-007) or in the change in which it leaves Draft (RUL-031), whatever the kind of its Realm. |
| RD027 | Error | `profiles` was added, removed, reordered or changed on a rule that has left Draft (RUL-007) or in the change in which it leaves Draft (RUL-031), whatever the kind of its Realm. |
| RD028 | Error | A Realm's `kind` changed, or a change to the manifests moved an existing file between a code Realm and a Standard Realm for a source rooted at or above it within the compared tree, or a manifest elsewhere in the tree declares an existing Realm's ID with another kind. A Standard Realm's rules aren't evaluated (STDRLM-011). |
| RD029 | Error | A Realm Note's `ref` changed, its type changed other than by withdrawing an exclusion to `reference` with its content unchanged, or a new `reference` has a `ref` (NTE-035). |
| RD030 | Error | A Draft rule of a Standard Realm came to supersede a rule that is not Published after the change, or a rule left Draft superseding one that was not Published before it (STDRLM-017). |
| RD031 | Error | A dependency's `source` changed other than by the ref of a `github://` source to a release tag `vX.Y.Z` no lower than the version a bounding ref names: another repository, path or local directory would fetch another tree under the same realm ID, a commit or branch may come from a fork GitHub serves through the repository, and an older release may hold weaker rules. The bounding refs are the same manifest's base refs for the dependency when one names a version, else those of the whole base tree; any ref holding a digit that is not a commit hash (7 to 40 hex digits, or 64) bounds the move by the version it names, or else by the highest version in it (`release-1.2` by 1.2.0), one too large to parse bounding every move, while a ref with no digit, such as a branch or `latest`, bounds none. A source the same manifest declared in base passes unchanged. |
| RD032 | Error | A rule that declares `overrides` moved from Draft to Published without an `override_ack` note whose content is its current revision (RUL-022). |
| RD033 | Error | An `override_ack` note present in the base changed in a field other than its type: `content`, `rule_ref`, `added_by`, `added_at` or `revision` (NTE-044). Removing or retyping one is RD012. |
| RD034 | Info | A note, Realm Note or rule body that the change left as it was cites, in the stored form `<EUID>-<NNN>`, a rule of its Realm tree whose body changed, that a rule comes to supersede, or that became Retired or Terminated. A reading list for the reviewer, never an error, also under `--strict`. Abandoned, Retired and Terminated citers, and citations qualified with a Realm outside the tree, such as a dependency, are left out. `CompareRealms` only, with a base. |
| RD035 | Error | A `realm.json` declares a `realm.version` lower, by semver precedence, than it had: the version base declares at its path for that realm ID or, for a manifest moved or added, the highest version of the base manifests of that ID that head no longer holds at their path, or of all of them when there are none. The highest version head declares for a realm ID must also be no lower than the highest base declares, reported on the head manifest declaring it unless that manifest is reported already (RLMMNFST-019). A version that isn't semver is left to RM007 and RM002. |
| RD036 | Error | An `applies_to` note was added, changed or retyped to or from that type, or moved onto or off a rule, in or after the change in which the rule leaves Draft (NTE-048). Removing one is RD014. |
| RD037 | Error | The `added_by` of a rule, note or Realm Note present in the base changed from a contributor identifier to a value that is not another identifier of the same contributor (CTRB-011): the same GitHub login in another case, or one that an entry of the Realm's contributors holding the same `github_id` names, an entry with the old one's `github_id` naming the old (CTRB-008). Where the Realm declares no contributors, only a change of case passes. The contributors are those of the Realm that holds the file or manifest in base, its parent's for a sub-realm its parent lists there (CTRB-006), or, where no Realm holds it in base, the `WithAddedByContributors` list, else the `WithContributors` one; head's manifests and realm IDs don't change which list is read. `Compare` and `Diff` read the `WithAddedByContributors` list when given, else the `WithContributors` one. An old value that is not a contributor identifier changes only to one, as RL032 asks; an `override_ack` note is RD033's. |
| RD038 | Error | A note or Realm Note of a type other than `structured` holds more than 800 Unicode code points after a change that added it or changed its content or type (NTE-050). A long note the change leaves as it is, or only moves to another rule or reattributes, is not reported; one retyped with its content as it was is, a `standard` note withdrawn to `reference` included. |

RD023 runs only when the caller passes the Realm's contributors with `WithContributors`; `Compare` and `CompareNew` read no manifest. The list must be the one base holds, as `entity.RealmContributors` returns it for the base tree: a list read from head lets a change list its own author, or drop the list, and pass (CTRB-005). `CompareDir` chooses the lists itself, as described below: from base, by realm ID, for each side of the file, with the author in both when they differ.

RD028 to RD030, RD034 and RD035 need both versions of the whole tree, as an entity file needn't change for them: `CompareRealms` takes the two directories, manifests included, and also reports RD011, RD013, RD014, RD015, RD037 and RD038 on Realm Notes. `CompareDir` runs it, with a missing base as an empty one (a dangling link or an empty path isn't missing: RD000); a head that is missing or not a directory is RD000 in both. `CompareDir` compares the entity files of the whole tree, sub-realms and other directories included, outside `_schema` directories, matched by their path below the directories: a file moved to another directory is deleted (RD005) and new. RD023 checks the new rules and notes of each entity file against a list from each side: that of the file's Realm there, the nearest manifest at or above it, chosen from base as for that Realm's Realm Notes, or the `WithContributors` list when no Realm holds the file on that side. When the two lists differ, as when a change adds, removes or moves a manifest, the author must be in both. A caller that uses only `Compare` gets RD026 and RD027 and none of those. A file's kind is found as the evaluator finds it (§8.3), from each directory at or above the file, as a source may be rooted at any of them; it depends only on the manifests from that directory down, so it is looked up once at the tree's root and once below each directory holding a manifest on either side, each manifest read once per tree. The two directories are Realm trees, such as the `rules/` directory a source names; a repository root is one only when the whole repository is. Every JSON file below them outside `_schema` directories is compared and every `realm.json` read as a manifest, so test fixtures meant to be invalid are reported as any other file (RD000 for a manifest that doesn't parse). No path can be left out, as a file left out is a change nobody compares.

#### `realm-lint` (RM)

RM002, RM003, RM004, RM007, RM014–RM016, RM018, RM019, RM021–RM028, RM035, RM036 and RM037 fire for the parent manifest and for each sub-realm manifest. RM021–RM025 check only what the schema can't: RM002 already checks `kind`, the shape of `attribution` and `profiles`, the form of a Realm Note `id`, `type` and `ref`, and the form of `hash`. The one overlap is RM023, which also reports an exclusion whose `ref` is not `<id>:<clause>`, through the same check `entityops.AddRealmNote` makes.
RM015, RM016 and the manifest half of RM014 need a dependency fetcher, and are skipped without one. A sub-realm that pins no core Realm of its own is compared with its parent's.
RM026–RM029 check each Standard Reference with a `realm`, in the manifests of the Realm and its sub-realms and in their entities, and each `standard` note that resolves to one (NTE-016). The dependencies of the Realm tree are those its manifests declare: the Realm's, its sub-realms' and, for a sub-realm linted on its own, its parent's, which is not fetched. A reference of a sub-realm uses the first declaration of the dependency its `realm` names: its parent's (RLM-014), then its own, then another sub-realm's. So a sub-realm that repeats its parent's pin, which RLM-027 forbids (RM032), has its references judged against the parent's. A sub-realm linted on its own looks at its own declarations first, as its parent's dependencies aren't fetched. RM029 resolves a note's reference where it is declared, as `coverage.Links` does, so both read one clause list: a reference a manifest declares against that manifest's Realm, and one an entity declares against the entity's Realm. An entity of a sub-realm that maps a reference the root declares is judged against the root's pin, even when the sub-realm pins another transcription of the same Standard Realm. A reference the parent of a Realm linted on its own declares resolves in that Realm, as the parent is not fetched. Without a dependency fetcher only RM026's "names no dependency" and RM027's "no `version`" run. A dependency that can't be fetched, or fails either half of RM014 (RM016, RM014), gets only those two checks too, and so does one only the parent declares. RM026–RM029 fetch nothing: they use what the RM014–RM016 checks fetched for each declaration.
RM035 checks the `<clause>` of each `exclusion` Realm Note, in the manifests of the Realm and its sub-realms, against the whole clause list of the Standard Realm its Standard Reference names, not the list narrowed by `profile`, matched exactly (STDREF-031). The reference is the manifest's own (NTE-034), so its `realm` resolves as RM026–RM028 resolve it for that manifest, from what the RM014–RM016 checks fetched. A `ref` that RM023 reports is not checked, nor is a note retyped to `reference`, a withdrawn exclusion (NTE-035). Like RM029 it needs a dependency fetcher, and a clause list that can't be read is RM016's warning, not a finding. `entityops.AddRealmNoteAt` refuses such an exclusion when the pin RM035 resolves can be read: given the Realm's directory, it resolves the pin through the same dependency scope (`entity.RealmTree`, `entity.DependencyScope`, `entity.NearestDeclaration`), its parent's for a sub-realm, else its own, else another Realm's in the tree, as realm-lint run on the tree's root resolves it, and asks the caller's loader for that pin. Run on a sub-realm alone, realm-lint fetches neither its parent's pins nor a sibling's, so it checks the clause against the sub-realm's own pin, or, when the sub-realm pins nothing of its own, not at all. A sub-realm that repeats its parent's dependency (RLM-027, RM032) is judged against a different pin by each run, so for it `AddRealmNoteAt` also reads its own pin and refuses a clause that either list lacks, so that neither run reports the exclusion. It reads the own pin of a sub-realm that is a link too: run on the tree's root, realm-lint fetches none of that sub-realm's pins (RM008), but run on the sub-realm alone it does. The deprecated `entityops.AddRealmNote` checks the first linked Standard Realm the caller passes with that ID, so it agrees with RM035 only when the caller puts that pin first.
RM002 and RL002 validate a Realm against the schemas of the core version it pins. The caller selects the core Realm's own `_schema/` explicitly (`--core`); a Realm declaring the core ID does not. Any other Realm's `_schema/` never decides validation. A sub-realm that pins no core Realm of its own uses its parent's, and so does one that repeats its parent's pin (RLM-027, RM032); one that pins a core Realm its parent doesn't is validated against its own pin only, not also against its parent's, when the caller supplies the linters for sub-realms to `realm-lint` and, for the Realm tree, to `rule-lint`. Its `_schema/` is compared (RM015) with the same core.
A caller that lints the entity files itself, as `rule-lint` over the Realm tree, can tell `realm-lint` so; `realm-lint` then runs without a rule linter and does not emit the Info form of RM005.
RM037 is Info, also under `--strict`, until the CLI writes a `hash` on every manifest write: strict mode promotes a Warning to an Error, so a Warning would fail each Realm written without one. Its severity is to be raised once the CLI hashes every manifest it writes. A manifest with a `hash` gets no RM037; a wrong one is RM025.
RM034 fires only for a Realm that is not a sub-realm: a sub-realm is skipped when linted from its parent, and one linted on its own is a sub-realm when the manifest in its parent directory lists it and its ID is that Realm's ID followed by its directory name (RLM-011).
RM999 is not emitted by `realm-lint`; it appears only as a placeholder in its strict-mode unit test.

| Code | Severity | When it fires |
|------|----------|---------------|
| RM001 | Error | `realm.json` cannot be read or parsed. |
| RM002 | Info / Error | Info if no schema fetcher is set; Error if the schema fails to load or validation fails. |
| RM003 | Error | `_schema/` is missing, inaccessible, or not a directory. |
| RM004 | Error | `_schema/entity.v1.schema.json` is missing or inaccessible. |
| RM005 | Info / Error | Info if no rule linter is configured and the caller does not lint the entity files itself; Error if a path cannot be accessed, the walk fails, or a file is not accepted as an entity file under its name. |
| RM006 | Error | The same EUID appears in more than one entity or sub-entity of the realm. |
| RM007 | Error | `realm.id` is missing or not reverse-domain notation, or `realm.version` is missing or not semver. |
| RM008 | Error | A `sub_realms` entry is not a clean directory name, or its directory does not exist. |
| RM009 | Error | A sub-realm has no `realm.json`, or it cannot be parsed. |
| RM010 | Error | A sub-realm `realm.id` is not `<parent id>.<directory name>`. |
| RM011 | Error | A sub-realm declares its own `sub_realms`. |
| RM012 | Error | An EUID in a sub-realm collides with the parent realm or a sibling sub-realm. |
| RM013 | Error | A sub-realm `realm.json` sets `rule_identifier_format`; a sub-realm inherits its parent's format (RLM-015, RLM-026). |
| RM014 | Error | A dependency's `version` differs from the release tag in its `github://` `source`, or the dependency's own manifest declares another `realm.id` or `realm.version`. |
| RM015 | Warning | A file in `_schema/` holds different JSON from the file of the same name in the pinned `dev.steerspec.core`, or cannot be compared with it; or has no counterpart, because the pinned core has no file of that name. Core files the Realm lacks are ignored. Skipped when the fetched core is not the one pinned, which RM014 reports. |
| RM016 | Warning | A pinned dependency or its manifest cannot be fetched or read, so the manifest half of RM014 and any RM015 comparison with it could not run; or an entity file of a linked Standard Realm cannot be read, so neither RM029 nor RM035 checks notes against its clause list. |
| RM017 | Error | A sub-realm `realm.json` sets `realm.language` (RLM-022); a sub-realm inherits its parent's language (RLM-018). |
| RM018 | Error | An entry of `realm.standards` has a bad `id`, an unknown `relation`, a `url` that is not http or https, a `profile` without a `realm`, or the relation `implements` with neither a `version` nor a `realm`, or repeats an `id` (STDREF-002 to STDREF-004, STDREF-008, STDREF-019, STDREF-032). An `implements` reference with a `realm` and no `version` is left to RM027 (STDREF-018). |
| RM019 | Error | An entry of `realm.contributors` has an `id` that is not a contributor identifier `<idp>:<subject>` with an identity provider that core lists, or repeats an `id` (CTRB-001, CTRB-002). |
| RM020 | Error | A sub-realm `realm.json` declares `realm.contributors`, even empty or null; a sub-realm uses its parent's contributors (CTRB-006, CTRB-010). |
| RM021 | Error | A `realm.json` that declares `kind` `standard` has no `edition`, `license` or `attribution` (STDRLM-002, STDRLM-003, STDRLM-015). |
| RM022 | Error | The Realm Notes of `realm.json` repeat or skip a number, or use `REALM/000`: they are numbered from `REALM/001` with no gap, in any order (NTE-030). |
| RM023 | Error | A Realm Note of type `exclusion` has no `ref`, a `ref` not of the form `<id>:<clause>`, or one whose `<id>` names no entry of `realm.standards` with a `realm` (NTE-034). |
| RM024 | Error | A Realm Note of type `rationale` or `clarification` has a `ref`; only an `exclusion`, or a `reference` withdrawn from one, has a `ref` (NTE-035). |
| RM025 | Error | `realm.json` declares a `hash` other than the Blake3 hash of the manifest without its `hash` field (RLMMNFST-013). A manifest without a `hash` is RM037. |
| RM026 | Error | The `realm` of a Standard Reference, in a manifest or an entity of the Realm tree, names no dependency that a manifest of the tree declares, or, with a dependency fetcher, a dependency whose manifest doesn't declare `kind` `standard` (STDREF-017). |
| RM027 | Error | A Standard Reference with a `realm` has no `version`, or, with a dependency fetcher, a `version` other than the `edition` of that Realm (STDREF-018). |
| RM028 | Error | With a dependency fetcher: the `profile` of a Standard Reference names none of the `profiles` of the Standard Realm its `realm` names (STDREF-027). |
| RM029 | Error | With a dependency fetcher: a `standard` note whose Standard Reference has a `realm` maps a clause that is not in that Realm's clause list, the distinct `clause` values of its live rules, matched exactly (STDREF-021). |
| RM030 | Error | The `added_by` of a Realm Note is not a contributor identifier `<idp>:<subject>` (CTRB-003). |
| RM031 | Error | A `realm.json` declares a `license` that is neither an SPDX license identifier, made of letters, digits, dots and hyphens, nor `LicenseRef-` followed by one or more of those characters (RLMMNFST-016). Only the form is checked, not the SPDX License List. In a Realm of any kind. |
| RM032 | Error | A sub-realm `realm.json` declares a dependency whose `realm_id` its parent also declares, at the same version or another; a sub-realm inherits its parent's dependencies (RLM-014, RLM-027). The parent's entry wins when the tree is resolved or linted from the parent; RM014–RM016 still check the repeated entry itself, and a sub-realm handled on its own is judged as written. |
| RM033 | Error | A number in a `realm.json`, the Realm's or a sub-realm's, is written with a sign, a fraction or an exponent, such as `-0` or `-1`; a number must be decimal digits only (RSTHSH-008). In a field typed as an integer, a fraction or an exponent (`10.0`, `1e1`) fails the parse instead (RM001, or RM009 for a sub-realm). |
| RM034 | Error | A Realm that is neither `dev.steerspec.core` nor a sub-realm declares no dependency on `dev.steerspec.core` in its `realm.json` (RLM-031). A sub-realm inherits its parent's dependencies (RLM-014), so it is not reported, whether linted from its parent or on its own with its parent's manifest listing it. |
| RM035 | Error | With a dependency fetcher: the `<clause>` of the `ref` of an `exclusion` Realm Note is not in the clause list of the Standard Realm its Standard Reference names, the distinct `clause` values of its live rules, matched exactly and whatever the reference's `profile` (STDREF-031), so it excludes nothing. A note retyped to `reference` is a withdrawn exclusion and is not checked (NTE-035). |
| RM036 | Info | Two entries of `realm.contributors` hold the same positive `github_id`, so rule-diff takes their logins for one contributor and lets an `added_by` move from one to the other (CTRB-008, CTRB-011, RD037). A rename at GitHub lists the new login with the old one's `github_id`, so it is Info, not a Warning: `--strict`, which the org's lint workflow and `strspc ci init` turn on, promotes a Warning to an Error and would fail the rename's first step. Each later entry is named with the first that holds its `github_id`. An entry that RM019 reports, one whose `id` is not a contributor identifier or repeats an earlier `id`, is not compared. |
| RM037 | Info | A `realm.json`, the Realm's or a sub-realm's, declares no `hash` (RLMMNFST-013). Info, also under `--strict`, until the CLI writes a hash on every manifest write: strict mode would otherwise fail each Realm written without one. `strspc realm rehash` adds it. |

#### `realm-resolve` (RR)

| Code | Severity | When it fires |
|------|----------|---------------|
| RR000 | Error | The context was cancelled or timed out during resolution. |
| RR001 | Error | A dependency `source` is empty, absolute, holds a backslash in a local path (a separator on Windows only, so the directory named would depend on the OS), or escapes the repository root of the realm's origin. |
| RR002 | Error | Dependency directory or `realm.json` cannot be loaded, or an entity file is unreadable or invalid. |
| RR003 | Error | A dependency's `realm.id` differs from the declared `realm_id`. |
| RR004 | Error | A dependency's `realm.version` differs from the declared `version`. |
| RR005 | Error | An EUID collides between the parent realm and a dependency, or between two dependencies. |
| RR006 | Error | A dependency's `realm_id` is the realm or sub-realm that declares it. |
| RR007 | Error | A `sub_realms` entry is not a clean directory name, or its directory does not exist. |
| RR008 | Error | A sub-realm's `realm.json` cannot be loaded. |
| RR009 | Error | A sub-realm `realm.id` is not `<parent id>.<directory name>`. |
| RR010 | Error | A sub-realm declares its own `sub_realms`. |
| RR011 | Error | An EUID in a sub-realm collides with the parent, a sibling sub-realm, or an effective dependency. |
| RR012 | Error | A `github://` dependency cannot be fetched (bad reference, no fetcher or cache dir, download error). |
| RR013 | Error | An `inherits` target cannot be resolved: no such entity, a qualifier that is not a dependency of the hop's Realm, a dependency that failed to resolve, or a short EUID that only exists in a dependency. |
| RR014 | Error | An inheritance chain, followed across Realms, is cyclic or longer than three hops. |
| RR015 | Error | The `overrides` target of a rule that is not Abandoned, Retired or Terminated, a superseded one included, is not a rule of an entity that the entity inherits: the entity inherits nothing, or no inherited entity holds the target (RUL-037). A bare target that names no rule of the Realm tree but a rule of an inherited entity outside it is RR031 instead. |
| RR016 | Warning | The `overrides` target of a rule that is not Abandoned, Retired or Terminated, a superseded one included, exists in the chain but is not Published or Implemented, so it is not inherited and the override has no effect. A Draft target named by a Published or Implemented override is RR028. For a Published or Implemented override of a Retired, Terminated or Abandoned target, this is the report RUL-040 asks for. |
| RR017 | Error | A `supersedes`/`extends`/`related` note of a live rule qualifies a reference with a Realm outside the tree that is neither a dependency of the note's Realm nor a declared sub-realm of one (NTE-007). |
| RR018 | Error | A `supersedes`/`extends`/`related` note of a live rule qualifies a reference with a known Realm that holds no such rule at the pinned version. |
| RR019 | Warning | An `extends`/`related` note or the body of a live rule makes a qualified reference to a rule that is Abandoned, Retired, Terminated or superseded (RUL-032). A live rule is one that is none of these. Text in backticks is ignored in bodies. |
| RR020 | Warning | The body of a live rule qualifies a reference with a Realm outside the tree that is neither a dependency of the rule's Realm nor a declared sub-realm of one. Text in backticks is ignored. |
| RR021 | Warning | The body of a live rule qualifies a reference with a known Realm that holds no such rule at the pinned version. Text in backticks is ignored. |
| RR022 | Error | An entity inherits an entity whose visibility does not permit inheritance from its Realm (ENT-014, ENT-016). |
| RR023 | Error | A rule that is not Abandoned, Retired or Terminated overrides a rule, and the visibility of an entity from the inherited entity up to the rule's owner does not permit it from the declaring Realm, whatever the state of the target (ENT-013, ENT-014, ENT-019). |
| RR024 | Error | An entity declares a `visibility` wider than that of the entity it inherits (ENT-015). An entity that declares none is never wider (ENT-011). |
| RR025 | Error | An `extends` note on a rule that is not Abandoned, Retired or Terminated references a rule whose entity's visibility does not permit inheritance from the note's Realm or is narrower than that of the entity holding the note (NTE-012). Short references count. |
| RR026 | Error | A sub-entity declares a `visibility` wider than the effective visibility of the entity containing it, which that entity, or one containing it, takes from the entity it inherits (ENT-011, ENT-018). Without inheritance rule-lint reports it (RL024). |
| RR027 | Warning | A Published or Implemented rule, a superseded one included, overrides a rule that is Published or Implemented in an inherited entity but that an override of an entity in between already replaces, so it is not in the rule set the entity inherits and the override replaces nothing (RUL-040). A Draft override is not reported. |
| RR028 | Error | A Published or Implemented rule, a superseded one included, overrides a rule that is Draft in an inherited entity (RUL-028). A Draft rule is not inherited and its text may still change. A Draft override of a Draft rule is RR016. |
| RR029 | Error | A rule that is not Abandoned, Retired or Terminated, a Draft or superseded one included, overrides a rule of an inherited entity that itself declares `overrides`, whatever its state (RUL-026). It is reported on top of RR016, RR027 or RR028 when the target also fails one of them. `rule-lint` reports the same for a target in the scanned files (RL057), so a plain lint sees it too. |
| RR030 | Error | A local dependency `source` names a directory that is not inside its root: the innermost git repository holding the realm that declares it, searched below the home directory only, or the root the caller names (`WithSourceRoot`); with no repository, the realm's own directory. A sub-realm, or a dependency for its own sources, is held to the innermost repository holding it inside that root, or to that root: a root only narrows. A named root that does not hold the realm is reported too, and then nothing is resolved. |
| RR031 | Error | The `overrides` target of a rule that is not Abandoned, Retired or Terminated, a superseded one included, is a bare `<EUID>-NNN` that names no rule of the Realm tree, but an inherited entity outside the tree holds a rule of that ID: a target outside the declaring entity's Realm tree must be qualified, `<realm-id>:<EUID>-NNN` (RUL-043). It is reported instead of RR015. |

#### `rule-resolve` (RSV)

RSV001 is unassigned. `rule-resolve` has no strict mode.

| Code | Severity | When it fires |
|------|----------|---------------|
| RSV000 | Error | The context was cancelled or timed out during resolution. |
| RSV002 | Error | A local source path cannot be resolved, is not a directory, or cannot be walked or read. |
| RSV003 | Error | An entity file cannot be parsed, or its `entity.id` is empty. |
| RSV004 | Error | `rule_set.hash` cannot be computed or differs from the Blake3 hash of the file. |
| RSV005 | Error | The same EUID is provided by two different sources. |
| RSV006 | Warning | A source directory yields no entity files and produced no errors. |
| RSV007 | Error | A `github://` source cannot be parsed, has no fetcher, or cannot be downloaded. |

#### `rule-eval` (RE)

| Code | Severity | When it fires |
|------|----------|---------------|
| RE001 | Warning / Error | The diff violates a rule; Error when the rule's enforced state (SPCFG-010) is in `fail_on`, Warning otherwise. |
| RE002 | Warning / Error | The AI provider failed for a rule or entity, or returned no verdict or an unrecognized one; Error for a rule left without a verdict whose enforced state (SPCFG-010) is in `fail_on` (SPCFGFAIL-003), Warning otherwise. |
| RE003 | Info | AI evaluation skipped because the evaluator runs in static-only mode. |
| RE004 | Info | The diff, or the file set of an audit, is empty; nothing to evaluate. |
| RE005 | Warning | Rules were not evaluated because their Realm declares `kind` `standard` (STDRLM-011). Reported also in static-only mode and when there is nothing to evaluate. |
| RE006 | Error | A rule not evaluated because its Realm declares `kind` `standard` is Implemented, or is in a state of `evaluate_on` and is in a state of `fail_on`, has `overrides` or is live without a `clause`: skipping it would switch off enforcement, so it blocks. Reported also in static-only mode and when there is nothing to evaluate. |
| RE007 | Warning | A Draft rule that overrides an inherited rule conflicts with it: code that follows the Draft would violate the inherited rule, which stays in force until the Draft is Published (RUL-023). The provider judges the two rules, and the answer is cached under them, not the diff. Never an Error, whatever `fail_on` says. |
| RE008 | Warning / Error | The run's context was cancelled or its deadline passed before a rule to be sent to the provider was judged; Error when the rule's enforced state (SPCFG-010) is in `fail_on` (SPCFGFAIL-005), Warning otherwise. A rule cut off in flight gets `RE002` from its provider error instead. |

#### `rule-refs` (RF)

The stored `<EUID>-<NNN>` form always matches, which also covers a rendered identifier under the default format. A Realm's other rendered shapes match only that Realm's EUIDs. An unknown prefix is reported only when it is uppercase and starts with a letter, so `feat-123` and `100-200` are not citations. URLs, identifiers inside a longer hyphenated token, identifiers passed to `WithIgnore` and states passed to `WithAllowedStates` are skipped, as is a line holding `strspc-refs: ignore` and the line after it. A superseder in `D` or `A` replaces nothing.

A clause qualified with the id of a declared external standard, as in `mitre.cwe` clause 787, is not a citation even when its shape is that of a rule ID. The standards that the entities of the sources declare count, and so do the ones passed with `WithStandards`, such as those of a Realm Manifest (RLMMNFST-007). A Realm that has the same id still resolves its own rules.

`Citations(text)` returns the stored-form citations of a text, each once in order, with their realm qualifier, skipping URLs, and resolves none: rule-lint's RL046 and RL048 and rule-diff's RD034 use it for notes and rule bodies. It reads the grammar of RUL-029 and RUL-030, which `CheckText` does not yet follow:

- **Boundary.** A citation is neither preceded by a letter, a digit, a colon or a dot nor followed by a letter or a digit, in any script. A hyphen or an underscore is neither, so unlike `CheckText` an identifier inside a hyphenated token is a citation. The tail of a qualified identifier after one of its dots is nothing, nor is an identifier after a colon that no realm qualifier precedes, as in `See:<EUID>-NNN`.
- **Qualifier.** A qualified citation `<realm-id>:<EUID>-NNN` names that Realm's rule whatever the qualifier's shape: a one-component qualifier such as `see` is a Realm, not a label in prose. `Citation.InTree` holds it in the Realm tree only when the tree has a Realm of that ID.
- **Range.** Two identifiers joined by `to`, with spaces or tabs around it and on one line, cite each rule from the first to the last, in ascending order after the first end. Only a range of one Entity with the same qualifier on both ends, or none on either, expands. A range across Entities or qualifiers, a reversed range, ends in backticks or another joining word cite only their ends. A chain such as `A to B to C` reads as two ranges. The rules between the ends of all ranges in one text are bounded at 1000; a range past what is left cites only its ends.

RF007 compares whole bodies in every rule state, after dropping URLs and HTML tags and comments, so `WithAllowedStates` doesn't exempt it. `WithIgnore` and the `strspc-refs: ignore` marker do, the marker on the line the copy starts on. Rules sharing a body are reported under the first one found, and a rule no citation can reach, because earlier sources hold its ID and its Realm, isn't compared. Rendered entity files are copies by construction, so leave them out of the scan. A paraphrase passes RF007; DOC-002 leaves that to the evaluator.

RF008 is a coverage check that runs after the texts are checked: `Checker.Coverage(entities, states)` reports each rule of the named entities, a sub-entity's rules counting toward its parent, that is in one of `states` and that no text checked since `New` or the last `ResetCoverage` cites. Only sources marked `Local`, the Realm being checked and its sub-realms as the caller chooses, are in scope, so a rule of a dependency is never reported, nor one that an earlier source shadows for both its bare ID and its Realm's qualifier, since no citation can reach it. A citation counts whatever the rule's state; an ignored identifier, an ignored line, a standard's clause and a citation that resolves to another Realm's rule do not. An entity that no local source holds, or a state outside the lifecycle, is a configuration error.

| Code | Severity | When it fires |
|------|----------|---------------|
| RF001 | Error | The cited rule does not exist in the sources, or the citation names a Realm that is not one of them. |
| RF002 | Error | The cited rule is in state `A`. |
| RF003 | Warning | The cited rule is in state `R` or `T`, whether or not a rule supersedes it. |
| RF004 | Error | The cited rule, in `D`, `P` or `I`, is superseded by a rule in `I`, `R` or `T`. |
| RF005 | Warning | The cited rule, in `D`, `P` or `I`, is superseded by a rule in `P`, so it stays in force until that rule reaches `I` (§3.3). |
| RF006 | Warning | The cited rule is in state `D` and no rule supersedes it. |
| RF007 | Error | The text holds the whole body of a rule of five words or more, ignoring case, punctuation and line breaks. |
| RF008 | Error | A rule of an entity named for coverage, in one of the states checked (`D`, `P` and `I` unless others are given), is cited by none of the texts checked. |

#### `eval-cache` (EC)

| Code | Severity | When it fires |
|------|----------|---------------|
| EC001 | Info | The evaluation cache file was corrupt and has been discarded and recreated. |

#### Rules the static checks decide

Some core rules are about the rule files themselves, and a static check finds every violation of them. `CodeInfo.Rules`, published in `docs/diagnostic-codes.json` as `rules`, lists for each code the core rules whose violations it reports, alone or with the other codes that list the same rule. The table below repeats it by rule, and a test holds the two together.

A rule is decided when `rule-lint` (through `LintRealm`) and `realm-lint` ran over the whole Realm tree, so did the module of every other code that lists it, and none of them reported an Error. The files checked then comply with it, so a caller may leave it out of AI evaluation.

- The two lints always count. The other checks rely on what they report: a manifest that doesn't load or a `sub_realms` entry that isn't a directory name hides files from `rule-lint`, a Realm's kind and standards come from its manifests, and an ID used twice hides a rule from `rule-diff` and an entity from `realm-resolve`.
- `realm-resolve` decides over the Realm tree it resolved.
- `rule-diff` decides through `CompareDir`, which compares the entity files as well as the Realms. Its codes decide the change it compared, not the state the files were in before it.

No code decides a rule alone: the codes that list it decide it together, such as RD023, which checks that a new `added_by` names a listed contributor, with RD011 for an empty one and RL032 and RM030 for one that isn't an identifier. Only Error codes list rules, each only for a part of its check that needs no fetcher: a Warning, or a check skipped for want of a fetcher, would leave the rule unenforced. A rule whose violations the checks find only in part lists no code, so the evaluator still judges it. RUL-007 is one, since `rule-diff` doesn't compare `added_at`, and so is STDRLM-017, since a Draft rule that supersedes a missing rule gets only a Warning.

| Rule | Codes |
|------|-------|
| CTRB-001 | RL032, RM019, RM030 |
| CTRB-002 | RL032, RM019, RM030 |
| CTRB-005 | RD011, RD023, RL032, RM030 |
| CTRB-010 | RM020 |
| ENT-007 | RR013 |
| ENT-008 | RL018, RR014 |
| ENT-015 | RR024 |
| ENT-016 | RR022 |
| ENT-018 | RL024, RR026 |
| ENT-019 | RR023 |
| ENTUQID-001 | RL003 |
| ENTUQID-002 | RL003 |
| ENTUQID-003 | RM006 |
| ENTUQID-004 | RL003 |
| NTE-008 | RD013, RD015 |
| NTE-009 | RD012, RD014 |
| NTE-011 | RL015 |
| NTE-014 | RL029, RL031 |
| NTE-015 | RL030 |
| NTE-016 | RL031 |
| NTE-018 | RD021 |
| NTE-019 | RD014, RD022 |
| NTE-032 | RL010 |
| NTE-034 | RM023 |
| NTE-035 | RD014, RD029, RM024 |
| NTE-037 | RL042 |
| NTE-040 | RL043 |
| NTE-041 | RD025 |
| NTE-043 | RL044 |
| NTE-044 | RD012, RD033 |
| NTE-047 | RL052 |
| NTE-048 | RD014, RD036 |
| NTE-049 | RL010 |
| NTE-050 | RD038 |
| RLM-003 | RM003, RM004 |
| RLM-006 | RR005, RR011 |
| RLM-022 | RM017 |
| RLM-026 | RM013 |
| RLM-027 | RM032 |
| RLM-031 | RM034 |
| RSTHSH-007 | RL011, RL049 |
| RSTHSH-008 | RL050, RM033 |
| RSTVRS-001 | RL013 |
| RSTVRS-005 | RD007 |
| RSTVRS-006 | RL053 |
| RSTVRS-007 | RD009, RL053 |
| RUL-003 | RD010, RL005 |
| RUL-017 | RL034 |
| RUL-026 | RL057, RR029 |
| RUL-027 | RD001, RD004, RD021 |
| RUL-028 | RR028 |
| RUL-031 | RD001, RD024, RD026, RD027 |
| RUL-033 | RL054 |
| RUL-034 | RL055 |
| RUL-037 | RR015 |
| RUL-038 | RD005 |
| RUL-039 | RD005 |
| RUL-043 | RR031 |
| RULST-002 | RD003, RD004 |
| RULST-003 | RD004 |
| RULST-012 | RD003 |
| RULST-014 | RL056 |
| RULST-015 | RL051 |
| RULST-016 | RD003, RD004 |
| RULST-017 | RD003, RD004 |
| RULST-018 | RD003, RD004 |
| RULST-019 | RD003, RD004 |
| RULST-020 | RD003, RD004 |
| STDREF-002 | RL028, RM018 |
| STDREF-003 | RL028, RM018 |
| STDREF-004 | RL028, RM018 |
| STDREF-008 | RL028, RM018 |
| STDREF-019 | RL028, RM018 |
| STDREF-032 | RL028, RM018, RM027 |
| STDRLM-002 | RM021 |
| STDRLM-003 | RM021 |
| STDRLM-008 | RL035 |
| STDRLM-015 | RM021 |
| STDRLM-016 | RL039 |
| STDRLM-022 | RL047 |

### 6.4 Remote Sources (`github://`)

Rule sources in a Configuration and dependency `source` fields in a Realm Manifest MAY point at a directory inside a GitHub repository:

```
github://<owner>/<repo>@<ref>[/<path>]
```

| Part | Meaning |
|------|---------|
| `<owner>/<repo>` | GitHub repository. |
| `@<ref>` | Mandatory. An exact tag (`v1.6.0`), a full commit SHA, or the literal `latest`. Every ref other than `latest` is treated as immutable and cached indefinitely, so branch names (`@main`) are discouraged: they resolve, but a forced sync is needed to pick up new commits. |
| `/<path>` | Optional directory inside the repository (`rules/core`). Omitted means the repository root. `..` segments are rejected. |

**Resolution.** Exact tags and SHAs are immutable: once downloaded they are served from the cache indefinitely (a forced sync re-downloads). `@latest` is resolved through the GitHub releases API (`GET /repos/{owner}/{repo}/releases/latest` → `tag_name`), the resolved tag is cached, and it is re-resolved once the configured cache TTL (default 24h) has elapsed. If the releases API is unreachable and a previously resolved tag exists, that tag is used so offline runs keep working.

**Download.** Content is fetched with `GET /repos/{owner}/{repo}/tarball/{ref}`. Only entries under `<path>/` are extracted; a link or special entry named `*.json`, in any case, fails the fetch, as it would stand where an entity file or manifest is read, and other links and special entries are skipped, entries that would escape the target directory are rejected, and extraction stops once 50 MB of file data has been written. The directory is assembled in a temporary location and installed with an atomic rename, so a cache directory either exists completely or not at all.

**Cache layout.**

```
<cache-dir>/github/<owner>/<repo>/<ref>/<sha256(path)[:12]>/   # extracted content
<cache-dir>/github/<owner>/<repo>/.meta/latest.json             # resolved @latest tag + timestamp
```

`<cache-dir>` is the cache directory configured on the resolver (`WithCacheDir`). Consumers SHOULD point it at a git-ignored location such as `.strspc/cache/` so downloaded rules are never committed alongside the Configuration.

**Authentication.** Private repositories and higher rate limits need a token. The resolvers read `GITHUB_TOKEN`, then `GH_TOKEN`, from the environment and send it as `Authorization: Bearer <token>`, but only for sources owned by `SteerSpec`, by `GITHUB_REPOSITORY_OWNER`, or by an owner listed in the comma-separated `STRSPC_TOKEN_OWNERS`. Any other source is fetched anonymously, because a source can come from a `realm.json` the user only cloned. A 404 without a token is reported as "private repo or missing token", and a 404 where the token was held back names `STRSPC_TOKEN_OWNERS`.

**Validation after download.** A fetched directory is treated exactly like a local one, its files read through the resolver's reader (§6.2): `rule-resolve` parses every entity file and verifies `rule_set.hash` (RSV003, RSV004); `realm-resolve` loads its `realm.json` and enforces the declared `realm_id` and `version` (RR003, RR004). Download failures are reported as RSV007 (rule sources) or RR012 (realm dependencies). A fetched directory holds only the requested subtree, so a relative dependency of a remote Realm that leaves it (`../core/` next to `rules/cli`, declared by the Realm or by one of its sub-realms) is rebased by `realm-resolve` onto the same repository and ref (`github://owner/repo@ref/rules/core`) when the consumer declares the Realm's origin (`WithOrigin`); a relative source that leaves the repository root is rejected (RR001).

---

## 7. CI/CD Workflows

### 7.1 Workflow I — Format Linter (`strspc-lint.yml`)

**Purpose:** Validate that entity JSON files conform to the schema and structural business rules.

**Trigger:** Push and pull request events touching `rules/**/*.json`.

**Checks performed:**

1. Valid JSON (parseable).
2. Passes JSON Schema validation against `entity.v1.schema.json`.
3. Entity ID conforms to EUID rules (3–18 upper-case letters A to Z and digits).
4. Each rule's ID is prefixed with its entity ID.
5. Rule numbers are sequential within each entity — no gaps, no duplicates.
6. State values are in the allowed enum (`D`, `A`, `P`, `I`, `R`, `T`).
7. Sub-entity `parent` field matches containing entity ID.
8. Each note's `rule_ref` points to an existing rule in the same entity.
9. Note IDs follow the `<rule_id>/<incremental>` format.
10. Note types are in the closed enum.
11. Recompute Blake3 over canonical JSON and verify that `rule_set.hash` matches, for the file's Entity and each contained Entity (RL011). A missing or null hash is RL049 (RSTHSH-007).
12. Cross-file references: each rule's `supersedes` points to an existing rule ID within the scanned realm.
13. `rule_set.version` is valid semver.
14. Relation notes (`supersedes`, `extends`, `related`): every unqualified `<EUID>-<NNN>` reference in the note content points to an existing rule ID within the scanned realm. Qualified `<realm-id>:<EUID>-<NNN>` references target another realm and are checked by `realm-resolve` (RR017 to RR019).
15. Note numbers under each rule are sequential from `01` — no gaps, no duplicates.
16. Inheritance references: an `inherits` target is an entity, and an `overrides` target a rule, within the scanned realm, where the target is bare or qualified with a Realm of the scanned files. Other qualified targets are resolved by `realm-resolve`. A bare target names a rule of the Realm tree (RUL-043): one outside it is not in the scanned realm here, and is RR031 in `realm-resolve`. An override that names a rule declaring `overrides` itself (RUL-026) is RL057 when the target is in the scanned files, and RR029 in `realm-resolve` wherever it is.
17. Within an entity, two rules that are not `A`, `R` or `T` override the same target only when one supersedes the other, directly or through other rules (RUL-035, RL017). A superseded rule still counts. A target qualified with a Realm of the tree names the same rule as the bare ID, as `realm-resolve` reads it: RUL-043 lets an `overrides` target inside the Realm tree use the bare form and requires the qualified form only outside it; the tree is the manifest's for `LintDir` (its own Realm) and `LintRealm`, and `WithRealmIDs` for `LintFile`, `LintBytes` and `LintFiles`.
18. Inheritance chains within the scanned realm do not cycle and do not exceed three hops.
19. Bodies of `D`, `P` and `I` rules: every unqualified `<EUID>-<NNN>` reference outside backticks points to an existing rule ID within the scanned realm. Qualified references are checked by `realm-resolve` (RR019 to RR021).
20. Bodies of `D`, `P` and `I` rules, and their `extends` and `related` notes, do not reference a rule in state `A`.
21. Bodies of `D` rules contain a key word from KWRD-002 to KWRD-006, or `DEFINES`, outside backticks and rule IDs.
22. Bodies of `D` rules are a single sentence (RUL-004). Other bodies are immutable, so checks 21, 22, 25 and 26 do not apply to them.
23. A declared `visibility` is `private`, `protected` or `public`, and no wider than the effective visibility of the containing entity (ENT-018).
24. A rule's `supersedes` names a rule of the same entity (RUL-012).
25. Bodies of `D` rules, and notes on them other than `example`, `counter_example` and `structured`, hold no inline example outside backticks (NTE-020). Notes on other rules are not checked.
26. Bodies of `D` rules with more than one key word outside backticks and rule IDs are reported at Info, since a relative clause can carry its own key word (RUL-004).
27. Each `entity.standards` entry is valid and its `id` unique (STDREF-002 to STDREF-004, STDREF-008), and one with the relation `implements` and no `realm` has a `version` (STDREF-032).
28. Each `standard` note holds `<id>:<clause>`, and no rule holds the same one twice (NTE-014, NTE-015).
29. Each `standard` note's `<id>` resolves to a declared reference (NTE-016). This needs the manifests, so it runs in `strspc realm validate` and only for a Realm with a `realm.json`, not in `strspc lint`. A sub-realm linted alone reads its parent from `../realm.json`.
30. Bodies of `P` and `I` rules cite no Draft rule of their Realm tree outside backticks (RULST-013, RL046). A rule never returns to Draft and its body is final once Published, so the citer entered Published citing a Draft rule. Citations qualified with a dependency are allowed (RULST-013/02).
31. In a Standard Realm, no rule that is not `A`, `R` or `T` declares `overrides` (STDRLM-022, RL047), whatever it names. A Draft rule drops it; a rule past Draft is cured by a successor without `overrides`, and enters `T` when that successor enters `P` (STDRLM-013).
32. Notes on `P` and `I` rules cite no Draft rule of their Realm tree (NTE-045, RL048). The condition is read on the result, so a note written on a Draft rule breaks it once that rule is Published while the cited rule stays Draft (NTE-045/02). Citations qualified with a dependency are allowed. NTE-045 is Draft in the pinned core, so RL048 is Info and fails no build until it is Implemented.
33. An `I` rule superseded by a `P`, `I`, `R` or `T` rule (RUL-032) has a successor, named in `supersedes` directly or through other rules that are not `A`, that is `D` or `P` (RULST-015, RL051). Once every successor is `I`, `A`, `R` or `T`, the superseded rule moves on to `R`.
34. No rule holds more than one note of type `applies_to` (NTE-047, RL052).
35. The `rule_set.timestamp` of every Entity, contained ones included, is a valid UTC time written exactly as `YYYY-MM-DDThh:mm:ssZ` (RSTVRS-006, RL053). The entity schema anchors only the start of the value, so an offset or text after the seconds passes RL002.
36. No rule's `supersedes`, whatever the rule's state, names a `D` or `A` rule (RUL-033, RL054). A `D` rule may still change and an `A` rule never had a final text. An `R` or `T` rule may be named.
37. No rule supersedes itself, directly or through other rules (RUL-034, RL055), whatever its state. A rule names at most one rule in `supersedes`, so only the rules on a loop are reported, not those that lead into it.
38. No `P` rule is superseded by a `P`, `I`, `R` or `T` rule (RULST-014, RUL-032, RL056). A `D` successor does not supersede yet, so a successor is added as `D` and, in the change that makes it `P`, the rule it supersedes enters `T` (RULST-012) or `I`.
39. No rule that is not `A`, `R` or `T` overrides a rule that itself declares `overrides`, whatever that rule's state (RUL-026, RL057), where the target is in the scanned files, bare or qualified with a Realm of them. A target in a dependency is left to `realm-resolve` (RR029). `LintFile` and `LintBytes` see the target only in the same file, and `LintFiles` in the set.

Checks 36 to 38 read `supersedes` within the rule's entity, where RUL-012 keeps it (RL025). A target in another entity or Realm, qualified or not, is RL025's finding and is not followed, and a target not found is RL012's. In a Standard Realm, RL040 (STDRLM-017) and RL041 (STDRLM-013) also report some of the same trees: a Draft fix naming a Draft rule, and a Published fix beside the Published rule it supersedes.

**Output:** GitHub Actions annotations inline on PR files, plus a summary check.

### 7.2 Workflow II — PR Update Validator (`strspc-validate-pr.yml`)

**Purpose:** Verify that changes to entity files follow lifecycle rules, versioning requirements, and immutability constraints.

**Trigger:** Pull request events targeting `develop`, touching `rules/**/*.json`.

**Base comparison:** The PR's target branch (`develop` HEAD).

For each changed entity file, the validator compares the before and after states:

1. **Draft rule edited:** When the body, `overrides`, `supersedes`, `clause` or `profiles` changes, the revision must equal `previous_revision + 1`, once however many of them change (RUL-027), and the state must remain `D` (RUL-031).
2. **Non-draft rule body edited:** Reject. The rule is immutable. The author must supersede it with a new rule.
3. **State transition:** Must follow the state machine (§3.2). No skipping states, no backward transitions; the one skip is P→T for a superseded Published rule whose successor is Published or later in head (RULST-012), or for any Published rule of a Standard Realm (§3.2).
4. **New rule added:** Must have `revision: 0`, `state: "D"`, and the next sequential number for that entity.
5. **Rule removed:** Reject. Rules are never removed from the file. They transition to `A` or `T`.
6. **Supersession consistency:** If a rule with `supersedes` reaches state `I`, the superseded rule must move to `R` (or to `T`, if it was Published) in the same PR or a linked subsequent PR.
7. **Rule Set version:** Must be strictly higher than the previous version (semver comparison), for the file's Entity and for each contained Entity whose Rule Set Hash changed, which also updates its timestamp (RSTVRS-005).
8. **Rule Set hash:** Must be recomputed and updated to match the new file content.
9. **Rule Set timestamp:** Must be updated, and set to a later time than the base's when the version rises (RSTVRS-007).
10. **No ID reuse:** New rule numbers must not reuse any previously existing rule number in the entity's history.
11. **`added_by` present:** Required on new rules and new notes. Must be present; its format is checked by `rule-lint` (RL032).
12. **Notes never removed:** Every note present in the base version must still be present. Append-only notes (`changelog`, `supersedes`, `extends`, `related`, `override_ack`) must also keep their type and content unchanged, and an `override_ack` note keeps every field, `added_by` and `revision` included (RD033, NTE-044). An `added_by` rewrite of the other append-only types stays allowed (NTE-010/01), within one contributor (item 28).
13. **Note edited:** When a note's content or type changes, its revision must equal `previous_revision + 1`. A revision change without a content or type change is rejected.
14. **New note added:** Must have `revision: 0`.
15. **Inheritance is stable:** Once an entity has a rule beyond Draft, its `inherits` may not change, and may not be removed while a rule is Published or Implemented; adding it where there was none is allowed.
16. **Overrides and supersedes are immutable:** Once a rule has left Draft, its `overrides` and its `supersedes` may not be added, removed or retargeted (RD018, RD024); to change either, add a new rule instead. Neither changes in the change that moves the rule out of Draft (RD001, RD024, RUL-031).
17. **Revision moves only with an edit:** A rule's `revision` may not change unless its body does, or the `overrides`, `supersedes`, `clause` or `profiles` of a Draft rule, by one (RUL-027). A `standard` note never moves it.
18. **`standard` notes are retyped through `reference`:** A note changes to or from type `standard` only by way of `reference`, and a withdrawal to `reference` keeps its content.
19. **Visibility changes are reported:** A new or changed `visibility` is reported as Info, naming the `realm.version` bump it needs. Removing the key is rejected: set `public` explicitly. An `inherits` change that RD017 allows, on an entity that declares no `visibility`, is reported as Info too, as its visibility follows the inherited entity (ENT-011).
20. **Clause and profiles are immutable:** Once a rule has left Draft, and in the change that moves it out, its `clause` and its `profiles` may not change, in a code Realm or a Standard Realm (RD026, RD027; RUL-007, RUL-031).
21. **A Realm keeps its kind:** Neither a `kind` field nor a change to the manifests around existing files may move rules between a code Realm and a Standard Realm (RD028). Relabeling is how evaluation would be switched off (STDRLM-011).
22. **Realm Notes keep their history:** None is removed, each change to its type, content or `ref` moves the revision by one (its `added_at` may be rewritten, and its `added_by` changed as item 28 allows, which RD037 checks: `strspc realm rewrite-added-by` rewrites it in the manifest, and no `entityops` operation does), and the only change of type is withdrawing an exclusion to `reference` with its `ref` and content unchanged (RD029).
23. **A fix supersedes a Published rule:** In a Standard Realm, the rule a Draft fix comes to supersede is Published after the change, and the rule a fix supersedes when it leaves Draft was Published before the change (RD030).
24. **An override is acknowledged before it governs:** A rule that declares `overrides` moves from Draft to Published only with an `override_ack` note whose content is its current revision (RD032, RUL-022). A later Draft edit moves the revision, so publishing it needs a new acknowledgement.
25. **What cites a moved rule is listed:** When a rule's body changes, a rule comes to supersede it, or it becomes Retired or Terminated, each note, Realm Note and rule body of the same Realm tree that cites it by its stored identifier, and that the change left as it was, is reported as Info (RD034): the reviewer rereads it, as a citation carries no revision. A citing text the change edited is left out, as are dead citers and citations across a dependency.
26. **A Realm's version never goes down:** No manifest may declare a `realm.version` lower, by semver precedence, than it had in base, at its path or, moved or added, wherever the manifests of that realm ID were, and the highest version declared for a realm ID may not go down (RLMMNFST-019, RD035).
27. **A rule's scope is set in Draft:** In the change in which a rule leaves Draft and after it, no `applies_to` note is added to it, changed, retyped to or from that type, or moved onto or off it (NTE-048, RD036). A different scope takes a rule that supersedes it.
28. **An author stays the same contributor:** The `added_by` of a rule, note or Realm Note changes only to another identifier of the same contributor (CTRB-011, RD037): the same GitHub login in another case, or, where the Realm declares contributors, one whose entry holds the same `github_id` as the old one's (CTRB-008). A rename is followed by listing the new login with that `github_id` first, as the contributors come from base. A value that is not yet a contributor identifier changes only to one.
29. **A note a change touches is short:** A note or Realm Note that a change adds, or whose content or type it changes, holds at most 800 Unicode code points after it, unless it is `structured` (NTE-050, RD038). A longer note the change leaves as it is passes.

**Output:** GitHub Actions check run with pass/fail per entity file, detailed error messages for each violation. Within one file, the diagnostics about its rules, notes and entities come first, then the rule set's version (RD007) and timestamp (RD009), those of the file's Entity before those of the Entities it contains, depth first in file order, then its hash (RD008): a hand edit that trips all of them names the edit before its consequences.

### 7.3 Files Outside the Compared Trees

Workflow II compares rule files. Some files decide which rules are enforced without being one, and a change to them passes it:

- `.strspc/config.yaml`: the rule sources, `fail_on`, `evaluate_on` and the evaluator;
- the Realm manifest (`realm.json`): its dependencies and sub-realms, which rule-diff checks (RD031 and others) but cannot judge;
- a dependency Realm copied into the repository and used as a local source, when it sits outside the trees `diff` compares;
- the CI workflows that run the gate.

A repository using strspc should name owners for these paths in `.github/CODEOWNERS` and require code-owner review on its protected branches. The owner must be an approver that does not approve every pull request on its own: a bot that approves once checks pass does not count. This repository's own CODEOWNERS is an example.

---

## 8. Enforcement Architecture

### 8.1 Developer Experience

A developer's repository contains a `.strspc/` directory (see §2.9) that configures which rule sets apply and how they are evaluated.

```
project-repo/
├── .strspc/
│   ├── config.yaml       ← rule sources, evaluation settings
│   └── cache.db          ← local evaluation cache (embedded key-value store)
├── src/
│   └── ...
└── .github/workflows/
    └── strspc.yml        ← CI workflow (paid tier)
```

### 8.2 Configuration

```yaml
rules:
  - source: github://SteerSpec/strspc-rules@v1/rules/core
    scope: global
  - source: ./rules/
    scope: local

evaluator:
  provider: claude          # or openai, openrouter, ollama (experimental), or static-only or null for no evaluator
  endpoint: null            # defaults per provider
  model: claude-haiku-5-5   # provider default when omitted
  effort: medium            # low | medium | high | xhigh | max
  triage:                   # optional: clear rules cheaply before the provider
    provider: jev           # requires JEV_API_KEY, else TYPESAFE_API_KEY
    threshold: 0.05         # P(violated) under which a rule is cleared

cache:
  ttl: 24h

evaluate_on:
  - D                       # states sent to the evaluator (default D, P, I)
  - P
  - I

fail_on:
  - I                       # fail if an Implemented rule is violated
```

The configuration structure is formally defined by the `SPCFG` entity and its sub-entities (`SPCFGSRC`, `SPCFGEVAL`, `SPCFGCCH`, `SPCFGFAIL`). The schema at `config.v1.schema.json` is generated from these rules and validates this format.

The `fail_on` list references rule lifecycle state codes, not severity levels (since severity is a consumer concern, not a rule property — see SPCFG-008). A project might fail on Implemented (`I`) rules only, while treating Published (`P`) rules as warnings.

### 8.3 Evaluation Flow

1. Resolve applicable rule sets (from config sources). A caller that validates rule files before evaluating them passes the resolvers a reader (`WithReadFile`, §6.2), so what is evaluated is what was validated.
2. Collect all rules whose state is listed in `evaluate_on` (default `D`, `P`, `I`), less the rules of Standard Realms, whatever their state: a standard's transcription is never evaluated against code (STDRLM-011, Draft). A rule's Realm is the one holding the entity that owns it, so a code entity that inherits from a Standard Realm is not judged by the rules it inherits from there, and a rule quoted through an `extends` note stays context, with no verdict of its own. The kind is read per manifest, from the root of the source or of the tree being resolved: `rule-resolve` gives it to each file in `ResolvedFile.RealmKind`, which a caller passes on with `ruleeval.AnnotateRealmKind`, and `realm-resolve` to each hop of a chain, so inherited rules carry it already. The skip fails closed: only two layouts are a Standard Realm's, and any other is a code Realm's, evaluated. Of the manifests from that root down to the file there is either one, `standard`, with no declared sub-realm of it holding the file; or two, a Realm's and, directly below, that of the sub-realm it declares by that name, which is `standard`, has the ID `<parent>.<name>` (RR009) and declares no sub-realm of its own (RR010). Each manifest is a regular file that loads, has an ID, declares `standard` or no kind (RLMMNFST-008, RLMMNFST-015) and lists its `sub_realms` as directory names, each once in any case. This is narrower than RL033–RL041, RL045 and RL047, which also read a malformed tree's files as a standard's. A skip is never silent either: a skipped rule gets `EventStandardRule` and neither a verdict nor a cache lookup, and `RE005` warns, or `RE006` blocks when the skip would switch off enforcement. Both are reported before the notices that end a run, static-only and the empty diff included, because a change that only relabels rules touches only `rules/` and so has an empty diff.
3. Gather the code diff (pre-commit) or PR diff (CI). An empty diff ends evaluation with an informational notice (`RE004`).
4. Judge `not_applicable`, without the provider, each rule of a `local` source whose directory the diff does not reach (see **Local scope** below). Look up each remaining rule in the evaluation cache (§8.4); only cache misses are sent to the provider.
5. Group the remaining rules by owning entity and send one request per entity: a shared system prompt, the diff, and the rules with their notes (`applies_to`, `rationale`, `example`, `counter_example`, `clarification`). Providers split large diffs on file and hunk boundaries and merge verdicts, a violation in any chunk winning; a hunk too large to send is reported, never silently skipped. A request that shows part of a diff says so and lists the files of the whole diff, so a rule spanning files is not reported as broken because the other file sits in another chunk. A file listed but not shown cannot fail such a rule, so a companion change that is missing from a file changed for another reason can go unreported on a split diff. A list too long for its share of the budget names as many files as fit, says how many it left out and is reported like an oversize hunk.

   **Edited Rules.** Rule files are files of the project like any other (SPCFGSRC-004), so a diff can edit a Rule or one of its Notes. A Note is judged with the Rule it supplements (NTE-023), which the diff shows only in part. A caller passes the entity files of the loaded rule sources, as the diff leaves them, with `ruleeval.WithRuleFiles`, each under its path as the diff names it. For each file of the diff found there, the evaluator reads the head version and finds every Rule whose object, or the object of one of whose Notes, holds a line the diff adds or changes, or a line it removes; a removed Note is traced to its Rule through the `rule_ref` on its removed lines. A line of JSON punctuation alone, such as the brace that gains a comma when an object is added after it, edits no Rule. A Rule the diff adds whole, with every Note, is already shown and is not sent again, and neither is any Rule of a file the diff creates or deletes. Each such Rule goes with the diff in an `<edited_rules>` block after it, with its file, entity, state, revision, body and every Note, of any type, with its ID, type and revision. The block is context: its Rules are not judged and get no verdict, and the same block goes with the detail requests. On a split diff a part carries the Rules of the files it shows. The block takes at most a quarter of the diff's budget, and a Rule that does not fit is left out and reported like an oversize hunk. The triage evaluator reads the block too, as `state.edited_rules`. An audit has no such block: its file set shows a rule file whole.
6. The AI returns exactly one verdict per rule — compliant, violated, or not applicable — as a structured object keyed by rule id, so the output schema itself guarantees a verdict for every rule sent; a second request per violated rule then re-reads the diff with that single rule in focus and either confirms the verdict with its explanation and evidence locations (file, line, excerpt) or withdraws it (`compliant` or `not_applicable`, explanation kept, counted in `Usage.Withdrawn`). `not_applicable` is the default when the rule's subject is absent from the diff. A caller that needs reasons for compliance too, such as a gate promoting a rule to Implemented, opts in with `ruleeval.WithDetail(ruleeval.DetailCompliant)`: each rule judged compliant then gets the same second request, which confirms the verdict with an explanation and the lines that satisfy the rule, or withdraws it (`violated`, keeping the lines that break the rule, or `not_applicable`), also counted in `Usage.Withdrawn`. It costs one more request per compliant rule, so a PR check leaves it off. On a split diff the evidence of every part that judged the rule compliant is merged, as it is for a violation. `not_applicable` is never detailed. A detailed verdict is cached apart from an undetailed one. A detail with a blank explanation or a confidence of 0 or less neither confirms nor withdraws the verdict: the verdict stands with an `RE002` warning, which keeps the result out of the cache.
7. Report results. Violations carry the first evidence location; a provider failure is `RE002` for each affected rule: an Error, which blocks like a violation, when `fail_on` names the rule's enforced state (SPCFGFAIL-003), and a warning otherwise. A partial failure that leaves every rule with a verdict is a warning for the entity. A run whose context is cancelled or whose deadline passes returns what it has judged, and each rule it never handed to the provider is `RE008`, an Error when `fail_on` names its enforced state (SPCFGFAIL-005) and a warning otherwise; a rule handed to the provider that got no verdict, as when the context ends during the call, is `RE002`, so a stopped run never passes with a `fail_on` rule unjudged. Block merge if `fail_on` conditions are met.
8. Check each evaluated Draft override against the inherited rule it overrides (RUL-023), when the provider implements `ruleeval.ConflictChecker`. The two rules conflict when code that follows the Draft would violate the inherited rule. Each conflict is a warning (`RE007`) that never blocks, whatever `fail_on` says; a failed check is `RE002`. The answer depends on the two rules alone, so it is cached under what the check sends (the Draft with its notes and the overridden rule, as in §8.4), the model and the conflict prompt version, never the diff. A Draft that supersedes a Published override, whose target that override already replaces, is not checked: the inherited rule is no longer in force there.

**Overrides.** An overriding rule is sent with the inherited rule it overrides, its ID, revision and body, as context (RUL-020), and that context is part of its cache key. A Published or Implemented override is marked `overrides`: it replaces the inherited rule for its entity, which is not sent. A Draft override is marked `proposes to override`: it replaces nothing, and the inherited rule is sent and judged on its own as well (RUL-018), unless another rule of the entity already replaces it, which the mark then says. Any other override that replaces nothing, such as a Retired one when `evaluate_on` asks for it, is marked `overrides, without replacing`. A rule whose enforced state differs from its state shows both, as `state: P (enforced as I)`.

**Local scope.** A rule of a source with scope `local` applies only to the files within the directory tree of that source (SPCFGSRC-005), and that is a limit, not a hint to the model (SPCFGSRC-005/01). The evaluator reads the source's directory from `RuleInput.Source`, relative to the root of the repository whose paths the diff gives (`strspc check` labels a local source that way, `./` for the root), and the paths of the diff from its file headers: both sides of every file, so a file deleted from the directory, or renamed or copied into or out of it, reaches it; hunks are skipped by their line counts, so a changed line that reads like a header is not taken for one. A path is under the directory when it is the directory or starts with it and a `/`, so `services/billing-old/` is not under `services/billing/`. A `---`/`+++` side is read only with git's default prefix, `a/` for the old side and `b/` for the new one, or as `/dev/null`: under `diff.mnemonicPrefix` (`i/`, `w/`, …) or `diff.noprefix`, or in a plain `diff -u`, a side can't tell its prefix from a real directory, so such a diff is unreadable here. A header-only file diff (binary, mode change) is read from its `diff --git` line when it names one path on both sides, with the default prefixes or none. When no path is under it, the rule is `not_applicable` with a confidence of 1 and an explanation saying the scope decided it; it gets `EventOutOfScope`, carrying that verdict so that a caller that records the provider's verdicts records it too, no cache lookup (a verdict cached before the scope was enforced is never served) and no request for its verdict, so it adds nothing to `Usage`, and it is not cached. A Draft override among them is still checked against the rule it overrides (step 8), a question about the two rules, not the diff. A rule the diff does reach is sent as before, with the whole diff: the diff prompt takes the diff it shows for the whole change, so showing only the directory's hunks would make a change the rule needs elsewhere look missing. A source that is the root reaches every file. The evaluator decides nothing when it can't be sure: a diff whose file headers or hunks it cannot read (a hunk count that doesn't parse or doesn't match its lines, a header cut short after one side, a side without the default prefix), or a source it can't place in the repository (empty, remote, absolute, leaving the root, or holding a backslash or a drive letter). Such a rule goes to the provider, whose prompt still names the scope. An audit is limited the same way by the paths of its file set, and a rule whose directory holds some file of the set is sent the whole set. An `applies_to` note is text, not a path, and stays the provider's to apply.

**Triage.** With `evaluator.triage` set, the provider is wrapped (`src/ruleeval/triage`) so that a cheap evaluator answers first:

1. Every rule of the request is asked of the triage evaluator in one request, with the diff or the audit's file set: compliant, violated or not applicable.
2. A rule is cleared, with no request to the provider, when the triage evaluator chose compliant or not applicable and its probability of violation is under `threshold`. The verdict is its choice, with a confidence of 1 − P(violated) and an explanation naming the model and the probabilities. With `DetailCompliant` only not applicable is cleared, so no rule is promoted to Implemented on triage alone.
3. The other rules go to the provider in one batch, the rest of the request unchanged. Triage never reports a violation.
4. For each rule the provider judges violated, the triage evaluator is asked where (the file, or a directory when there are 255 files or more; then the hunk, or in an audit the 40-line range, when the file's probability is at least 0.5), what kind of violation it is, which note it breaks, and in a diff whether it is in added lines. The answers are appended to the explanation as hints, never as evidence. A probe failure keeps the verdicts and is an `RE002` warning, which keeps the result out of the cache.

A triage failure fails the batch with no fallback to the provider: its rules get `RE002`, and a missing key or a refused one (401, 403, 404) is `ErrUnavailable`, which stops the run. A rule the triage evaluator gives no answer for gets no verdict and `RE002`. The exception is a diff or file set too large for the triage evaluator (over Jev's 262,000-token long context), which it does not split: triage is skipped for that batch, and every rule goes to the provider, which splits it; a rule is then never cleared. Probes too large for it are skipped, without hints or an error. The cache key's model is both models (`jev-1.14.0+claude-haiku-5-5`) and its prompt version carries the triage question and probe versions and the threshold.

**Audit mode.** `Evaluator.Audit` judges rules against code as it stands, a set of files, instead of a change, which a gate needs before promoting a rule to Implemented. The flow is the one above with these differences:

- **The question.** An audit has its own system prompt: does the code comply with the rule? Something the rule requires that is missing from the code is a violation, where a diff only answers for what it changes.
- **The input.** Each file is sent in a `<file>` block naming its path, with its lines numbered, so evidence cites exact lines. The file set stands for the whole code the rules may need to see: what it leaves out counts as absent. A caller that narrows it, to some paths say, asserts that nothing outside them bears on the rules.
- **Large sets.** A file set too large for one request is audited in parts, a map-reduce. It is split by whole files; a file too large for one part is split into line ranges, each tag giving its range and the file's line count, and a line too large to send is reported like an oversize hunk.
  1. *Extract.* Each part, against each group of rules, judges nothing: it lists the findings its files hold for each rule, each with its file, line, excerpt and a short note, of kind `violation` (code that breaks the rule on its own) or `fact` (something the rule needs judged across files, such as what is defined and what meets a requirement). A response cut short by `max_tokens` is asked again for each half of the group.
  2. *Judge.* One request per group of rules carries the paths of the whole set, every part's findings for those rules and the rules, and no code. The findings stand for the whole code, so something a rule requires that no finding or path shows is missing, and a violation, as in a set that fits one request. Each verdict comes with its explanation, confidence and evidence, cited from the findings. A judgement with a blank explanation or a confidence of 0 or less is no judgement: the rule is judged again, alone, once, and if that one is empty too it gets no verdict and `RE002`.

  A rule whose findings could not be collected from every part, or are too large to judge in one request, gets no verdict and `RE002`, which keeps the result out of the cache. A line too long to send is read by no part: it gets an `RE002` warning, which keeps the result out of the cache, and the judgement is told of it, so that nothing that could sit on it counts as missing. A set that would fit one request but for such a line is audited in parts all the same, so that the judgement is told of it: a single request always shows every file whole. When the list of paths is too long to give whole, the judgement is told how many it leaves off, and a file it does not name may still exist; every file was still read for findings.
- **Providers.** The provider must implement `ruleeval.Auditor`. `Audit` refuses any other with `ErrAuditUnsupported`, because a provider that ignored the files would judge an empty diff and pass every rule.
- **Cache.** An audit verdict is keyed on the file set (every path and content, in order) and on the audit prompt version, which also carries the diff prompt version it shares the rules block with. It never serves a diff verdict, nor the other way round.
- **Cache of parts.** When the cache also implements `ruleeval.BlobStore` (as the bbolt store does), the evaluator hands it to the provider with each audit, so that a set audited in parts is not read again whole when one file changes. The Claude provider keeps:
  1. *Per file and rule*, the findings the file holds for the rule, keyed on the rule (as in a verdict key), the file's path and content, the model and the audit prompt version. A group of rules reads only the files some rule of it has no findings of. A finding is kept with the file it names, matched exactly against the paths its part showed; when it names none of them, it is judged but nothing of that part is kept for the rule. Nothing is kept of a file with content no part shows, nor for a rule whose findings could not be collected from every part. A rule whose findings are too large to judge keeps them: they are complete, and a rerun reports the same warning without reading every file again.
  2. *Per rule*, its judgement, keyed on the rule and on exactly what its request carried for it: the audit scope and its findings. A rule whose findings and scope are unchanged is not judged again. An empty judgement is never kept, and one in the store reads as a miss.

  Findings are given to the judgement file by file in the order of the set, then those naming no file of their part, so the request does not depend on what was kept. A failing store reads as empty and is reported to the observer as `EventCacheError`; it never fails the audit nor keeps its verdicts out of the cache.
- **Standard Realms.** Their rules are not audited either (step 2). `RE005` and `RE006` report them, also for an empty file set. No verdict is not compliance: a gate must refuse a rule that got none.
- **Notices.** An empty file set reports `RE004`, and static-only mode `RE003`, before the provider is checked, since neither sends anything. Details (`WithDetail`) work as in step 6.

### 8.4 Local Mode (Pre-commit Hook, Free Tier)

- CLI tool: `strspc init`, `strspc check`, `strspc sync`.
- Resolved rules cached locally under `.strspc/cache/`; evaluation results in `.strspc/cache.db`, an embedded key-value store (no external database).
- Evaluation results are keyed on `(rule_id, rule_revision, rule_body, notes, source, scope, diff_hash, model, prompt_version)`, where `diff_hash` also carries the hash of the edited Rules sent with the diff (§8.3 step 5), since the same diff can leave a Rule with another body or other Notes, and `prompt_version` also carries the detail level when it isn't the default, and for the Claude provider the effort and the split configuration (input budget, rules per request, bytes per token): a part cannot report what may sit in another, so a verdict judged in parts must not serve a request that fits in one. In an audit, `diff_hash` is the file set's hash and `prompt_version` the audit prompt version (§8.3) — the same diff against the same rule skips re-evaluation, while a rule edit, model change or prompt revision invalidates the entry. A provider that cannot report its model and prompt version cannot be used with the cache. Entries expire after `cache.ttl`.
- If the cache file is locked by another process the check runs without a cache and says so; a corrupt cache file is recreated.
- The developer provides their own LLM via `.strspc/config.yaml`: an API key for Claude, OpenAI or OpenRouter, or a local Ollama server.
- Graceful degradation: if no LLM is configured, only JSON Schema validation runs (structural checks, no behavioral evaluation).

### 8.5 Cloud Mode (CI Action, Paid Tier)

- GitHub Action calls `api.steerspec.io/evaluate`.
- Sends: the diff, the resolved rule set references.
- SteerSpec cloud resolves rules, runs AI evaluation, returns results.
- Server-side caching across organizations using the same global rules.
- Dashboard: compliance trends, most-violated rules, per-repo status.

---

## 9. Self-Referential Bootstrapping

The Core Rule Set (`rules/core/`) contains entities that define the system itself:

| Entity | Sub-entity | Defines |
|--------|------------|---------|
| `ENT` | — | What an Entity is. |
| `ENT` | `ENTUQID` | Format of Entity Unique Identifiers. |
| `RUL` | — | What a Rule is, including immutability constraints. |
| `RUL` | `RULST` | Rule States and their transitions. |
| `RST` | — | What a Rule Set is. |
| `RST` | `RSTVRS` | Rule Set Version format. |
| `RST` | `RSTHSH` | Rule Set Hash requirements. |
| `RLIFRMT` | — | How Rule Identifiers are rendered. |
| `KWRD` | — | Key Word semantics (RFC-2119 derived: MUST, SHOULD, MAY, …). |
| `NTE` | — | What a Note is and how it relates to rules. |
| `RLM` | — | What a Realm is: namespace boundaries, identifiers, dependencies, cross-realm references. |
| `RLM` | `RLMMNFST` | Realm Manifest: identity, version, dependency declarations. |
| `SPCFG` | — | Consumer-side configuration (`.strspc/` directory and `config.yaml`). |
| `SPCFG` | `SPCFGSRC` | Rule Source entries in config.yaml. |
| `SPCFG` | `SPCFGEVAL` | Evaluator configuration. |
| `SPCFG` | `SPCFGCCH` | Cache configuration. |
| `SPCFG` | `SPCFGFAIL` | Fail condition configuration. |

The JSON Schema (`_schema/entity.v1.schema.json`) is the machine-readable expression of the entity rules. The config schema (`_schema/config.v1.schema.json`) is the machine-readable expression of the SPCFG rules. Changes to these schemas are governed by the same lifecycle: proposed as Draft, validated, published, implemented. The bootstrap schema (`_schema/bootstrap.schema.json`) and the realm schema (`_schema/realm.v1.schema.json`) are hand-maintained axioms — they are valid by convention, and everything else derives from them.

---

## 10. Glossary

| Term | Definition |
|------|------------|
| **Realm** | A namespace in which Entity Unique Identifiers are unique and Rule Identifier Format is consistent (RLM-001, RLM-002). Identified by reverse domain notation (RLM-023). Contains a `realm.json` manifest (RLM-004) and a `_schema/` directory (RLM-003). An Entity resides in exactly one Realm (RLM-007). See also: cross-realm references (RLM-024, RLM-025), Realm dependencies (RLM-005). |
| **Realm Manifest** | The `realm.json` file at a Realm's root declaring its identity, version, and dependencies (RLMMNFST). |
| **Configuration** | The `.strspc/` directory and its `config.yaml` manifest that declare which rules a project subscribes to and how they are enforced (SPCFG). |
| **Rule Source** | An entry in `config.yaml` specifying where rules are fetched from and their applicability scope (SPCFGSRC). |
| **Evaluator** | The AI provider configuration used for rule enforcement (SPCFGEVAL). |
| **Fail Condition** | A rule lifecycle state code that, when violated, causes enforcement failure (SPCFGFAIL). |
| **Cross-Realm Reference** | A qualified reference using `<realm-id>:<EUID>` format to identify an entity in another Realm (RLM-024). |
| **EUID** | Entity Unique Identifier. 3–18 upper-case letters A to Z and digits. |
| **Supersession** | The process of replacing an immutable rule with a new rule that declares `supersedes`. |
| **Canonical JSON** | JSON serialized with sorted keys and no extraneous whitespace, used as input for Blake3 hashing. |
| **Rule Set Hash** | Blake3 hash of the canonical JSON content of an entity file, used for fast-track change detection. |

