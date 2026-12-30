package mod

import (
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
)

// found is one version of a module, located in its repository.
type found struct {
	path, version string
	files         []blob
	mirrored      bool // a mirror sent it, not its repository
}

// The hosts whose repositories are always the first two parts of the path.
var forges = map[string]bool{"github.com": true, "bitbucket.org": true}

const maxProbes = 20

// locate finds the repository that holds a module, and the module's directory
// in it. On other hosts, GitLab's with its subgroups among them, it is the
// shortest beginning of the path that answers, and no probe asks for a
// password.
func (g *fetcher) locate(path string) (*repository, string, error) {
	base, _ := splitMajor(path)
	parts := strings.Split(base, "/")
	if forges[parts[0]] {
		if len(parts) < 3 {
			return nil, "", fmt.Errorf("a repository of %s is an owner and a name", parts[0])
		}
		r, err := g.repository(strings.Join(parts[:3], "/"), true)
		return r, strings.Join(parts[3:], "/"), err
	}
	var tried []string
	var last error
	for i := 2; i <= len(parts) && len(tried) < maxProbes; i++ {
		name := strings.Join(parts[:i], "/")
		r, err := g.repository(name, false)
		if err == nil {
			return r, strings.Join(parts[i:], "/"), nil
		}
		if stopped := g.stopped(); stopped != nil {
			return nil, "", stopped
		}
		tried, last = append(tried, name), err
	}
	return nil, "", fmt.Errorf("no repository answered at %s: %w\n"+
		"For a private repository, set up a git credential helper or use ssh.", strings.Join(tried, ", "), last)
}

// tags lists the versions of the module at path that a repository has tags for,
// lowest first.
func tags(r *repository, sub, path string) []string {
	prefix := "refs/tags/"
	if sub != "" {
		prefix += sub + "/"
	}
	var out []string
	for ref := range r.refs {
		v, ok := strings.CutPrefix(ref, prefix)
		if ok && ValidVersion(v) && matches(path, v) && !pseudoSyntax.MatchString(v) {
			out = append(out, v)
		}
	}
	sort.Slice(out, func(i, j int) bool { return Compare(out[i], out[j]) < 0 })
	return out
}

var hashSyntax = regexp.MustCompile(`^[0-9a-f]{7,64}$`)

// resolve turns what was asked for, "" or "latest", a version, a tag, a branch
// or a commit, into a version of the module at path and its commit.
func (g *fetcher) resolve(r *repository, sub, path, query string) (string, source, error) {
	tagRef := func(v string) string {
		if sub != "" {
			return "refs/tags/" + sub + "/" + v
		}
		return "refs/tags/" + v
	}
	fail := func(format string, a ...any) (string, source, error) {
		return "", source{}, fmt.Errorf(format, a...)
	}
	untagged := func(s source, err error) (string, source, error) {
		if err != nil {
			return "", s, err
		}
		t, err := g.commitTime(s)
		if err != nil {
			return "", s, err
		}
		return pseudoVersion(path, t, s.commit), s, nil
	}
	switch m := pseudoSyntax.FindStringSubmatch(query); {
	case query == "" || query == "latest":
		all := tags(r, sub, path)
		if len(all) == 0 {
			if r.refs["HEAD"] == "" {
				return fail("the repository has no default branch; ask for a version, a branch or a commit")
			}
			return untagged(g.ref(r, "HEAD"))
		}
		best := all[len(all)-1]
		for i := len(all) - 1; i >= 0; i-- {
			if !strings.Contains(all[i], "-") { // a release before any pre-release
				best = all[i]
				break
			}
		}
		query = best
	case ValidVersion(query) && !matches(path, query):
		return fail("%s can't be a version of %s: from version 2 on, the path ends in /v2, /v3, ..", query, path)
	case m != nil:
		v, s, err := untagged(g.hash(r, m[2]))
		if err == nil && v != query {
			err = fmt.Errorf("that commit is written %s", v)
		}
		return v, s, err
	}
	// A version is a tag of this module and nothing else.
	if ValidVersion(query) {
		if r.refs[tagRef(query)] == "" {
			return fail("there is no tag %s", strings.TrimPrefix(tagRef(query), "refs/tags/"))
		}
		s, err := g.ref(r, tagRef(query))
		return query, s, err
	}
	// A tag or branch by its name, or a commit by its hash.
	var s source
	var err error
	switch {
	case r.refs["refs/tags/"+query] != "":
		s, err = g.ref(r, "refs/tags/"+query)
	case r.refs["refs/heads/"+query] != "":
		s, err = g.ref(r, "refs/heads/"+query)
	case hashSyntax.MatchString(query):
		s, err = g.hash(r, query)
	default:
		return fail("there is no tag, branch or commit %q", query)
	}
	if err != nil {
		return "", s, err
	}
	all := tags(r, sub, path)
	for i := len(all) - 1; i >= 0; i-- {
		if r.refs[tagRef(all[i])] == s.commit {
			return all[i], s, nil
		}
	}
	return untagged(s, nil)
}

// get fetches the module at path in the version that query asks for. An
// exact version is asked of a mirror first, when one is set, and then of the
// repository; anything else only the repository can answer.
func (g *fetcher) get(path, query string) (*found, error) {
	var mirrorErr error
	if g.mirror != "" && ValidVersion(query) && matches(path, query) {
		m, err := g.fromMirror(g.mirror, path, query)
		if err == nil {
			return m, nil
		}
		if stopped := g.stopped(); stopped != nil {
			return nil, stopped
		}
		if errors.Is(err, errUnreachable) {
			g.mirror = ""
		}
		if errors.Is(err, errNotFound) {
			mirrorErr = err
		} else {
			fmt.Fprintf(g.log, "alloyc: the mirror has no usable copy of %s %s: %v; asking the repository\n", path, query, printable(err.Error()))
		}
	}
	m, err := g.fromOrigin(path, query)
	if err != nil && mirrorErr != nil {
		return nil, fmt.Errorf("mirror: %v\n%w", mirrorErr, err)
	}
	return m, err
}

// fromOrigin fetches the module at path from its repository.
func (g *fetcher) fromOrigin(path, query string) (*found, error) {
	r, sub, err := g.locate(path)
	if err != nil {
		return nil, err
	}
	version, at, err := g.resolve(r, sub, path, query)
	if err != nil {
		return nil, err
	}
	files, err := g.files(at, sub)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", version, err)
	}
	return finish(path, version, files)
}

// finish checks that files hold an alloy.mod of the module at path, wherever
// they came from.
func finish(path, version string, files []blob) (*found, error) {
	for _, f := range files {
		if f.name != FileName {
			continue
		}
		m, err := ParseFile(path+" "+version+" "+FileName, f.data)
		if err != nil {
			return nil, err
		}
		if m.Module != path {
			return nil, fmt.Errorf("its %s at %s is of the module %s, not %s", FileName, version, m.Module, path)
		}
		return &found{path: path, version: version, files: files}, nil
	}
	return nil, errors.New("there is no " + FileName + " for it at " + version)
}
