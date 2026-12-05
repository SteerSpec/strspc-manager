package realmresolve

import (
	"testing"

	"github.com/SteerSpec/strspc-manager/src/entity"
	"github.com/SteerSpec/strspc-manager/src/inherit"
	"github.com/SteerSpec/strspc-manager/src/result"
)

// A Retired rule is out of force (GH #453 4.1), as Abandoned and Terminated
// ones are, so it is not live.
func TestIsLive_RetiredIsOutOfForce(t *testing.T) {
	for state, want := range map[string]bool{
		entity.StateDraft: true, entity.StatePublished: true, entity.StateImplemented: true,
		entity.StateRetired: false, entity.StateAbandoned: false, entity.StateTerminated: false,
	} {
		if got := isLive(entity.Rule{ID: "E-001", State: state}, nil); got != want {
			t.Errorf("isLive(%s) = %v, want %v", state, got, want)
		}
	}
}

// RR015 and RR016 no longer run on a Retired overriding rule: it overrides
// nothing once out of force.
func TestCheckOverrides_SkipsRetired(t *testing.T) {
	target := "BASE-001"
	child := inherit.Hop{Entity: &entity.File{
		Entity: entity.Entity{ID: "KID"}, // inherits nothing: a live override is RR015
		Rules:  []entity.Rule{{ID: "KID-001", State: entity.StateRetired, Overrides: &target}},
	}}
	res := &result.Result{}
	checkOverrides(child, nil, nil, "kid.json", res)
	if len(res.Diagnostics) != 0 {
		t.Errorf("got %v, want none for a Retired override", res.Diagnostics)
	}
	child.Entity.Rules[0].State = entity.StateImplemented
	checkOverrides(child, nil, nil, "kid.json", res)
	if len(res.Diagnostics) != 1 || res.Diagnostics[0].Code != "RR015" {
		t.Errorf("got %v, want one RR015 for an Implemented override", res.Diagnostics)
	}
}

// notLive names the Retired state as it names Abandoned and Terminated.
func TestNotLive_NamesRetired(t *testing.T) {
	n := &node{entities: map[string]*entity.File{}}
	s := &chainState{superseded: map[*node]map[string]bool{}}
	if got, want := s.notLive(n, entity.Rule{ID: "E-001", State: entity.StateRetired}), "rule E-001 is Retired"; got != want {
		t.Errorf("notLive = %q, want %q", got, want)
	}
	// A rule in force that another rule supersedes is named superseded. A new
	// node, as notLive caches each node's superseded rules.
	old := "E-001"
	n = &node{entities: map[string]*entity.File{}}
	n.entities["E"] = &entity.File{Rules: []entity.Rule{{ID: "E-001", State: entity.StateImplemented}, {ID: "E-002", State: entity.StatePublished, Supersedes: &old}}}
	if got, want := s.notLive(n, n.entities["E"].Rules[0]), "rule E-001 is superseded"; got != want {
		t.Errorf("notLive = %q, want %q", got, want)
	}
}
