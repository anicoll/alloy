package mod

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const hashPrefix = "sha256:"

// The hash of a module is the SHA-256 of a list with one line a file, sorted by
// name: the SHA-256 of the file's contents in hex, two spaces, and the file's
// name from the module's directory with "/" between its parts. Only names and
// contents count, so it is the same whatever git, umask or system wrote them.

type sumFile struct {
	name string
	sum  [sha256.Size]byte
}

func hashList(files []sumFile) string {
	sort.Slice(files, func(i, j int) bool { return files[i].name < files[j].name })
	h := sha256.New()
	for _, f := range files {
		fmt.Fprintf(h, "%x  %s\n", f.sum, f.name)
	}
	return hashPrefix + hex.EncodeToString(h.Sum(nil))
}

// hashData is the hash of one file's contents, as alloy.sum writes it.
func hashData(data []byte) string {
	sum := sha256.Sum256(data)
	return hashPrefix + hex.EncodeToString(sum[:])
}

func hashFiles(files []blob) string {
	list := make([]sumFile, len(files))
	for i, f := range files {
		list[i] = sumFile{f.name, sha256.Sum256(f.data)}
	}
	return hashList(list)
}

// HashDir is the hash of the module in a directory of the module cache.
func HashDir(dir string) (string, error) {
	var list []sumFile
	err := filepath.WalkDir(dir, func(p string, e fs.DirEntry, err error) error {
		if err != nil || e.IsDir() {
			return err
		}
		if !e.Type().IsRegular() {
			return fmt.Errorf("%s: not a plain file", p)
		}
		f, err := os.Open(p)
		if err != nil {
			return err
		}
		defer f.Close()
		h := sha256.New()
		if _, err := io.Copy(h, f); err != nil {
			return err
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		s := sumFile{name: filepath.ToSlash(rel)}
		h.Sum(s.sum[:0])
		if strings.ContainsRune(s.name, '\n') {
			return fmt.Errorf("%s: a line break in a file name", dir)
		}
		list = append(list, s)
		return nil
	})
	if err != nil {
		return "", err
	}
	return hashList(list), nil
}
