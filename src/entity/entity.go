// Package entity defines the shared domain types for SteerSpec entity files
// and Realm manifests. All modules in strspc-manager operate on these types.
package entity

// File represents a SteerSpec entity file conforming to entity.v1.schema.json.
type File struct {
	// Schema is the $schema URI the file declares; it must name the entity.v1
	// schema.
	Schema string `json:"$schema"`
	// Entity holds the identity and metadata of the entity the file describes.
	Entity Entity `json:"entity"`
	// RuleSet carries the version, timestamp and integrity hash of the rule
	// set.
	RuleSet RuleSet `json:"rule_set"`
	// Rules lists the rules owned directly by this entity, in file order.
	Rules []Rule `json:"rules"`
	// SubEntities holds nested entity files whose Parent is this entity.
	SubEntities []File `json:"sub_entities,omitempty"`
	// Notes lists the annotations attached to rules of this entity.
	Notes []Note `json:"notes"`
}

// Entity holds the identity and metadata for a SteerSpec entity.
type Entity struct {
	// ID is the unique entity identifier, 3 to 18 characters long.
	ID string `json:"id"`
	// Title is the human-readable name of the entity.
	Title string `json:"title"`
	// Description is an optional free-text summary of the entity's purpose.
	Description string `json:"description,omitempty"`
	// Parent is the ID of the containing entity; empty for a top-level entity.
	Parent string `json:"parent,omitempty"`
	// Inherits is the identifier of the entity whose rule set this entity
	// inherits (ENT-006): a short EUID in-realm or <realm-id>:<EUID> across
	// realms; empty when the entity inherits nothing.
	Inherits string `json:"inherits,omitempty"`
	// Visibility limits who may inherit the entity and override its rules
	// (ENT-011): one of the Visibility* constants, or empty when the entity
	// takes the default (see EffectiveVisibility).
	Visibility string `json:"visibility,omitempty"`
	// Standards lists the external standards the entity cites (ENT-017). They
	// apply to the entity and the entities it contains, and an inheriting
	// entity does not receive them (STDREF-009). It stays omitted when empty,
	// so files that declare none keep their bytes and hash.
	Standards []StandardRef `json:"standards,omitempty"`
}

// RuleSet holds versioning and integrity metadata for an entity's rule set.
type RuleSet struct {
	// Version is the semantic version of the rule set.
	Version string `json:"version"`
	// Timestamp is the RFC 3339 UTC time of the last change to the rule set.
	Timestamp string `json:"timestamp"`
	// Hash is the blake3:<hex> hash of the canonical file content, or nil when
	// not yet computed.
	Hash *string `json:"hash"`
}

// Rule represents a single rule within an entity.
type Rule struct {
	// ID is the rule identifier in <PREFIX>-<NNN> form.
	ID string `json:"id"`
	// Revision is the edit counter of the rule; it starts at 0 and grows by one
	// per edit.
	Revision int `json:"revision"`
	// State is the lifecycle state code of the rule, one of the State*
	// constants.
	State string `json:"state"`
	// Body is the normative text of the rule.
	Body string `json:"body"`
	// AddedBy names the author who added the rule.
	AddedBy string `json:"added_by"`
	// AddedAt is the YYYY-MM-DD date the rule was added.
	AddedAt string `json:"added_at"`
	// Supersedes is the ID of the rule this rule replaces, or nil when it
	// replaces none.
	Supersedes *string `json:"supersedes"`
	// Overrides is the ID of the inherited rule this rule replaces within the
	// inheriting entity's effective rule set (RUL-009), short or
	// realm-qualified, or nil when it overrides none. Unlike Supersedes it is
	// omitted when nil, so files without overrides keep their bytes and hash.
	Overrides *string `json:"overrides,omitempty"`
	// Clause names the clause of an external standard the rule transcribes
	// (RUL-015). Only a Standard Realm's rules have one, though an Abandoned,
	// Retired or Terminated rule elsewhere may keep it (RUL-017). It stays
	// omitted when empty, so files without it keep their bytes and hash.
	Clause string `json:"clause,omitempty"`
	// Profiles lists the profiles of its Standard Realm the rule belongs to
	// (RUL-016). As for Clause, an Abandoned, Retired or Terminated rule of
	// another Realm may keep them (RUL-017). It stays omitted when empty.
	Profiles []string `json:"profiles,omitempty"`
}

// Note represents an annotation attached to a specific rule.
type Note struct {
	// ID is the note identifier in <rule_id>/<NN> form.
	ID string `json:"id"`
	// RuleRef is the ID of the rule the note is attached to.
	RuleRef string `json:"rule_ref"`
	// Type is the note kind, such as rationale, example, counter_example,
	// applies_to or clarification.
	Type string `json:"type"`
	// Content is the free-text body of the note.
	Content string `json:"content"`
	// AddedBy names the author who added the note.
	AddedBy string `json:"added_by"`
	// AddedAt is the YYYY-MM-DD date the note was added.
	AddedAt string `json:"added_at"`
	// Revision is the edit counter of the note; it is 0 when the note is
	// added and grows by one per change to its content or type.
	Revision int `json:"revision"`
}

// RealmFile represents a SteerSpec Realm manifest (realm.json).
type RealmFile struct {
	// Schema is the $schema URI the manifest declares; it must name the
	// realm.v1 schema.
	Schema string `json:"$schema"`
	// Realm holds the identity and version of the Realm the manifest describes.
	Realm RealmMeta `json:"realm"`
	// Dependencies lists the other Realms this Realm depends on, each pinned to
	// a version.
	Dependencies []RealmDep `json:"dependencies,omitempty"`
	// SubRealms lists the subdirectory names of child Realms, if any.
	SubRealms []string `json:"sub_realms,omitempty"`
	// RuleIdentifierFormat overrides the RLIFRMT rule identifier rendering
	// defaults (RLM-002, RLMMNFST-004); nil keeps them, or for a sub-realm
	// means the parent's format applies (RLM-015).
	RuleIdentifierFormat *RuleIdentifierFormat `json:"rule_identifier_format,omitempty"`
	// Notes lists the Realm Notes (RLMMNFST-012, NTE-029). It stays omitted
	// when empty, so a manifest declaring none keeps its bytes.
	Notes []RealmNote `json:"notes,omitempty"`
	// Hash is the blake3:<hex> hash of the manifest without its hash field
	// (RLMMNFST-013), which every manifest has; realm-lint reports one without
	// (RM037). Empty, and then omitted, when the manifest has none.
	Hash string `json:"hash,omitempty"`
}

// RealmNote is a Note stored in a Realm manifest rather than attached to a
// rule (NTE-029).
type RealmNote struct {
	// ID is the note identifier in REALM/NNN form (NTE-030).
	ID string `json:"id"`
	// Type is one of exclusion, rationale, clarification or reference
	// (NTE-031).
	Type string `json:"type"`
	// Ref is the <id>:<clause> an exclusion excludes (NTE-034), kept when
	// the exclusion is withdrawn by retyping it to reference (NTE-035); empty
	// on any other note.
	Ref string `json:"ref,omitempty"`
	// Content is the free-text body of the note.
	Content string `json:"content"`
	// AddedBy names the author who added the note.
	AddedBy string `json:"added_by"`
	// AddedAt is the YYYY-MM-DD date the note was added.
	AddedAt string `json:"added_at"`
	// Revision is the edit counter of the note; it is 0 when the note is
	// added.
	Revision int `json:"revision"`
}

// Attribution credits the source of a Realm's content (RLMMNFST-011).
type Attribution struct {
	// Text is the attribution statement.
	Text string `json:"text"`
	// URL is the absolute http or https URL of the source.
	URL string `json:"url"`
}

// DependsOn reports whether the manifest declares a dependency on the Realm
// with the given ID. A sub-realm that depends on dev.steerspec.core pins its
// own schemas; one that doesn't uses its parent's (RLM-014).
func (rf *RealmFile) DependsOn(realmID string) bool {
	for _, d := range rf.Dependencies {
		if d.RealmID == realmID {
			return true
		}
	}
	return false
}

// RuleIdentifierFormat is a Realm's rule_identifier_format setting. It only
// changes how a rule identifier is rendered, never the stored "<EUID>-<NNN>"
// form (RLIFRMT-008). An empty field falls back to its RLIFRMT default.
type RuleIdentifierFormat struct {
	// Brackets is the opening and closing pair: "(,)", "{,}" or "[,]"
	// (RLIFRMT-002).
	Brackets string `json:"brackets,omitempty"`
	// EUIDPosition places the Entity Unique Identifier at the "opening" or
	// "closing" part of the identifier; the Rule Set Unique Number takes the
	// other one (RLIFRMT-003, RLIFRMT-004).
	EUIDPosition string `json:"euid_position,omitempty"`
	// IDSplitter separates the EUID and the number: "-" or "_" (RLIFRMT-005).
	IDSplitter string `json:"id_splitter,omitempty"`
	// RevisionSplitter precedes the revision: "." or "#" (RLIFRMT-006).
	RevisionSplitter string `json:"revision_splitter,omitempty"`
	// StateSplitter precedes the state: "/", "\" or "|" (RLIFRMT-007).
	StateSplitter string `json:"state_splitter,omitempty"`
}

// KindStandard is the kind of a Standard Realm, the only value a manifest may
// declare (RLMMNFST-015).
const KindStandard = "standard"

// RealmMeta holds the identity and versioning for a Realm.
type RealmMeta struct {
	// ID is the Realm identifier.
	ID string `json:"id"`
	// Title is the human-readable name of the Realm.
	Title string `json:"title"`
	// Version is the semantic version of the Realm.
	Version string `json:"version"`
	// Language is the Realm's natural language (RLMMNFST-006), whose only
	// value is `en` (RLMMNFST-017).
	// Empty means `en` for a top-level Realm (RLM-021), and the parent's
	// language for a sub-realm (RLM-018), which leaves it out (RLM-022). It stays
	// omitted when empty, because the schema rejects an empty value.
	Language string `json:"language,omitempty"`
	// Standards lists the external standards the Realm cites (RLMMNFST-007).
	// It stays omitted when empty, so a manifest declaring none keeps its
	// bytes.
	Standards []StandardRef `json:"standards,omitempty"`
	// Kind is the Realm's kind (RLMMNFST-008): KindStandard (RLMMNFST-015), or
	// empty for a code Realm (RLMMNFST-009).
	Kind string `json:"kind,omitempty"`
	// License is the license of the Realm's content (RLMMNFST-010): an SPDX
	// license identifier or a LicenseRef- identifier (RLMMNFST-016, RM031).
	License string `json:"license,omitempty"`
	// Attribution credits the source of the Realm's content (RLMMNFST-011);
	// nil when the manifest has none.
	Attribution *Attribution `json:"attribution,omitempty"`
	// Edition names the edition of the standard a Standard Realm transcribes
	// (STDRLM-002).
	Edition string `json:"edition,omitempty"`
	// Profiles lists, in order, the profile names a Standard Realm's rules may
	// declare (STDRLM-004).
	Profiles []string `json:"profiles,omitempty"`
	// Contributors lists the Realm's contributors (CTRB-004). A sub-realm
	// uses its parent's (CTRB-006). It stays omitted when empty, so a
	// manifest declaring none keeps its bytes.
	Contributors []Contributor `json:"contributors,omitempty"`
}

// RealmDep declares a dependency on another Realm.
type RealmDep struct {
	// RealmID is the identifier the dependency's own manifest must declare.
	RealmID string `json:"realm_id"`
	// Version is the exact version the dependency's own manifest must declare.
	Version string `json:"version"`
	// Source is where the dependency is fetched from: a path relative to the
	// manifest directory or a github:// reference.
	Source string `json:"source,omitempty"`
}
