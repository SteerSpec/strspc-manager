package entityops_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/SteerSpec/strspc-manager/src/entity"
	"github.com/SteerSpec/strspc-manager/src/entityops"
	"github.com/SteerSpec/strspc-manager/src/realmlint"
)

// The manifest is written in the layout of the CLI's realm init, dependencies
// and rule_identifier_format always present, with the hash of what is written
// (RLMMNFST-013) last.
func TestMarshalRealmManifest_Layout(t *testing.T) {
	rf := &entity.RealmFile{
		Schema: "./_schema/realm.v1.schema.json",
		Realm:  entity.RealmMeta{ID: "dev.test", Title: "T & <t>", Version: "0.1.0"},
	}
	data, err := entityops.MarshalRealmManifest(rf)
	if err != nil {
		t.Fatal(err)
	}
	want := `{
  "$schema": "./_schema/realm.v1.schema.json",
  "realm": {
    "id": "dev.test",
    "title": "T & <t>",
    "version": "0.1.0"
  },
  "dependencies": [],
  "rule_identifier_format": null,
  "hash": "` + rf.Hash + `"
}
`
	if string(data) != want {
		t.Errorf("got\n%s\nwant\n%s", data, want)
	}
}

// The hash written is the manifest hash of the bytes written, set on rf too,
// whatever hash rf held, and realm-lint reports neither a wrong hash (RM025)
// nor a missing one (RM037).
func TestMarshalRealmManifest_Hash(t *testing.T) {
	rf := &entity.RealmFile{
		Schema: "./_schema/realm.v1.schema.json",
		Realm:  entity.RealmMeta{ID: "dev.test", Title: "T", Version: "1.2.0", License: "Apache-2.0"},
		Dependencies: []entity.RealmDep{
			{RealmID: "dev.steerspec.core", Version: "1.33.0", Source: "github://SteerSpec/strspc-rules@v1.33.0/rules/core"},
		},
		Notes: []entity.RealmNote{
			{ID: "REALM/001", Type: "rationale", Content: "Why.", AddedBy: "github:a", AddedAt: "2026-01-01"},
		},
		Hash: "blake3:" + "00000000000000000000000000000000000000000000000000000000000000ff",
	}
	data, err := entityops.MarshalRealmManifest(rf)
	if err != nil {
		t.Fatal(err)
	}
	want, err := entity.ComputeRealmHash(data)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := entity.ParseRealm(data)
	if err != nil {
		t.Fatal(err)
	}
	if parsed.Hash != want || rf.Hash != want {
		t.Errorf("written hash %q, rf.Hash %q, want %q", parsed.Hash, rf.Hash, want)
	}

	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "realm.json"), data, 0o644); err != nil {
		t.Fatal(err)
	}
	for _, d := range realmlint.New().Lint(t.Context(), dir).Diagnostics {
		if d.Code == "RM025" || d.Code == "RM037" {
			t.Errorf("realm-lint reported %s", d)
		}
	}

	// Writing it again gives the same bytes: the hash doesn't hash itself.
	again, err := entityops.MarshalRealmManifest(parsed)
	if err != nil {
		t.Fatal(err)
	}
	if string(again) != string(data) {
		t.Errorf("rewrite changed the manifest:\n%s\nwas\n%s", again, data)
	}
}

func TestMarshalRealmManifest_Nil(t *testing.T) {
	if _, err := entityops.MarshalRealmManifest(nil); err == nil {
		t.Error("want an error for a nil manifest")
	}
}
