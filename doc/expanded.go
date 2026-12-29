package doc

// Some functions of the standard library take any number of values of any
// types, which the language has no way to write. The compiler expands them, so
// they are described here.
func expanded(name string) []Symbol {
	var out []Symbol
	add := func(name, recv, kind, sig, doc string) {
		out = append(out, Symbol{Name: name, Recv: recv, Kind: kind, Sig: sig, Doc: doc})
	}
	switch name {
	case "os":
		add("GOOS", "", "const", "const GOOS string",
			"GOOS is the operating system the program is built for: \"linux\" or \"darwin\".\nIt is a constant, so a comparison folds away.")
		add("GOARCH", "", "const", "const GOARCH string",
			"GOARCH is the architecture the program is built for: \"amd64\" or \"arm64\".\nIt is a constant, so a comparison folds away.")
	case "log":
		for _, level := range []string{"Debug", "Info", "Warn", "Error"} {
			add(level, "", "func", "func "+level+"(msg string, keyValues ...any)",
				level+" writes a line at Level"+level+": the message, then key=value pairs. Nothing is\nevaluated if the level is disabled.")
		}
		for _, f := range [][3]string{
			{"Print", "args ...any", "Print writes its arguments as one line with the time."},
			{"Println", "args ...any", "Println is Print with spaces between all arguments."},
			{"Printf", "format string, args ...any", "Printf writes formatted text as one line with the time."},
			{"Fatal", "args ...any", "Fatal is Print followed by exit with status 1; defers don't run."},
			{"Fatalln", "args ...any", "Fatalln is Println followed by exit with status 1."},
			{"Fatalf", "format string, args ...any", "Fatalf is Printf followed by exit with status 1."},
			{"Panic", "args ...any", "Panic is Print followed by a panic with the text."},
			{"Panicln", "args ...any", "Panicln is Println followed by a panic with the text."},
			{"Panicf", "format string, args ...any", "Panicf is Printf followed by a panic with the text."},
		} {
			add(f[0], "", "func", "func "+f[0]+"("+f[1]+")", f[2])
		}
	case "testing":
		for _, t := range []string{"T", "B"} {
			for _, f := range [][2]string{{"Errorf", "Error"}, {"Fatalf", "Fatal"}, {"Logf", "Log"}} {
				add(t+"."+f[0], t, "method", "func (t mut "+t+") "+f[0]+"(format string, args ...any)",
					f[0]+" is "+f[1]+" of the formatted text.")
			}
		}
	}
	return out
}
