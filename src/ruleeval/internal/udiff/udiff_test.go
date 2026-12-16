package udiff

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

func TestSplitFiles(t *testing.T) {
	a := fileDiff("a.go", hunk(1, "x"))
	b := fileDiff("b.go", hunk(1, "y"), hunk(5, "z"))
	files := SplitFiles(a + b)
	if len(files) != 2 || files[0] != a || files[1] != b {
		t.Fatalf("SplitFiles = %q", files)
	}
	if got := SplitFiles(""); len(got) != 0 {
		t.Errorf("empty diff → %d files", len(got))
	}
	if got := SplitFiles("preamble\n" + a); len(got) != 2 || got[0] != "preamble\n" {
		t.Errorf("preamble should be its own element, got %q", got)
	}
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

func TestFilePath(t *testing.T) {
	cases := map[string]struct{ diff, want string }{
		"plain":         {fileDiff("src/x.go", hunk(1, "a")), "src/x.go"},
		"plus-only":     {"--- a/old.go\n+++ b/new.go\n@@ -1 +1 @@\n", "new.go"},
		"garbage":       {"garbage\n", "<unknown>"},
		"spaces":        {fileDiff("src/my file.go", hunk(1, "a")), "src/my file.go"},
		"spaces-header": {"diff --git a/src/my file.go b/src/my file.go\nBinary files differ\n", "src/my file.go"},
		"quoted":        {"diff --git \"a/caf\\303\\251.go\" \"b/caf\\303\\251.go\"\n--- \"a/caf\\303\\251.go\"\n+++ \"b/caf\\303\\251.go\"\n@@ -1 +1 @@\n", "café.go"},
		"quoted-header": {"diff --git \"a/with \\\"q\\\".go\" \"b/with \\\"q\\\".go\"\nBinary files differ\n", "with \"q\".go"},
		"deleted":       {"diff --git a/gone.go b/gone.go\ndeleted file mode 100644\n--- a/gone.go\n+++ /dev/null\n@@ -1 +0,0 @@\n-x\n", "gone.go"},
		"timestamp":     {"--- a/t.go\t2026-01-01 00:00:00\n+++ b/t.go\t2026-01-02 00:00:00\n@@ -1 +1 @@\n", "t.go"},
		"rename-header": {"diff --git a/old name.go b/new name.go\nsimilarity index 90%\n", "new name.go"},
		"rename-to":     {"diff --git a/old b/y b/docs/SPEC.md\nsimilarity index 100%\nrename from old\nrename to y b/docs/SPEC.md\n", "y b/docs/SPEC.md"},
		"rename-quoted": {"diff --git a/old \"b/caf\\303\\251 b/x.go\"\nrename from old\nrename to \"caf\\303\\251 b/x.go\"\n", "café b/x.go"},
		"copy-to":       {"diff --git a/old b/y b/docs/SPEC.md\nsimilarity index 100%\ncopy from old\ncopy to y b/docs/SPEC.md\n", "y b/docs/SPEC.md"},
	}
	for name, tc := range cases {
		if got := FilePath(tc.diff); got != tc.want {
			t.Errorf("%s: FilePath = %q, want %q", name, got, tc.want)
		}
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
