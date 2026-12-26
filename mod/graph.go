package mod

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode"
)

// Module is one module of a build.
type Module struct {
	Path    string
	Version string // "" for the main module
	Dir     string
	File    *File
	// Replaced is set for a module built from a directory of the user's.
	Replaced bool
}

// Project is a main module with everything it needs, each module in one
// version.
type Project struct {
	Root    string // the directory of the main alloy.mod, absolute
	Cache   string
	Main    *Module
	Modules map[string]*Module // by path, the main one included
}

type version struct{ path, version string }

const maxGraph = 10000

// FindRoot is the nearest directory at or above dir that has an alloy.mod.
func FindRoot(dir string) (string, bool) {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return "", false
	}
	for {
		if fi, err := os.Stat(filepath.Join(dir, FileName)); err == nil && !fi.IsDir() {
			return dir, true
		}
		up := filepath.Dir(dir)
		if up == dir {
			return "", false
		}
		dir = up
	}
}

func readModFile(name string) (*File, []byte, error) {
	fi, err := os.Stat(name)
	if err != nil {
		return nil, nil, err
	}
	if !fi.Mode().IsRegular() || fi.Size() > maxFileSize {
		return nil, nil, fmt.Errorf("%s: not a plain file of a reasonable size", name)
	}
	data, err := os.ReadFile(name)
	if err != nil {
		return nil, nil, err
	}
	f, err := ParseFile(name, data)
	return f, data, err
}

func readSums(root string) (Sums, error) {
	name := filepath.Join(root, SumName)
	data, err := os.ReadFile(name)
	if errors.Is(err, os.ErrNotExist) {
		return Sums{}, nil
	}
	if err != nil {
		return nil, err
	}
	return ParseSums(name, data)
}

// downloaded reports whether the main module is one of the cache, opened by
// itself: its directory is that of the version of it that was fetched.
func (p *Project) downloaded() bool {
	rel, err := filepath.Rel(p.Cache, p.Root)
	if err != nil {
		return false
	}
	_, v, ok := strings.Cut(filepath.ToSlash(rel), "@")
	if !ok {
		return false
	}
	var b strings.Builder
	upper := false
	for _, r := range v { // the capitals of a pre-release are written "!x"
		if r == '!' {
			upper = true
			continue
		}
		if upper {
			r, upper = unicode.ToUpper(r), false
		}
		b.WriteRune(r)
	}
	v = b.String()
	if !ValidVersion(v) || moduleDir(p.Cache, p.Main.Path, v) != p.Root {
		return false
	}
	_, err = os.Stat(p.Root + hashSuffix)
	return err == nil
}

// replaceDir is the directory that the main module builds path from, or "".
// The replace lines of a module in the cache, opened by itself, don't count.
func (p *Project) replaceDir(path string) string {
	if p.downloaded() {
		return ""
	}
	for _, r := range p.Main.File.Replace {
		if r.Path == path {
			if filepath.IsAbs(r.Dir) {
				return filepath.Clean(r.Dir)
			}
			return filepath.Join(p.Root, filepath.FromSlash(r.Dir))
		}
	}
	return ""
}

func (p *Project) replaced(path, v, dir string) (*Module, error) {
	f, _, err := readModFile(filepath.Join(dir, FileName))
	if err != nil {
		return nil, fmt.Errorf("replace %s: %w", path, err)
	}
	if f.Module != path {
		return nil, fmt.Errorf("replace %s: the %s in %s is of the module %s", path, FileName, dir, f.Module)
	}
	return &Module{Path: path, Version: v, Dir: dir, File: f, Replaced: true}, nil
}

// build walks the requirements from the main module, asking open for each
// module version, and picks for each path the highest version that any of them
// requires (minimal version selection).
func (p *Project) build(open func(path, v string) (*Module, error)) (all []version, err error) {
	selected := map[string]*Module{p.Main.Path: p.Main}
	seen := map[version]bool{}
	queue := []*Module{p.Main}
	for i := 0; i < len(queue); i++ {
		for _, r := range queue[i].File.Require {
			v := version{r.Path, r.Version}
			if r.Path == p.Main.Path || seen[v] {
				continue
			}
			seen[v] = true
			if len(seen) > maxGraph {
				return nil, fmt.Errorf("more than %d module versions are required", maxGraph)
			}
			var m *Module
			if dir := p.replaceDir(r.Path); dir != "" {
				m, err = p.replaced(r.Path, r.Version, dir)
			} else {
				all = append(all, v)
				m, err = open(r.Path, r.Version)
			}
			if err != nil {
				return nil, err
			}
			queue = append(queue, m)
			if old := selected[r.Path]; old == nil || Compare(m.Version, old.Version) > 0 {
				selected[r.Path] = m
			}
		}
	}
	p.Modules = selected
	return all, nil
}

func newProject(dir string) (*Project, error) {
	root, ok := FindRoot(dir)
	if !ok {
		return nil, nil
	}
	cache, err := CacheDir()
	if err != nil {
		return nil, err
	}
	f, _, err := readModFile(filepath.Join(root, FileName))
	if err != nil {
		return nil, err
	}
	p := &Project{Root: root, Cache: cache, Main: &Module{Path: f.Module, Dir: root, File: f}}
	p.Modules = map[string]*Module{f.Module: p.Main}
	return p, nil
}

// cached opens a module of the cache, and checks its alloy.mod against sum, the
// line of alloy.sum for it.
func (p *Project) cached(path, v, sum string) (*Module, error) {
	dir := moduleDir(p.Cache, path, v)
	f, data, err := readModFile(filepath.Join(dir, FileName))
	if err != nil {
		return nil, fmt.Errorf("%s %s: %w", path, v, err)
	}
	if sum != "" && hashData(data) != sum {
		return nil, mismatch(path, v, dir)
	}
	if f.Module != path {
		return nil, fmt.Errorf("%s %s: its %s is of the module %s", path, v, FileName, f.Module)
	}
	return &Module{Path: path, Version: v, Dir: dir, File: f}, nil
}

func mismatch(path, v, dir string) error {
	return fmt.Errorf("%s %s: checksum mismatch: %s doesn't hold what %s records.\n"+
		"Either the downloaded copy was changed, or the version was moved upstream.\n"+
		"Remove the directory and run: alloyc mod download (chmod -R u+w makes it removable).", path, v, dir, SumName)
}

// Load is the project that dir belongs to, or nil when no alloy.mod is at or
// above it. It never uses the network.
//
// Every module used is hashed and compared with alloy.sum on each load: a
// module is a few small files, which the compiler is about to read anyway.
func Load(dir string) (*Project, error) {
	p, err := newProject(dir)
	if p == nil || err != nil {
		return nil, err
	}
	sums, err := readSums(p.Root)
	if err != nil {
		return nil, err
	}
	// A downloaded module opened by itself, as an editor does when it goes to
	// a definition there, has no alloy.sum of its own.
	own := p.downloaded()
	line := func(path, v string) (string, error) {
		if s := sums[sumKey(path, v)]; s != "" || own {
			return s, nil
		}
		return "", fmt.Errorf("no line in %s for %s %s; run: alloyc mod download", SumName, path, v)
	}
	_, err = p.build(func(path, v string) (*Module, error) {
		if !present(moduleDir(p.Cache, path, v)) {
			return nil, fmt.Errorf("module %s %s is not downloaded; run: alloyc mod download", path, v)
		}
		sum, err := line(path, v+modSuffix)
		if err != nil {
			return nil, err
		}
		return p.cached(path, v, sum)
	})
	if err != nil {
		return nil, err
	}
	for _, m := range p.sorted() {
		if m == p.Main || m.Replaced || own {
			continue
		}
		want, err := line(m.Path, m.Version)
		if err != nil {
			return nil, err
		}
		got, err := HashDir(m.Dir)
		if err != nil {
			return nil, err
		}
		if got != want {
			return nil, mismatch(m.Path, m.Version, m.Dir)
		}
	}
	return p, nil
}

func (p *Project) sorted() []*Module {
	var out []*Module
	for _, m := range p.Modules {
		out = append(out, m)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out
}

// IsRoot reports whether a directory is the top of a module.
func IsRoot(dir string) bool {
	_, err := os.Stat(filepath.Join(dir, FileName))
	return err == nil
}
