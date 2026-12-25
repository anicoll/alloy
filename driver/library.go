package driver

import "path/filepath"

// libraryMain gives a package that isn't main an empty func main, so that
// "alloyc check" can look at a library on its own.
func (l *loader) libraryMain(input string) {
	files := l.in.User[""]
	if len(files) == 0 || files[0] == nil || files[0].Package == "main" {
		return
	}
	l.in.User[""] = append(files, l.parse(filepath.Join(input, "alloyc_check_main.alloy"), []byte("package main\n\nfunc main() {}\n")))
}
