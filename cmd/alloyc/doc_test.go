package main

import (
	"os"
	"os/exec"
	"testing"
)

// A dot doesn't make a module path: that takes a "/" after a host.
func TestDocOfStdWithADot(t *testing.T) {
	out := os.Stdout
	null, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	defer null.Close()
	os.Stdout = null
	defer func() { os.Stdout = out }()
	for _, what := range []string{"strings.Fields", "Option.map", "fmt.Println", "container/list.List", "len"} {
		if code := docCommand([]string{what}); code != 0 {
			t.Errorf("alloyc doc %s: status %d", what, code)
		}
	}
}

// Process groups and their like stay out of the files built everywhere.
func TestBuildsForOtherSystems(t *testing.T) {
	for _, system := range []string{"windows", "darwin"} {
		cmd := exec.Command("go", "vet", ".", "github.com/anicoll/alloy/mod")
		cmd.Env = append(os.Environ(), "GOOS="+system, "CGO_ENABLED=0")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Errorf("GOOS=%s: %v\n%s", system, err, out)
		}
	}
}
