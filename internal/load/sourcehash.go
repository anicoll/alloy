package load

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"slices"
)

// SourceHash fingerprints the source of a package and everything it imports,
// by import path, file name and content, so that two checkouts of the same
// sources agree. It is "" when the package is unknown or a file cannot be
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
	slices.Sort(queue)
	h := sha256.New()
	for _, path := range queue {
		for _, file := range p.Facts[path].Files {
			data, err := os.ReadFile(file)
			if err != nil {
				return ""
			}
			fmt.Fprintf(h, "%s/%s %x\n", path, filepath.Base(file), sha256.Sum256(data))
		}
	}
	return hex.EncodeToString(h.Sum(nil))
}
