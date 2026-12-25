package tests

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestTools runs the command-line programs in ../examples with arguments.
// What each prints (standard output, then standard error, then a non-zero exit
// status) is in ../examples/testdata/NAME.out. Run with UPDATE=1 to rewrite.
func TestTools(t *testing.T) {
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("clang is not installed")
	}
	tmp := t.TempDir()
	alloyc := filepath.Join(tmp, "alloyc")
	build := exec.Command("go", "build", "-o", alloyc, "github.com/anicoll/alloy/lang/cmd/alloyc")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("building alloyc: %v\n%s", err, out)
	}
	examples, err := filepath.Abs("../examples")
	if err != nil {
		t.Fatal(err)
	}
	data := filepath.Join(examples, "testdata")

	tools := []struct {
		name, src string
		runs      []string // arguments of each run, split at spaces
		stdin     string   // file in testdata given to the last run
	}{
		{"csvq", "csvq.alloy", []string{
			"-where dept=eng -sort salary -desc people.csv",
			"-select name,city -n 2 people.csv",
			"-sum salary -group dept people.csv",
			"-where zz=1 people.csv",
			"-n x people.csv",
			"--help",
		}, ""},
		{"logan", "logan", []string{"-top 3 -j 3 logan.a.log logan.b.log missing.log"}, ""},
		{"md2html", "md2html.alloy", []string{"-title Test doc.md"}, ""},
		{"du", "du.alloy", []string{"-d 3 -top 3 tree", "-H tree", "missing"}, ""},
		{"calc", "calc", []string{""}, "calc.in"},
		{"keygen", "keygen.alloy", []string{
			"-kind dice -seed 7 -len 5 -n 2",
			"-kind words -seed 7 -len 4",
			"-kind nothing",
			"-len 2",
		}, ""},
		{"sift", "sift", []string{
			"-sort login.*500 logan.b.log logan.a.log tree",
			"-sort -c -hidden -no-ignore e tree doc.md",
			"-sort -color always -context 1 -g *.csv -i b[aeiou] .",
			"nowhere tree",
			"-sort ( tree",
			"x missing",
		}, ""},
		{"tack", "tack", []string{"bank.tack broken.tack", "nowhere.tack"}, ""},
		{"press", "press", []string{"-out $TMP/a build press", "-out $TMP/b -drafts build press", "build nowhere"}, ""},
		{"vault", "vault", []string{
			"-dir $TMP/v set name Ann", "-dir $TMP/v set name Bo", "-dir $TMP/v set n 1", "-dir $TMP/v del n",
			"-dir $TMP/v get name", "-dir $TMP/v get n", "-dir $TMP/v info", "-dir $TMP/v compact", "-dir $TMP/v info",
			"-dir $TMP/v keys", "-dir $TMP/v what",
		}, ""},
		{"kv", "kv.alloy", []string{"-f $TMP/data.kv", "-f $TMP/data.kv stats", "-f $TMP/data.kv get nothing"}, "kv.in"},
	}
	for _, tool := range tools {
		t.Run(tool.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			bin := filepath.Join(dir, tool.name)
			if out, errOut, code := command(dir, "", 2*time.Minute, alloyc, "build", "-o", bin, filepath.Join(examples, tool.src)); code != 0 {
				t.Fatalf("compile failed:\n%s%s", out, errOut)
			}
			var got strings.Builder
			for i, line := range tool.runs {
				stdin := ""
				// kv reads its commands on the first run, the others on the last.
				if tool.stdin != "" && (i == 0 && tool.name == "kv" || i == len(tool.runs)-1 && tool.name != "kv") {
					b, err := os.ReadFile(filepath.Join(data, tool.stdin))
					if err != nil {
						t.Fatal(err)
					}
					stdin = string(b)
				}
				args := strings.Fields(strings.ReplaceAll(line, "$TMP", dir))
				out, errOut, code := command(data, stdin, time.Minute, bin, args...)
				fmt.Fprintf(&got, "$ %s %s\n%s%s", tool.name, line, out, errOut)
				if code != 0 {
					fmt.Fprintf(&got, "exit status %d\n", code)
				}
			}
			golden := filepath.Join(data, tool.name+".out")
			if os.Getenv("UPDATE") != "" {
				if err := os.WriteFile(golden, []byte(got.String()), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			want, err := os.ReadFile(golden)
			if err != nil {
				t.Fatal(err)
			}
			if got.String() != string(want) {
				t.Errorf("output differs:\n--- got\n%s--- want\n%s", got.String(), want)
			}
		})
	}
}
