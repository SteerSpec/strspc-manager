package gitdiff

import (
	"strconv"
	"strings"
)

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

// SplitFileDiffs splits a unified diff into its file diffs, as SplitFiles
// does, and also splits a plain unified diff, which has no "diff --git"
// lines: there a file starts at a "---" line that follows the "+++" line of
// the file before. Hunks are skipped by their line counts, so a removed or
// added line that reads like a header ("--- a/x") stays in its hunk. Any
// preamble before the first file becomes its own element.
func SplitFileDiffs(diff string) []string {
	var files []string
	var cur strings.Builder
	var oldLeft, newLeft int
	inHunk, newSide := false, false
	flush := func() {
		if cur.Len() > 0 {
			files = append(files, cur.String())
			cur.Reset()
		}
		newSide = false
	}
	for _, raw := range strings.SplitAfter(diff, "\n") {
		if raw == "" {
			continue // after the final newline
		}
		line := strings.TrimRight(raw, "\r\n")
		if inHunk {
			switch {
			case line == "" || line[0] == ' ':
				oldLeft--
				newLeft--
			case line[0] == '-':
				oldLeft--
			case line[0] == '+':
				newLeft--
			case line[0] == '\\': // "\ No newline at end of file"
			default:
				inHunk = false // the counts were wrong: read it as a header line
			}
			if inHunk {
				inHunk = oldLeft > 0 || newLeft > 0
				cur.WriteString(raw)
				continue
			}
		}
		switch {
		case strings.HasPrefix(line, "diff --git "):
			flush()
		case strings.HasPrefix(line, "--- "):
			if newSide {
				flush()
			}
		case strings.HasPrefix(line, "+++ "):
			newSide = true
		case strings.HasPrefix(line, "@@"):
			if m := hunkHeader.FindStringSubmatch(line); m != nil {
				oldLeft, newLeft = hunkCount(m[1]), hunkCount(m[2])
				inHunk = oldLeft > 0 || newLeft > 0
			}
		}
		cur.WriteString(raw)
	}
	flush()
	return files
}
