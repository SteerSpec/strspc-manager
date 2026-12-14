package rulediff

import (
	"strings"
	"testing"

	"github.com/SteerSpec/strspc-manager/src/entity"
	"github.com/SteerSpec/strspc-manager/src/result"
)

// The Notes of type `applies_to` on a Rule don't change in or after the change
// in which the Rule leaves Draft (NTE-048): none is added, none changes its
// content, and none is retyped to or from the type (NTE-048/03).
func TestRD036_AppliesToFreeze(t *testing.T) {
	note := func(rule, typ, content string, rev int) *entity.Note {
		return &entity.Note{
			ID: "TSTENT-009/01", RuleRef: rule, Type: typ, Content: content,
			AddedBy: "test@example.com", AddedAt: "2026-01-01", Revision: rev,
		}
	}
	const (
		draft     = "TSTENT-001"
		published = "TSTENT-002"
		scope     = "applies_to"
	)
	tests := []struct {
		name     string
		from, to *entity.Note
		publish  bool // TSTENT-001 goes from D to P in the change
		want     string
	}{
		{"added to a Draft rule", nil, note(draft, scope, "the API", 0), false, ""},
		{"revised on a Draft rule", note(draft, scope, "the API", 0), note(draft, scope, "the CLI", 1), false, ""},
		{"retyped on a Draft rule", note(draft, scope, "the API", 0), note(draft, "reference", "the API", 1), false, ""},
		{"added to a Published rule", nil, note(published, scope, "the API", 0), false, published},
		{"revised on a Published rule", note(published, scope, "the API", 0), note(published, scope, "the CLI", 1), false, published},
		{"retyped to applies_to on a Published rule", note(published, "clarification", "the API", 0), note(published, scope, "the API", 1), false, published},
		{"retyped from applies_to on a Published rule", note(published, scope, "the API", 0), note(published, "reference", "the API", 1), false, published},
		{"moved onto a Published rule", note(draft, scope, "the API", 0), note(published, scope, "the API", 0), false, published},
		{"moved off a Published rule", note(published, scope, "the API", 0), note(draft, scope, "the API", 0), false, published},
		{"added in the change that publishes", nil, note(draft, scope, "the API", 0), true, draft},
		{"revised in the change that publishes", note(draft, scope, "the API", 0), note(draft, scope, "the CLI", 1), true, draft},
		{"unchanged in the change that publishes", note(draft, scope, "the API", 0), note(draft, scope, "the API", 0), true, ""},
		{"unchanged on a Published rule", note(published, scope, "the API", 0), note(published, scope, "the API", 0), false, ""},
		{"added_by rewritten on a Published rule", note(published, scope, "the API", 0), &entity.Note{ID: "TSTENT-009/01", RuleRef: published, Type: scope, Content: "the API", AddedBy: "github:t", AddedAt: "2026-01-01"}, false, ""},
		{"other type added to a Published rule", nil, note(published, "rationale", "why", 0), false, ""},
		{"removed from a Published rule", note(published, scope, "the API", 0), nil, false, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			base := makeBase()
			if tt.from != nil {
				base.Notes = append(base.Notes, *tt.from)
			}
			head := makeHead(base)
			head.Notes = head.Notes[:1]
			if tt.to != nil {
				head.Notes = append(head.Notes, *tt.to)
			}
			if tt.publish {
				head.Rules[0].State = entity.StatePublished
			}
			var got []result.Diagnostic
			for _, d := range New().Diff(base, head).Diagnostics {
				if d.Code == "RD036" {
					got = append(got, d)
				}
			}
			if tt.want == "" {
				if len(got) != 0 {
					t.Fatalf("unexpected RD036: %v", got)
				}
				return
			}
			if len(got) != 1 {
				t.Fatalf("RD036 = %v, want one", got)
			}
			d := got[0]
			if d.Severity != result.Error || d.Path != "TSTENT/notes/TSTENT-009/01" {
				t.Errorf("got %+v, want an Error at TSTENT/notes/TSTENT-009/01", d)
			}
			for _, w := range []string{tt.want, "NTE-048"} {
				if !strings.Contains(d.Message, w) {
					t.Errorf("message %q lacks %q", d.Message, w)
				}
			}
		})
	}
}

// A contained Entity's rules are held to it too.
func TestRD036_ContainedEntity(t *testing.T) {
	sub := func() entity.File {
		return entity.File{
			Entity:  entity.Entity{ID: "SUB", Title: "Sub"},
			RuleSet: entity.RuleSet{Version: "0.1.0", Timestamp: "2026-01-01T00:00:00Z"},
			Rules:   []entity.Rule{{ID: "SUB-001", State: entity.StateImplemented, Body: "b", AddedBy: "test@example.com", AddedAt: "2026-01-01"}},
			Notes:   []entity.Note{},
		}
	}
	base := makeBase()
	base.SubEntities = []entity.File{sub()}
	head := makeHead(base)
	head.SubEntities = []entity.File{sub()}
	head.SubEntities[0].Notes = []entity.Note{{
		ID: "SUB-001/01", RuleRef: "SUB-001", Type: "applies_to", Content: "the API",
		AddedBy: "test@example.com", AddedAt: "2026-01-01",
	}}
	res := New().Diff(base, head)
	assertHasCode(t, res, "RD036")
	for _, d := range res.Diagnostics {
		if d.Code == "RD036" && d.Path != "TSTENT > SUB/notes/SUB-001/01" {
			t.Errorf("path = %q", d.Path)
		}
	}
}
