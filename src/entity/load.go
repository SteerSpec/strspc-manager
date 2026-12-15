package entity

import (
	"encoding/json"
	"errors"
	"fmt"

	"github.com/SteerSpec/strspc-manager/src/internal/realmfs"
)

// ErrNotEntityFile marks a file the entity walker refuses for its name or a
// top-level "realm" key, rather than for bytes that don't parse: a reserved
// index.json of another shape, or a manifest under another name.
var ErrNotEntityFile = errors.New("not an entity file")

// rejection is an error that is ErrNotEntityFile.
type rejection string

func (r rejection) Error() string        { return string(r) }
func (r rejection) Is(target error) bool { return target == ErrNotEntityFile }

// errRealmKey is Parse's error for a file that claims to be a manifest.
var errRealmKey error = rejection(`an entity file can't have a top-level "realm" key`)

// errReservedIndex is the walker's error for an index.json of another shape.
var errReservedIndex error = rejection("index.json is reserved for a published index of the Realm")

// IsPublishedIndex reports whether data has the shape of the index.json
// published with a Realm, the only index.json the walker skips.
func IsPublishedIndex(data []byte) bool { return isPublishedIndex(data) }

// ReadFileFunc returns the bytes of the file at path for the caller to parse,
// as ReadFile does. A resolver given one parses exactly the bytes it returns,
// so a caller that validates each file in it, then returns what it validated,
// knows the resolver used nothing else. Which files and directories
// exist is still read from disk: a reader supplies content, not layout. Nil
// bytes with a nil error are read as an empty file.
type ReadFileFunc func(path string) ([]byte, error)

// ReadFile is the reader used when none is given: it reads the regular file at
// path, and refuses a link, a directory or a special file there, or one swapped
// in while it is read. A ReadFileFunc that wraps it keeps that refusal.
func ReadFile(path string) ([]byte, error) { return realmfs.ReadFile(path) }

// orDefault returns read, or ReadFile when read is nil. Nil data that read
// returns with no error is an empty file, so that it takes the path of an
// empty file on disk: a parse error with data, not a read error without.
func (read ReadFileFunc) orDefault() ReadFileFunc {
	if read == nil {
		return ReadFile
	}
	return func(path string) ([]byte, error) {
		data, err := read(path)
		if data == nil && err == nil {
			data = []byte{}
		}
		return data, err
	}
}

// Parse decodes raw JSON into a File. Use this when the data is already in
// memory (e.g. received over HTTP in strspc-cloud). Entity content beside a
// top-level "realm" key is an error.
func Parse(data []byte) (*File, error) {
	var f File
	if err := json.Unmarshal(data, &f); err != nil {
		return nil, fmt.Errorf("parsing entity JSON: %w", err)
	}
	if IsRealmJSON(data) && hasEntityContent(data) {
		return nil, fmt.Errorf("parsing entity JSON: %w", errRealmKey)
	}
	return &f, nil
}

// Load reads and parses an entity JSON file from the given path.
func Load(path string) (*File, error) {
	data, err := realmfs.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("reading entity file %q: %w", path, err)
	}
	return Parse(data)
}

// ParseRealm decodes raw JSON into a RealmFile.
func ParseRealm(data []byte) (*RealmFile, error) {
	var r RealmFile
	if err := json.Unmarshal(data, &r); err != nil {
		return nil, fmt.Errorf("parsing realm JSON: %w", err)
	}
	return &r, nil
}

// IsRealmJSON detects Realm manifest files by checking for a "realm" top-level key.
func IsRealmJSON(data []byte) bool {
	var probe struct {
		// Realm is present (non-nil) only in a Realm manifest.
		Realm *json.RawMessage `json:"realm"`
	}
	if err := json.Unmarshal(data, &probe); err != nil {
		return false
	}
	return probe.Realm != nil
}

// hasEntityContent reports whether data has an "entity", "rule_set" or
// "sub_entities" key, or "rules" that aren't a list of objects free of "id",
// "state" and "body".
func hasEntityContent(data []byte) bool {
	var content struct {
		// Entity, RuleSet and SubEntities are non-empty when the key is present,
		// even as null.
		Entity      json.RawMessage `json:"entity"`
		RuleSet     json.RawMessage `json:"rule_set"`
		SubEntities json.RawMessage `json:"sub_entities"`
		// Rules holds what tells a rule from an index entry.
		Rules []struct {
			ID    json.RawMessage `json:"id"`
			State json.RawMessage `json:"state"`
			Body  json.RawMessage `json:"body"`
		} `json:"rules"`
	}
	if err := json.Unmarshal(data, &content); err != nil {
		return true // Not provably free of it.
	}
	if content.Entity != nil || content.RuleSet != nil || content.SubEntities != nil {
		return true
	}
	for _, r := range content.Rules {
		if r.ID != nil || r.State != nil || r.Body != nil {
			return true
		}
	}
	return false
}

// HoldsNoEntity reports whether data has a top-level "realm" key and no entity
// content: a manifest, wherever it is, which holds no rules.
func HoldsNoEntity(data []byte) bool {
	return IsRealmJSON(data) && !hasEntityContent(data)
}

// isPublishedIndex reports whether data has the shape of the index.json
// published with a Realm: a "realm" key, "rules" that each name a file, and no
// entity content.
func isPublishedIndex(data []byte) bool {
	if !HoldsNoEntity(data) {
		return false
	}
	var index struct {
		// Rules lists the published files.
		Rules []struct {
			File string `json:"file"`
		} `json:"rules"`
	}
	if err := json.Unmarshal(data, &index); err != nil || len(index.Rules) == 0 {
		return false // Not provably an index, so not to be skipped.
	}
	for _, r := range index.Rules {
		if r.File == "" {
			return false
		}
	}
	return true
}

// LoadRealm reads and parses a realm.json file from the given path.
func LoadRealm(path string) (*RealmFile, error) {
	return LoadRealmUsing(path, nil)
}

// LoadRealmUsing is LoadRealm with the bytes read by read; nil reads with
// ReadFile.
func LoadRealmUsing(path string, read ReadFileFunc) (*RealmFile, error) {
	data, err := read.orDefault()(path)
	if err != nil {
		return nil, fmt.Errorf("reading realm file %q: %w", path, err)
	}
	return ParseRealm(data)
}
