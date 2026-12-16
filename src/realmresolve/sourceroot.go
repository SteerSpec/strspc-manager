package realmresolve

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// userHomeDir returns the user's home directory. Tests replace it.
var userHomeDir = os.UserHomeDir

// realDir returns dir made absolute, with its links evaluated.
func realDir(dir string) (string, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(abs)
}

// treeSourceRoot returns the root that the local dependency sources of the
// Realm at rootDir must stay inside, and that its sub-realms narrow
// (narrowRoot): the root the caller named (WithSourceRoot), which must hold
// rootDir; with none named, the materialised subtree itself for a Realm with
// an origin, whose sources that leave it are rebased on the origin repository
// instead; otherwise the innermost git repository holding rootDir (repoTop),
// or rootDir itself when no repository holds it. The result has its links
// evaluated. A named root does not hold a rootDir that does not resolve. With
// none named, the result is "" with no error when rootDir does not resolve:
// no local source can be checked then, so none is resolved.
func (r *RealmResolver) treeSourceRoot(rootDir string) (string, error) {
	d, dirErr := realDir(rootDir)
	if r.cfg.SourceRoot != "" {
		root, err := realDir(r.cfg.SourceRoot)
		if err != nil {
			return "", fmt.Errorf("source root %q: %w", r.cfg.SourceRoot, err)
		}
		if dirErr != nil {
			return "", fmt.Errorf("source root %q: realm directory %q: %w", r.cfg.SourceRoot, rootDir, dirErr)
		}
		if !within(root, d) {
			return "", fmt.Errorf("source root %q does not hold the realm directory %q", r.cfg.SourceRoot, rootDir)
		}
		return root, nil
	}
	if dirErr != nil {
		return "", nil
	}
	if r.cfg.Origin != nil {
		return d, nil
	}
	if top := repoTop(d); top != "" {
		return top, nil
	}
	return d, nil
}

// narrowRoot returns the root that the local sources of the Realm in d, a
// directory with its links evaluated inside root, must stay inside: the
// innermost git repository holding d when that is inside root, and root
// otherwise. A Realm's root only narrows the one it was reached in.
func narrowRoot(root, d string) string {
	if top := repoTop(d); top != "" && within(root, top) {
		return top
	}
	return root
}

// repoTop returns the top level of the innermost git repository holding d, a
// directory with its links evaluated, or "" when there is none. For a
// directory under the home directory the search stops below it: neither the
// home directory nor one above it is taken for the repository.
func repoTop(d string) string {
	home := ""
	if h, err := userHomeDir(); err == nil && h != "" {
		if h, err = realDir(h); err == nil && within(h, d) {
			home = h
		}
	}
	for cur := d; ; {
		if home != "" && within(cur, home) {
			return "" // The home directory or one above it.
		}
		if isRepoDir(cur) {
			return cur
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return ""
		}
		cur = parent
	}
}

// isRepoDir reports whether dir is the top level of a git repository: its
// .git is a directory holding HEAD, or a file whose gitdir: line names a
// directory that exists, as a worktree's or a submodule's does.
func isRepoDir(dir string) bool {
	dotGit := filepath.Join(dir, ".git")
	info, err := os.Lstat(dotGit)
	if err != nil {
		return false
	}
	if info.IsDir() {
		head, err := os.Lstat(filepath.Join(dotGit, "HEAD"))
		return err == nil && head.Mode().IsRegular()
	}
	if !info.Mode().IsRegular() {
		return false
	}
	data, err := os.ReadFile(dotGit)
	if err != nil {
		return false
	}
	line, _, _ := strings.Cut(string(data), "\n")
	gitDir, ok := strings.CutPrefix(strings.TrimSpace(line), "gitdir:")
	if gitDir = strings.TrimSpace(gitDir); !ok || gitDir == "" {
		return false
	}
	if !filepath.IsAbs(gitDir) {
		gitDir = filepath.Join(dir, gitDir)
	}
	info, err = os.Stat(gitDir)
	return err == nil && info.IsDir()
}

// within reports whether p is root or below it. Both are absolute and clean.
func within(root, p string) bool {
	rel, err := filepath.Rel(root, p)
	if err != nil || filepath.IsAbs(rel) {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// sourceTarget returns the directory that the local source, walked from
// baseDir as realmfs.DirFrom walks it, names, with the links of the part of
// baseDir it keeps evaluated. It looks at nothing below that part: DirFrom
// refuses a link there.
func sourceTarget(baseDir, source string) (string, error) {
	abs, err := filepath.Abs(baseDir)
	if err != nil {
		return "", err
	}
	target := filepath.Join(abs, filepath.FromSlash(source))
	kept := abs
	for !within(kept, target) {
		kept = filepath.Dir(kept)
	}
	real, err := filepath.EvalSymlinks(kept)
	if err != nil {
		return "", err
	}
	rel, err := filepath.Rel(kept, target)
	if err != nil {
		return "", err
	}
	return filepath.Join(real, rel), nil
}
