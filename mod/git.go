package mod

// Modules are fetched with the git command, so that private repositories work
// with its usual credentials. What a repository holds is hostile until proven
// otherwise:
//
//   - git's arguments are a URL made from a checked module path, and refs that
//     git itself listed or that are checked, after --end-of-options;
//   - only https and ssh are spoken;
//   - nothing is checked out: files are read as the objects they are, so hooks,
//     filters, LFS, textconv and .gitattributes have no say, and the files are
//     those of the commit's tree;
//   - submodules are left out, and symbolic links and odd names are refused.

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	maxFiles   = 10000
	maxBytes   = 64 << 20
	maxListing = 32 << 20

	// testRoot, for tests of alloyc, names a directory that stands for every
	// host: the repository of example.com/a/b is <root>/example.com/a/b. Only
	// while it is set is the file transport allowed.
	testRoot = "ALLOY_TEST_GIT_ROOT"
)

type blob struct {
	name string
	data []byte
}

// repository is one fetched with all its branches and tags.
type repository struct {
	dir  string // a bare repository
	refs map[string]string
}

type fetcher struct {
	tmp   string
	repos map[string]*repository // by URL
	fails map[string]error
}

func newFetcher() (*fetcher, error) {
	tmp, err := os.MkdirTemp("", "alloyc-git-")
	if err != nil {
		return nil, err
	}
	return &fetcher{tmp: tmp, repos: map[string]*repository{}, fails: map[string]error{}}, nil
}

func (g *fetcher) close() { os.RemoveAll(g.tmp) }

func gitEnv() []string {
	var env []string
	for _, e := range os.Environ() {
		name, _, _ := strings.Cut(e, "=")
		switch name { // these would point git at another repository
		case "GIT_DIR", "GIT_WORK_TREE", "GIT_COMMON_DIR", "GIT_INDEX_FILE", "GIT_OBJECT_DIRECTORY",
			"GIT_ALTERNATE_OBJECT_DIRECTORIES", "GIT_NAMESPACE", "GIT_ALLOW_PROTOCOL":
			continue
		}
		env = append(env, e)
	}
	protocols := "https:ssh"
	if os.Getenv(testRoot) != "" {
		protocols += ":file"
	}
	env = append(env, "GIT_ALLOW_PROTOCOL="+protocols)
	if !interactive() {
		env = append(env, "GIT_TERMINAL_PROMPT=0")
	}
	return env
}

func interactive() bool {
	in, err := os.Stdin.Stat()
	if err != nil || in.Mode()&os.ModeCharDevice == 0 {
		return false
	}
	null, err := os.Stat(os.DevNull)
	return err != nil || !os.SameFile(in, null)
}

type limited struct {
	b    bytes.Buffer
	left int
}

func (l *limited) Write(p []byte) (int, error) {
	if len(p) > l.left {
		return 0, errors.New("too much output")
	}
	l.left -= len(p)
	return l.b.Write(p)
}

func (g *fetcher) command(dir string, args ...string) *exec.Cmd {
	all := []string{
		"-c", "core.hooksPath=" + os.DevNull,
		"-c", "core.attributesFile=" + os.DevNull,
		"-c", "core.fsmonitor=false",
		"-c", "submodule.recurse=false",
		"-c", "fetch.recurseSubmodules=false",
		"-c", "transfer.fsckObjects=true",
	}
	if dir != "" {
		all = append(all, "--git-dir="+dir)
	}
	cmd := exec.Command("git", append(all, args...)...)
	cmd.Dir, cmd.Env = g.tmp, gitEnv()
	return cmd
}

func (g *fetcher) git(dir string, args ...string) (string, error) {
	cmd := g.command(dir, args...)
	out, msg := &limited{left: maxListing}, &limited{left: 1 << 16}
	cmd.Stdout, cmd.Stderr = out, msg
	if err := cmd.Run(); err != nil {
		if text := strings.TrimSpace(msg.b.String()); text != "" {
			return "", fmt.Errorf("git %s: %s", args[0], printable(text))
		}
		return "", fmt.Errorf("git %s: %w", args[0], err)
	}
	return out.b.String(), nil
}

// printable keeps what a server says from writing to the terminal as it likes.
func printable(s string) string {
	return strings.Map(func(r rune) rune {
		if r != '\n' && !unicode.IsPrint(r) {
			return '?'
		}
		return r
	}, s)
}

// repository fetches the repository at the host and path name.
func (g *fetcher) repository(name string) (*repository, error) {
	url := "https://" + name
	if root := os.Getenv(testRoot); root != "" {
		url = "file://" + filepath.ToSlash(filepath.Join(root, filepath.FromSlash(name)))
	}
	if r := g.repos[url]; r != nil {
		return r, nil
	}
	if err := g.fails[url]; err != nil {
		return nil, err
	}
	r, err := g.fetch(url)
	if err != nil {
		g.fails[url] = err
		return nil, err
	}
	g.repos[url] = r
	return r, nil
}

func (g *fetcher) fetch(url string) (*repository, error) {
	dir, err := os.MkdirTemp(g.tmp, "repo-")
	if err != nil {
		return nil, err
	}
	// An empty template: nothing, hooks included, is copied into the repository.
	if _, err := g.git("", "init", "--quiet", "--bare", "--template=", "--end-of-options", dir); err != nil {
		return nil, err
	}
	if _, err := g.git(dir, "fetch", "--quiet", "--no-tags", "--no-recurse-submodules", "--end-of-options", url,
		"+HEAD:refs/alloy/HEAD", "+refs/heads/*:refs/heads/*", "+refs/tags/*:refs/tags/*"); err != nil {
		return nil, err
	}
	out, err := g.git(dir, "for-each-ref", "--format=%(refname) %(objectname) %(*objectname)")
	if err != nil {
		return nil, err
	}
	r := &repository{dir: dir, refs: map[string]string{}}
	for _, line := range strings.Split(out, "\n") {
		if w := strings.Fields(line); len(w) >= 2 {
			r.refs[w[0]] = w[len(w)-1] // the commit an annotated tag points at
		}
	}
	return r, nil
}

// commit is the full hash of the commit that an object name stands for.
func (g *fetcher) commit(r *repository, object string) (string, error) {
	out, err := g.git(r.dir, "rev-parse", "--verify", "--quiet", "--end-of-options", object+"^{commit}")
	if err != nil {
		return "", errors.New("there is no such commit in the repository")
	}
	return strings.TrimSpace(out), nil
}

// commitTime is when a commit was made.
func (g *fetcher) commitTime(r *repository, commit string) (time.Time, error) {
	out, err := g.git(r.dir, "cat-file", "commit", commit)
	if err != nil {
		return time.Time{}, err
	}
	head, _, _ := strings.Cut(out, "\n\n")
	for _, line := range strings.Split(head, "\n") {
		if rest, ok := strings.CutPrefix(line, "committer "); ok {
			w := strings.Fields(rest)
			if len(w) < 2 {
				break
			}
			s, err := strconv.ParseInt(w[len(w)-2], 10, 64)
			if err != nil || s < 0 || s > 1<<37 {
				break
			}
			return time.Unix(s, 0).UTC(), nil
		}
	}
	return time.Time{}, errors.New("a commit without a readable time")
}

// files reads the module in the directory sub of a commit's tree. Directories
// with an alloy.mod of their own are other modules and are left out.
func (g *fetcher) files(r *repository, commit, sub string) ([]blob, error) {
	out, err := g.git(r.dir, "ls-tree", "-r", "-z", "-l", "--full-tree", "--end-of-options", commit)
	if err != nil {
		return nil, err
	}
	type entry struct {
		mode, object, name string
		size               int64
	}
	var all []entry
	var nested []string
	for _, rec := range strings.Split(out, "\x00") {
		meta, name, ok := strings.Cut(rec, "\t")
		w := strings.Fields(meta) // mode type object size
		if !ok || len(w) != 4 {
			continue
		}
		if sub != "" {
			if name, ok = strings.CutPrefix(name, sub+"/"); !ok {
				continue
			}
		}
		if dir, ok := strings.CutSuffix(name, "/"+FileName); ok {
			nested = append(nested, dir+"/")
		}
		size, _ := strconv.ParseInt(w[3], 10, 64)
		all = append(all, entry{w[0], w[2], name, size})
	}
	var kept []entry
	var total int64
	for _, e := range all {
		if slices.ContainsFunc(nested, func(d string) bool { return strings.HasPrefix(e.name, d) }) {
			continue
		}
		switch e.mode {
		case "160000": // a submodule: not fetched
			continue
		case "100644", "100755":
		case "120000":
			return nil, fmt.Errorf("%q is a symbolic link, which a module can't hold", e.name)
		default:
			return nil, fmt.Errorf("%q is not a plain file", e.name)
		}
		if total += e.size; e.size < 0 || total > maxBytes || len(kept) == maxFiles {
			return nil, fmt.Errorf("the module is larger than %d files or %d MiB", maxFiles, maxBytes>>20)
		}
		kept = append(kept, e)
	}
	names := make([]string, len(kept))
	var want strings.Builder
	for i, e := range kept {
		names[i] = e.name
		want.WriteString(e.object + "\n")
	}
	if err := checkNames(names); err != nil {
		return nil, err
	}

	cmd := g.command(r.dir, "cat-file", "--batch")
	cmd.Stdin = strings.NewReader(want.String())
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	defer func() {
		cmd.Process.Kill()
		cmd.Wait()
	}()
	in := bufio.NewReader(pipe)
	files := make([]blob, len(kept))
	for i, e := range kept {
		head, err := in.ReadString('\n')
		if err != nil || head != fmt.Sprintf("%s blob %d\n", e.object, e.size) {
			return nil, fmt.Errorf("git cat-file: can't read %q", e.name)
		}
		data := make([]byte, e.size+1) // the line break after the contents
		if _, err := io.ReadFull(in, data); err != nil {
			return nil, err
		}
		files[i] = blob{e.name, data[:e.size]}
	}
	return files, nil
}

// checkNames refuses names that could leave the module's directory, that some
// system can't hold, or that are one file where case doesn't count.
func checkNames(names []string) error {
	seen := map[string]string{} // lower case -> as written, for files and directories
	for _, name := range names {
		parts := strings.Split(name, "/")
		for i, p := range parts {
			if p == "" || p == "." || p == ".." || strings.EqualFold(p, ".git") || !utf8.ValidString(p) || len(p) > 255 ||
				strings.ContainsAny(p, "\\:<>\"|?*") || strings.HasSuffix(p, ".") || strings.HasSuffix(p, " ") ||
				strings.ContainsFunc(p, func(r rune) bool { return !unicode.IsPrint(r) }) {
				return fmt.Errorf("a module can't hold a file named %q", name)
			}
			whole := strings.Join(parts[:i+1], "/")
			fold := strings.ToLower(strings.ToUpper(whole))
			if old, ok := seen[fold]; ok && old != whole {
				return fmt.Errorf("the names %q and %q differ only in case", old, whole)
			}
			seen[fold] = whole
		}
	}
	return nil
}
