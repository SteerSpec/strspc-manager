package ruleeval

import (
	"fmt"
	"path"
	"strings"

	"github.com/SteerSpec/strspc-manager/src/ruleeval/internal/gitdiff"
)

// scopeLocal is the Scope of a rule source whose rules apply only to the
// files within its own directory tree (SPCFGSRC-005).
const scopeLocal = "local"

// localDir returns the directory that limits in, a rule of a local source:
// its Source cleaned, relative to the root of the repository whose paths the
// diff and file sets give. ok is false when the scope is not local or when
// Source names no directory inside that root: empty, the root itself, a
// remote reference, an absolute path, a path leaving the root, or one with
// a backslash or a drive letter, whose meaning depends on the OS. Such a
// rule is left to the provider, as the prompt also tells it the scope.
func localDir(in RuleInput) (dir string, ok bool) {
	s := in.Source
	if in.Scope != scopeLocal || s == "" || strings.Contains(s, "://") || strings.Contains(s, `\`) ||
		path.IsAbs(s) || (len(s) >= 2 && s[1] == ':') {
		return "", false
	}
	dir = path.Clean(s)
	if dir == "." || dir == ".." || strings.HasPrefix(dir, "../") {
		return "", false
	}
	return dir, true
}

// under reports whether the path p, relative to the root, lies in the
// directory tree of dir.
func under(p, dir string) bool {
	p = path.Clean(p)
	return p == dir || strings.HasPrefix(p, dir+"/")
}

// reaches reports whether p, a path as a diff names it, may lie in the
// directory tree of dir. Its first segment may be the prefix of a ---/+++
// side (a/, b/, or another one under git's diff.mnemonicPrefix) or a real
// directory (under diff.noprefix), so p reaches dir when it does as given or
// past that segment. Reading the prefix the wrong way only ever sends a rule
// to the provider, never decides one.
func reaches(p, dir string) bool {
	if under(p, dir) {
		return true
	}
	_, rest, found := strings.Cut(p, "/")
	return found && under(rest, dir)
}

// scopePaths lists the paths of a subject, once: every path a diff names,
// old and new, or the paths of an audit's files. ok is false when the diff
// can't be read for sure, so no rule is decided on a partial list.
type scopePaths struct {
	sub   subject
	read  bool
	paths []string
	ok    bool
}

// get returns the subject's paths, reading them on first use.
func (s *scopePaths) get() ([]string, bool) {
	if !s.read {
		s.read = true
		if s.sub.audit() {
			s.ok = true
			for _, f := range s.sub.files {
				s.paths = append(s.paths, f.Path)
			}
		} else {
			s.paths, s.ok = gitdiff.Paths(s.sub.diff)
		}
	}
	return s.paths, s.ok
}

// outOfScope returns the not_applicable verdict of in when its source is
// local and the subject touches no file under the source's directory, nil
// when in must be judged. A diff touches a path it names on either side,
// so a file deleted from the directory, or renamed into or out of it,
// counts.
func outOfScope(in RuleInput, paths *scopePaths) *EvalResponse {
	dir, ok := localDir(in)
	if !ok {
		return nil
	}
	ps, ok := paths.get()
	if !ok {
		return nil
	}
	match := reaches
	if paths.sub.audit() {
		match = under // an audit's paths have no prefix
	}
	for _, p := range ps {
		if match(p, dir) {
			return nil
		}
	}
	what := "the diff changes no file"
	if paths.sub.audit() {
		what = "the file set holds no file"
	}
	return &EvalResponse{
		Verdict: NotApplicable,
		Explanation: fmt.Sprintf("not applicable by scope, decided without the provider: the rule's source %s has scope local, "+
			"which limits its rules to the files under %s/ (SPCFGSRC-005), and %s there", in.Source, dir, what),
		Confidence: 1,
	}
}
