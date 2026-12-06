package entityops

import (
	"fmt"
	"slices"

	"github.com/SteerSpec/strspc-manager/src/entity"
)

// PromoteRule advances a rule: D→P or P→I. A rule that declares `overrides`
// enters Published only with an `override_ack` note acknowledging its current
// revision (RUL-022). It doesn't know the Realm: use PromoteRuleWith for a
// Standard Realm's rule.
func PromoteRule(f *entity.File, ruleID string) error {
	return promote(f, ruleID, false)
}

// PromoteOptions holds the Realm a rule is promoted in.
type PromoteOptions struct {
	// Realm is the manifest of the Realm holding the entity, as for
	// SupersedeOptions.Realm. Only its kind is read.
	Realm *entity.RealmMeta
}

// PromoteRuleWith is PromoteRule knowing the Realm. In a Standard Realm, a
// rule doesn't enter Implemented (STDRLM-010), as its rules aren't evaluated
// against code, and a rule that supersedes another enters Published only with
// the rule it supersedes entering Terminated in the same change (STDRLM-013).
// That rule must be Published (STDRLM-017), as rule-diff's RD030 requires of
// a fix that leaves Draft, so any other state refuses the promotion. Elsewhere
// it is PromoteRule.
func PromoteRuleWith(f *entity.File, ruleID string, opts PromoteOptions) error {
	return promote(f, ruleID, opts.Realm != nil && opts.Realm.Kind == entity.KindStandard)
}

// promote is PromoteRule, with the Standard Realm checks when standard is set.
func promote(f *entity.File, ruleID string, standard bool) error {
	r, err := findRule(f, ruleID)
	if err != nil {
		return err
	}

	var target string
	switch r.State {
	case entity.StateDraft:
		target = entity.StatePublished
	case entity.StatePublished:
		target = entity.StateImplemented
	default:
		return fmt.Errorf("rule %q is in state %q: cannot promote", ruleID, r.State)
	}

	if err := entity.ValidateTransition(r.State, target); err != nil {
		return err
	}
	if target == entity.StatePublished && r.Overrides != nil && *r.Overrides != "" &&
		!entity.HasOverrideAck(f.Notes, ruleID, r.Revision) {
		return fmt.Errorf("rule %q overrides %s: add an override_ack note whose content is its revision, %d, before publishing it (RUL-022)",
			ruleID, *r.Overrides, r.Revision)
	}

	var superseded *entity.Rule // terminated in the same change (STDRLM-013)
	if standard {
		if target == entity.StateImplemented {
			return fmt.Errorf("rule %q is a Standard Realm's: it stays Published, as a Rule of a Standard Realm MUST NOT enter Implemented (STDRLM-010)", ruleID)
		}
		if r.Supersedes != nil && *r.Supersedes != "" {
			if superseded, err = findRule(f, *r.Supersedes); err != nil {
				return fmt.Errorf("rule %q supersedes %w", ruleID, err)
			}
			if superseded.State != entity.StatePublished {
				return fmt.Errorf("rule %q supersedes %q, which is in state %q: a Standard Realm's fix supersedes only a Published rule (STDRLM-017), which enters Terminated when the fix enters Published (STDRLM-013)", ruleID, superseded.ID, superseded.State)
			}
		}
	}

	// Compute the new version first, so that a version that does not parse
	// fails before anything is edited.
	v, err := BumpMinor(f.RuleSet.Version)
	if err != nil {
		return fmt.Errorf("bumping version: %w", err)
	}

	r.State = target
	if superseded != nil {
		superseded.State = entity.StateTerminated
	}
	f.RuleSet.Version = v
	if err := UpdateMeta(f); err != nil {
		return fmt.Errorf("updating metadata: %w", err)
	}
	return nil
}

// RetireRule advances a rule: I→R or R→T.
func RetireRule(f *entity.File, ruleID string) error {
	r, err := findRule(f, ruleID)
	if err != nil {
		return err
	}

	var target string
	switch r.State {
	case entity.StateImplemented:
		target = entity.StateRetired
	case entity.StateRetired:
		target = entity.StateTerminated
	case entity.StatePublished:
		return fmt.Errorf("rule %q is in state %q: cannot retire; a superseded Published rule goes to Terminated with TerminateRule (RULST-012)", ruleID, r.State)
	default:
		return fmt.Errorf("rule %q is in state %q: cannot retire", ruleID, r.State)
	}

	if err := entity.ValidateTransition(r.State, target); err != nil {
		return err
	}

	// Compute the new version first, so that a version that does not parse
	// fails before anything is edited.
	v, err := BumpMinor(f.RuleSet.Version)
	if err != nil {
		return fmt.Errorf("bumping version: %w", err)
	}

	r.State = target
	f.RuleSet.Version = v
	if err := UpdateMeta(f); err != nil {
		return fmt.Errorf("updating metadata: %w", err)
	}
	return nil
}

// TerminateRule moves a rule to Terminated: P→T or R→T. A Published rule may
// go to Terminated only once a rule of the same entity that supersedes it is
// Published or later (RULST-012): a Published rule's text can't be edited, so a
// wrong text is fixed by a superseding rule, and the old rule, never in force,
// skips Retired. R→T is the same move as RetireRule makes from Retired.
// It doesn't know the Realm: use TerminateRuleWith for a Standard Realm's rule.
func TerminateRule(f *entity.File, ruleID string) error {
	return terminate(f, ruleID, false)
}

// TerminateOptions holds the Realm a rule is terminated in.
type TerminateOptions struct {
	// Realm is the manifest of the Realm holding the entity, as for
	// PromoteOptions.Realm. Only its kind is read.
	Realm *entity.RealmMeta
}

// TerminateRuleWith is TerminateRule knowing the Realm. In a Standard Realm a
// Published rule goes to Terminated with no rule that supersedes it: its rules
// never become Implemented (STDRLM-010), so it could not end otherwise (GH #453
// item 4.5). Elsewhere it is TerminateRule.
func TerminateRuleWith(f *entity.File, ruleID string, opts TerminateOptions) error {
	return terminate(f, ruleID, opts.Realm != nil && opts.Realm.Kind == entity.KindStandard)
}

// terminate is TerminateRule, with no successor needed for P→T when standard
// is set.
func terminate(f *entity.File, ruleID string, standard bool) error {
	r, err := findRule(f, ruleID)
	if err != nil {
		return err
	}

	switch r.State {
	case entity.StatePublished:
		if !standard {
			if err := entity.ValidateSupersededTermination(ruleID, slices.Values(f.Rules)); err != nil {
				return err
			}
		}
	case entity.StateRetired:
		if err := entity.ValidateTransition(r.State, entity.StateTerminated); err != nil {
			return err
		}
	default:
		if standard {
			return fmt.Errorf("rule %q is in state %q: only a Published rule that is superseded, a Published rule of a Standard Realm, or a Retired rule can be terminated", ruleID, r.State)
		}
		return fmt.Errorf("rule %q is in state %q: only a Published rule that is superseded, or a Retired rule, can be terminated", ruleID, r.State)
	}

	// Compute the new version first, so that a version that does not parse
	// fails before anything is edited.
	v, err := BumpMinor(f.RuleSet.Version)
	if err != nil {
		return fmt.Errorf("bumping version: %w", err)
	}

	r.State = entity.StateTerminated
	f.RuleSet.Version = v
	if err := UpdateMeta(f); err != nil {
		return fmt.Errorf("updating metadata: %w", err)
	}
	return nil
}

// AbandonRule transitions a Draft rule to Abandoned (D→A).
func AbandonRule(f *entity.File, ruleID string) error {
	r, err := findRule(f, ruleID)
	if err != nil {
		return err
	}

	if r.State != entity.StateDraft {
		return fmt.Errorf("rule %q is in state %q: only Draft rules can be abandoned", ruleID, r.State)
	}

	if err := entity.ValidateTransition(r.State, entity.StateAbandoned); err != nil {
		return err
	}

	// Compute the new version first, so that a version that does not parse
	// fails before anything is edited.
	v, err := BumpPatch(f.RuleSet.Version)
	if err != nil {
		return fmt.Errorf("bumping version: %w", err)
	}

	r.State = entity.StateAbandoned
	f.RuleSet.Version = v
	if err := UpdateMeta(f); err != nil {
		return fmt.Errorf("updating metadata: %w", err)
	}
	return nil
}
