package entity

import (
	"reflect"
	"strings"
	"testing"
)

func TestContainedHashes(t *testing.T) {
	// The leaf and middle Entities as written in the file. Each one's Rule Set
	// Hash is ComputeHash over its own JSON, which nulls the hashes below it.
	leaf := `{"entity": {"id": "LEAF", "title": "Leaf"},
		"rule_set": {"version": "0.1.0", "timestamp": "2026-01-01T00:00:00Z", "hash": "blake3:` + strings.Repeat("b", 64) + `"},
		"rules": [], "notes": []}`
	mid := `{"entity": {"id": "MID", "title": "Mid"},
		"rule_set": {"version": "0.1.0", "timestamp": "2026-01-01T00:00:00Z", "hash": "blake3:` + strings.Repeat("a", 64) + `"},
		"rules": [], "notes": [], "sub_entities": [` + leaf + `]}`
	other := `{"entity": {"id": "OTH", "title": "Other"},
		"rule_set": {"version": "0.1.0", "timestamp": "2026-01-01T00:00:00Z", "hash": null},
		"rules": [], "notes": []}`
	file := `{"entity": {"id": "TOP", "title": "Top"},
		"rule_set": {"version": "0.1.0", "timestamp": "2026-01-01T00:00:00Z", "hash": null},
		"rules": [], "notes": [], "sub_entities": [` + mid + `, ` + other + `]}`

	hashOf := func(s string) string {
		t.Helper()
		h, err := ComputeHash([]byte(s))
		if err != nil {
			t.Fatalf("ComputeHash: %v", err)
		}
		return h
	}
	str := func(s string) *string { return &s }

	got, err := ContainedHashes([]byte(file))
	if err != nil {
		t.Fatalf("ContainedHashes: %v", err)
	}
	want := []ContainedHash{
		{Path: []string{"MID"}, Stored: str("blake3:" + strings.Repeat("a", 64)), Computed: hashOf(mid)},
		{Path: []string{"MID", "LEAF"}, Stored: str("blake3:" + strings.Repeat("b", 64)), Computed: hashOf(leaf)},
		{Path: []string{"OTH"}, Stored: nil, Computed: hashOf(other)},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("ContainedHashes:\n got %+v\nwant %+v", got, want)
	}
}

func TestContainedHashes_NoSubEntities(t *testing.T) {
	got, err := ContainedHashes([]byte(`{"entity": {"id": "TOP"}, "rule_set": {"hash": null}}`))
	if err != nil {
		t.Fatalf("ContainedHashes: %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("want none, got %+v", got)
	}
}

func TestContainedHashes_InvalidJSON(t *testing.T) {
	if _, err := ContainedHashes([]byte(`{`)); err == nil {
		t.Fatal("want an error for invalid JSON")
	}
}
