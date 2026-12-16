// Package udiff reads unified diffs as git writes them: it splits a diff
// into its files and a file into its hunks, names the path of a file diff,
// and lists the lines a hunk changes. It imports nothing of ruleeval, so
// that both the Evaluator and the planners of the providers can use it.
package udiff

import (
	"strconv"
	"strings"
)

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

// SplitHunks separates a single file's diff into its header (everything
// before the first "@@") and its hunks.
func SplitHunks(file string) (header string, hunks []string) {
	var cur strings.Builder
	inHunk := false
	for _, line := range strings.SplitAfter(file, "\n") {
		if strings.HasPrefix(line, "@@") {
			if inHunk {
				hunks = append(hunks, cur.String())
			} else {
				header = cur.String()
				inHunk = true
			}
			cur.Reset()
		}
		cur.WriteString(line)
	}
	if inHunk {
		hunks = append(hunks, cur.String())
	} else {
		header = cur.String()
	}
	return header, hunks
}

// FilePath extracts the path of a file diff, which diagnostics and the file
// list of a partial diff both use. It prefers the exact "rename to" or
// "copy to" line, then the "+++" line (the "---" line for deletions),
// decoding Git's C-style quoting, and falls back to the "diff --git a/X b/X"
// header, which it splits in the middle so that paths containing spaces
// survive.
func FilePath(file string) string {
	var header, oldSide string
	for _, line := range strings.SplitAfter(file, "\n") {
		line = strings.TrimRight(line, "\r\n")
		switch {
		case strings.HasPrefix(line, "diff --git "):
			header = strings.TrimPrefix(line, "diff --git ")
		case strings.HasPrefix(line, "rename to "):
			return unquoteGit(strings.TrimPrefix(line, "rename to "))
		case strings.HasPrefix(line, "copy to "):
			return unquoteGit(strings.TrimPrefix(line, "copy to "))
		case strings.HasPrefix(line, "--- "):
			oldSide = strings.TrimPrefix(line, "--- ")
		case strings.HasPrefix(line, "+++ "):
			if p := diffSidePath(strings.TrimPrefix(line, "+++ "), "b/"); p != "" {
				return p
			}
			if p := diffSidePath(oldSide, "a/"); p != "" {
				return p // new side is /dev/null: the file was deleted
			}
		}
	}
	if header != "" {
		if p := headerPath(header); p != "" {
			return p
		}
	}
	return "<unknown>"
}

// diffSidePath decodes one side of a ---/+++ line. It returns "" for
// /dev/null or an empty side.
func diffSidePath(side, prefix string) string {
	side = strings.TrimSpace(side)
	if i := strings.Index(side, "\t"); i >= 0 {
		side = side[:i] // optional timestamp after a tab
	}
	if side == "" || side == "/dev/null" {
		return ""
	}
	side = unquoteGit(side)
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
			return strings.TrimPrefix(unquoteGit(rest[i+1:]), "b/")
		}
		return ""
	}
	if len(rest)%2 == 1 {
		mid := len(rest) / 2
		if rest[mid] == ' ' && rest[:mid] == "a"+rest[mid+2:] {
			return strings.TrimPrefix(rest[mid+1:], "b/")
		}
	}
	// Different sides (rename) or unusual spacing: best effort on the last
	// "b/" token.
	if i := strings.LastIndex(rest, " b/"); i >= 0 {
		return rest[i+3:]
	}
	return ""
}

// unquoteGit decodes a Git-quoted path ("my\303\251.go") when quoted;
// unquoted input is returned unchanged.
func unquoteGit(s string) string {
	if len(s) < 2 || s[0] != '"' || s[len(s)-1] != '"' {
		return s
	}
	if u, err := strconv.Unquote(s); err == nil {
		return u
	}
	return s[1 : len(s)-1]
}

// Removed is a line a hunk removes: its text, without the "-", and where it
// was, as the number of the line of the new file it now sits before.
type Removed struct {
	// Before is the new-file line the removed line sat just above.
	Before int
	// Text is the line's content.
	Text string
}

// Changes lists the lines a hunk changes: the new-file numbers of the lines
// it adds, and the lines it removes. A hunk whose "@@" header does not parse
// changes nothing that can be placed.
func Changes(hunk string) (added []int, removed []Removed) {
	lines := strings.Split(strings.TrimSuffix(hunk, "\n"), "\n")
	line, ok := newStart(lines[0])
	if !ok {
		return nil, nil
	}
	for _, l := range lines[1:] {
		l = strings.TrimSuffix(l, "\r")
		switch {
		case strings.HasPrefix(l, "+"):
			added = append(added, line)
			line++
		case strings.HasPrefix(l, "-"):
			removed = append(removed, Removed{Before: line, Text: l[1:]})
		case strings.HasPrefix(l, "\\"):
			// "\ No newline at end of file" belongs to the line before.
		default:
			line++
		}
	}
	return added, removed
}

// newStart reads the first new-file line of a hunk from its header,
// "@@ -a[,b] +c[,d] @@".
func newStart(header string) (int, bool) {
	rest, ok := strings.CutPrefix(header, "@@ -")
	if !ok {
		return 0, false
	}
	_, rest, ok = strings.Cut(rest, " +")
	if !ok {
		return 0, false
	}
	end := strings.IndexAny(rest, ", ")
	if end < 0 {
		return 0, false
	}
	n, err := strconv.Atoi(rest[:end])
	if err != nil {
		return 0, false
	}
	return n, true
}

// Created reports whether a file diff creates its file.
func Created(file string) bool {
	header, _ := SplitHunks(file)
	return hasHeaderLine(header, "new file mode ") || hasHeaderLine(header, "--- /dev/null")
}

// Deleted reports whether a file diff deletes its file.
func Deleted(file string) bool {
	header, _ := SplitHunks(file)
	return hasHeaderLine(header, "deleted file mode ") || hasHeaderLine(header, "+++ /dev/null")
}

// hasHeaderLine reports whether a line of header starts with prefix.
func hasHeaderLine(header, prefix string) bool {
	for _, l := range strings.Split(header, "\n") {
		if strings.HasPrefix(strings.TrimRight(l, "\r"), prefix) {
			return true
		}
	}
	return false
}
