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
}

// locate finds the repository that holds a module, and the module's directory
// in it: the longest beginning of the path that is a repository.
func (g *fetcher) locate(path string) (*repository, string, error) {
	base, _ := splitMajor(path)
	parts := strings.Split(base, "/")
	var first error
	for i := len(parts); i >= 2; i-- {
		r, err := g.repository(strings.Join(parts[:i], "/"))
		if err == nil {
			return r, strings.Join(parts[i:], "/"), nil
		}
		if first == nil {
			first = err
		}
	}
	return nil, "", first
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

var hashSyntax = regexp.MustCompile(`^[0-9a-f]{7,40}$`)

// resolve turns what was asked for, "" or "latest", a version, a tag, a branch
// or a commit, into a version of the module at path and its commit.
func (g *fetcher) resolve(r *repository, sub, path, query string) (version, commit string, err error) {
	tagRef := func(v string) string {
		if sub != "" {
			return "refs/tags/" + sub + "/" + v
		}
		return "refs/tags/" + v
	}
	untagged := func(object string) (string, string, error) {
		commit, err := g.commit(r, object)
		if err != nil {
			return "", "", err
		}
		t, err := g.commitTime(r, commit)
		if err != nil {
			return "", "", err
		}
		return pseudoVersion(path, t, commit), commit, nil
	}
	switch m := pseudoSyntax.FindStringSubmatch(query); {
	case query == "" || query == "latest":
		all := tags(r, sub, path)
		if len(all) == 0 {
			return untagged(r.refs["refs/alloy/HEAD"])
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
		return "", "", fmt.Errorf("%s can't be a version of %s: from version 2 on, the path ends in /v2, /v3, ..", query, path)
	case m != nil:
		v, commit, err := untagged(m[2])
		if err == nil && v != query {
			err = fmt.Errorf("that commit is written %s", v)
		}
		return v, commit, err
	}
	// A version is a tag of this module and nothing else.
	if ValidVersion(query) {
		object, ok := r.refs[tagRef(query)]
		if !ok {
			return "", "", fmt.Errorf("there is no tag %s", strings.TrimPrefix(tagRef(query), "refs/tags/"))
		}
		commit, err := g.commit(r, object)
		return query, commit, err
	}
	// A tag or branch by its name, or a commit by its hash.
	object, ok := r.refs["refs/tags/"+query]
	if !ok {
		object, ok = r.refs["refs/heads/"+query]
	}
	if !ok {
		if !hashSyntax.MatchString(query) {
			return "", "", fmt.Errorf("there is no tag, branch or commit %q", query)
		}
		object = query
	}
	commit, err = g.commit(r, object)
	if err != nil {
		return "", "", err
	}
	all := tags(r, sub, path)
	for i := len(all) - 1; i >= 0; i-- {
		if r.refs[tagRef(all[i])] == commit {
			return all[i], commit, nil
		}
	}
	return untagged(commit)
}

// get fetches the module at path in the version that query asks for.
func (g *fetcher) get(path, query string) (*found, error) {
	r, sub, err := g.locate(path)
	if err != nil {
		return nil, err
	}
	version, commit, err := g.resolve(r, sub, path, query)
	if err != nil {
		return nil, err
	}
	files, err := g.files(r, commit, sub)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", version, err)
	}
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
		return &found{path, version, files}, nil
	}
	return nil, errors.New("there is no " + FileName + " for it at " + version)
}
