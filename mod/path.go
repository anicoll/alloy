package mod

import (
	"fmt"
	"regexp"
	"strings"
)

// Module paths go into URLs, git's arguments and file names, so only a narrow
// set of characters is allowed, and no element can start with "-" or ".".
var (
	hostSyntax    = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)+$`)
	elementSyntax = regexp.MustCompile(`^[A-Za-z0-9_~]([A-Za-z0-9._~-]*[A-Za-z0-9_~-])?$`)
	majorSyntax   = regexp.MustCompile(`^v(0|[1-9]\d*)$`)
)

const maxPath = 200

// IsModuleImport reports whether an import path is of a package of a module:
// its first part has a dot, which no std path has.
func IsModuleImport(imp string) bool {
	first, _, _ := strings.Cut(imp, "/")
	return !strings.HasPrefix(imp, ".") && strings.Contains(first, ".")
}

// CheckImportPath checks the path of a package of a module.
func CheckImportPath(p string) error {
	parts := strings.Split(p, "/")
	if len(p) > maxPath || len(parts) < 2 || !hostSyntax.MatchString(parts[0]) {
		return fmt.Errorf("%q is not a module path: it is a host and the path of a repository", p)
	}
	for _, e := range parts[1:] {
		if !elementSyntax.MatchString(e) {
			return fmt.Errorf("%q is not a module path: %q can't be part of one", p, e)
		}
	}
	return nil
}

// CheckPath checks the path of a module.
func CheckPath(p string) error {
	if err := CheckImportPath(p); err != nil {
		return err
	}
	last := p[strings.LastIndexByte(p, '/')+1:]
	if last == "v0" || last == "v1" {
		return fmt.Errorf("%q is not a module path: major versions 0 and 1 aren't written in it", p)
	}
	return nil
}

// splitMajor cuts the major version, 2 or later, off a module path.
func splitMajor(path string) (base, major string) {
	i := strings.LastIndexByte(path, '/')
	if last := path[i+1:]; i > 0 && majorSyntax.MatchString(last) && last != "v0" && last != "v1" {
		return path[:i], last
	}
	return path, ""
}

// within reports whether the package path imp is in the module at path, and
// gives its directory there.
func within(imp, path string) (string, bool) {
	if imp == path {
		return "", true
	}
	return strings.CutPrefix(imp, path+"/")
}
