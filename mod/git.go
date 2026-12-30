package mod

// Modules are fetched with the git command, so that private repositories work
// with its usual credentials. What a repository holds is hostile until proven
// otherwise:
//
//   - git's arguments are a URL made from a checked module path, and refs that
//     git itself listed or that are checked, after --end-of-options;
//   - only https and ssh are spoken;
//   - one command has a limited time and disk space for all its fetching;
//   - nothing is checked out: files are read as the objects they are, so hooks,
//     filters, LFS, textconv and .gitattributes have no say, and the files are
//     those of the commit's tree;
//   - submodules are left out, and symbolic links and odd names are refused.

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode"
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

var objectSyntax = regexp.MustCompile(`^([0-9a-f]{40}|[0-9a-f]{64})$`)

type blob struct {
	name string
	data []byte
}

// Limits of all the fetching of one command. They are variables for tests.
var (
	fetchTime       = 10 * time.Minute
	maxTemp   int64 = 1 << 30
)

// repository is one that answered: its refs, and what has been fetched of it.
type repository struct {
	url    string
	prompt bool // git may ask for a password on the terminal
	// HEAD, branches and tags by full name; an annotated tag as its commit.
	refs map[string]string
	// Two bare repositories: one of single commits, and one, made only if
	// that doesn't do, of all the history.
	shallow, full string
}

type fetcher struct {
	tmp        string
	ctx        context.Context
	cancel     context.CancelCauseFunc
	stops      []func()
	repos      map[string]*repository // by URL
	fails      map[string]error
	mirror     string        // base URL of a mirror to ask first, or empty
	mirrorLeft time.Duration // how long it may still take
	log        io.Writer     // for what the person should know though it works
}

func newFetcher(log io.Writer) (*fetcher, error) {
	mirror, err := mirrorBase()
	if err != nil {
		return nil, err
	}
	tmp, err := os.MkdirTemp("", "alloyc-git-")
	if err != nil {
		return nil, err
	}
	g := &fetcher{tmp: tmp, repos: map[string]*repository{}, fails: map[string]error{}, mirror: mirror, mirrorLeft: fetchTime / 2, log: log}
	// An interrupt stops git and lets the caller remove what it wrote. A
	// second one ends alloyc at once.
	signals := []os.Signal{os.Interrupt, syscall.SIGTERM}
	if !signal.Ignored(syscall.SIGHUP) { // as it is under nohup, which stays
		signals = append(signals, syscall.SIGHUP)
	}
	signalled, restore := signal.NotifyContext(context.Background(), signals...)
	context.AfterFunc(signalled, restore)
	timed, stop := context.WithTimeoutCause(signalled, fetchTime, fmt.Errorf("fetching took longer than %s", fetchTime))
	g.ctx, g.cancel = context.WithCancelCause(timed)
	g.stops = []func(){stop, restore}
	go g.watch()
	return g, nil
}

// watch stops the fetching when it has written too much.
func (g *fetcher) watch() {
	tick := time.NewTicker(200 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-g.ctx.Done():
			return
		case <-tick.C:
			g.checkSize()
		}
	}
}

func (g *fetcher) checkSize() {
	var total int64
	filepath.WalkDir(g.tmp, func(_ string, e fs.DirEntry, err error) error {
		if err == nil && !e.IsDir() {
			if fi, err := e.Info(); err == nil {
				total += fi.Size()
			}
		}
		return nil // git removes files of its own as it goes
	})
	if total > maxTemp {
		g.cancel(fmt.Errorf("fetching wrote more than %d MiB", maxTemp>>20))
	}
}

// stopped is why the fetching was stopped, or nil.
func (g *fetcher) stopped() error {
	switch err := context.Cause(g.ctx); {
	case errors.Is(err, context.Canceled):
		return errors.New("interrupted")
	default:
		return err
	}
}

func (g *fetcher) close() {
	g.cancel(nil)
	for _, stop := range g.stops {
		stop()
	}
	os.RemoveAll(g.tmp)
}

func gitEnv(prompt bool) []string {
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
	if !prompt {
		env = append(env, "GIT_TERMINAL_PROMPT=0", "GCM_INTERACTIVE=never")
		// With someone there, a window mustn't ask either. Without, the askpass
		// programs are how a build machine gives its token.
		if interactive() {
			env = append(env, "GIT_ASKPASS=", "SSH_ASKPASS=")
		}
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

func (g *fetcher) command(dir string, prompt bool, args ...string) *exec.Cmd {
	all := []string{
		"-c", "core.hooksPath=" + os.DevNull,
		"-c", "core.attributesFile=" + os.DevNull,
		"-c", "core.fsmonitor=false",
		"-c", "submodule.recurse=false",
		"-c", "fetch.recurseSubmodules=false",
		"-c", "gc.auto=0",
		"-c", "maintenance.auto=false",
		"-c", "http.lowSpeedLimit=1000",
		"-c", "http.lowSpeedTime=60",
	}
	if dir != "" {
		all = append(all, "--git-dir="+dir)
	}
	cmd := exec.CommandContext(g.ctx, "git", append(all, args...)...)
	cmd.Dir, cmd.Env = g.tmp, gitEnv(prompt)
	cmd.WaitDelay = 5 * time.Second
	// git starts helpers, which have to stop with it. A process group of their
	// own would keep ssh from reading a terminal, so only without one.
	if !interactive() {
		ownGroup(cmd)
	}
	return cmd
}

func (g *fetcher) run(cmd *exec.Cmd, what string) (string, error) {
	out, msg := &limited{left: maxListing}, &limited{left: 1 << 16}
	cmd.Stdout, cmd.Stderr = out, msg
	err := cmd.Run()
	g.checkSize()
	if stopped := g.stopped(); stopped != nil {
		return "", stopped
	}
	if err != nil {
		if text := strings.TrimSpace(msg.b.String()); text != "" {
			return "", fmt.Errorf("git %s: %s", what, printable(text))
		}
		return "", fmt.Errorf("git %s: %w", what, err)
	}
	return out.b.String(), nil
}

func (g *fetcher) git(dir string, args ...string) (string, error) {
	return g.run(g.command(dir, false, args...), args[0])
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

// bare makes an empty repository.
func (g *fetcher) bare() (string, error) {
	dir, err := os.MkdirTemp(g.tmp, "repo-")
	if err != nil {
		return "", err
	}
	// An empty template: nothing, hooks included, is copied into the repository.
	_, err = g.git("", "init", "--quiet", "--bare", "--template=", "--end-of-options", dir)
	return dir, err
}

// repository asks the repository at the host and path name for its refs.
// prompt allows git to ask for a password.
func (g *fetcher) repository(name string, prompt bool) (*repository, error) {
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
	r, err := g.list(url, prompt && interactive())
	if err != nil {
		g.fails[url] = err
		return nil, err
	}
	g.repos[url] = r
	return r, nil
}

func (g *fetcher) list(url string, prompt bool) (*repository, error) {
	dir, err := g.bare()
	if err != nil {
		return nil, err
	}
	out, err := g.run(g.command(dir, prompt, "ls-remote", "--quiet", "--end-of-options", url), "ls-remote")
	if err != nil {
		return nil, err
	}
	r := &repository{url: url, prompt: prompt, shallow: dir, refs: map[string]string{}}
	for _, line := range strings.Split(out, "\n") {
		object, name, ok := strings.Cut(line, "\t")
		if !ok || !objectSyntax.MatchString(object) || strings.ContainsAny(name, " :*") {
			continue
		}
		// "^{}" follows an annotated tag: the commit it points at.
		name, peeled := strings.CutSuffix(name, "^{}")
		if name == "HEAD" || strings.HasPrefix(name, "refs/heads/") || strings.HasPrefix(name, "refs/tags/") {
			if _, seen := r.refs[name]; !seen || peeled {
				r.refs[name] = object
			}
		}
	}
	return r, nil
}

// fetch brings what names, refs or hashes, into the repository at dir. No ref
// is written there, so names that differ only in case can't clash.
func (g *fetcher) fetch(r *repository, dir string, what []string, flags ...string) error {
	args := append([]string{"fetch", "--quiet", "--no-tags", "--no-recurse-submodules", "--stdin"}, flags...)
	cmd := g.command(dir, r.prompt, append(args, "--end-of-options", r.url)...)
	cmd.Stdin = strings.NewReader(strings.Join(what, "\n") + "\n")
	_, err := g.run(cmd, "fetch")
	return err
}

// source is a commit that has been fetched, and the repository it is in.
type source struct{ dir, commit string }

func (g *fetcher) lookup(dir, object string) (source, error) {
	out, err := g.git(dir, "rev-parse", "--verify", "--quiet", "--end-of-options", object+"^{commit}")
	if err != nil {
		if stopped := g.stopped(); stopped != nil {
			return source{}, stopped
		}
		return source{}, errors.New("there is no such commit in the repository")
	}
	return source{dir, strings.TrimSpace(out)}, nil
}

// all fetches the whole history of the branches and tags.
func (g *fetcher) all(r *repository) (string, error) {
	if r.full != "" {
		return r.full, nil
	}
	var names []string
	for name := range r.refs {
		names = append(names, name)
	}
	if len(names) == 0 {
		return "", errors.New("the repository is empty")
	}
	sort.Strings(names)
	dir, err := g.bare()
	if err != nil {
		return "", err
	}
	if err := g.fetch(r, dir, names); err != nil {
		return "", err
	}
	r.full = dir
	return dir, nil
}

// single fetches one commit without its history, and all of the history if the
// server won't give it so. what is a ref or a hash, and object the hash.
func (g *fetcher) single(r *repository, what, object string) (source, error) {
	if g.fetch(r, r.shallow, []string{what}, "--depth=1") == nil {
		if s, err := g.lookup(r.shallow, object); err == nil {
			return s, nil
		}
	}
	dir, err := g.all(r)
	if err != nil {
		return source{}, err
	}
	return g.lookup(dir, object)
}

// ref fetches the commit of a ref that the repository listed.
func (g *fetcher) ref(r *repository, name string) (source, error) {
	return g.single(r, name, r.refs[name])
}

// hash fetches a commit by its hash or the beginning of it.
func (g *fetcher) hash(r *repository, prefix string) (source, error) {
	var tips []string
	for name, object := range r.refs {
		if strings.HasPrefix(object, prefix) {
			tips = append(tips, name)
		}
	}
	if len(tips) > 0 {
		sort.Strings(tips)
		return g.ref(r, tips[0])
	}
	if objectSyntax.MatchString(prefix) {
		return g.single(r, prefix, prefix)
	}
	dir, err := g.all(r)
	if err != nil {
		return source{}, err
	}
	return g.lookup(dir, prefix)
}

// commitTime is when a commit was made.
func (g *fetcher) commitTime(s source) (time.Time, error) {
	out, err := g.git(s.dir, "cat-file", "commit", s.commit)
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
func (g *fetcher) files(s source, sub string) ([]blob, error) {
	out, err := g.git(s.dir, "ls-tree", "-r", "-z", "-l", "--full-tree", "--end-of-options", s.commit)
	if err != nil {
		return nil, err
	}
	type entry struct {
		mode, object, name string
		size               int64
	}
	var all []entry
	nested := map[string]bool{}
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
			nested[dir] = true
		}
		size, _ := strconv.ParseInt(w[3], 10, 64)
		all = append(all, entry{w[0], w[2], name, size})
	}
	var kept []entry
	var total int64
	for _, e := range all {
		if below(e.name, nested) {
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

	cmd := g.command(s.dir, false, "cat-file", "--batch")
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

// below reports whether a file is in one of the directories.
func below(name string, dirs map[string]bool) bool {
	for i := range len(name) {
		if name[i] == '/' && dirs[name[:i]] {
			return true
		}
	}
	return false
}

// deviceName is a name that Windows takes for a device, with any extension.
var deviceName = regexp.MustCompile(`(?i)^(con|prn|aux|nul|com[0-9]|lpt[0-9]|conin\$|conout\$) *(\..*)?$`)

// checkNames refuses names that could leave the module's directory, that some
// system can't hold, or that are one file where case doesn't count. Names are
// ASCII: some systems take two spellings of a letter outside it for one name,
// which the standard library can't tell.
func checkNames(names []string) error {
	seen := map[string]string{} // lower case -> as written, for files and directories
	for _, name := range names {
		parts := strings.Split(name, "/")
		for i, p := range parts {
			if p == "" || p == "." || p == ".." || strings.EqualFold(p, ".git") || len(p) > 255 || deviceName.MatchString(p) ||
				strings.ContainsAny(p, "\\:<>\"|?*") || strings.HasSuffix(p, ".") || strings.HasSuffix(p, " ") ||
				strings.ContainsFunc(p, func(r rune) bool { return r < ' ' || r > '~' }) {
				return fmt.Errorf("a module can't hold a file named %q", name)
			}
			whole := strings.Join(parts[:i+1], "/")
			fold := strings.ToLower(whole)
			if old, ok := seen[fold]; ok && old != whole {
				return fmt.Errorf("the names %q and %q differ only in case", old, whole)
			}
			seen[fold] = whole
		}
	}
	return nil
}
