package tests

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

type docBlock struct {
	line int
	lang string
	text string
}

func docBlocks(md string) []docBlock {
	var out []docBlock
	var open *docBlock
	for i, l := range strings.Split(md, "\n") {
		lang, fence := strings.CutPrefix(l, "```")
		switch {
		case fence && open == nil:
			open = &docBlock{line: i + 1, lang: lang}
		case fence:
			out = append(out, *open)
			open = nil
		case open != nil:
			open.text += l + "\n"
		}
	}
	return out
}

// TestDocs builds every go block of the README and the tour. One that starts
// with "// error: text" must be rejected with that text; the others must run,
// and print what a following text block shows.
func TestDocs(t *testing.T) {
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("clang is not installed")
	}
	tmp := t.TempDir()
	alloyc := filepath.Join(tmp, "alloyc")
	build := exec.Command("go", "build", "-o", alloyc, "github.com/anicoll/alloy/lang/cmd/alloyc")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("building alloyc: %v\n%s", err, out)
	}
	for _, doc := range []string{"../README.md", "../docs/TOUR.md"} {
		md, err := os.ReadFile(doc)
		if err != nil {
			t.Fatal(err)
		}
		blocks := docBlocks(string(md))
		for i, b := range blocks {
			switch b.lang {
			case "go":
			case "sh", "text":
				continue
			default:
				t.Errorf("%s:%d: a %q block is not tested; use go, sh or text", doc, b.line, b.lang)
				continue
			}
			t.Run(filepath.Base(doc)+":"+strconv.Itoa(b.line), func(t *testing.T) {
				t.Parallel()
				dir := t.TempDir()
				if err := os.WriteFile(filepath.Join(dir, "main.alloy"), []byte(b.text), 0o644); err != nil {
					t.Fatal(err)
				}
				first, _, _ := strings.Cut(b.text, "\n")
				if want, ok := strings.CutPrefix(first, "// error: "); ok {
					out, errOut, code := command(dir, "", 2*time.Minute, alloyc, "check")
					if code != 1 || !strings.Contains(out+errOut, want) {
						t.Errorf("status %d, want an error containing %q:\n%s%s", code, want, out, errOut)
					}
					return
				}
				out, errOut, code := command(dir, "", 2*time.Minute, alloyc, "run", ".")
				if code != 0 {
					t.Fatalf("status %d\n%s%s", code, out, errOut)
				}
				if i+1 < len(blocks) && blocks[i+1].lang == "text" && out != blocks[i+1].text {
					t.Errorf("prints\n%s\nthe page shows\n%s", out, blocks[i+1].text)
				}
			})
		}
	}
}
