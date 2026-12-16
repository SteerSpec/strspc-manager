// Package gitdiff reads the files of a unified diff, as git prints it or as
// `diff -u` does: where each file starts, which paths it names, its hunks,
// and the lines a hunk changes. The request planner splits a diff on it, and
// the Evaluator reads from it which files a diff touches and which rule files
// it edits.
package gitdiff

import (
	"regexp"
	"strconv"
	"strings"
)

// Unknown is the path Path returns for a file diff it can read no path from.
const Unknown = "<unknown>"

// SplitFiles splits a unified diff on "diff --git" headers. Any preamble
// before the first header becomes its own element.
func SplitFiles(diff string) []string {
	var files []string
	var cur strings.Builder
	for _, line := range strings.SplitAfter(diff, "\n") {
		if strings.HasPrefix(line, "diff --git ") && cur.Len() > 0 {
			files = append(files, cur.String())
			cur.Reset()
		}
		cur.WriteString(line)
	}
	if cur.Len() > 0 {
		files = append(files, cur.String())
	}
	return files
}

// Path extracts the path of a file diff, which diagnostics and the file
// list of a partial diff both use. It prefers the exact "rename to" or
// "copy to" line, then the "+++" line (the "---" line for deletions),
// decoding Git's C-style quoting, and falls back to the "diff --git a/X b/X"
// header, which it splits in the middle so that paths containing spaces
// survive. It returns Unknown when it finds none.
func Path(file string) string {
	var header, oldSide string
	for _, line := range strings.SplitAfter(file, "\n") {
		line = strings.TrimRight(line, "\r\n")
		switch {
		case strings.HasPrefix(line, "diff --git "):
			header = strings.TrimPrefix(line, "diff --git ")
		case strings.HasPrefix(line, "rename to "):
			return unquote(strings.TrimPrefix(line, "rename to "))
		case strings.HasPrefix(line, "copy to "):
			return unquote(strings.TrimPrefix(line, "copy to "))
		case strings.HasPrefix(line, "--- "):
			oldSide = strings.TrimPrefix(line, "--- ")
		case strings.HasPrefix(line, "+++ "):
			if p := sidePath(strings.TrimPrefix(line, "+++ "), "b/"); p != "" {
				return p
			}
			if p := sidePath(oldSide, "a/"); p != "" {
				return p // new side is /dev/null: the file was deleted
			}
		}
	}
	if header != "" {
		if p := headerPath(header); p != "" {
			return p
		}
	}
	return Unknown
}

// Paths returns every path the diff names, in diff order and each once:
// both sides of a file diff, so the old path of a deleted, renamed or copied
// file as well as the new path of an added, renamed or copied one. ok is
// false when some file diff could not be read for sure, or when the diff
// names no path at all: a caller must then not rely on the list being
// complete.
//
// A ---/+++ side is read only with git's default prefix, a/ for the old
// side and b/ for the new one, or as /dev/null. Under diff.mnemonicPrefix
// (i/, w/, …) or diff.noprefix, or in a plain `diff -u`, a side can't tell
// its prefix from a real directory, so such a diff is reported unreadable
// (ok false) rather than read with a guess.
//
// Hunks are skipped by their line counts, so a removed or added line that
// reads like a file header ("--- a/x") is never taken for one, and the
// files of a plain unified diff, which has no "diff --git" line to split
// on, are found all the same.
func Paths(diff string) (paths []string, ok bool) {
	ok = true
	seen := map[string]bool{}
	for _, f := range SplitFiles(diff) {
		ps, fileOK := sectionPaths(f)
		ok = ok && fileOK
		for _, p := range ps {
			if !seen[p] {
				seen[p] = true
				paths = append(paths, p)
			}
		}
	}
	return paths, ok && len(paths) > 0
}

// hunkHeader matches the "@@ -a[,b] +c[,d] @@" line that opens a hunk,
// capturing the old and new line counts (1 when left out).
var hunkHeader = regexp.MustCompile(`^@@ -\d+(?:,(\d+))? \+\d+(?:,(\d+))? @@`)

// sectionPaths returns the paths one element of SplitFiles names, as Paths
// gives them: a file diff that opens with "diff --git", or text that does
// not, which may hold the files of a plain unified diff or be a preamble
// that names none. ok is false when a hunk can't be read, when a hunk comes
// before any path, when a ---/+++ side comes without the other (a header
// cut short), or when a "diff --git" header alone is not known to name one
// path.
func sectionPaths(section string) (paths []string, ok bool) {
	var header string
	var oldLeft, newLeft int
	inHunk := false
	oldSide := false // a "---" line waits for its "+++"
	for _, line := range strings.SplitAfter(section, "\n") {
		if line == "" {
			continue // after the final newline
		}
		line = strings.TrimRight(line, "\r\n")
		if inHunk {
			switch {
			case line == "" || line[0] == ' ': // context, its blank stripped by some tools
				oldLeft--
				newLeft--
			case line[0] == '-':
				oldLeft--
			case line[0] == '+':
				newLeft--
			case line[0] == '\\': // "\ No newline at end of file"
			default:
				return paths, false
			}
			if oldLeft < 0 || newLeft < 0 {
				return paths, false
			}
			inHunk = oldLeft > 0 || newLeft > 0
			continue
		}
		switch {
		case strings.HasPrefix(line, "diff --git "):
			header = strings.TrimPrefix(line, "diff --git ")
		case strings.HasPrefix(line, "@@"):
			m := hunkHeader.FindStringSubmatch(line)
			if m == nil || len(paths) == 0 || oldSide {
				return paths, false
			}
			oldLeft, newLeft = hunkCount(m[1]), hunkCount(m[2])
			if oldLeft < 0 || newLeft < 0 {
				return paths, false
			}
			inHunk = oldLeft > 0 || newLeft > 0
		case strings.HasPrefix(line, "--- "):
			p, sideOK := prefixedSide(strings.TrimPrefix(line, "--- "), "a/")
			if oldSide || !sideOK {
				return paths, false
			}
			oldSide = true
			paths = appendPath(paths, p)
		case strings.HasPrefix(line, "+++ "):
			p, sideOK := prefixedSide(strings.TrimPrefix(line, "+++ "), "b/")
			if !oldSide || !sideOK {
				return paths, false
			}
			oldSide = false
			paths = appendPath(paths, p)
		default:
			for _, prefix := range []string{"rename from ", "rename to ", "copy from ", "copy to "} {
				if strings.HasPrefix(line, prefix) {
					paths = appendPath(paths, unquote(strings.TrimPrefix(line, prefix)))
				}
			}
		}
	}
	if inHunk || oldSide {
		return paths, false // cut short
	}
	if len(paths) > 0 || !strings.HasPrefix(section, "diff --git ") {
		return paths, true
	}
	// A file diff with no hunk and no rename or copy, such as a binary or
	// mode change, names its file only in its header, whose two sides are
	// then the same path.
	p := headerPath(header)
	if p == "" {
		return nil, false
	}
	return []string{p}, sameSides(header, p)
}

// hunkCount parses the line count of one side of a hunk header, 1 when it
// is left out.
func hunkCount(s string) int {
	if s == "" {
		return 1
	}
	n, err := strconv.Atoi(s)
	if err != nil {
		return -1 // too large to be real: the hunk can't be read
	}
	return n
}

// appendPath appends p to paths unless it is empty (a /dev/null side).
// Paths drops repeats.
func appendPath(paths []string, p string) []string {
	if p == "" {
		return paths
	}
	return append(paths, p)
}

// sameSides reports whether the "diff --git" header names the path p on
// both sides, plain or quoted, with git's default a/ and b/ prefixes or
// with none (diff.noprefix).
func sameSides(header, p string) bool {
	if header == "a/"+p+" b/"+p || header == p+" "+p {
		return true
	}
	i := strings.LastIndex(header, ` "`)
	if !strings.HasPrefix(header, `"`) || i <= 0 {
		return false
	}
	oldSide, newSide := unquote(header[:i]), unquote(header[i+1:])
	return (oldSide == "a/"+p && newSide == "b/"+p) || (oldSide == p && newSide == p)
}

// prefixedSide decodes one side of a ---/+++ line that must carry prefix,
// git's default for that side: it returns the path without it, or "" for
// /dev/null. ok is false for an empty side or one without the prefix.
func prefixedSide(side, prefix string) (p string, ok bool) {
	side = strings.TrimSpace(side)
	if i := strings.Index(side, "\t"); i >= 0 {
		side = side[:i] // optional timestamp after a tab
	}
	if side == "/dev/null" {
		return "", true
	}
	side = unquote(side)
	if len(side) <= len(prefix) || !strings.HasPrefix(side, prefix) {
		return "", false
	}
	return side[len(prefix):], true
}

// sidePath decodes one side of a ---/+++ line. It returns "" for /dev/null
// or an empty side.
func sidePath(side, prefix string) string {
	side = strings.TrimSpace(side)
	if i := strings.Index(side, "\t"); i >= 0 {
		side = side[:i] // optional timestamp after a tab
	}
	if side == "" || side == "/dev/null" {
		return ""
	}
	side = unquote(side)
	return strings.TrimPrefix(side, prefix)
}

// headerPath splits "a/X b/X" (both sides identical for a modification)
// in the middle so that a path containing spaces is kept whole; quoted
// sides are decoded. Renames (different sides) yield the new side when it
// can be identified, else "".
func headerPath(rest string) string {
	rest = strings.TrimSpace(rest)
	if strings.HasPrefix(rest, "\"") {
		// "a/X" "b/Y": take the last quoted token.
		if i := strings.LastIndex(rest, " \""); i >= 0 {
			return strings.TrimPrefix(unquote(rest[i+1:]), "b/")
		}
		return ""
	}
	if len(rest)%2 == 1 {
		mid := len(rest) / 2
		if rest[mid] == ' ' && rest[:mid] == "a"+rest[mid+2:] {
			return strings.TrimPrefix(rest[mid+1:], "b/")
		}
		if rest[mid] == ' ' && rest[:mid] == rest[mid+1:] {
			return rest[:mid] // no prefixes (diff.noprefix)
		}
	}
	// Different sides (rename) or unusual spacing: best effort on the last
	// "b/" token.
	if i := strings.LastIndex(rest, " b/"); i >= 0 {
		return rest[i+3:]
	}
	return ""
}

// unquote decodes a Git-quoted path ("my\303\251.go") when quoted;
// unquoted input is returned unchanged.
func unquote(s string) string {
	if len(s) < 2 || s[0] != '"' || s[len(s)-1] != '"' {
		return s
	}
	if u, err := strconv.Unquote(s); err == nil {
		return u
	}
	return s[1 : len(s)-1]
}
