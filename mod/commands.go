package mod

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/anicoll/alloy/diag"
	"github.com/anicoll/alloy/parser"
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
				return nil, fmt.Errorf("%s %s: %w", path, v, err)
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
// optional @version, tag, branch or commit.
func Get(dir, arg string, log io.Writer) error {
	p, sums, err := open(dir)
	if err != nil {
		return err
	}
	path, query, _ := strings.Cut(arg, "@")
	if err := CheckImportPath(path); err != nil {
		return err
	}
	// A repository can hold several modules: only what has no alloy.mod of its
	// own is part of this one.
	if sub, ok := within(path, p.Main.Path); ok && (sub == "" || ownPackage(p.Root, sub)) {
		return fmt.Errorf("%s is part of this module", path)
	}
	g, err := newFetcher()
	if err != nil {
		return err
	}
	defer g.close()
	var m *found
	var first error
	// The path may be of a package: the module is then a beginning of it.
	for c := path; strings.Contains(c, "/"); c = c[:strings.LastIndexByte(c, '/')] {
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
		return fmt.Errorf("%s: %w", arg, first)
	}
	if err := p.store(m, sums); err != nil {
		return err
	}
	p.Main.File.setRequire(m.path, m.version)
	if _, err := p.download(g, sums, log); err != nil {
		return err
	}
	if err := writeFile(filepath.Join(p.Root, FileName), p.Main.File.Format()); err != nil {
		return err
	}
	if err := saveSums(p.Root, sums); err != nil {
		return err
	}
	fmt.Fprintf(log, "alloyc: require %s %s\n", m.path, m.version)
	if s := p.Modules[m.path]; s != nil && s.Version != m.version {
		fmt.Fprintf(log, "alloyc: the build uses %s, which another module requires\n", s.Version)
	}
	return nil
}

func ownPackage(root, sub string) bool {
	dir := filepath.Join(root, filepath.FromSlash(sub))
	_, err := os.Stat(filepath.Join(dir, FileName))
	return present(dir) && err != nil
}

// imports lists what the .alloy files of the main module import, tests
// included.
func (p *Project) imports() ([]string, error) {
	var out []string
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
			return fmt.Errorf("%s: fix its syntax errors first", name)
		}
		for _, im := range f.Imports {
			out = append(out, im.Path)
		}
		return nil
	})
	return out, err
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

// Tidy drops the requirements that nothing imports, and the lines of alloy.sum
// that the build no longer needs.
func Tidy(dir string, log io.Writer) error {
	p, sums, err := open(dir)
	if err != nil {
		return err
	}
	imports, err := p.imports()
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
	if _, err := p.download(g, sums, log); err != nil {
		return err
	}
	// A requirement nothing imports may still be what decides the version of a
	// module that others need: dropping it would take that one back.
	for _, r := range slices.Clone(p.Main.File.Require) {
		if used[r.Path] {
			continue
		}
		before, text := p.Modules, p.Main.File.Format()
		p.Main.File.dropRequire(r.Path)
		if _, err := p.download(g, sums, log); err != nil {
			return err
		}
		if lower := lowered(before, p.Modules); lower != "" {
			if p.Main.File, err = ParseFile(FileName, text); err != nil {
				return err
			}
			p.Main.Path = p.Main.File.Module
			fmt.Fprintf(log, "alloyc: kept %s %s, which nothing imports: without it %s\n", r.Path, r.Version, lower)
			continue
		}
		fmt.Fprintf(log, "alloyc: dropped %s %s\n", r.Path, r.Version)
	}
	needed, err := p.download(g, sums, log)
	if err != nil {
		return err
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
