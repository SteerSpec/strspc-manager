package rulerefs_test

import (
	"reflect"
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
		{"hyphenated token is no citation", "foo-RUL-004 and RUL-004-bar", nil},
		{"rendered form is no citation", "[RUL_004.1/I]", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := rulerefs.Citations(tt.text); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("Citations(%q) = %v, want %v", tt.text, got, tt.want)
			}
		})
	}
}
