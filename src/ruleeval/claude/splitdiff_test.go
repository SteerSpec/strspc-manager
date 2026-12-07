package claude

import "testing"

func TestSplitDiff(t *testing.T) {
	diff := "preamble\n" +
		"diff --git a/a.go b/a.go\n--- a/a.go\n+++ b/a.go\n@@ -1,2 +1,2 @@ func A() {\n-x\n+y\n@@ -10,1 +10,2 @@ func B() {\n+z\n" +
		"diff --git a/old.go b/new.go\nrename from old.go\nrename to new.go\n"
	got := SplitDiff(diff)
	if len(got) != 2 {
		t.Fatalf("got %d files: %+v", len(got), got)
	}
	if got[0].Path != "a.go" || len(got[0].Hunks) != 2 || got[0].Hunks[1] != "@@ -10,1 +10,2 @@ func B() {\n+z\n" {
		t.Errorf("a.go = %+v", got[0])
	}
	if got[1].Path != "new.go" || len(got[1].Hunks) != 0 {
		t.Errorf("rename = %+v", got[1])
	}
}
