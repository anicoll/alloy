

// Prints the native-shadow instrumented source of one Go file, using the same
// options `golife run -shadow=native` uses by default.
//
//	go run ./docs/audit/testdata/REPRO-BASE-008/instrument testdata/adversarial/channel_signal_class/channel_signal_class.go
package main

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/anicoll/alloy/internal/nativetransform"
)

func main() {
	src, err := os.ReadFile(os.Args[1])
	if err != nil {
		panic(err)
	}
	o := nativetransform.DefaultOptions()
	o.Filename = filepath.Base(os.Args[1])
	r := nativetransform.Transform(src, o)
	if len(r.Errors) > 0 {
		fmt.Fprintln(os.Stderr, r.Errors[0])
		os.Exit(1)
	}
	os.Stdout.Write(r.Code)
}
