package gitdiff

import (
	"slices"
	"strconv"
	"strings"
	"testing"
)

func fileDiff(path string, hunks ...string) string {
	var b strings.Builder
	b.WriteString("diff --git a/" + path + " b/" + path + "\n")
	b.WriteString("--- a/" + path + "\n+++ b/" + path + "\n")
	for _, h := range hunks {
		b.WriteString(h)
	}
	return b.String()
}

func hunk(start int, lines ...string) string {
	var b strings.Builder
	b.WriteString("@@ -" + strconv.Itoa(start) + ",1 +" + strconv.Itoa(start) + "," + strconv.Itoa(len(lines)) + " @@\n")
	for _, l := range lines {
		b.WriteString("+" + l + "\n")
	}
	return b.String()
}

func TestSplitHunks(t *testing.T) {
	h1, h2 := hunk(1, "y"), hunk(5, "z")
	header, hunks := SplitHunks(fileDiff("b.go", h1, h2))
	if header != "diff --git a/b.go b/b.go\n--- a/b.go\n+++ b/b.go\n" {
		t.Errorf("header = %q", header)
	}
	if len(hunks) != 2 || hunks[0] != h1 || hunks[1] != h2 {
		t.Errorf("hunks = %q", hunks)
	}
	header, hunks = SplitHunks("Binary files differ\n")
	if header != "Binary files differ\n" || len(hunks) != 0 {
		t.Errorf("no-hunk file: header=%q hunks=%q", header, hunks)
	}
}

func TestChanges(t *testing.T) {
	h := "@@ -10,6 +12,6 @@ func x() {\n" +
		" ctx\n" + // 12
		"-old a\n" + // before 13
		"+new a\n" + // 13
		" ctx\n" + // 14
		"-gone\n" + // before 15
		"\\ No newline at end of file\n" +
		"\n" + // a blank context line some tools write without its space: 15
		"+added\n" // 16
	added, removed := Changes(h)
	if want := []int{13, 16}; !slices.Equal(added, want) {
		t.Errorf("added = %v, want %v", added, want)
	}
	want := []Removed{{Before: 13, Text: "old a"}, {Before: 15, Text: "gone"}}
	if !slices.Equal(removed, want) {
		t.Errorf("removed = %+v, want %+v", removed, want)
	}
	if a, r := Changes("@@ garbage @@\n+x\n"); a != nil || r != nil {
		t.Errorf("unparsable header: added %v removed %v, want none", a, r)
	}
	if a, _ := Changes("@@ -0,0 +1 @@\n+only\n"); !slices.Equal(a, []int{1}) {
		t.Errorf("header without counts: added %v, want [1]", a)
	}
}

func TestCreatedDeleted(t *testing.T) {
	created := "diff --git a/n.json b/n.json\nnew file mode 100644\n--- /dev/null\n+++ b/n.json\n@@ -0,0 +1 @@\n+{}\n"
	deleted := "diff --git a/g.json b/g.json\ndeleted file mode 100644\n--- a/g.json\n+++ /dev/null\n@@ -1 +0,0 @@\n-{}\n"
	plain := fileDiff("p.json", hunk(1, "x"))
	bare := "--- /dev/null\n+++ b/n.json\n@@ -0,0 +1 @@\n+{}\n"
	for name, tc := range map[string]struct {
		diff             string
		created, deleted bool
	}{
		"created": {created, true, false},
		"deleted": {deleted, false, true},
		"plain":   {plain, false, false},
		"bare":    {bare, true, false},
		// A hunk line that looks like a header is content, not a header.
		"content": {fileDiff("p.json", "@@ -1 +1 @@\n---- /dev/null\n++++ /dev/null\n"), false, false},
	} {
		if got := Created(tc.diff); got != tc.created {
			t.Errorf("%s: Created = %v, want %v", name, got, tc.created)
		}
		if got := Deleted(tc.diff); got != tc.deleted {
			t.Errorf("%s: Deleted = %v, want %v", name, got, tc.deleted)
		}
	}
}

func TestSplitFileDiffs(t *testing.T) {
	gitA, gitB := fileDiff("a.go", hunk(1, "x")), fileDiff("b.go", hunk(1, "y"))
	plainA := "--- a/a.go\n+++ b/a.go\n@@ -1 +1 @@\n--- not a header\n+++ nor this\n"
	plainB := "--- a/b.go\t2026-01-01\n+++ b/b.go\t2026-01-02\n@@ -1 +1 @@\n-y\n+z\n\\ No newline at end of file\n"
	for name, tc := range map[string]struct {
		diff string
		want []string
	}{
		"git":          {gitA + gitB, []string{gitA, gitB}},
		"plain":        {plainA + plainB, []string{plainA, plainB}},
		"preamble":     {"note\n" + gitA, []string{"note\n", gitA}},
		"empty":        {"", nil},
		"one plain":    {plainB, []string{plainB}},
		"short hunk":   {"--- a/a.go\n+++ b/a.go\n@@ -1,5 +1,5 @@\n-a\n+b\n" + gitB, []string{"--- a/a.go\n+++ b/a.go\n@@ -1,5 +1,5 @@\n-a\n+b\n", gitB}},
		"unread count": {"--- a/a.go\n+++ b/a.go\n@@ -1,x +1 @@\n-a\n" + plainB, []string{"--- a/a.go\n+++ b/a.go\n@@ -1,x +1 @@\n-a\n", plainB}},
	} {
		if got := SplitFileDiffs(tc.diff); !slices.Equal(got, tc.want) {
			t.Errorf("%s: SplitFileDiffs = %q, want %q", name, got, tc.want)
		}
	}
}
