package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"
)

// --- go tool argument validation -------------------------------------------

// goFlagSpec describes one supported go build/test flag.
type goFlagSpec struct {
	value bool // takes a separate (or =) value
	opt   bool // supported in optimised mode too; false = stock passthrough only
}

// supportedGoFlags is the documented allowlist for `alloy build` /
// `alloy test` passthrough arguments (docs/alloy-cli.md). Anything else is
// rejected clearly rather than silently forwarded. -overlay and
// -modfile are never supported: alloy owns the overlay in optimised mode,
// and -modfile changes module resolution away from the analysed one.
var supportedGoFlags = map[string]goFlagSpec{
	// shared
	"tags":     {value: true, opt: true},
	"mod":      {value: true, opt: true},
	"v":        {opt: true},
	"x":        {opt: true},
	"n":        {opt: true},
	"trimpath": {opt: true},
	"a":        {opt: true},
	"p":        {value: true, opt: true},
	"buildvcs": {value: true, opt: true},
	"race":     {opt: false}, // optimised builds race the stock semantics separately; not in the fingerprint
	// build
	"o":         {value: true, opt: true},
	"cover":     {opt: false},
	"covermode": {value: true, opt: false},
	"ldflags":   {value: true, opt: false}, // can change link/codegen inputs outside the fingerprint
	"gcflags":   {value: true, opt: false},
	// test
	"run":          {value: true, opt: true},
	"bench":        {value: true, opt: true},
	"benchtime":    {value: true, opt: true},
	"count":        {value: true, opt: true},
	"timeout":      {value: true, opt: true},
	"cpu":          {value: true, opt: true},
	"short":        {opt: true},
	"failfast":     {opt: true},
	"coverprofile": {value: true, opt: false},
	"exec":         {value: true, opt: false},
	"args":         {value: false, opt: true}, // terminal: rest are test-binary args
	// -test.* style flags are passed via -args or go test's own parsing;
	// alloy forwards only the flags above.
}

type parsedGoArgs struct {
	Packages []string
	Tags     []string // raw -tags values, in order
	Flags    []string // flag names seen, in order
	Terminal []string // args after -args (test only)
}

// parseGoArgs validates args against the allowlist for cmd ("build"/"test")
// and optimised mode, extracting packages and -tags. It rejects -overlay
// always (alloy owns it) and -modfile always (unsupported configuration).
// Flag values may use -flag=value or -flag value forms; arguments are
// forwarded to the go tool as an argv slice, never through a shell.
func parseGoArgs(cmd string, args []string, optimised bool) (*parsedGoArgs, error) {
	p := &parsedGoArgs{}
	for i := 0; i < len(args); i++ {
		tok := args[i]
		if tok == "--" {
			// Remainder are packages / test args verbatim; go tools do
			// not document `--`, so treat following flags as packages
			// is wrong. alloy documents `--` as its own separator
			// before go args, already consumed by scanAlloyFlags; a
			// second -- here is passed only as package separator for
			// `go test --`? Reject to stay clear.
			return nil, fmt.Errorf("unexpected %q in go %s arguments (alloy's -- separator goes before them)", tok, cmd)
		}
		name, val, hasEq, isFlag := splitFlag(tok)
		if !isFlag {
			p.Packages = append(p.Packages, tok)
			continue
		}
		if name == "overlay" {
			return nil, fmt.Errorf("-%s is managed by alloy and must not be supplied (conflicting overlay): remove it; alloy build/test -optimise creates its own temporary -overlay, and stock passthrough takes no overlay either (use `golife reuse -out` for a manual overlay)", name)
		}
		if name == "modfile" {
			return nil, fmt.Errorf("-%s is unsupported: it changes module resolution away from the analysed module (unsupported configuration)", name)
		}
		if name == "args" {
			if cmd != "test" {
				return nil, fmt.Errorf("-args is only supported for `alloy test`")
			}
			p.Terminal = append(p.Terminal, args[i+1:]...)
			p.Flags = append(p.Flags, name)
			break
		}
		spec, ok := supportedGoFlags[name]
		if !ok {
			return nil, fmt.Errorf("unsupported go %s flag -%s (supported flags are documented in docs/alloy-cli.md)", cmd, name)
		}
		if cmd == "build" && name == "run" {
			return nil, fmt.Errorf("unsupported go build flag -run")
		}
		if optimised && !spec.opt {
			return nil, fmt.Errorf("go %s flag -%s is unsupported with -optimise: it is outside the analysis fingerprint (unsupported configuration); run without -optimise for a stock passthrough", cmd, name)
		}
		p.Flags = append(p.Flags, name)
		if spec.value {
			if !hasEq {
				if i+1 >= len(args) {
					return nil, fmt.Errorf("go %s flag -%s requires a value", cmd, name)
				}
				val = args[i+1]
				i++
			}
			if name == "tags" {
				p.Tags = append(p.Tags, val)
			}
		} else if hasEq {
			// Boolean flags given as -flag=true are accepted by go tools.
			if val != "true" && val != "false" {
				return nil, fmt.Errorf("go %s flag -%s: invalid boolean value %q", cmd, name, val)
			}
		}
	}
	return p, nil
}

// checkGoFlagsEnv rejects a GOFLAGS that smuggles in an overlay, a
// -modfile, or -tags that would diverge from the analysed tags. GOFLAGS
// splitting here is whitespace-based; a quoted value containing spaces
// cannot smuggle these tokens past the go tool without also appearing as
// a whitespace-separated token containing the prefix, which we reject.
func checkGoFlagsEnv(envTags string) error {
	gof := os.Getenv("GOFLAGS")
	if gof == "" {
		return nil
	}
	for _, tok := range strings.Fields(gof) {
		name, val, hasEq, isFlag := splitFlag(tok)
		if !isFlag {
			continue
		}
		switch name {
		case "overlay":
			return fmt.Errorf("GOFLAGS contains -overlay, which conflicts with alloy's managed overlay: remove it from GOFLAGS")
		case "modfile":
			return fmt.Errorf("GOFLAGS contains -modfile, which alloy does not support (unsupported configuration)")
		case "tags":
			register := val
			if !hasEq {
				register = ""
			}
			if normalizeTags(register) != nil && !tagsEqual(normalizeTags(register), normalizeTags(envTags)) {
				return fmt.Errorf("GOFLAGS -tags=%q does not match alloy -tags=%q (fingerprint mismatch)", register, envTags)
			}
		}
	}
	return nil
}

// normalizeTags splits a -tags value on commas and/or whitespace (go
// accepts both), drops empties and duplicates, and sorts.
func normalizeTags(s string) []string {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	parts := strings.FieldsFunc(s, func(r rune) bool {
		return r == ',' || r == ' ' || r == '\t'
	})
	seen := map[string]bool{}
	var out []string
	for _, p := range parts {
		if p == "" || seen[p] {
			continue
		}
		seen[p] = true
		out = append(out, p)
	}
	sort.Strings(out)
	return out
}

func tagsEqual(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// --- fingerprint matching ----------------------------------------------------

// buildContext is the build identity that must match between the analysed
// program and the actual go tool invocation: toolchain, target,
// tags, package patterns, and module resolution.
type buildContext struct {
	GoVersion   string
	GOOS        string
	GOARCH      string
	Tags        []string
	Patterns    []string
	Modules     []string // "path@version" lines from `go list -m all`, sorted
	ModulesNote string   // set when `go list -m all` is unavailable (module-less dir)
}

func (c buildContext) String() string {
	return fmt.Sprintf("go=%s os=%s arch=%s tags=%s patterns=%s modules=%s note=%s",
		c.GoVersion, c.GOOS, c.GOARCH,
		strings.Join(c.Tags, ","), strings.Join(c.Patterns, " "),
		strings.Join(c.Modules, ";"), c.ModulesNote)
}

func (c buildContext) hash() string {
	sum := sha256.Sum256([]byte(c.String()))
	return hex.EncodeToString(sum[:8])
}

// mismatches lists fields that differ; empty means the fingerprints match.
func (a buildContext) mismatches(b buildContext) []string {
	var out []string
	if a.GoVersion != b.GoVersion {
		out = append(out, fmt.Sprintf("toolchain: analysis=%s build=%s", a.GoVersion, b.GoVersion))
	}
	if a.GOOS != b.GOOS {
		out = append(out, fmt.Sprintf("GOOS: analysis=%s build=%s", a.GOOS, b.GOOS))
	}
	if a.GOARCH != b.GOARCH {
		out = append(out, fmt.Sprintf("GOARCH: analysis=%s build=%s", a.GOARCH, b.GOARCH))
	}
	if !tagsEqual(a.Tags, b.Tags) {
		out = append(out, fmt.Sprintf("tags: analysis=%q build=%q", a.Tags, b.Tags))
	}
	if !tagsEqual(a.Patterns, b.Patterns) {
		out = append(out, fmt.Sprintf("patterns: analysis=%q build=%q", a.Patterns, b.Patterns))
	}
	if !tagsEqual(a.Modules, b.Modules) || a.ModulesNote != b.ModulesNote {
		out = append(out, fmt.Sprintf("module resolution: analysis=%q(%s) build=%q(%s)", a.Modules, a.ModulesNote, b.Modules, b.ModulesNote))
	}
	return out
}

const goToolTimeout = 2 * time.Minute

// runGoCaptured runs the go tool with args in dir under a bounded context
// and returns its combined output. Used only for fingerprint probes
// (`go version`, `go env`, `go list -m all`); build/test themselves stream.
func runGoCaptured(ctx context.Context, dir string, args ...string) (string, error) {
	cctx, cancel := context.WithTimeout(ctx, goToolTimeout)
	defer cancel()
	cmd := exec.CommandContext(cctx, "go", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if err != nil {
		return string(out), fmt.Errorf("go %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(string(out)))
	}
	return string(out), nil
}

func parseGoVersion(out string) (string, error) {
	f := strings.Fields(out)
	if len(f) >= 3 && f[0] == "go" && f[1] == "version" {
		return f[2], nil
	}
	return "", fmt.Errorf("cannot parse `go version` output %q", strings.TrimSpace(out))
}

// moduleResolution runs `go list -m all` in dir. Outside a module the go
// tool legitimately fails; both sides of the comparison record the same
// note, so the comparison still decides on the remaining fields. Any
// other failure is also recorded rather than hidden.
func moduleResolution(ctx context.Context, dir string, tags []string) ([]string, string) {
	args := []string{"list", "-m"}
	if len(tags) > 0 {
		args = append(args, "-tags="+strings.Join(tags, ","))
	}
	args = append(args, "all")
	out, err := runGoCaptured(ctx, dir, args...)
	if err != nil {
		return nil, "go list -m all unavailable: " + firstLine(lastLine(err.Error()))
	}
	var mods []string
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		f := strings.Fields(line)
		switch len(f) {
		case 1:
			mods = append(mods, f[0]+"@")
		default:
			mods = append(mods, f[0]+"@"+f[1])
		}
	}
	sort.Strings(mods)
	return mods, ""
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}

func lastLine(s string) string {
	s = strings.TrimRight(s, "\n")
	if i := strings.LastIndexByte(s, '\n'); i >= 0 {
		return s[i+1:]
	}
	return s
}

// goEnvTarget returns GOOS/GOARCH from `go env` under the current env.
func goEnvTarget(ctx context.Context, dir string) (goos, goarch string, err error) {
	out, err := runGoCaptured(ctx, dir, "env", "GOOS", "GOARCH")
	if err != nil {
		return "", "", err
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if len(lines) != 2 {
		return "", "", fmt.Errorf("unexpected `go env GOOS GOARCH` output %q", out)
	}
	return strings.TrimSpace(lines[0]), strings.TrimSpace(lines[1]), nil
}

func resolveDir(f *optFlags) (string, error) {
	dir := f.Dir
	if dir == "" {
		cwd, err := os.Getwd()
		if err != nil {
			return "", err
		}
		return cwd, nil
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	return abs, nil
}

// analysisContext derives the build identity of the analysed program.
func analysisContext(ctx context.Context, prev *preview, f *optFlags, effTags, patterns []string, dir string) (buildContext, error) {
	goos, goarch, err := goEnvTarget(ctx, dir)
	if err != nil {
		// Fall back to the compiled-in target only as labels; the build
		// side runs the same probe, so a probe failure fails closed here.
		return buildContext{}, err
	}
	mods, note := moduleResolution(ctx, dir, effTags)
	return buildContext{
		GoVersion:   runtime.Version(),
		GOOS:        goos,
		GOARCH:      goarch,
		Tags:        append([]string{}, effTags...),
		Patterns:    append([]string{}, patterns...),
		Modules:     mods,
		ModulesNote: note,
	}, nil
}

// buildSideContext independently derives the build identity of the actual
// go tool invocation from its own version/env/module probes.
func buildSideContext(ctx context.Context, dir string, tags, patterns []string) (buildContext, error) {
	out, err := runGoCaptured(ctx, dir, "version")
	if err != nil {
		return buildContext{}, err
	}
	gv, err := parseGoVersion(out)
	if err != nil {
		return buildContext{}, err
	}
	goos, goarch, err := goEnvTarget(ctx, dir)
	if err != nil {
		return buildContext{}, err
	}
	mods, note := moduleResolution(ctx, dir, tags)
	return buildContext{
		GoVersion:   gv,
		GOOS:        goos,
		GOARCH:      goarch,
		Tags:        append([]string{}, tags...),
		Patterns:    append([]string{}, patterns...),
		Modules:     mods,
		ModulesNote: note,
	}, nil
}

// --- overlay -----------------------------------------------------------------

// writeOverlay writes the rewritten files and overlay.json into tmpDir and
// returns the overlay path. The overlay JSON alloy itself wrote is read
// back and validated: a malformed overlay must fail loudly here, never
// reach the go tool as a mystery, and never trigger a stock retry.
func writeOverlay(tmpDir string, files map[string][]byte) (string, error) {
	paths := make([]string, 0, len(files))
	for p := range files {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	replace := map[string]string{}
	for i, p := range paths {
		dst := filepath.Join(tmpDir, fmt.Sprintf("%d_%s", i, filepath.Base(p)))
		if err := os.WriteFile(dst, files[p], 0o644); err != nil {
			return "", err
		}
		replace[p] = dst
	}
	data, err := json.MarshalIndent(map[string]any{"Replace": replace}, "", "  ")
	if err != nil {
		return "", err
	}
	overlayPath := filepath.Join(tmpDir, "overlay.json")
	if err := os.WriteFile(overlayPath, append(data, '\n'), 0o644); err != nil {
		return "", err
	}
	if err := validateOverlay(overlayPath); err != nil {
		return "", fmt.Errorf("internal overlay validation: %w", err)
	}
	return overlayPath, nil
}

func validateOverlay(path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var ov struct {
		Replace map[string]string `json:"Replace"`
	}
	if err := json.Unmarshal(data, &ov); err != nil {
		return fmt.Errorf("malformed overlay %s: %w", path, err)
	}
	if ov.Replace == nil {
		return fmt.Errorf("malformed overlay %s: missing Replace map", path)
	}
	for orig, repl := range ov.Replace {
		if _, err := os.Stat(repl); err != nil {
			return fmt.Errorf("malformed overlay %s: replacement for %s unreadable: %w", path, orig, err)
		}
	}
	return nil
}

// --- build / test --------------------------------------------------------------

func runBuildTest(ctx context.Context, cmd string, args []string, stdout, stderr *os.File) int {
	f := newOptFlags()
	goArgs, err := scanAlloyFlags(f, args)
	if err != nil {
		fmt.Fprintf(stderr, "alloy %s: %v\n", cmd, err)
		return 2
	}
	if f.Format != "" && f.Format != "text" {
		fmt.Fprintf(stderr, "alloy %s: -format is only valid for analyse/diff/suggest/explain\n", cmd)
		return 2
	}
	if f.suggestFlagsUsed() {
		fmt.Fprintf(stderr, "alloy %s: -profile/-rank/-site/-top are suggest/explain flags (move them before any go tool arguments)\n", cmd)
		return 2
	}
	if err := checkGoFlagsEnv(f.Tags); err != nil {
		fmt.Fprintf(stderr, "alloy %s: %v\n", cmd, err)
		return 2
	}
	parsed, err := parseGoArgs(cmd, goArgs, f.Optimise)
	if err != nil {
		fmt.Fprintf(stderr, "alloy %s: %v\n", cmd, err)
		return 2
	}
	dir, err := resolveDir(f)
	if err != nil {
		fmt.Fprintf(stderr, "alloy %s: %v\n", cmd, err)
		return 1
	}

	if !f.Optimise {
		fmt.Fprintf(stderr, "alloy %s: stock go %s (optimisation not opted in; pass -optimise to apply eligible rewrites)\n", cmd, cmd)
		return runGoTool(ctx, dir, cmd, goArgsWithTags(goArgs, parsed, f), stdout, stderr)
	}

	// Effective tags: alloy -tags and any go-args -tags must agree.
	effTags := normalizeTags(f.Tags)
	for _, t := range parsed.Tags {
		nt := normalizeTags(t)
		if len(effTags) == 0 {
			effTags = nt
			continue
		}
		if !tagsEqual(nt, effTags) {
			fmt.Fprintf(stderr, "alloy %s: build fingerprint mismatch (tags: analysis=%q build=%q): -tags given to alloy and to go %s disagree; refusing optimised %s (no stock fallback)\n",
				cmd, effTags, nt, cmd, cmd)
			return 2
		}
	}
	patterns := parsed.Packages
	if len(patterns) == 0 {
		patterns = []string{"."}
	}

	prev, err := buildPreviewForBuild(f, patterns, effTags)
	if err != nil {
		fmt.Fprintf(stderr, "alloy %s: %v\n", cmd, err)
		return 1
	}
	prev.warn(cmd, stderr)

	ac, err := analysisContext(ctx, prev, f, effTags, patterns, dir)
	if err != nil {
		fmt.Fprintf(stderr, "alloy %s: fingerprint probe (analysis side): %v\n", cmd, err)
		return 1
	}
	bc, err := buildSideContext(ctx, dir, effTags, patterns)
	if err != nil {
		fmt.Fprintf(stderr, "alloy %s: fingerprint probe (build side): %v\n", cmd, err)
		return 1
	}
	if mm := ac.mismatches(bc); len(mm) > 0 {
		fmt.Fprintf(stderr, "alloy %s: build fingerprint mismatch (%s): analysis fingerprint %s vs build fingerprint %s; refusing optimised %s (no stock fallback)\n",
			cmd, strings.Join(mm, "; "), ac.hash(), bc.hash(), cmd)
		return 2
	}

	sum := prev.summary()
	if sum.Proposed == 0 {
		fmt.Fprintf(stderr, "alloy %s: 0 eligible sites (of %d declined); stock go %s, no overlay\n", cmd, sum.Declined, cmd)
		return runGoTool(ctx, dir, cmd, goArgsWithTags(goArgs, parsed, f), stdout, stderr)
	}

	// Isolated temporary directory per invocation: concurrent alloy
	// processes never share overlay state. Removed on every exit path
	// (success, failure, context cancellation) via this defer.
	tmpDir, err := os.MkdirTemp("", "alloy-*")
	if err != nil {
		fmt.Fprintf(stderr, "alloy %s: %v\n", cmd, err)
		return 1
	}
	defer os.RemoveAll(tmpDir)

	overlay, err := writeOverlay(tmpDir, prev.Result.Files)
	if err != nil {
		fmt.Fprintf(stderr, "alloy %s: %v\n", cmd, err)
		return 1
	}
	toolArgs := append([]string{"-" + "overlay=" + overlay}, goArgsWithTags(goArgs, parsed, f)...)
	fmt.Fprintf(stderr, "alloy %s: -optimise: %d proposed site(s) in %d file(s) via temporary overlay %s (analysis fingerprint %s, build fingerprint %s)\n",
		cmd, sum.Proposed, sum.Files, overlay, ac.hash(), bc.hash())
	code := runGoTool(ctx, dir, cmd, toolArgs, stdout, stderr)
	if code != 0 {
		fmt.Fprintf(stderr, "alloy %s: optimised go %s failed with status %d; not retrying as a stock %s\n", cmd, cmd, code, cmd)
	}
	return code
}

// buildPreviewForBuild runs the preview with the effective tags (alloy
// -tags already merged with any identical go-args -tags).
func buildPreviewForBuild(f *optFlags, patterns, effTags []string) (*preview, error) {
	saved := f.Tags
	f.Tags = strings.Join(effTags, ",")
	defer func() { f.Tags = saved }()
	return buildPreview(f, patterns)
}

// goArgsWithTags returns goArgs with alloy's -tags injected when the go
// args carry no -tags of their own, so the go tool builds exactly the
// configuration that was analysed.
func goArgsWithTags(goArgs []string, parsed *parsedGoArgs, f *optFlags) []string {
	if len(parsed.Tags) > 0 || f.Tags == "" {
		return goArgs
	}
	return append([]string{"-tags=" + f.Tags}, goArgs...)
}

// runGoTool runs `go <cmd> args...` without a shell, streaming stdio, and
// returns the child's exit status (1 when it could not be run, context
// cancellation included). Arguments travel as argv; no rewriting, retrying
// or fallback happens here.
func runGoTool(ctx context.Context, dir, cmd string, args []string, stdout, stderr *os.File) int {
	c := exec.CommandContext(ctx, "go", append([]string{cmd}, args...)...)
	c.Dir = dir
	c.Stdin = os.Stdin
	c.Stdout = stdout
	c.Stderr = stderr
	if err := c.Start(); err != nil {
		fmt.Fprintf(stderr, "alloy: cannot start `go %s`: %v\n", cmd, err)
		return 1
	}
	err := c.Wait()
	if err == nil {
		return 0
	}
	if ctx.Err() != nil {
		fmt.Fprintf(stderr, "alloy: go %s cancelled: %v\n", cmd, ctx.Err())
		return 1
	}
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		return ee.ExitCode()
	}
	fmt.Fprintf(stderr, "alloy: go %s: %v\n", cmd, err)
	return 1
}
