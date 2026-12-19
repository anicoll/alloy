package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/anicoll/alloy/internal/load"
	"github.com/anicoll/alloy/internal/model"
	"github.com/anicoll/alloy/internal/nativetransform"
)

type verifyOutput struct {
	Model    *model.ShadowReport `json:"model"`
	Native   *NativeReport       `json:"native"`
	Diff     *DifferentialResult `json:"differential"`
	OK       bool                `json:"ok"`
}

type NativeReport struct {
	Events     []NativeEvent    `json:"events"`
	Violations []NativeViolation `json:"violations"`
	Steps      int               `json:"steps"`
}

type NativeEvent struct {
	Seq       int    `json:"seq"`
	Goroutine int    `json:"goroutine"`
	Kind      string `json:"kind"`
	ObjectID  int    `json:"object_id"`
	Pos       string `json:"pos,omitempty"`
}

type NativeViolation struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

type DifferentialResult struct {
	MatchedEvents   int               `json:"matched_events"`
	MismatchedSeqs  []int             `json:"mismatched_seqs"`
	ModelOnly      []string          `json:"model_only"`
	NativeOnly     []string          `json:"native_only"`
	Discrepancies  []Discrepancy    `json:"discrepancies"`
}

type Discrepancy struct {
	Category   string `json:"category"`
	ObjectID   int    `json:"object_id"`
	ModelSeq   int    `json:"model_seq"`
	NativeSeq  int    `json:"native_seq"`
	Detail     string `json:"detail"`
}

func runVerify(args []string, stdout, stderr *os.File) int {
	fs := flag.NewFlagSet("verify", flag.ContinueOnError)
	fs.SetOutput(stderr)
	differential := fs.Bool("differential", false, "enable differential verification (compare model vs native)")
	timeout := fs.Duration("timeout", 30*time.Second, "timeout for each execution")
	format := fs.String("format", "text", "output format: text or json")
	tags := fs.String("tags", "", "comma-separated build tags")
	dir := fs.String("dir", "", "directory to load packages from (default: working directory)")
	if err := fs.Parse(args); err != nil {
		return 2
	}

	patterns := fs.Args()
	if len(patterns) == 0 {
		patterns = []string{"."}
	}

	if !*differential {
		fmt.Fprintf(stderr, "golife verify: must specify -differential flag for differential verification\n")
		return 2
	}

	// Load the program.
	opts := load.Options{Patterns: patterns, Dir: *dir}
	if *tags != "" {
		opts.BuildFlags = []string{"-tags=" + *tags}
	}
	prog, err := load.Load(opts)
	if err != nil {
		fmt.Fprintf(stderr, "golife verify: load packages: %v\n", err)
		return 2
	}

	// Run the model shadow.
	modelRep, modelGaps := shadowTranslate(prog)
	if modelGaps != nil {
		for _, g := range modelGaps {
			fmt.Fprintf(stderr, "model path gap: %s\n", g)
		}
	}

	// Run the native shadow (instrumented).
	nativeRep, nativeGaps := runInstrumented(prog, *timeout, stderr)

	// Build the differential result.
	diff := buildDifferential(modelRep, nativeRep, modelGaps, nativeGaps)

	out := verifyOutput{
		Model:  modelRep,
		Native: nativeRep,
		Diff:   diff,
		OK:     len(diff.Discrepancies) == 0 && len(modelGaps) == 0 && len(nativeGaps) == 0,
	}

	if *format == "json" {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(out); err != nil {
			fmt.Fprintf(stderr, "golife verify: encode json: %v\n", err)
			return 1
		}
		return 0
	}

	// Text format.
	fmt.Fprintf(stdout, "ALLOY DIFFERENTIAL VERIFICATION\n")
	fmt.Fprintf(stdout, "mode: %s\n", differentialModeLabel())
	if out.OK {
		fmt.Fprintf(stdout, "\n✓ differential verification passed\n")
		fmt.Fprintf(stdout, "  model steps: %d\n", out.Model.Steps)
		fmt.Fprintf(stdout, "  native steps: %d\n", out.Native.Steps)
		fmt.Fprintf(stdout, "  matched events: %d\n", out.Diff.MatchedEvents)
		return 0
	}

	fmt.Fprintf(stdout, "\n✗ differential verification failed\n")
	if len(out.Diff.Discrepancies) > 0 {
		fmt.Fprintf(stdout, "\nDISCREPANCIES:\n")
		for _, d := range out.Diff.Discrepancies {
			fmt.Fprintf(stdout, "  [%s] object #%d: %s\n", d.Category, d.ObjectID, d.Detail)
		}
	}
	if len(modelGaps) > 0 {
		fmt.Fprintf(stdout, "\nMODEL GAPS:\n")
		for _, g := range modelGaps {
			fmt.Fprintf(stdout, "  %s\n", g)
		}
	}
	if len(nativeGaps) > 0 {
		fmt.Fprintf(stdout, "\nNATIVE GAPS:\n")
		for _, g := range nativeGaps {
			fmt.Fprintf(stdout, "  %s\n", g)
		}
	}
	return 1
}

func differentialModeLabel() string {
	return "model + native instrumented"
}

// runInstrumented executes the instrumented program and returns its events.
func runInstrumented(prog *load.Program, timeout time.Duration, stderr *os.File) (*NativeReport, []string) {
	// Read all Go files in the package.
	files := map[string]string{}
	for _, pkg := range prog.Packages {
		for _, path := range pkg.GoFiles {
			data, err := os.ReadFile(path)
			if err != nil {
				fmt.Fprintf(stderr, "golife verify: read %s: %v\n", path, err)
				return &NativeReport{
					Events:     []NativeEvent{},
					Violations: []NativeViolation{},
					Steps:      0,
				}, nil
			}
			files[pathBase(path)] = string(data)
		}
	}

	// Transform each file with instrumentation.
	transformOpts := nativetransform.DefaultOptions()
	var instrumentedFiles []string
	for name, src := range files {
		result := nativetransform.Transform([]byte(src), transformOpts)
		if len(result.Errors) > 0 {
			fmt.Fprintf(stderr, "golife verify: transform %s: %v\n", name, result.Errors[0])
			return &NativeReport{
				Events:     []NativeEvent{},
				Violations: []NativeViolation{},
				Steps:      0,
			}, nil
		}
		instrumentedFiles = append(instrumentedFiles, string(result.Code))
	}

	if len(instrumentedFiles) == 0 {
		return &NativeReport{
			Events:     []NativeEvent{},
			Violations: []NativeViolation{},
			Steps:      0,
		}, []string{"no files to instrument"}
	}

	// Create a temporary directory for the instrumented code.
	tmpDir, err := os.MkdirTemp("", "alloy-verify-native-*")
	if err != nil {
		fmt.Fprintf(stderr, "golife verify: temp dir: %v\n", err)
		return &NativeReport{
			Events:     []NativeEvent{},
			Violations: []NativeViolation{},
			Steps:      0,
		}, nil
	}
	defer os.RemoveAll(tmpDir)

	// Write the instrumented files to the temp directory.
	var instrumentedPaths []string
	for i, code := range instrumentedFiles {
		path := filepath.Join(tmpDir, fmt.Sprintf("instrumented_%d.go", i))
		if err := os.WriteFile(path, []byte(code), 0644); err != nil {
			fmt.Fprintf(stderr, "golife verify: write: %v\n", err)
			return &NativeReport{
				Events:     []NativeEvent{},
				Violations: []NativeViolation{},
				Steps:      0,
			}, nil
		}
		instrumentedPaths = append(instrumentedPaths, path)
	}

	// Create a go.mod file for the instrumented code.
	alloyRoot, err := findAlloyRoot()
	if err != nil {
		fmt.Fprintf(stderr, "golife verify: %v\n", err)
		return &NativeReport{
			Events:     []NativeEvent{},
			Violations: []NativeViolation{},
			Steps:      0,
		}, nil
	}

	goMod := `module alloy/shadow/native

go 1.21

require github.com/anicoll/alloy v0.0.0

replace github.com/anicoll/alloy => ` + alloyRoot

	goModPath := filepath.Join(tmpDir, "go.mod")
	if err := os.WriteFile(goModPath, []byte(goMod), 0644); err != nil {
		fmt.Fprintf(stderr, "golife verify: go.mod: %v\n", err)
		return &NativeReport{
			Events:     []NativeEvent{},
			Violations: []NativeViolation{},
			Steps:      0,
		}, nil
	}

	// Run go mod tidy to ensure dependencies are correct.
	tidyCmd := exec.Command("go", "mod", "tidy")
	tidyCmd.Dir = tmpDir
	tidyOut, tidyErr := tidyCmd.CombinedOutput()
	if tidyErr != nil {
		fmt.Fprintf(stderr, "golife verify: go mod tidy failed: %v\n%s\n", tidyErr, tidyOut)
		return &NativeReport{
			Events:     []NativeEvent{},
			Violations: []NativeViolation{},
			Steps:      0,
		}, nil
	}

	// Build the instrumented code.
	buildCmd := exec.Command("go", append([]string{"build", "-o", filepath.Join(tmpDir, "instrumented")}, instrumentedPaths...)...)
	buildCmd.Dir = tmpDir
	buildOut, buildErr := buildCmd.CombinedOutput()
	if buildErr != nil {
		fmt.Fprintf(stderr, "golife verify: build failed: %v\n%s\n", buildErr, buildOut)
		return &NativeReport{
			Events:     []NativeEvent{},
			Violations: []NativeViolation{},
			Steps:      0,
		}, nil
	}

	// Run the instrumented code.
	runCmd := exec.Command(filepath.Join(tmpDir, "instrumented"))
	runOut, _ := runCmd.CombinedOutput()

	output := string(runOut)

	// Parse the output to see if there are any violations.
	// The instrumented code prints violations as "ALLOY LIFETIME VIOLATION: code - message" lines.
	var violations []NativeViolation
	for _, line := range strings.Split(output, "\n") {
		if strings.Contains(line, "ALLOY LIFETIME VIOLATION:") {
			// Parse "ALLOY LIFETIME VIOLATION: code - message"
			prefix := "ALLOY LIFETIME VIOLATION: "
			if idx := strings.Index(line, prefix); idx >= 0 {
				rest := line[idx+len(prefix):]
				if dash := strings.Index(rest, " - "); dash >= 0 {
					code := rest[:dash]
					message := rest[dash+3:]
					violations = append(violations, NativeViolation{
						Code:    code,
						Message: message,
					})
				}
			}
		}
	}

	// Parse the output to see if there are any events.
	// The instrumented code prints events as "ALLOY EVENT: seq goroutine kind object_id pos" lines.
	var events []NativeEvent
	for _, line := range strings.Split(output, "\n") {
		if strings.Contains(line, "ALLOY EVENT:") {
			// Parse "ALLOY EVENT: seq goroutine kind object_id pos"
			const prefix = "ALLOY EVENT: "
			if idx := strings.Index(line, prefix); idx >= 0 {
				rest := line[idx+len(prefix):]
				fields := strings.Fields(rest)
				if len(fields) >= 5 {
					seq := 0
					goroutine := 0
					objectID := 0
					// Parse seq, goroutine, and object_id as integers
					if _, err := fmt.Sscanf(fields[0], "%d", &seq); err == nil {
						if _, err := fmt.Sscanf(fields[1], "%d", &goroutine); err == nil {
							if _, err := fmt.Sscanf(fields[3], "%d", &objectID); err == nil {
								kind := fields[2]
								pos := ""
								if len(fields) >= 6 {
									pos = fields[5]
								}
								events = append(events, NativeEvent{
									Seq:       seq,
									Goroutine: goroutine,
									Kind:      kind,
									ObjectID:  objectID,
									Pos:       pos,
								})
							}
						}
					}
				}
			}
		}
	}

	return &NativeReport{
		Events:     events,
		Violations: violations,
		Steps:      len(events),
	}, nil
}

// buildDifferential compares the model and native reports.
func buildDifferential(model *model.ShadowReport, native *NativeReport, modelGaps, nativeGaps []string) *DifferentialResult {
	result := &DifferentialResult{
		MatchedEvents:  0,
		MismatchedSeqs: []int{},
		ModelOnly:      []string{},
		NativeOnly:     []string{},
		Discrepancies:  []Discrepancy{},
	}

	// Build sets of events by sequence number for comparison.
	modelSeqs := make(map[int]bool)
	nativeSeqs := make(map[int]bool)

	for _, ev := range model.Events {
		modelSeqs[ev.Seq] = true
	}

	for _, ev := range native.Events {
		nativeSeqs[ev.Seq] = true
	}

	// Find matched events (same sequence number in both).
	for seq := range modelSeqs {
		if nativeSeqs[seq] {
			result.MatchedEvents++
		}
	}

	// Find mismatched sequences (only in one).
	for seq := range modelSeqs {
		if !nativeSeqs[seq] {
			result.MismatchedSeqs = append(result.MismatchedSeqs, seq)
		}
	}

	// Find model-only events.
	for _, ev := range model.Events {
		if !nativeSeqs[ev.Seq] {
			result.ModelOnly = append(result.ModelOnly, fmt.Sprintf("seq #%d %s", ev.Seq, ev.Kind))
		}
	}

	// Find native-only events.
	for _, ev := range native.Events {
		if !modelSeqs[ev.Seq] {
			result.NativeOnly = append(result.NativeOnly, fmt.Sprintf("seq #%d %s", ev.Seq, ev.Kind))
		}
	}

	// Add explanations for gaps.
	for _, g := range modelGaps {
		result.Discrepancies = append(result.Discrepancies, Discrepancy{
			Category: "model_gap",
			Detail:   g,
		})
	}

	for _, g := range nativeGaps {
		result.Discrepancies = append(result.Discrepancies, Discrepancy{
			Category: "native_gap",
			Detail:   g,
		})
	}

	if len(result.MismatchedSeqs) > 0 {
		result.Discrepancies = append(result.Discrepancies, Discrepancy{
			Category: "sequence_mismatch",
			Detail:   fmt.Sprintf("%d seqs absent in one side", len(result.MismatchedSeqs)),
		})
	}

	if len(result.ModelOnly) > 0 {
		result.Discrepancies = append(result.Discrepancies, Discrepancy{
			Category: "model_only",
			Detail:   fmt.Sprintf("%d events only in model", len(result.ModelOnly)),
		})
	}

	if len(result.NativeOnly) > 0 {
		result.Discrepancies = append(result.Discrepancies, Discrepancy{
			Category: "native_only",
			Detail:   fmt.Sprintf("%d events only in native", len(result.NativeOnly)),
		})
	}

	return result
}