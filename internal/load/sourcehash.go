package load

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// SourceHash fingerprints the source of a package and everything it imports,
// by import path, file name, content and go directive, so that two checkouts of
// the same sources agree. Only compiled Go files count. It is "" when the package is unknown or a file cannot be
// read, which matches nothing.
func (p *Program) SourceHash(pkgPath string) string {
	seen := map[string]bool{}
	queue := []string{pkgPath}
	for i := 0; i < len(queue); i++ {
		facts, ok := p.Facts[queue[i]]
		if !ok {
			return ""
		}
		for _, imp := range facts.Imports {
			if !seen[imp] && p.Facts[imp].Files != nil {
				seen[imp] = true
				queue = append(queue, imp)
			}
		}
	}
	var lines []string
	for _, path := range queue {
		for _, file := range p.Facts[path].Files {
			data, err := os.ReadFile(file)
			if err != nil {
				return ""
			}
			lines = append(lines, fmt.Sprintf("%s/%s %x\n", path, filepath.Base(file), sha256.Sum256(data)))
			if v := goDirective(filepath.Dir(file)); v != "" {
				lines = append(lines, fmt.Sprintf("%s %s\n", path, v))
			}
		}
	}
	// Order by what is hashed: cgo files live under GOCACHE, so the order of
	// their full paths differs from machine to machine.
	slices.Sort(lines)
	sum := sha256.Sum256([]byte(strings.Join(slices.Compact(lines), "")))
	return hex.EncodeToString(sum[:])
}

// goDirective returns the go line of the nearest go.mod at or above dir, or "".
func goDirective(dir string) string {
	for {
		data, err := os.ReadFile(filepath.Join(dir, "go.mod"))
		if err == nil {
			for line := range strings.Lines(string(data)) {
				if f := strings.Fields(line); len(f) > 1 && f[0] == "go" {
					return "go " + f[1]
				}
			}
			return ""
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return ""
		}
		dir = parent
	}
}
