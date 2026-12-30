package driver

import (
	"cmp"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// use is what a test did with a file or port.
type use struct {
	p      *testPackage
	r      *testResult
	how    byte   // as in runtime/rt_internal.h
	addr   string // of a port
	locked bool   // after t.Lock or t.Alone
}

func (u *use) String() string {
	did := map[byte]string{'R': "reads it", 'l': "looks at it", 'W': "writes it", 'X': "makes, moves or removes it", 'D': "lists its directory", 'P': "listens on it"}
	return fmt.Sprintf("%s in %s %s", u.r.name, u.p.o.Input, did[u.how])
}

func (u *use) changes() bool { return u.how == 'W' || u.how == 'X' || u.how == 'P' }

// apart says whether two uses can't get in each other's way: t.Lock or t.Alone
// keeps them from happening at once, or they are ports of two addresses.
func (u *use) apart(v *use) bool {
	if u.addr != v.addr && !anyAddr(u.addr) && !anyAddr(v.addr) {
		return true
	}
	for _, x := range []*use{u, v} {
		if x.locked && x.r.hold != nil && x.r.hold.alone {
			return true
		}
	}
	if !u.locked || !v.locked || u.r.hold == nil || v.r.hold == nil {
		return false
	}
	return slices.ContainsFunc(u.r.hold.names, func(n string) bool { return slices.Contains(v.r.hold.names, n) })
}

func anyAddr(s string) bool { return s == "" || s == "0.0.0.0" || s == "::" }

// uses reads what a test has noted, by path or port. A later use of the same kind
// isn't noted again.
func (p *testPackage) uses(r *testResult, into map[string][]*use, own string, dirs realDirs) {
	notes, err := os.ReadFile(p.file(r, ".use"))
	if err != nil {
		return
	}
	locked := false
	for _, note := range strings.Split(string(notes), "\x00") {
		if note == "" {
			continue
		}
		how, what, addr := note[0], note[1:], ""
		switch how {
		case 'L':
			locked = true
			continue
		case 'N': // the test ran once more
			locked = false
			continue
		case 'P':
			what, addr, _ = strings.Cut(what, " on ")
		default:
			what = dirs.path(what, how == 'X' || how == 'l')
			if strings.HasPrefix(what, own) || strings.HasPrefix(what, "/dev/") || strings.HasPrefix(what, "/proc/") {
				continue
			}
		}
		into[what] = append(into[what], &use{p, r, how, addr, locked})
	}
}

// realDirs remembers which directories are links to others.
type realDirs map[string]string

func (d realDirs) dir(dir string) string {
	if real, ok := d[dir]; ok {
		return real
	}
	real, err := filepath.EvalSymlinks(dir)
	if err != nil { // it has gone
		real = dir
		if up := filepath.Dir(dir); up != dir {
			real = filepath.Join(d.dir(up), filepath.Base(dir))
		}
	}
	d[dir] = real
	return real
}

// path resolves the links in a path, but if itself is true, not one that it names.
func (d realDirs) path(path string, itself bool) string {
	path = filepath.Clean(path)
	path = filepath.Join(d.dir(filepath.Dir(path)), filepath.Base(path))
	if !itself {
		if fi, err := os.Lstat(path); err == nil && fi.Mode()&os.ModeSymlink != 0 {
			return d.dir(path)
		}
	}
	return path
}

// reportClashes names the tests that use the same file or port, if one of them
// changes it. They are a mistake also if all went well this time. It says whether
// there are any.
func reportClashes(w io.Writer, pkgs []*testPackage, tmp string) bool {
	all := map[string][]*use{}
	dirs := realDirs{}
	own := dirs.dir(tmp) + "/"
	for _, p := range pkgs {
		for _, r := range p.results {
			p.uses(r, all, own, dirs)
		}
	}
	names := slices.Sorted(maps.Keys(all))
	// Whoever moves or removes a directory does so to all in it.
	within := map[string][]*use{}
	for i, dir := range names {
		for _, u := range all[dir] {
			if u.how != 'X' {
				continue
			}
			for _, name := range names[i+1:] {
				if strings.HasPrefix(name, dir+"/") {
					within[name] = append(within[name], u)
				} else if name > dir+"/\xff" {
					break
				}
			}
		}
	}
	for name, uses := range within {
		all[name] = append(all[name], uses...)
	}
	const most = 10 // files, and tests for each
	found := 0
	for _, what := range names {
		uses := all[what]
		if !slices.ContainsFunc(uses, (*use).changes) {
			continue
		}
		for _, u := range all[filepath.Dir(what)] {
			if u.how == 'D' && filepath.IsAbs(what) {
				uses = append(slices.Clip(uses), u)
			}
		}
		// Those that clash with another test. Of the uses of one test, those that
		// change something count first.
		clash := map[*testResult]*use{}
		for i, u := range uses {
			for _, v := range uses[i+1:] {
				if u.r == v.r || !u.changes() && !v.changes() || u.apart(v) {
					continue
				}
				for _, x := range []*use{u, v} {
					if old := clash[x.r]; old == nil || !old.changes() && x.changes() {
						clash[x.r] = x
					}
				}
			}
		}
		if len(clash) == 0 {
			continue
		}
		if found++; found > most {
			continue
		}
		fmt.Fprintf(w, "--- CLASH: %s\n", what)
		who := slices.SortedFunc(maps.Values(clash), func(a, b *use) int {
			return cmp.Or(slices.Index(pkgs, a.p)-slices.Index(pkgs, b.p), cmp.Compare(a.r.name, b.r.name))
		})
		for i, u := range who {
			if i == most {
				fmt.Fprintf(w, "    and %d more\n", len(who)-i)
				break
			}
			fmt.Fprintf(w, "    %s\n", u)
		}
	}
	if found == 0 {
		return false
	}
	if found > most {
		fmt.Fprintf(w, "    and %d more files or ports\n", found-most)
	}
	fmt.Fprint(w, "FAIL\ttests that may run at the same time use the same file or port.\n"+
		"\tGive each its own, with t.TempDir() or port 0, or have them call t.Lock with the same name.\n")
	return true
}

// tryAlone runs tests that have failed once more, when nothing else runs, and
// tells of those that pass then.
func tryAlone(w io.Writer, pkgs []*testPackage) {
	const most = 10 // more have something else in common
	type failure struct {
		p *testPackage
		r *testResult
	}
	var failed []failure
	ran := 0
	for _, p := range pkgs {
		ran += len(p.results)
		for _, r := range p.results {
			if r.failed && !r.stopped {
				failed = append(failed, failure{p, r})
			}
		}
	}
	if ran < 2 || len(failed) > most {
		return
	}
	for _, f := range failed {
		// Not in a group: it is a test of the test alone.
		apart := f.r.apart
		if apart == inGroup {
			apart = ownProcess()
		}
		again := &testResult{name: f.r.name, number: f.r.number, apart: apart, order: f.r.order, replay: f.r.replay, done: make(chan struct{})}
		if f.r.check != nil {
			again.replay = f.r.check.token
		}
		f.p.places.enter(test, func() {
			if again.replay != "" {
				f.p.replay(again)
			} else {
				f.p.runOnce(again)
			}
			f.p.places.leave(again.hold)
			close(again.done)
		})
		<-again.done
		f.p.endWorkers()
		if !again.failed {
			fmt.Fprintf(w, "%s in %s passes when it runs alone: another test gets in its way, or it depends on timing\n", f.r.name, f.p.o.Input)
		}
	}
}
