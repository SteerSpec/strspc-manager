package entity

import (
	"reflect"
	"testing"
)

// RSTHSH-008: a number in an Entity file or a Realm manifest is written as
// decimal digits only, with no sign, fraction or exponent.
func TestNonDigitNumbers(t *testing.T) {
	tests := []struct {
		name, json string
		want       []NumberAt
	}{
		{"digits", `{"a":10,"b":0,"c":[1,2]}`, nil},
		{"integer past 2^53", `{"a":9007199254740993}`, nil},
		{"strings are not numbers", `{"a":"-0","b":"1e1"}`, nil},
		{"fraction", `{"a":10.0}`, []NumberAt{{Path: "a", Literal: "10.0"}}},
		{"exponent", `{"a":1e1}`, []NumberAt{{Path: "a", Literal: "1e1"}}},
		{"negative zero", `{"rules":[{"revision":-0}]}`, []NumberAt{{Path: "rules[0].revision", Literal: "-0"}}},
		{"negative", `{"x":{"y":[3,-1]}}`, []NumberAt{{Path: "x.y[1]", Literal: "-1"}}},
		{"in document order", `{"b":-1,"a":[1.5,{"c":2E3}]}`, []NumberAt{
			{Path: "b", Literal: "-1"},
			{Path: "a[0]", Literal: "1.5"},
			{Path: "a[1].c", Literal: "2E3"},
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := NonDigitNumbers([]byte(tt.json))
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("got %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestNonDigitNumbers_InvalidJSON(t *testing.T) {
	for name, data := range map[string]string{
		"truncated":       `{"a":`,
		"empty":           ``,
		"two root values": `{} {}`,
		"trailing number": `{"a":1} -0`,
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := NonDigitNumbers([]byte(data)); err == nil {
				t.Errorf("want an error for %q", data)
			}
		})
	}
}
