package rulediff

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/SteerSpec/strspc-manager/src/entity"
	"github.com/SteerSpec/strspc-manager/src/result"
)

// citeRule is a rule of entity file JSON for the citation tests.
func citeRule(id, state string, rev int, body string) entity.Rule {
	return entity.Rule{ID: id, State: state, Revision: rev, Body: body, AddedBy: "github:test"}
}

// citeNote is a note on rule, numbered nn.
func citeNote(rule, nn, content string) entity.Note {
	return entity.Note{ID: rule + "/" + nn, RuleRef: rule, Type: "rationale", Content: content, AddedBy: "github:test"}
}

// citeFile returns the JSON of an entity file.
func citeFile(t *testing.T, id string, rules []entity.Rule, notes ...entity.Note) string {
	t.Helper()
	data, err := json.Marshal(entity.File{Entity: entity.Entity{ID: id}, Rules: rules, Notes: notes})
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// RD034 lists, as Info, the unchanged notes and rule bodies of the Realm tree
// that cite a rule the change moved, so the reviewer can reread them (gh #434).
func TestCompareRealms_CitersOfChangedRule(t *testing.T) {
	const cited = "RUL-001"
	baseRUL := func(t *testing.T) string {
		return citeFile(t, "RUL", []entity.Rule{citeRule(cited, "D", 0, "A Rule MUST hold.")})
	}
	// citer is an entity whose rule body and note cite RUL-001.
	citer := func(t *testing.T, body, note string) string {
		return citeFile(t, "NTE", []entity.Rule{citeRule("NTE-001", "P", 0, body)}, citeNote("NTE-001", "01", note))
	}
	plainCiter := func(t *testing.T) string { return citer(t, "As RUL-001 says.", "See RUL-001.") }

	tests := []struct {
		name         string
		base, head   func(t *testing.T) tree
		opts         []Option
		noBase       bool
		wantMessages []string
	}{
		{
			name: "body change: unchanged body and note are listed",
			base: func(t *testing.T) tree {
				return tree{"realm.json": codeRealm, "RUL.json": baseRUL(t), "NTE.json": plainCiter(t)}
			},
			head: func(t *testing.T) tree {
				return tree{"realm.json": codeRealm, "RUL.json": citeFile(t, "RUL", []entity.Rule{citeRule(cited, "D", 1, "A Rule MUST hold, now.")}), "NTE.json": plainCiter(t)}
			},
			wantMessages: []string{
				"the body of rule NTE-001 cites RUL-001, whose body changed (r0 to r1): check that it still reads right",
				"note NTE-001/01 cites RUL-001, whose body changed (r0 to r1): check that it still reads right",
			},
		},
		{
			name: "retired",
			base: func(t *testing.T) tree {
				return tree{"realm.json": codeRealm, "RUL.json": citeFile(t, "RUL", []entity.Rule{citeRule(cited, "I", 0, "x")}), "NTE.json": citer(t, "No citation.", "See RUL-001.")}
			},
			head: func(t *testing.T) tree {
				return tree{"realm.json": codeRealm, "RUL.json": citeFile(t, "RUL", []entity.Rule{citeRule(cited, "R", 0, "x")}), "NTE.json": citer(t, "No citation.", "See RUL-001.")}
			},
			wantMessages: []string{"note NTE-001/01 cites RUL-001, which is now Retired: check that it still reads right"},
		},
		{
			name: "terminated and superseded",
			base: func(t *testing.T) tree {
				return tree{"realm.json": codeRealm, "RUL.json": citeFile(t, "RUL", []entity.Rule{citeRule(cited, "P", 0, "x")}), "NTE.json": citer(t, "No citation.", "See RUL-001.")}
			},
			head: func(t *testing.T) tree {
				next := citeRule("RUL-002", "P", 0, "y")
				next.Supersedes = new(cited)
				return tree{"realm.json": codeRealm, "RUL.json": citeFile(t, "RUL", []entity.Rule{citeRule(cited, "T", 0, "x"), next}), "NTE.json": citer(t, "No citation.", "See RUL-001.")}
			},
			wantMessages: []string{"note NTE-001/01 cites RUL-001, which is now Terminated and which RUL-002 supersedes: check that it still reads right"},
		},
		{
			name: "a changed citer is left out, as its author looked",
			base: func(t *testing.T) tree {
				return tree{"realm.json": codeRealm, "RUL.json": baseRUL(t), "NTE.json": plainCiter(t)}
			},
			head: func(t *testing.T) tree {
				ent := citeFile(t, "NTE", []entity.Rule{citeRule("NTE-001", "D", 0, "As RUL-001 says, still.")}, entity.Note{ID: "NTE-001/01", RuleRef: "NTE-001", Type: "rationale", Content: "See RUL-001, still.", AddedBy: "github:test", Revision: 1})
				return tree{"realm.json": codeRealm, "RUL.json": citeFile(t, "RUL", []entity.Rule{citeRule(cited, "D", 1, "New.")}), "NTE.json": ent}
			},
		},
		{
			name: "a dead citer is left out",
			base: func(t *testing.T) tree {
				return tree{"realm.json": codeRealm, "RUL.json": baseRUL(t), "NTE.json": citeFile(t, "NTE", []entity.Rule{citeRule("NTE-001", "R", 0, "As RUL-001 says.")}, citeNote("NTE-001", "01", "See RUL-001."))}
			},
			head: func(t *testing.T) tree {
				return tree{"realm.json": codeRealm, "RUL.json": citeFile(t, "RUL", []entity.Rule{citeRule(cited, "D", 1, "New.")}), "NTE.json": citeFile(t, "NTE", []entity.Rule{citeRule("NTE-001", "R", 0, "As RUL-001 says.")}, citeNote("NTE-001", "01", "See RUL-001."))}
			},
		},
		{
			name: "an unchanged rule is not reported",
			base: func(t *testing.T) tree {
				return tree{"realm.json": codeRealm, "RUL.json": baseRUL(t), "NTE.json": plainCiter(t)}
			},
			head: func(t *testing.T) tree {
				return tree{"realm.json": codeRealm, "RUL.json": baseRUL(t), "NTE.json": citer(t, "As RUL-001 says.", "See RUL-001 again.")}
			},
		},
		{
			name: "a sub-realm is in the tree; another top-level Realm and a dependency are not",
			base: func(t *testing.T) tree {
				return tree{
					"realm.json": codeParent, "RUL.json": baseRUL(t),
					childManifest: codeChild, "app/NTE.json": citer(t, "As a.b:RUL-001 says, and RUL-001 too.", "See dev.other:RUL-001."),
					"other/realm.json": `{"realm":{"id":"x.y"}}`, "other/NTE.json": plainCiter(t),
				}
			},
			head: func(t *testing.T) tree {
				return tree{
					"realm.json": codeParent, "RUL.json": citeFile(t, "RUL", []entity.Rule{citeRule(cited, "D", 1, "New.")}),
					childManifest: codeChild, "app/NTE.json": citer(t, "As a.b:RUL-001 says, and RUL-001 too.", "See dev.other:RUL-001."),
					"other/realm.json": `{"realm":{"id":"x.y"}}`, "other/NTE.json": plainCiter(t),
				}
			},
			wantMessages: []string{"the body of rule NTE-001 cites RUL-001, whose body changed (r0 to r1): check that it still reads right"},
		},
		{
			name: "a Realm Note is listed, also under strict",
			base: func(t *testing.T) tree {
				return tree{"realm.json": `{"realm":{"id":"a.b"},"notes":[{"id":"REALM/001","type":"rationale","content":"Mind RUL-001.","added_by":"github:test","revision":0}]}`, "RUL.json": baseRUL(t)}
			},
			head: func(t *testing.T) tree {
				return tree{"realm.json": `{"realm":{"id":"a.b","version":"0.2.0"},"notes":[{"id":"REALM/001","type":"rationale","content":"Mind RUL-001.","added_by":"github:test","revision":0}]}`, "RUL.json": citeFile(t, "RUL", []entity.Rule{citeRule(cited, "D", 1, "New.")})}
			},
			opts:         []Option{WithStrict(true)},
			wantMessages: []string{"Realm Note REALM/001 cites RUL-001, whose body changed (r0 to r1): check that it still reads right"},
		},
		{
			name: "a body citing its own rule is left out",
			base: func(t *testing.T) tree {
				return tree{"realm.json": codeRealm, "RUL.json": citeFile(t, "RUL", []entity.Rule{citeRule(cited, "P", 0, "RUL-001 holds.")}), "NTE.json": citer(t, "No citation.", "See RUL-001.")}
			},
			head: func(t *testing.T) tree {
				next := citeRule("RUL-002", "D", 0, "y")
				next.Supersedes = new(cited)
				return tree{"realm.json": codeRealm, "RUL.json": citeFile(t, "RUL", []entity.Rule{citeRule(cited, "P", 0, "RUL-001 holds."), next}), "NTE.json": citer(t, "No citation.", "See RUL-001.")}
			},
			wantMessages: []string{"note NTE-001/01 cites RUL-001, which RUL-002 supersedes: check that it still reads right"},
		},
		{
			name: "a one-component qualifier names another Realm, not the tree's rule",
			base: func(t *testing.T) tree {
				return tree{"realm.json": codeRealm, "RUL.json": baseRUL(t), "NTE.json": citer(t, "No citation.", "see:RUL-001")}
			},
			head: func(t *testing.T) tree {
				return tree{"realm.json": codeRealm, "RUL.json": citeFile(t, "RUL", []entity.Rule{citeRule(cited, "D", 1, "New.")}), "NTE.json": citer(t, "No citation.", "see:RUL-001")}
			},
		},
		{
			name: "a range cites the rules between its ends",
			base: func(t *testing.T) tree {
				return tree{"realm.json": codeRealm, "RUL.json": citeFile(t, "RUL", []entity.Rule{citeRule("RUL-000", "P", 0, "x"), citeRule(cited, "D", 0, "A Rule MUST hold."), citeRule("RUL-002", "P", 0, "y")}), "NTE.json": citer(t, "No citation.", "See RUL-000 to RUL-002.")}
			},
			head: func(t *testing.T) tree {
				return tree{"realm.json": codeRealm, "RUL.json": citeFile(t, "RUL", []entity.Rule{citeRule("RUL-000", "P", 0, "x"), citeRule(cited, "D", 1, "New."), citeRule("RUL-002", "P", 0, "y")}), "NTE.json": citer(t, "No citation.", "See RUL-000 to RUL-002.")}
			},
			wantMessages: []string{"note NTE-001/01 cites RUL-001, whose body changed (r0 to r1): check that it still reads right"},
		},
		{
			name: "Realm Notes are matched by manifest, as their IDs repeat",
			base: func(t *testing.T) tree {
				return tree{
					"realm.json":  `{"realm":{"id":"a.b"},"sub_realms":["app"],"notes":[{"id":"REALM/001","type":"rationale","content":"No citation.","added_by":"github:test","revision":0}]}`,
					childManifest: `{"realm":{"id":"a.b.app"},"notes":[{"id":"REALM/001","type":"rationale","content":"Mind RUL-001.","added_by":"github:test","revision":0}]}`,
					"RUL.json":    baseRUL(t),
				}
			},
			head: func(t *testing.T) tree {
				return tree{
					"realm.json":  `{"realm":{"id":"a.b"},"sub_realms":["app"],"notes":[{"id":"REALM/001","type":"rationale","content":"No citation.","added_by":"github:test","revision":0}]}`,
					childManifest: `{"realm":{"id":"a.b.app"},"notes":[{"id":"REALM/001","type":"rationale","content":"Mind RUL-001.","added_by":"github:test","revision":0}]}`,
					"RUL.json":    citeFile(t, "RUL", []entity.Rule{citeRule(cited, "D", 1, "New.")}),
				}
			},
			wantMessages: []string{"Realm Note REALM/001 cites RUL-001, whose body changed (r0 to r1): check that it still reads right"},
		},
		{
			name: "a Draft that comes to supersede the rule moves it",
			base: func(t *testing.T) tree {
				return tree{"realm.json": codeRealm, "RUL.json": citeFile(t, "RUL", []entity.Rule{citeRule(cited, "P", 0, "x"), citeRule("RUL-002", "D", 0, "y")}), "NTE.json": citer(t, "No citation.", "See RUL-001.")}
			},
			head: func(t *testing.T) tree {
				next := citeRule("RUL-002", "D", 0, "y")
				next.Supersedes = new(cited)
				return tree{"realm.json": codeRealm, "RUL.json": citeFile(t, "RUL", []entity.Rule{citeRule(cited, "P", 0, "x"), next}), "NTE.json": citer(t, "No citation.", "See RUL-001.")}
			},
			wantMessages: []string{"note NTE-001/01 cites RUL-001, which RUL-002 supersedes: check that it still reads right"},
		},
		{
			name: "a dotless qualifier naming a dependency is left out",
			base: func(t *testing.T) tree {
				return tree{"realm.json": `{"realm":{"id":"a.b"},"dependencies":[{"realm_id":"core","version":"1.0.0","source":"../core"}]}`, "RUL.json": baseRUL(t), "NTE.json": citer(t, "As core:RUL-001 says.", "No citation.")}
			},
			head: func(t *testing.T) tree {
				return tree{"realm.json": `{"realm":{"id":"a.b"},"dependencies":[{"realm_id":"core","version":"1.0.0","source":"../core"}]}`, "RUL.json": citeFile(t, "RUL", []entity.Rule{citeRule(cited, "D", 1, "New.")}), "NTE.json": citer(t, "As core:RUL-001 says.", "No citation.")}
			},
		},
		{
			name: "a sub-entity's citer, in a tree with no manifest",
			base: func(t *testing.T) tree {
				return tree{"RUL.json": baseRUL(t), "NTE.json": `{"entity":{"id":"NTE"},"rules":[],"sub_entities":[` + citer(t, "As RUL-001 says.", "No citation.") + `]}`}
			},
			head: func(t *testing.T) tree {
				return tree{"RUL.json": citeFile(t, "RUL", []entity.Rule{citeRule(cited, "D", 1, "New.")}), "NTE.json": `{"entity":{"id":"NTE"},"rules":[],"sub_entities":[` + citer(t, "As RUL-001 says.", "No citation.") + `]}`}
			},
			wantMessages: []string{"the body of rule NTE-001 cites RUL-001, whose body changed (r0 to r1): check that it still reads right"},
		},
		{
			name:   "a new tree has nothing that moved",
			noBase: true,
			head: func(t *testing.T) tree {
				return tree{"realm.json": codeRealm, "RUL.json": baseRUL(t), "NTE.json": plainCiter(t)}
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var res *result.Result
			if tt.noBase {
				res = compareRealms("", tt.head(t).write(t), tt.opts...)
			} else {
				res = compareTrees(t, tt.base(t), tt.head(t), tt.opts...)
			}
			if !res.OK() {
				t.Errorf("an Info code failed the result: %v", res.Diagnostics)
			}
			var got []string
			for _, d := range res.Diagnostics {
				if d.Code != "RD034" {
					continue
				}
				if d.Severity != result.Info {
					t.Errorf("RD034 severity = %v, want Info", d.Severity)
				}
				got = append(got, d.Message)
			}
			if !slices.Equal(got, tt.wantMessages) {
				t.Errorf("RD034 messages:\n got %q\nwant %q\nall: %v", got, tt.wantMessages, res.Diagnostics)
			}
		})
	}
}
