package driver

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"
)

// The user cache directory holds two things: alloyc/<hash> is the runtime
// compiled for one compiler and set of flags, alloyc/programs/<hash> a finished
// executable. The hash of a program covers its whole LLVM IR, the link's
// arguments and, through the runtime's directory name, the C compiler, the
// flags, the CPU and the runtime's source. Entries are complete files moved
// into place, and are never changed. ALLOYC_CACHE=off builds every time.

const (
	maxPrograms   = 100
	runtimeMaxAge = 30 * 24 * time.Hour // since its last use
)

func programCache(objs []string, args []string, ir []byte) string {
	if len(objs) == 0 || os.Getenv("ALLOYC_CACHE") == "off" {
		return ""
	}
	h := sha256.New()
	fmt.Fprintf(h, "program v1 %q %q\n", objs, args)
	h.Write(ir)
	root := filepath.Dir(filepath.Dir(objs[0]))
	return filepath.Join(root, "programs", hex.EncodeToString(h.Sum(nil))[:32])
}

// fetch puts the cached program at out. A program that is only run may be a
// link to the entry. One given to the user is a copy, which they may change.
func fetch(entry, out string, link bool) bool {
	if entry == "" {
		return false
	}
	if fi, err := os.Lstat(out); err == nil && !fi.Mode().IsRegular() {
		return false // -o /dev/null: not something to replace
	}
	now := time.Now()
	if os.Chtimes(entry, now, now) != nil {
		return false
	}
	return link && os.Link(entry, out) == nil || copyInto(entry, out) == nil
}

// store keeps a copy of the program just built. Failing to is no error.
func store(entry, out string) {
	if entry == "" {
		return
	}
	dir := filepath.Dir(entry)
	if os.MkdirAll(dir, 0o700) != nil || copyInto(out, entry) != nil {
		return
	}
	prune(dir, maxPrograms)
}

// copyInto copies a file under a temporary name and renames it, so that nobody
// sees half of it and a program that is running at to isn't written to.
func copyInto(from, to string) error {
	defer noForks()()
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	fi, err := in.Stat()
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(to), ".alloyc-")
	if err != nil {
		return err
	}
	_, err = io.Copy(tmp, in)
	if e := tmp.Close(); err == nil {
		err = e
	}
	if err == nil {
		err = os.Chmod(tmp.Name(), fi.Mode().Perm())
	}
	if err == nil {
		err = os.Rename(tmp.Name(), to)
	}
	if err != nil {
		os.Remove(tmp.Name())
	}
	return err
}

// noForks keeps this process from starting others until its result is called. Until
// it runs its own program, a new process has the files open that this one was
// writing, and one that is open for writing can't be run: "text file busy".
func noForks() (over func()) {
	syscall.ForkLock.RLock()
	return syscall.ForkLock.RUnlock
}

// prune removes the entries unused for longest until keep are left.
func prune(dir string, keep int) {
	es, err := os.ReadDir(dir)
	if err != nil || len(es) <= keep {
		return
	}
	type entry struct {
		name string
		used time.Time
	}
	var all []entry
	for _, e := range es {
		if fi, err := e.Info(); err == nil {
			all = append(all, entry{e.Name(), fi.ModTime()})
		}
	}
	sort.Slice(all, func(i, j int) bool { return all[i].used.After(all[j].used) })
	for i := keep; i < len(all); i++ {
		// A copy in progress has just been written to, so it is not among these.
		os.Remove(filepath.Join(dir, all[i].name))
	}
}

// pruneRuntimes removes runtimes of compilers and flags not used for long.
func pruneRuntimes(root string) {
	es, _ := os.ReadDir(root)
	for _, e := range es {
		fi, err := e.Info()
		if err != nil || !e.IsDir() || e.Name() == "programs" || time.Since(fi.ModTime()) < runtimeMaxAge {
			continue
		}
		if len(e.Name()) == 24 || strings.HasPrefix(e.Name(), "build-") {
			os.RemoveAll(filepath.Join(root, e.Name()))
		}
	}
}
