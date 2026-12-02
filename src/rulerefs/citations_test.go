package rulerefs_test

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/SteerSpec/strspc-manager/src/rulerefs"
)

func TestCitations(t *testing.T) {
	tests := []struct {
		name string
		text string
		want []rulerefs.Citation
	}{
		{"none", "No rule here.", nil},
		{"bare", "See RUL-004 and ENT-013.", []rulerefs.Citation{{ID: "RUL-004"}, {ID: "ENT-013"}}},
		{"each once, in order", "RUL-004, then ENT-013, then RUL-004 again.", []rulerefs.Citation{{ID: "RUL-004"}, {ID: "ENT-013"}}},
		{"qualified", "Per dev.steerspec.core:RUL-004.", []rulerefs.Citation{{Realm: "dev.steerspec.core", ID: "RUL-004"}}},
		{"qualified and bare are distinct", "dev.x:RUL-004 and RUL-004", []rulerefs.Citation{{Realm: "dev.x", ID: "RUL-004"}, {ID: "RUL-004"}}},
		{"across lines", "First RUL-004.\nThen ENT-013.", []rulerefs.Citation{{ID: "RUL-004"}, {ID: "ENT-013"}}},
		{"URL path is no citation", "https://example.com/RUL-004 is a page", nil},
		{"a hyphen is no boundary", "foo-RUL-004 and RUL-005-bar", []rulerefs.Citation{{ID: "RUL-004"}, {ID: "RUL-005"}}},
		{"rendered form is no citation", "[RUL_004.1/I]", nil},
		{"note identifier cites its rule", "As RUL-004/01 says.", []rulerefs.Citation{{ID: "RUL-004"}}},
		{"longer EUID is another rule", "STDRLM-001", []rulerefs.Citation{{ID: "STDRLM-001"}}},

		// RUL-029: a qualifier is a realm ID, whatever its shape, and a
		// citation is not preceded by a letter, a digit, a colon or a dot.
		{"one-component qualifier is a realm", "see:RUL-004", []rulerefs.Citation{{Realm: "see", ID: "RUL-004"}}},
		{"one-component qualifier stays distinct from bare", "see:RUL-004 and RUL-004", []rulerefs.Citation{{Realm: "see", ID: "RUL-004"}, {ID: "RUL-004"}}},
		{"after a colon is no citation", "See:RUL-004 and 1.5:RUL-005", nil},
		{"qualifier tail after a dot is no citation", "Com.Acme.shop:RUL-004", nil},
		{"after a dot is no citation", "v1.RUL-004", nil},
		{"after a non-ASCII letter is no citation", "éRUL-004", nil},
		{"before a non-ASCII letter is no citation", "RUL-004é", nil},
		{"after a non-ASCII digit is no citation", "٣RUL-004", nil},
		{"before a non-ASCII digit is no citation", "RUL-004٣", nil},
		{"before an ASCII digit is no citation", "RUL-0045", nil},
		{"an underscore is no letter or digit", "_RUL-004 and RUL-005_", []rulerefs.Citation{{ID: "RUL-004"}, {ID: "RUL-005"}}},
		{"a too-long prefix is no citation", "ABCDEFGHIJKLMNOPQRSTU-001", nil},
		{"after a dash or bracket", "—RUL-004 (RUL-005)", []rulerefs.Citation{{ID: "RUL-004"}, {ID: "RUL-005"}}},

		// RUL-030: a range of one Entity cites each rule from the first to
		// the last.
		{"range", "RUL-009 to RUL-011", []rulerefs.Citation{{ID: "RUL-009"}, {ID: "RUL-010"}, {ID: "RUL-011"}}},
		{"range in a sentence", "Per RUL-001 to RUL-003, it holds.", []rulerefs.Citation{{ID: "RUL-001"}, {ID: "RUL-002"}, {ID: "RUL-003"}}},
		{"and is no range", "RUL-009 and RUL-011", []rulerefs.Citation{{ID: "RUL-009"}, {ID: "RUL-011"}}},
		{"range of one", "RUL-009 to RUL-009", []rulerefs.Citation{{ID: "RUL-009"}}},
		{"reversed range cites its ends", "RUL-011 to RUL-009", []rulerefs.Citation{{ID: "RUL-011"}, {ID: "RUL-009"}}},
		{"range across Entities cites its ends", "RUL-009 to ENT-011", []rulerefs.Citation{{ID: "RUL-009"}, {ID: "ENT-011"}}},
		{"qualified range", "a.b:RUL-001 to a.b:RUL-003", []rulerefs.Citation{{Realm: "a.b", ID: "RUL-001"}, {Realm: "a.b", ID: "RUL-002"}, {Realm: "a.b", ID: "RUL-003"}}},
		{"range across qualifiers cites its ends", "a.b:RUL-001 to RUL-003", []rulerefs.Citation{{Realm: "a.b", ID: "RUL-001"}, {ID: "RUL-003"}}},
		{"chained ranges", "RUL-001 to RUL-002 to RUL-004", []rulerefs.Citation{{ID: "RUL-001"}, {ID: "RUL-002"}, {ID: "RUL-003"}, {ID: "RUL-004"}}},
		{"range across lines cites its ends", "RUL-001 to\nRUL-003", []rulerefs.Citation{{ID: "RUL-001"}, {ID: "RUL-003"}}},
		{"backticked ends cite their ends", "`RUL-001` to `RUL-003`", []rulerefs.Citation{{ID: "RUL-001"}, {ID: "RUL-003"}}},
		{"another joining word is no range", "RUL-001 up to RUL-003", []rulerefs.Citation{{ID: "RUL-001"}, {ID: "RUL-003"}}},
		{"range across a URL cites its ends", "RUL-001 to https://example.com RUL-003", []rulerefs.Citation{{ID: "RUL-001"}, {ID: "RUL-003"}}},
		{"skipped end is no range end", "RUL-001 to RUL-0035", []rulerefs.Citation{{ID: "RUL-001"}}},
		{"hyphenated end is a range end", "RUL-001 to RUL-003-bar", []rulerefs.Citation{{ID: "RUL-001"}, {ID: "RUL-002"}, {ID: "RUL-003"}}},
		{"range overlaps earlier citations", "RUL-002, RUL-001 to RUL-003", []rulerefs.Citation{{ID: "RUL-002"}, {ID: "RUL-001"}, {ID: "RUL-003"}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := rulerefs.Citations(tt.text); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("Citations(%q) = %v, want %v", tt.text, got, tt.want)
			}
		})
	}
}

// The ranges of one text expand to a bounded number of rules; past the bound,
// a range cites only its ends.
func TestCitations_RangeBound(t *testing.T) {
	var text strings.Builder
	for i := range 30 {
		fmt.Fprintf(&text, "E%03dX-001 to E%03dX-999.\n", i, i)
	}
	got := rulerefs.Citations(text.String())
	if len(got) > 1100 {
		t.Fatalf("Citations returned %d, want the expansion bounded", len(got))
	}
	// The first range expands in full: 999 rules.
	if len(got) < 999 || got[998] != (rulerefs.Citation{ID: "E000X-999"}) {
		t.Fatalf("first range not expanded: %d citations", len(got))
	}
	// Each later range still cites its ends.
	if !slices.Contains(got, rulerefs.Citation{ID: "E029X-001"}) || !slices.Contains(got, rulerefs.Citation{ID: "E029X-999"}) {
		t.Errorf("ends of the last range missing")
	}
}

// RUL-029: a qualified citation names that Realm's rule, so it is in the tree
// only when the tree holds that Realm.
func TestCitation_InTree(t *testing.T) {
	realms := map[string]bool{"a.b": true, "a.b.app": true, "core": true}
	deps := map[string]bool{"dev.dep": true, "dep": true}
	tests := []struct {
		cit  rulerefs.Citation
		want bool
	}{
		{rulerefs.Citation{ID: "RUL-001"}, true},
		{rulerefs.Citation{Realm: "a.b", ID: "RUL-001"}, true},
		{rulerefs.Citation{Realm: "a.b.app", ID: "RUL-001"}, true},
		{rulerefs.Citation{Realm: "core", ID: "RUL-001"}, true},
		{rulerefs.Citation{Realm: "dev.dep", ID: "RUL-001"}, false},
		{rulerefs.Citation{Realm: "dep", ID: "RUL-001"}, false},
		{rulerefs.Citation{Realm: "see", ID: "RUL-001"}, false},
		{rulerefs.Citation{Realm: "x.y", ID: "RUL-001"}, false},
	}
	for _, tt := range tests {
		if got := tt.cit.InTree(realms, deps); got != tt.want {
			t.Errorf("%v.InTree = %v, want %v", tt.cit, got, tt.want)
		}
	}
}
