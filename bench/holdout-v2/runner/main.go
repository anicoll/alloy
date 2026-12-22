// Command runner executes holdout v2 sessions as PROTOCOL.md pre-registers
// them, and analyses their raw data.
//
//	runner session -n 1 -alloy-dir ../alloy-pinned -alloy-revision <sha> -work /path/build -out s1.json
//	runner session -dry-run -out smoke.json      (NOT EVIDENCE)
//	runner analyse s1.json s2.json
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "runner:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: runner session|analyse ...")
	}
	switch args[0] {
	case "session":
		return sessionCommand(args[1:])
	case "analyse":
		if len(args) < 2 {
			return fmt.Errorf("usage: runner analyse s1.json [s2.json]")
		}
		var sessions []*Session
		for _, p := range args[1:] {
			b, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			s := new(Session)
			if err := json.Unmarshal(b, s); err != nil {
				return fmt.Errorf("%s: %w", p, err)
			}
			sessions = append(sessions, s)
		}
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(Analyse(sessions))
	}
	return fmt.Errorf("unknown command %q", args[0])
}

func sessionCommand(args []string) error {
	fs := flag.NewFlagSet("session", flag.ContinueOnError)
	var c Config
	fs.StringVar(&c.Manifest, "manifest", "bench/holdout-v2/manifest.json", "corpus manifest")
	fs.StringVar(&c.Harness, "harness", "", "harness module directory (default: harness beside the manifest)")
	fs.IntVar(&c.Number, "n", 1, "session number")
	fs.StringVar(&c.Out, "out", "", "raw.json to create (required)")
	fs.StringVar(&c.Work, "work", "", "empty directory for sources and binaries (default: a temporary one)")
	fs.StringVar(&c.AlloyDir, "alloy-dir", ".", "Alloy checkout that golife is built from")
	fs.StringVar(&c.AlloyRevision, "alloy-revision", "", "the pinned Phase B commit; required for evidence")
	fs.BoolVar(&c.DryRun, "dry-run", false, "smoke mode: preconditions are only recorded; the result is NOT EVIDENCE")
	fs.IntVar(&c.Blocks, "blocks", 0, "blocks per workload (dry run only; default 2)")
	seed := fs.Uint64("seed", 0, "block order seed (default: random, recorded)")
	cpus := fs.String("cpus", "", "four comma-separated CPUs on distinct physical cores (default: the first four)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if c.Out == "" || fs.NArg() != 0 {
		return fmt.Errorf("-out is required and takes no positional arguments")
	}
	c.Seed = *seed
	if c.Seed == 0 {
		c.Seed = rand.Uint64()
	}
	if *cpus != "" {
		for _, s := range strings.Split(*cpus, ",") {
			n, err := strconv.Atoi(s)
			if err != nil {
				return fmt.Errorf("-cpus: %w", err)
			}
			c.CPUs = append(c.CPUs, n)
		}
	}
	if c.Harness == "" {
		c.Harness = filepath.Join(filepath.Dir(c.Manifest), "harness")
	}
	s, err := RunSession(c, os.Stderr)
	if err != nil {
		return err
	}
	if !s.Evidence {
		fmt.Fprintln(os.Stderr, "runner: DRY RUN, NOT EVIDENCE")
	}
	if s.Status != StatusComplete {
		return fmt.Errorf("session %s: %s (published in %s)", s.Status, s.Reason, c.Out)
	}
	return nil
}
