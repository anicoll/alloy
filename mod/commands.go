package mod

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/anicoll/alloy/diag"
	"github.com/anicoll/alloy/parser"
	"github.com/anicoll/alloy/target"
)

// Init writes an alloy.mod for the module path in dir.
func Init(dir, path string) error {
	if err := CheckPath(path); err != nil {
		return err
	}
	name := filepath.Join(dir, FileName)
	f, err := os.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if errors.Is(err, fs.ErrExist) {
		return fmt.Errorf("%s exists", name)
	}
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(f, "module %s\n\nalloy %s\n", path, Language)
	if e := f.Close(); err == nil {
		err = e
	}
	return err
}

func open(dir string) (*Project, Sums, error) {
	p, err := newProject(dir)
	if err == nil && p == nil {
		err = fmt.Errorf("no %s here or above; run: alloyc mod init PATH", FileName)
	}
	if err != nil {
		return nil, nil, err
	}
	sums, err := readSums(p.Root)
	return p, sums, err
}

// fetchError is that a module couldn't be had, as opposed to being wrong.
type fetchError struct{ error }

func (e *fetchError) Unwrap() error { return e.error }

// store puts a downloaded module into the cache. It is compared with alloy.sum
// first: a download that doesn't match is not kept.
func (p *Project) store(m *found, sums Sums) error {
	got := map[string]string{m.version: hashFiles(m.files)}
	for _, f := range m.files {
		if f.name == FileName {
			got[m.version+modSuffix] = hashData(f.data)
		}
	}
	for v, sum := range got {
		if old := sums[sumKey(m.path, v)]; old != "" && old != sum {
			return fmt.Errorf("%s %s: checksum mismatch: the download is not what %s records; the version was moved upstream", m.path, m.version, SumName)
		}
	}
	if err := os.MkdirAll(p.Cache, 0o755); err != nil {
		return err
	}
	return addToCache(p.Cache, m.path, m.version, m.files)
}

// download fetches whatever of the build isn't in the cache, checks what is,
// and records hashes in sums. It returns the lines of alloy.sum in use.
func (p *Project) download(g *fetcher, sums Sums, log io.Writer) (Sums, error) {
	used := Sums{}
	record := func(path, v, sum string) error {
		key := sumKey(path, v)
		if old := sums[key]; old != "" && old != sum {
			return mismatch(path, strings.TrimSuffix(v, modSuffix), moduleDir(p.Cache, path, strings.TrimSuffix(v, modSuffix)))
		}
		sums[key], used[key] = sum, sum
		return nil
	}
	all, err := p.build(func(path, v string) (*Module, error) {
		if !present(moduleDir(p.Cache, path, v)) {
			fmt.Fprintf(log, "alloyc: downloading %s %s\n", path, v)
			m, err := g.get(path, v)
			if err != nil {
				return nil, &fetchError{fmt.Errorf("%s %s: %w", path, v, err)}
			}
			if m.version != v {
				return nil, fmt.Errorf("%s %s: that is written %s", path, v, m.version)
			}
			if err := p.store(m, sums); err != nil {
				return nil, err
			}
		}
		m, err := p.cached(path, v, sums[sumKey(path, v+modSuffix)])
		if err != nil {
			return nil, err
		}
		// A new line in alloy.sum must be of what was downloaded, not of a copy
		// that has been changed since.
		sum, err := HashDir(m.Dir)
		if err != nil {
			return nil, err
		}
		if was, err := os.ReadFile(m.Dir + hashSuffix); err != nil || strings.TrimSpace(string(was)) != sum {
			return nil, mismatch(path, v, m.Dir)
		}
		data, err := os.ReadFile(filepath.Join(m.Dir, FileName))
		if err != nil {
			return nil, err
		}
		return m, record(path, v+modSuffix, hashData(data))
	})
	if err != nil {
		return nil, err
	}
	for _, v := range all {
		if p.Modules[v.path].Version != v.version {
			continue
		}
		dir := moduleDir(p.Cache, v.path, v.version)
		sum, err := HashDir(dir)
		if err != nil {
			return nil, err
		}
		if err := record(v.path, v.version, sum); err != nil {
			return nil, err
		}
	}
	return used, nil
}

func saveSums(root string, sums Sums) error {
	name := filepath.Join(root, SumName)
	if len(sums) == 0 {
		if err := os.Remove(name); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		return nil
	}
	data := sums.Format()
	if old, err := os.ReadFile(name); err == nil && string(old) == string(data) {
		return nil
	}
	return writeFile(name, data)
}

// Download fetches everything the build needs.
func Download(dir string, log io.Writer) error {
	p, sums, err := open(dir)
	if err != nil {
		return err
	}
	g, err := newFetcher()
	if err != nil {
		return err
	}
	defer g.close()
	if _, err := p.download(g, sums, log); err != nil {
		return err
	}
	return saveSums(p.Root, sums)
}

// Get requires a module: arg is its path, or that of a package in it, with an
// optional @version, tag, branch or commit. It returns the path of the module.
func Get(dir, arg string, log io.Writer) (string, error) {
	p, sums, err := open(dir)
	if err != nil {
		return "", err
	}
	path, query, _ := strings.Cut(arg, "@")
	if err := CheckImportPath(path); err != nil {
		return "", err
	}
	// A repository can hold several modules: only what has no alloy.mod of its
	// own is part of this one.
	if sub, ok := within(path, p.Main.Path); ok && (sub == "" || ownPackage(p.Root, sub)) {
		return "", fmt.Errorf("%s is part of this module", path)
	}
	g, err := newFetcher()
	if err != nil {
		return "", err
	}
	defer g.close()
	var m *found
	if ValidVersion(query) && matches(path, query) && present(moduleDir(p.Cache, path, query)) {
		m = &found{path: path, version: query} // no version ever changes
	}
	var first error
	// The path may be of a package: the module is then a beginning of it.
	for c := path; m == nil && strings.Contains(c, "/"); c = c[:strings.LastIndexByte(c, '/')] {
		if CheckPath(c) != nil {
			continue
		}
		if m, err = g.get(c, query); err == nil {
			break
		}
		if first == nil {
			first = err
		}
	}
	if m == nil {
		if err := g.stopped(); err != nil {
			return "", err
		}
		// Only now by the path of a package: a repository could have said that
		// there is a module of its own at it.
		if m = p.packageInCache(path, query); m != nil {
			fmt.Fprintf(log, "alloyc: %s can't be fetched; using the downloaded copy of %s %s\n", path, m.path, m.version)
		}
	}
	if m == nil {
		err := fmt.Errorf("%s: %w", arg, first)
		if v := cachedVersions(p.Cache, path); len(v) > 0 {
			err = fmt.Errorf("%w\nThis machine has %s of it: name the version to use that, as in %s@%s", err, strings.Join(v, ", "), path, v[len(v)-1])
		}
		return "", err
	}
	if m.files != nil {
		if err := p.store(m, sums); err != nil {
			return "", err
		}
	}
	p.Main.File.setRequire(m.path, m.version)
	if _, err := p.download(g, sums, log); err != nil {
		return "", err
	}
	if err := writeFile(filepath.Join(p.Root, FileName), p.Main.File.Format()); err != nil {
		return "", err
	}
	if err := saveSums(p.Root, sums); err != nil {
		return "", err
	}
	fmt.Fprintf(log, "alloyc: require %s %s\n", m.path, m.version)
	if s := p.Modules[m.path]; s != nil && s.Version != m.version {
		fmt.Fprintf(log, "alloyc: the build uses %s, which another module requires\n", s.Version)
	}
	return m.path, nil
}

// packageInCache finds the module of a package in the cache, if it is there in
// the version asked for.
func (p *Project) packageInCache(path, version string) *found {
	if !ValidVersion(version) {
		return nil
	}
	for c := path; strings.Contains(c, "/"); c = c[:strings.LastIndexByte(c, '/')] {
		if CheckPath(c) != nil || !matches(c, version) {
			continue
		}
		if dir := moduleDir(p.Cache, c, version); present(dir) && present(filepath.Join(dir, filepath.FromSlash(path[len(c):]))) {
			return &found{path: c, version: version}
		}
	}
	return nil
}

// cachedVersions lists the versions of a module in the cache, the oldest first.
func cachedVersions(cache, path string) []string {
	dir, prefix := filepath.Split(moduleDir(cache, path, ""))
	entries, _ := os.ReadDir(dir)
	var out []string
	for _, e := range entries {
		v, ok := strings.CutPrefix(e.Name(), prefix)
		if v = capitals(v); ok && e.IsDir() && ValidVersion(v) {
			out = append(out, v)
		}
	}
	slices.SortFunc(out, Compare)
	return out
}

func ownPackage(root, sub string) bool {
	dir := filepath.Join(root, filepath.FromSlash(sub))
	_, err := os.Stat(filepath.Join(dir, FileName))
	return present(dir) && err != nil
}

// imports lists what the .alloy files of the main module import, tests
// included. A file for another system that doesn't parse is warned
// about, and stops the list once the walk is done: tidy guesses at
// this system's imports from every file, so it must not drop a
// requirement only such a file uses. One for this system stops the
// list at once.
func (p *Project) imports(log io.Writer) ([]string, error) {
	var out []string
	broken := ""
	err := filepath.WalkDir(p.Root, func(name string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if e.IsDir() {
			if name == p.Root {
				return nil
			}
			if _, err := os.Stat(filepath.Join(name, FileName)); err == nil || strings.HasPrefix(e.Name(), ".") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(name, ".alloy") || !e.Type().IsRegular() {
			return nil
		}
		src, err := os.ReadFile(name)
		if err != nil {
			return err
		}
		var d diag.List
		f := parser.ParseFile(name, src, &d)
		if d.HasErrors() {
			if c, _ := target.ConstraintOf(e.Name()); !c.Matches(target.Host()) {
				fmt.Fprintf(log, "alloyc: %s has errors, so it may use more than was found\n", name)
				if broken == "" {
					broken = name
				}
				return nil
			}
			return fmt.Errorf("%s: fix its syntax errors first", name)
		}
		for _, im := range f.Imports {
			out = append(out, im.Path)
		}
		return nil
	})
	if err == nil && broken != "" {
		err = fmt.Errorf("%s: fix its syntax errors first (tidy guesses at this system's imports from every file)", broken)
	}
	return out, err
}

// dropUnused removes the requirements of modules that nothing imports. One may
// still be what decides the version of a module that others need, and stays:
// dropping it would take that one back.
func (p *Project) dropUnused(g *fetcher, sums Sums, used map[string]bool, log io.Writer) error {
	all := slices.Clone(p.Main.File.Require)
	drop := func(r Require, why string) {
		p.Main.File.dropRequire(r.Path)
		fmt.Fprintf(log, "alloyc: dropped %s %s%s\n", r.Path, r.Version, why)
	}
	// What is imported has to be there. Of the rest, one that can't be had any
	// more goes, unless it seems to have had a say in the versions of others: the build
	// must not change unseen because a server is down.
	var unused []Require
	kept := p.Main.File.Format()
	for _, r := range all {
		if !used[r.Path] {
			unused = append(unused, r)
			p.Main.File.dropRequire(r.Path)
		}
	}
	if _, err := p.download(g, sums, log); err != nil {
		return err
	}
	only, needed := p.Main.File.Format(), p.Modules
	var gone []Require
	for _, r := range unused {
		if err := p.parse(only); err != nil {
			return err
		}
		p.Main.File.setRequire(r.Path, r.Version)
		_, err := p.download(g, sums, log)
		var f *fetchError
		switch {
		case errors.As(err, &f) && g.stopped() == nil:
			if path := sums.newer(needed); path != "" || needed[r.Path] != nil {
				if path == "" {
					path = r.Path
				}
				return fmt.Errorf("%w\nnothing imports %s, but without it the build could use an older %s: if it is gone for good, remove its line from %s by hand", err, r.Path, path, FileName)
			}
			gone = append(gone, r)
		case err != nil:
			return err
		}
	}
	if err := p.parse(kept); err != nil {
		return err
	}
	for _, r := range gone {
		drop(r, ", which can't be fetched")
		unused = slices.DeleteFunc(unused, func(u Require) bool { return u.Path == r.Path })
	}
	// Dropping one can free another, so go round until nothing changes.
	why := map[string]string{}
	for again := true; again; {
		again = false
		for _, r := range slices.Clone(unused) {
			if _, err := p.download(g, sums, log); err != nil {
				return err
			}
			before, text := p.Modules, p.Main.File.Format()
			p.Main.File.dropRequire(r.Path)
			if _, err := p.download(g, sums, log); err != nil {
				return err
			}
			if why[r.Path] = lowered(before, p.Modules); why[r.Path] != "" {
				if err := p.parse(text); err != nil {
					return err
				}
				continue
			}
			fmt.Fprintf(log, "alloyc: dropped %s %s\n", r.Path, r.Version)
			unused = slices.DeleteFunc(unused, func(u Require) bool { return u.Path == r.Path })
			again = true
		}
	}
	for _, r := range unused {
		fmt.Fprintf(log, "alloyc: kept %s %s, which nothing imports: without it %s\n", r.Path, r.Version, why[r.Path])
	}
	return nil
}

// parse replaces the main module's alloy.mod by text.
func (p *Project) parse(text []byte) error {
	f, err := ParseFile(FileName, text)
	if err == nil {
		p.Main.File = f
	}
	return err
}

// lowered says which module of a build is in a lower version than before.
func lowered(before, after map[string]*Module) string {
	var paths []string
	for path, m := range after {
		if old := before[path]; old != nil && old.Version != "" && Compare(m.Version, old.Version) < 0 {
			paths = append(paths, path)
		}
	}
	if len(paths) == 0 {
		return ""
	}
	slices.Sort(paths)
	return paths[0] + " would go from " + before[paths[0]].Version + " to " + after[paths[0]].Version
}

// newer is the path of a module that the sums have in a newer version than the
// build uses, or "".
func (s Sums) newer(modules map[string]*Module) string {
	for _, key := range slices.Sorted(maps.Keys(s)) {
		path, version, _ := strings.Cut(key, " ")
		if m := modules[path]; m != nil && m.Version != "" && !strings.HasSuffix(version, modSuffix) && Compare(version, m.Version) > 0 {
			return path
		}
	}
	return ""
}

// Tidy drops the requirements that nothing imports, the allow lines of modules
// that aren't in the build, and the lines of alloy.sum that it no longer needs.
func Tidy(dir string, log io.Writer) error {
	p, sums, err := open(dir)
	if err != nil {
		return err
	}
	imports, err := p.imports(log)
	if err != nil {
		return err
	}
	used := map[string]bool{}
	for _, imp := range imports {
		best := ""
		for _, r := range p.Main.File.Require {
			if _, ok := within(imp, r.Path); ok && len(r.Path) > len(best) {
				best = r.Path
			}
		}
		used[best] = true
	}
	g, err := newFetcher()
	if err != nil {
		return err
	}
	defer g.close()
	if err := p.dropUnused(g, sums, used, log); err != nil {
		return err
	}
	needed, err := p.download(g, sums, log)
	if err != nil {
		return err
	}
	for i := len(p.Main.File.AllowC) - 1; i >= 0; i-- {
		if a := p.Main.File.AllowC[i]; p.Modules[a.Path] == nil {
			p.Main.File.dropAllowC(i)
			fmt.Fprintf(log, "alloyc: dropped the allow-c line of %s, which isn't in the build\n", a.Path)
		}
	}
	for i := len(p.Main.File.Allow) - 1; i >= 0; i-- {
		if a := p.Main.File.Allow[i]; p.Modules[a.Path] == nil {
			p.Main.File.dropAllow(i)
			fmt.Fprintf(log, "alloyc: dropped the allow line of %s, which isn't in the build\n", a.Path)
		}
	}
	if err := writeFile(filepath.Join(p.Root, FileName), p.Main.File.Format()); err != nil {
		return err
	}
	return saveSums(p.Root, needed)
}

// Verify hashes the downloaded modules of the build and compares them with
// alloy.sum.
func Verify(dir string, out io.Writer) error {
	// Load does that, and stops at the first that differs.
	p, err := Load(dir)
	if err == nil && p == nil {
		err = fmt.Errorf("no %s here or above", FileName)
	}
	if err != nil {
		return err
	}
	fmt.Fprintln(out, "all modules verified")
	return nil
}
