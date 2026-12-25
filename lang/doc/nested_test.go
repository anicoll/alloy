package doc

import (
	"slices"
	"strings"
	"testing"
)

func TestNestedPackages(t *testing.T) {
	names := StdPackages()
	for _, want := range []string{"container/heap", "crypto/sha256", "encoding/base64", "hash/crc32", "os", "os/exec", "text/tabwriter"} {
		if !slices.Contains(names, want) {
			t.Errorf("%s is not listed", want)
		}
	}
	for _, not := range []string{"container", "crypto", "encoding", "hash", "text"} {
		if slices.Contains(names, not) {
			t.Errorf("%s is listed, but holds no code of its own", not)
		}
		if _, err := Std(not); err == nil {
			t.Errorf("Std(%q) succeeded", not)
		}
	}
	p, err := Std("container/heap")
	if err != nil {
		t.Fatal(err)
	}
	if p.Name != "heap" || p.Doc == "" || p.Lookup("Heap.Push") == nil {
		t.Errorf("container/heap: name %q, doc %q", p.Name, p.Doc)
	}
	page, err := Page("container/heap")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`title: "Package container/heap"`, "\n# Package container/heap\n"} {
		if !strings.Contains(page, want) {
			t.Errorf("no %q in the page", want)
		}
	}
}
