package entityops

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/SteerSpec/strspc-manager/src/entity"
)

// realmManifestLayout is rf as realm.json holds it, in the layout of the CLI's
// realm init: dependencies and rule_identifier_format are always present,
// notes and sub_realms only when there are some, and the hash last.
type realmManifestLayout struct {
	Schema               string                       `json:"$schema"`
	Realm                entity.RealmMeta             `json:"realm"`
	Dependencies         []entity.RealmDep            `json:"dependencies"`
	SubRealms            []string                     `json:"sub_realms,omitempty"`
	RuleIdentifierFormat *entity.RuleIdentifierFormat `json:"rule_identifier_format"`
	Notes                []entity.RealmNote           `json:"notes,omitempty"`
	Hash                 string                       `json:"hash,omitempty"`
}

// MarshalRealmManifest returns rf as realm.json holds it, indented by two
// spaces with a final newline, and with a hash: the manifest hash of the bytes
// returned (RLMMNFST-013), which it also sets as rf.Hash. A manifest is
// written through it after every change, so the hash is recomputed each time
// (RLMMNFST-014). Whatever hash rf held is replaced.
func MarshalRealmManifest(rf *entity.RealmFile) ([]byte, error) {
	if rf == nil {
		return nil, errors.New("realm file is nil")
	}
	deps := rf.Dependencies
	if deps == nil {
		deps = []entity.RealmDep{}
	}
	out := realmManifestLayout{
		Schema:               rf.Schema,
		Realm:                rf.Realm,
		Dependencies:         deps,
		SubRealms:            rf.SubRealms,
		RuleIdentifierFormat: rf.RuleIdentifierFormat,
		Notes:                rf.Notes,
	}
	data, err := encodeManifest(out)
	if err != nil {
		return nil, err
	}
	// ComputeRealmHash leaves the hash key out, so the hash of the bytes
	// without it is the hash of the bytes with it.
	h, err := entity.ComputeRealmHash(data)
	if err != nil {
		return nil, fmt.Errorf("computing the manifest hash: %w", err)
	}
	out.Hash = h
	if data, err = encodeManifest(out); err != nil {
		return nil, err
	}
	rf.Hash = h
	return data, nil
}

// encodeManifest writes v as indented JSON with a final newline, leaving <, >
// and & as they are.
func encodeManifest(v realmManifestLayout) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		return nil, fmt.Errorf("marshaling realm.json: %w", err)
	}
	return buf.Bytes(), nil
}
