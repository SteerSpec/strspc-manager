package ruleeval

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"regexp"
	"strings"

	"lukechampine.com/blake3"

	"github.com/SteerSpec/strspc-manager/src/entity"
	"github.com/SteerSpec/strspc-manager/src/ruleeval/internal/gitdiff"
)

// RuleFile is an entity file of a loaded rule source, as the diff under
// review leaves it: the head of the change, which is what is judged.
type RuleFile struct {
	// Path is the file's path as the diff names it, relative to the
	// repository root with forward slashes, such as "rules/core/NTE.json".
	Path string
	// Content is the file's text.
	Content string
}

// EditedRule is a Rule whose body or Notes the diff changes, read from its
// RuleFile. It goes with the request as context, with its body and every
// Note, so that a change to a Rule or to one of its Notes is judged with
// the rest of that Rule (NTE-023). It is not judged itself.
type EditedRule struct {
	// Path is the path of the file holding the Rule, as the diff names it.
	Path string
	// EntityID is the ID of the entity that owns the Rule.
	EntityID string
	// Rule is the Rule as the diff leaves it.
	Rule entity.Rule
	// Notes lists every Note of the Rule, of any type, in file order.
	Notes []entity.Note
}

// WithRuleFiles gives the Evaluator the entity files of the loaded rule
// sources, as the diff leaves them. Evaluate sends each Rule whose body or
// Notes the diff changes in one of them as context (see EditedRules). An
// audit needs none: its file set shows a rule file whole.
func WithRuleFiles(files []RuleFile) Option {
	return func(c *Config) { c.RuleFiles = append([]RuleFile(nil), files...) }
}

// EditedRules returns the Rules that diff edits in files: for each file of
// the diff that files holds under the same path, the Rules whose object, or
// the object of one of whose Notes, holds a line the diff adds or changes,
// or sat around a line it removes. A line of JSON punctuation alone, such
// as a closing brace gaining a comma, edits nothing, and a Rule the diff
// adds whole, with every Note, is shown by the diff and left out. A removed line that names a Rule of the
// file, as the "rule_ref" of a removed Note does, edits that Rule. Rules
// come in the order of the diff's files and, within a file, in file order,
// each once. A file the diff creates is shown whole by the diff and gives
// none; neither does a deleted file, nor one whose content does not parse.
func EditedRules(diff string, files []RuleFile) []EditedRule {
	if len(files) == 0 {
		return nil
	}
	byPath := make(map[string]string, len(files))
	for _, f := range files {
		byPath[f.Path] = f.Content
	}
	var out []EditedRule
	seen := map[string]bool{}
	for _, fd := range gitdiff.SplitFileDiffs(diff) {
		path := gitdiff.Path(fd)
		content, ok := byPath[path]
		if !ok || seen[path] || gitdiff.Created(fd) || gitdiff.Deleted(fd) {
			continue
		}
		seen[path] = true
		_, hunks := gitdiff.SplitHunks(fd)
		out = append(out, editedInFile(path, content, hunks)...)
	}
	return out
}

// ruleObject is a rule or note object of an entity file: the entity it
// belongs to, as an index in preorder, the Rule it is or supplements, and
// the lines it spans, from 1.
type ruleObject struct {
	entity     int
	ruleID     string
	start, end int
}

// editedInFile returns the Rules of the entity file content that hunks
// edit.
func editedInFile(path, content string, hunks []string) []EditedRule {
	f, err := entity.Parse([]byte(content))
	if err != nil {
		return nil
	}
	entities := preorder(f)
	objects, err := ruleObjects(content)
	if err != nil {
		return nil
	}
	edited := map[[2]string]bool{} // entity ID, rule ID
	mark := func(o ruleObject) {
		if o.entity < len(entities) {
			edited[[2]string{entities[o.entity].Entity.ID, o.ruleID}] = true
		}
	}
	lines := strings.Split(content, "\n")
	shown := map[int]bool{} // head lines the diff adds
	for _, h := range hunks {
		added, removed := gitdiff.Changes(h)
		for _, n := range added {
			if n < 1 || n > len(lines) || structural(lines[n-1]) {
				continue
			}
			shown[n] = true
			for _, o := range objects {
				if o.start <= n && n <= o.end {
					mark(o)
				}
			}
		}
		for _, r := range removed {
			if structural(r.Text) {
				continue
			}
			// The removed line sat between lines Before-1 and Before of the
			// head: inside an object when both are.
			for _, o := range objects {
				if o.start <= r.Before-1 && r.Before <= o.end {
					mark(o)
				}
			}
			for _, id := range namedRules(r.Text) {
				for _, e := range entities {
					edited[[2]string{e.Entity.ID, id}] = true
				}
			}
		}
	}
	// A Rule whose objects the diff adds whole, its Notes' with it, is
	// shown by the diff itself.
	partly := map[[2]string]bool{}
	for _, o := range objects {
		if o.entity >= len(entities) {
			continue
		}
		for n := o.start; n <= o.end; n++ {
			if !shown[n] && !structural(lines[n-1]) {
				partly[[2]string{entities[o.entity].Entity.ID, o.ruleID}] = true
				break
			}
		}
	}
	var out []EditedRule
	for _, e := range entities {
		for _, r := range e.Rules {
			if k := [2]string{e.Entity.ID, r.ID}; !edited[k] || !partly[k] {
				continue
			}
			er := EditedRule{Path: path, EntityID: e.Entity.ID, Rule: r}
			for _, n := range e.Notes {
				if n.RuleRef == r.ID {
					er.Notes = append(er.Notes, n)
				}
			}
			out = append(out, er)
		}
	}
	return out
}

// structural reports whether a line of an entity file holds only JSON
// punctuation, such as the brace that gains a comma when an object is
// added after it: it edits no Rule.
func structural(line string) bool {
	return strings.Trim(line, " \t\r{}[],") == ""
}

// preorder lists f and its sub-entities, each before its own.
func preorder(f *entity.File) []*entity.File {
	out := []*entity.File{f}
	for i := range f.SubEntities {
		out = append(out, preorder(&f.SubEntities[i])...)
	}
	return out
}

// ruleIDField matches the "id" or "rule_ref" field of a rule or note
// object written on one line.
var ruleIDField = regexp.MustCompile(`"(?:id|rule_ref)"\s*:\s*"([^"/]+)(?:/[^"]*)?"`)

// namedRules returns the Rule IDs that a line of an entity file names in an
// "id" or "rule_ref" field; a Note ID names its Rule.
func namedRules(line string) []string {
	var ids []string
	for _, m := range ruleIDField.FindAllStringSubmatch(line, -1) {
		ids = append(ids, m[1])
	}
	return ids
}

// ruleObjects returns the rule and note objects of the entity file content,
// those of its sub-entities included, with the lines each spans.
func ruleObjects(content string) ([]ruleObject, error) {
	s := &objectScanner{dec: json.NewDecoder(strings.NewReader(content)), content: content}
	s.dec.UseNumber()
	if err := s.value("", 0, false); err != nil {
		return nil, err
	}
	return s.objects, nil
}

// objectScanner walks the tokens of an entity file, counting entities in
// preorder and recording the span of every object of a "rules" or "notes"
// array.
type objectScanner struct {
	dec      *json.Decoder
	content  string
	entities int
	objects  []ruleObject
}

// value reads one value, the member key of its object or the key of the
// array holding it (inArray), owned by the entity numbered ent.
func (s *objectScanner) value(key string, ent int, inArray bool) error {
	tok, err := s.dec.Token()
	if err != nil {
		return err
	}
	switch tok {
	case json.Delim('['):
		for s.dec.More() {
			if err := s.value(key, ent, true); err != nil {
				return err
			}
		}
		_, err = s.dec.Token()
		return err
	case json.Delim('{'):
		start := int(s.dec.InputOffset()) - 1
		own := ent
		if inArray && key == "sub_entities" {
			s.entities++
			own = s.entities
		}
		for s.dec.More() {
			k, err := s.dec.Token()
			if err != nil {
				return err
			}
			name, _ := k.(string)
			if err := s.value(name, own, false); err != nil {
				return err
			}
		}
		if _, err := s.dec.Token(); err != nil {
			return err
		}
		end := int(s.dec.InputOffset()) - 1
		if inArray && (key == "rules" || key == "notes") {
			s.record(key, ent, start, end)
		}
	}
	return nil
}

// record keeps the object at content[start:end+1] of the array key.
func (s *objectScanner) record(key string, ent, start, end int) {
	var o struct {
		ID      string `json:"id"`
		RuleRef string `json:"rule_ref"`
	}
	if json.Unmarshal([]byte(s.content[start:end+1]), &o) != nil {
		return
	}
	id := o.ID
	if key == "notes" {
		id = o.RuleRef
	}
	if id == "" {
		return
	}
	s.objects = append(s.objects, ruleObject{
		entity: ent,
		ruleID: id,
		start:  1 + strings.Count(s.content[:start], "\n"),
		end:    1 + strings.Count(s.content[:end], "\n"),
	})
}

// EditedHash returns the hex-encoded BLAKE3 hash of edited, every field of
// every Rule and Note in order, or "" when there is none. The Evaluator
// mixes it into the cache key of a diff whose edited Rules go with it: the
// diff shows only the lines it changes, so the same diff can leave a Rule
// with another body or other Notes.
func EditedHash(edited []EditedRule) string {
	if len(edited) == 0 {
		return ""
	}
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	for _, e := range edited {
		_ = enc.Encode(e) // strings, ints and pointers to strings always encode
	}
	sum := blake3.Sum256(b.Bytes())
	return hex.EncodeToString(sum[:])
}

// editedDiffHash is the diffHash of CacheKey for diff sent with edited.
func editedDiffHash(diff string, edited []EditedRule) string {
	h := DiffHash(diff)
	if eh := EditedHash(edited); eh != "" {
		h += "+edited:" + eh
	}
	return h
}
