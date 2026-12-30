package mod

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"unicode"
)

// The module cache holds each module version in <path>@<version>, read-only,
// and its hash at download time in <path>@<version>@sha256, a name that no
// version can have. A directory is
// written elsewhere and renamed into place, so that it is either complete or
// absent, also with two alloyc processes at once.

const hashSuffix = "@sha256"

// CacheDir is where downloaded modules are kept.
func CacheDir() (string, error) {
	if d := os.Getenv("ALLOY_MODCACHE"); d != "" {
		return filepath.Abs(d)
	}
	d, err := os.UserCacheDir()
	if err != nil {
		return "", fmt.Errorf("no place for modules: set ALLOY_MODCACHE: %w", err)
	}
	return filepath.Join(d, "alloy", "mod"), nil
}

// escapedName writes "Bob" as "!bob", so that two paths that differ only in
// case stay apart on a file system that ignores it. It is the name of a
// module version in the cache, and of its zip in a mirror.
func escapedName(path, version string) string {
	var b strings.Builder
	for _, r := range path + "@" + version {
		if r >= 'A' && r <= 'Z' {
			b.WriteByte('!')
			r += 'a' - 'A'
		}
		b.WriteRune(r)
	}
	return b.String()
}

func moduleDir(cache, path, version string) string {
	return filepath.Join(cache, filepath.FromSlash(escapedName(path, version)))
}

// capitals undoes that: "!b" is "B".
func capitals(name string) string {
	var b strings.Builder
	upper := false
	for _, r := range name {
		if r == '!' {
			upper = true
			continue
		}
		if upper {
			r, upper = unicode.ToUpper(r), false
		}
		b.WriteRune(r)
	}
	return b.String()
}

func present(dir string) bool {
	fi, err := os.Stat(dir)
	return err == nil && fi.IsDir()
}

// addToCache puts a module's files, their names already checked, into the cache.
func addToCache(cache, path, version string, files []blob) error {
	dir := moduleDir(cache, path, version)
	if present(dir) {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(dir), 0o755); err != nil {
		return err
	}
	tmp, err := os.MkdirTemp(cache, ".tmp-")
	if err != nil {
		return err
	}
	defer removeTree(tmp) // nothing is left there once it has been renamed
	for _, f := range files {
		name := filepath.Join(tmp, filepath.FromSlash(f.name))
		if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
			return err
		}
		// O_EXCL: a file system that takes two names for one stops here.
		out, err := os.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o444)
		if err != nil {
			return err
		}
		_, err = out.Write(f.data)
		if e := out.Close(); err == nil {
			err = e
		}
		if err != nil {
			return err
		}
	}
	want := hashFiles(files)
	if got, err := HashDir(tmp); err != nil {
		return err
	} else if got != want {
		return fmt.Errorf("%s %s: what was written is not what was downloaded", path, version)
	}
	if err := writeFile(dir+hashSuffix, []byte(want+"\n")); err != nil {
		return err
	}
	// The top is made read-only after the rename, which needs to write in it.
	var subs []string
	filepath.WalkDir(tmp, func(p string, e fs.DirEntry, err error) error {
		if err == nil && e.IsDir() && p != tmp {
			subs = append(subs, p)
		}
		return nil
	})
	for _, p := range subs {
		if err := os.Chmod(p, 0o555); err != nil {
			return err
		}
	}
	if err := os.Rename(tmp, dir); err != nil {
		if present(dir) {
			return nil // another process got there first
		}
		return err
	}
	return os.Chmod(dir, 0o555)
}

// removeTree removes a directory that may have been made read-only.
func removeTree(dir string) {
	filepath.WalkDir(dir, func(p string, e fs.DirEntry, err error) error {
		if err == nil && e.IsDir() {
			os.Chmod(p, 0o755)
		}
		return nil
	})
	os.RemoveAll(dir)
}

// writeFile replaces a file in one step.
func writeFile(name string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(name), ".alloy-")
	if err != nil {
		return err
	}
	_, err = tmp.Write(data)
	if e := tmp.Close(); err == nil {
		err = e
	}
	if err == nil {
		err = os.Chmod(tmp.Name(), 0o644)
	}
	if err == nil {
		err = os.Rename(tmp.Name(), name)
	}
	if err != nil {
		os.Remove(tmp.Name())
	}
	return err
}
