package mod

import (
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/anicoll/alloy/service"
)

// Language is the version of the compiler that an alloy.mod's "alloy" line is
// compared with.
const Language = "0.1"

const (
	// FileName is the project file, and SumName the hashes beside it.
	FileName = "alloy.mod"
	SumName  = "alloy.sum"

	maxFileSize = 1 << 20
)

// Require is one "require" line.
type Require struct {
	Path, Version string
	line          int
}

// Replace is one "replace" line: the module at Path is built from Dir.
type Replace struct {
	Path, Dir string
}

// Allow is one "allow" line: what the module at Path may use of the system.
type Allow struct {
	Path     string
	Services []string
	line     int
}

// AllowC is one "allow-c" line: the module at Path may call C.
type AllowC struct {
	Path string
	line int
}

// File is a parsed alloy.mod. The lines are kept, so that a change leaves the
// comments and the order as they were.
type File struct {
	Module  string
	Alloy   string
	Require []Require
	Replace []Replace
	Allow   []Allow
	AllowC  []AllowC
	Link    []string // names of C libraries
	lines   []string
}

// ParseFile reads the text of an alloy.mod; name is used in errors.
func ParseFile(name string, data []byte) (*File, error) {
	if len(data) > maxFileSize {
		return nil, fmt.Errorf("%s: too large", name)
	}
	f := &File{lines: strings.Split(strings.TrimRight(string(data), "\n"), "\n")}
	var first error // held back: a newer compiler may know what this one doesn't
	bad := func(n int, format string, args ...any) {
		if first == nil {
			first = fmt.Errorf("%s:%d: %s", name, n+1, fmt.Sprintf(format, args...))
		}
	}
	for n, line := range f.lines {
		words := strings.Fields(withoutComment(line))
		if len(words) == 0 {
			continue
		}
		switch {
		case words[0] == "module" && len(words) == 2 && f.Module == "":
			f.Module = words[1]
			if err := CheckPath(f.Module); err != nil {
				bad(n, "%v", err)
			}
		case words[0] == "alloy" && len(words) == 2 && f.Alloy == "":
			if _, ok := language(words[1]); !ok {
				bad(n, "%q is not a compiler version such as %s", words[1], Language)
				continue
			}
			f.Alloy = words[1]
		case words[0] == "require" && len(words) == 3:
			path, v := words[1], words[2]
			switch err := CheckPath(path); {
			case err != nil:
				bad(n, "%v", err)
			case !ValidVersion(v):
				bad(n, "%q is not a version such as v1.2.3", v)
			case !matches(path, v):
				bad(n, "%s can't be a version of %s: from version 2 on, the path ends in /v2, /v3, ..", v, path)
			case f.requires(path) != "":
				bad(n, "%s is required twice", path)
			default:
				f.Require = append(f.Require, Require{path, v, n})
			}
		case words[0] == "replace" && len(words) == 4 && words[2] == "=>":
			if err := CheckPath(words[1]); err != nil {
				bad(n, "%v", err)
			} else if slices.ContainsFunc(f.Replace, func(r Replace) bool { return r.Path == words[1] }) {
				bad(n, "%s is replaced twice", words[1])
			} else {
				f.Replace = append(f.Replace, Replace{words[1], words[3]})
			}
		case words[0] == "allow" && len(words) >= 3:
			path, services := words[1], words[2:]
			unknown := slices.IndexFunc(services, func(s string) bool { return !slices.Contains(service.All, s) })
			switch err := CheckPath(path); {
			case err != nil:
				bad(n, "%v", err)
			case unknown >= 0:
				bad(n, "%q can't be allowed: there are %s; calling C has a line of its own, allow-c", services[unknown], strings.Join(service.All, ", "))
			case slices.ContainsFunc(f.Allow, func(a Allow) bool { return a.Path == path }):
				bad(n, "%s has two allow lines: write all it may use on one", path)
			default:
				f.Allow = append(f.Allow, Allow{path, services, n})
			}
		case words[0] == "allow-c" && len(words) == 2:
			if err := CheckPath(words[1]); err != nil {
				bad(n, "%v", err)
			} else if slices.ContainsFunc(f.AllowC, func(a AllowC) bool { return a.Path == words[1] }) {
				bad(n, "%s has two allow-c lines", words[1])
			} else {
				f.AllowC = append(f.AllowC, AllowC{words[1], n})
			}
		case words[0] == "link" && len(words) == 2:
			// A name and nothing else: a flag could have the linker run code.
			if !librarySyntax.MatchString(words[1]) {
				bad(n, "%q is not the name of a library, such as sqlite3", words[1])
			} else if slices.Contains(f.Link, words[1]) {
				bad(n, "%s is linked twice", words[1])
			} else {
				f.Link = append(f.Link, words[1])
			}
		default:
			bad(n, "expected \"module PATH\", \"alloy VERSION\", \"require PATH VERSION\", \"replace PATH => DIR\", \"allow PATH SERVICES\", \"allow-c PATH\" or \"link LIBRARY\", once each where it says so")
		}
	}
	if want, ok := language(f.Alloy); ok {
		if have, _ := language(Language); slices.Compare(want, have) > 0 {
			return nil, fmt.Errorf("%s: needs alloyc %s or later, and this is %s", name, f.Alloy, Language)
		}
	}
	if first == nil && f.Module == "" {
		first = fmt.Errorf("%s: no \"module\" line", name)
	}
	if first != nil {
		return nil, first
	}
	return f, nil
}

var librarySyntax = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.+-]*$`)

func withoutComment(line string) string {
	// "//" starts a comment where it starts a word: a directory may hold one.
	for i := 0; i+1 < len(line); i++ {
		if line[i] == '/' && line[i+1] == '/' && (i == 0 || line[i-1] == ' ' || line[i-1] == '\t') {
			return line[:i]
		}
	}
	return line
}

func language(v string) ([]int, bool) {
	parts := strings.Split(v, ".")
	if len(parts) < 2 || len(parts) > 3 {
		return nil, false
	}
	n := make([]int, 3)
	for i, p := range parts {
		x, err := strconv.ParseUint(p, 10, 16)
		if err != nil {
			return nil, false
		}
		n[i] = int(x)
	}
	return n, true
}

// Format is the text of the file.
func (f *File) Format() []byte { return []byte(strings.Join(f.lines, "\n") + "\n") }

func (f *File) requires(path string) string {
	for _, r := range f.Require {
		if r.Path == path {
			return r.Version
		}
	}
	return ""
}

// setRequire adds a requirement, or changes its version.
func (f *File) setRequire(path, v string) {
	text := "require " + path + " " + v
	last := -1
	for i := range f.Require {
		r := &f.Require[i]
		if r.Path == path {
			line := f.lines[r.line]
			f.lines[r.line] = strings.TrimRight(text+" "+line[len(withoutComment(line)):], " ")
			r.Version = v
			return
		}
		last = max(last, r.line)
	}
	at := last + 1
	if last < 0 {
		at = len(f.lines)
		f.lines = append(f.lines, "")
		at++
	}
	f.lines = slices.Insert(f.lines, at, text)
	f.moved(at, 1)
	f.Require = append(f.Require, Require{path, v, at})
}

// dropRequire removes a requirement.
func (f *File) dropRequire(path string) {
	i := slices.IndexFunc(f.Require, func(r Require) bool { return r.Path == path })
	if i < 0 {
		return
	}
	at := f.Require[i].line
	f.lines = slices.Delete(f.lines, at, at+1)
	f.Require = slices.Delete(f.Require, i, i+1)
	f.moved(at, -1)
}

// dropAllow removes the i-th allow line.
func (f *File) dropAllow(i int) {
	at := f.Allow[i].line
	f.lines = slices.Delete(f.lines, at, at+1)
	f.Allow = slices.Delete(f.Allow, i, i+1)
	f.moved(at, -1)
}

// dropAllowC removes the i-th allow-c line.
func (f *File) dropAllowC(i int) {
	at := f.AllowC[i].line
	f.lines = slices.Delete(f.lines, at, at+1)
	f.AllowC = slices.Delete(f.AllowC, i, i+1)
	f.moved(at, -1)
}

// moved notes that the lines from at on are by lines further down.
func (f *File) moved(at, by int) {
	for i := range f.Require {
		if f.Require[i].line >= at {
			f.Require[i].line += by
		}
	}
	for i := range f.Allow {
		if f.Allow[i].line >= at {
			f.Allow[i].line += by
		}
	}
	for i := range f.AllowC {
		if f.AllowC[i].line >= at {
			f.AllowC[i].line += by
		}
	}
}

// Sums is the content of an alloy.sum: the hash of each module version, under
// "path version", and of its alloy.mod, under "path version/alloy.mod".
type Sums map[string]string

func sumKey(path, version string) string { return path + " " + version }

const modSuffix = "/" + FileName

// ParseSums reads the text of an alloy.sum.
func ParseSums(name string, data []byte) (Sums, error) {
	s := Sums{}
	for n, line := range strings.Split(string(data), "\n") {
		words := strings.Fields(line)
		if len(words) == 0 {
			continue
		}
		if len(words) != 3 || !strings.HasPrefix(words[2], hashPrefix) {
			return nil, fmt.Errorf("%s:%d: expected a module, a version and a hash", name, n+1)
		}
		key := sumKey(words[0], words[1])
		if old, ok := s[key]; ok && old != words[2] {
			return nil, fmt.Errorf("%s:%d: two hashes for %s", name, n+1, key)
		}
		s[key] = words[2]
	}
	return s, nil
}

// Format is the text of the file, sorted.
func (s Sums) Format() []byte {
	keys := make([]string, 0, len(s))
	for k := range s {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	for _, k := range keys {
		b.WriteString(k + " " + s[k] + "\n")
	}
	return []byte(b.String())
}
