package gitdiff

import (
	"reflect"
	"testing"
)

func TestSplitFiles(t *testing.T) {
	a := "diff --git a/a.go b/a.go\n--- a/a.go\n+++ b/a.go\n@@ -1 +1 @@\n+x\n"
	b := "diff --git a/b.go b/b.go\n--- a/b.go\n+++ b/b.go\n@@ -1 +1 @@\n+y\n@@ -5 +5 @@\n+z\n"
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

func TestPaths(t *testing.T) {
	cases := []struct {
		name string
		diff string
		want []string
		ok   bool
	}{
		{"modified", "diff --git a/src/x.go b/src/x.go\n--- a/src/x.go\n+++ b/src/x.go\n@@ -1 +1 @@\n-a\n+b\n", []string{"src/x.go"}, true},
		{"added", "diff --git a/n.go b/n.go\nnew file mode 100644\n--- /dev/null\n+++ b/n.go\n@@ -0,0 +1 @@\n+x\n", []string{"n.go"}, true},
		{"deleted", "diff --git a/gone.go b/gone.go\ndeleted file mode 100644\n--- a/gone.go\n+++ /dev/null\n@@ -1 +0,0 @@\n-x\n", []string{"gone.go"}, true},
		// A rename touches both directories: what left one and what arrived in
		// the other.
		{"rename", "diff --git a/svc/a.go b/lib/a.go\nsimilarity index 90%\nrename from svc/a.go\nrename to lib/a.go\n--- a/svc/a.go\n+++ b/lib/a.go\n@@ -1 +1 @@\n-x\n+y\n", []string{"svc/a.go", "lib/a.go"}, true},
		{"pure rename", "diff --git a/old b/y b/docs/SPEC.md\nsimilarity index 100%\nrename from old\nrename to y b/docs/SPEC.md\n", []string{"old", "y b/docs/SPEC.md"}, true},
		{"rename quoted", "diff --git a/old \"b/caf\\303\\251 b/x.go\"\nrename from old\nrename to \"caf\\303\\251 b/x.go\"\n", []string{"old", "café b/x.go"}, true},
		{"copy", "diff --git a/a.go b/b.go\nsimilarity index 100%\ncopy from a.go\ncopy to b.go\n", []string{"a.go", "b.go"}, true},
		{"binary", "diff --git a/img/x.png b/img/x.png\nindex 1..2 100644\nBinary files a/img/x.png and b/img/x.png differ\n", []string{"img/x.png"}, true},
		{"mode only, spaces", "diff --git a/my dir/x.sh b/my dir/x.sh\nold mode 100644\nnew mode 100755\n", []string{"my dir/x.sh"}, true},
		{"quoted header only", "diff --git \"a/caf\\303\\251.png\" \"b/caf\\303\\251.png\"\nBinary files differ\n", []string{"café.png"}, true},
		{"quoted sides", "diff --git \"a/caf\\303\\251.go\" \"b/caf\\303\\251.go\"\n--- \"a/caf\\303\\251.go\"\n+++ \"b/caf\\303\\251.go\"\n@@ -1 +1 @@\n-a\n+b\n", []string{"café.go"}, true},
		// A removed line that reads like a file header is hunk content.
		{"header-like content", "diff --git a/q.sql b/q.sql\n--- a/q.sql\n+++ b/q.sql\n@@ -1 +1 @@\n--- a/elsewhere/x\n+++ b/elsewhere/y\n", []string{"q.sql"}, true},
		{"two files", "diff --git a/a/x.go b/a/x.go\n--- a/a/x.go\n+++ b/a/x.go\n@@ -1 +1 @@\n-a\n+b\ndiff --git a/b/y.go b/b/y.go\n--- a/b/y.go\n+++ b/b/y.go\n@@ -1 +1 @@\n-a\n+b\n", []string{"a/x.go", "b/y.go"}, true},
		{"same path twice", "diff --git a/x.go b/x.go\n--- a/x.go\n+++ b/x.go\n@@ -1 +1 @@\n-a\n+b\ndiff --git a/x.go b/x.go\n--- a/x.go\n+++ b/x.go\n@@ -9 +9 @@\n-a\n+b\n", []string{"x.go"}, true},
		{"preamble", "commit abc\nAuthor: x\n\ndiff --git a/x.go b/x.go\n--- a/x.go\n+++ b/x.go\n@@ -1 +1 @@\n-a\n+b\n", []string{"x.go"}, true},
		// A plain unified diff has no "diff --git" header to split it on: its
		// hunks are counted so that the next file's header is found.
		{"plain two files", "--- a/x.go\t2026-01-01\n+++ b/x.go\t2026-01-02\n@@ -1,2 +1,2 @@\n ctx\n-a\n+b\n--- a/y/z.go\n+++ b/y/z.go\n@@ -3 +3 @@\n-c\n+d\n", []string{"x.go", "y/z.go"}, true},
		{"plain no newline marker", "--- a/x.go\n+++ b/x.go\n@@ -1 +1 @@\n-a\n\\ No newline at end of file\n+b\n\\ No newline at end of file\n--- a/w.go\n+++ b/w.go\n@@ -1 +1 @@\n-a\n+b\n", []string{"x.go", "w.go"}, true},
		{"plain empty context line", "--- a/x.go\n+++ b/x.go\n@@ -1,3 +1,3 @@\n\n-a\n+b\n\n--- a/w.go\n+++ b/w.go\n@@ -1 +1 @@\n-a\n+b\n", []string{"x.go", "w.go"}, true},
		// Only git's default a/ and b/ prefixes are read off a ---/+++ side:
		// under diff.mnemonicPrefix (i/, w/, …) or diff.noprefix a side can't
		// tell its prefix from a real directory, nor can a plain diff -u.
		{"mnemonic prefixes", "diff --git i/x.go w/x.go\nindex 1..2 100644\n--- i/x.go\n+++ w/x.go\n@@ -1 +1 @@\n-a\n+b\n", nil, false},
		{"no prefix", "diff --git x.go x.go\nindex 1..2 100644\n--- x.go\n+++ x.go\n@@ -1 +1 @@\n-a\n+b\n", nil, false},
		// Under diff.noprefix a file in a real top-level a/ directory looks
		// prefixed on its old side, but its new side has no b/: refused.
		{"no prefix, top-level a/", "diff --git a/x.go a/x.go\nindex 1..2 100644\n--- a/x.go\n+++ a/x.go\n@@ -1 +1 @@\n-a\n+b\n", []string{"x.go"}, false},
		{"plain unprefixed", "--- x.go\t2026-01-01\n+++ x.go\t2026-01-02\n@@ -1 +1 @@\n-a\n+b\n", nil, false},
		{"deleted, no prefix", "--- x.go\n+++ /dev/null\n@@ -1 +0,0 @@\n-a\n", nil, false},
		{"mnemonic binary", "diff --git i/a/b.png w/a/b.png\nindex 1..2 100644\nBinary files i/a/b.png and w/a/b.png differ\n", nil, false},
		{"no prefix binary", "diff --git a/b.png a/b.png\nindex 1..2 100644\nBinary files a/b.png and a/b.png differ\n", []string{"a/b.png"}, true},
		{"no prefix header only", "diff --git my dir/b.png my dir/b.png\nindex 1..2 100644\nBinary files my dir/b.png and my dir/b.png differ\n", []string{"my dir/b.png"}, true},
		{"no prefix quoted header only", "diff --git \"caf\\303\\251.png\" \"caf\\303\\251.png\"\nBinary files differ\n", []string{"café.png"}, true},
		{"crlf", "diff --git a/x.go b/x.go\r\n--- a/x.go\r\n+++ b/x.go\r\n@@ -1 +1 @@\r\n-a\r\n+b\r\n", []string{"x.go"}, true},
		// What can't be read for sure is reported, so a caller never decides
		// on a partial list.
		{"garbage", "garbage\n", nil, false},
		{"bad hunk header", "--- a/x.go\n+++ b/x.go\n@@ nonsense @@\n+a\n", []string{"x.go"}, false},
		{"hunk count too large", "--- a/x.go\n+++ b/x.go\n@@ -1,99999999999999999999 +1,99999999999999999999 @@\n-a\n+b\n", []string{"x.go"}, false},
		{"combined diff", "--- a/x.go\n+++ b/x.go\n@@@ -1,1 -1,1 +1,1 @@@\n++a\n", []string{"x.go"}, false},
		// A file header cut short names one side only: the other could be
		// anywhere.
		{"truncated header", "diff --git a/svc/x b/svc/x\n--- a/svc/x\n", []string{"svc/x"}, false},
		{"old side only before a hunk", "--- a/x.go\n@@ -1 +1 @@\n-a\n+b\n", []string{"x.go"}, false},
		{"new side only", "--- a/x.go\n+++ b/x.go\n@@ -1 +1 @@\n-a\n+b\n+++ b/y.go\n@@ -1 +1 @@\n-a\n+b\n", []string{"x.go"}, false},
		{"hunk without header", "@@ -1 +1 @@\n-a\n+b\n", nil, false},
		{"unreadable header", "diff --git nonsense\nBinary files differ\n", nil, false},
		{"rename header without rename lines", "diff --git a/old name.go b/new name.go\nsimilarity index 90%\n", []string{"new name.go"}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := Paths(tc.diff)
			if !reflect.DeepEqual(got, tc.want) || ok != tc.ok {
				t.Errorf("Paths = %q, %v; want %q, %v", got, ok, tc.want, tc.ok)
			}
		})
	}
}

func TestPath(t *testing.T) {
	cases := map[string]struct{ diff, want string }{
		"plain":         {"diff --git a/src/x.go b/src/x.go\n--- a/src/x.go\n+++ b/src/x.go\n@@ -1 +1 @@\n", "src/x.go"},
		"plus-only":     {"--- a/old.go\n+++ b/new.go\n@@ -1 +1 @@\n", "new.go"},
		"garbage":       {"garbage\n", Unknown},
		"spaces":        {"diff --git a/src/my file.go b/src/my file.go\n--- a/src/my file.go\n+++ b/src/my file.go\n@@ -1 +1 @@\n", "src/my file.go"},
		"spaces-header": {"diff --git a/src/my file.go b/src/my file.go\nBinary files differ\n", "src/my file.go"},
		"quoted":        {"diff --git \"a/caf\\303\\251.go\" \"b/caf\\303\\251.go\"\n--- \"a/caf\\303\\251.go\"\n+++ \"b/caf\\303\\251.go\"\n@@ -1 +1 @@\n", "café.go"},
		"quoted-header": {"diff --git \"a/with \\\"q\\\".go\" \"b/with \\\"q\\\".go\"\nBinary files differ\n", "with \"q\".go"},
		"deleted":       {"diff --git a/gone.go b/gone.go\ndeleted file mode 100644\n--- a/gone.go\n+++ /dev/null\n@@ -1 +0,0 @@\n-x\n", "gone.go"},
		"timestamp":     {"--- a/t.go\t2026-01-01 00:00:00\n+++ b/t.go\t2026-01-02 00:00:00\n@@ -1 +1 @@\n", "t.go"},
		"no-prefix":     {"diff --git my dir/b.png my dir/b.png\nBinary files differ\n", "my dir/b.png"},
		"rename-header": {"diff --git a/old name.go b/new name.go\nsimilarity index 90%\n", "new name.go"},
		"rename-to":     {"diff --git a/old b/y b/docs/SPEC.md\nsimilarity index 100%\nrename from old\nrename to y b/docs/SPEC.md\n", "y b/docs/SPEC.md"},
		"rename-quoted": {"diff --git a/old \"b/caf\\303\\251 b/x.go\"\nrename from old\nrename to \"caf\\303\\251 b/x.go\"\n", "café b/x.go"},
		"copy-to":       {"diff --git a/old b/y b/docs/SPEC.md\nsimilarity index 100%\ncopy from old\ncopy to y b/docs/SPEC.md\n", "y b/docs/SPEC.md"},
	}
	for name, tc := range cases {
		if got := Path(tc.diff); got != tc.want {
			t.Errorf("%s: Path = %q, want %q", name, got, tc.want)
		}
	}
}
