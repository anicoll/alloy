package codegen

import (
	"io/fs"
	"regexp"
	"strings"
	"testing"

	"github.com/anicoll/alloy"
)

// alias.go relies on the allocator: whatever was done to a block stays before
// whatever is done to the block that reuses its memory. A small free is inlined
// into the program by LTO, so it needs the compiler barrier; other frees and
// reallocations must go through calls LLVM can't see into.
func TestAllocatorBarrier(t *testing.T) {
	b, err := fs.ReadFile(alloy.Runtime, "runtime/alloc.c")
	if err != nil {
		t.Fatal(err)
	}
	src := regexp.MustCompile(`(?m)\s*//.*$`).ReplaceAllString(string(b), "")
	body := func(name string) string {
		m := regexp.MustCompile(`(?ms)\b` + name + `\([^;{]*\) \{\n(.*?)^\}`).FindStringSubmatch(src)
		if m == nil {
			t.Fatalf("%s not found in runtime/alloc.c", name)
		}
		return strings.TrimSpace(m[1])
	}
	if free := body("small_free"); !strings.HasPrefix(free, `__asm__ volatile("" : : : "memory");`) {
		t.Errorf("small_free must begin with a compiler barrier:\n%s", free)
	}
	// Every other way to give up a block ends in small_free, large_free or libc.
	if f := body("rt_free"); !strings.Contains(f, "small_free(p,") || !strings.Contains(f, "large_free(p,") {
		t.Errorf("rt_free:\n%s", f)
	}
	if f := body("large_free"); !strings.Contains(f, "free(p)") || !strings.Contains(f, `__asm__ volatile("" : : : "memory");`) {
		t.Errorf("large_free must reach libc for sizes past the last class and keep the barrier:\n%s", f)
	}
	if f := body("rt_realloc"); !strings.Contains(f, "rt_free(p, old_size)") {
		t.Errorf("rt_realloc:\n%s", f)
	}
}
