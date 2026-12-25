package driver

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// Profile-guided optimisation is clang's own, on the program's LLVM IR.
//
// --pgo=collect builds a program that counts how often its branches and calls
// are taken and, when it exits, adds a file to a directory beside it. --pgo=DIR
// builds with those counts. They only steer what is inlined and how code is
// laid out: a function that has changed since is compiled as without them.

// pgoArgs returns clang's arguments, using dir for temporary files.
func (t *toolchain) pgoArgs(mode, out, dir string) ([]string, error) {
	if mode == "" {
		return nil, nil
	}
	if t.sanitize != "" {
		return nil, errors.New("--pgo and --sanitize don't go together")
	}
	if mode == "collect" {
		if !t.hasProfileRuntime() {
			return nil, fmt.Errorf("--pgo=collect needs clang's profile runtime, which %s doesn't have: install compiler-rt (on Debian and Ubuntu the package libclang-rt-18-dev, with clang's version)", t.cc)
		}
		to, err := filepath.Abs(out + ".profile")
		if err != nil {
			return nil, err
		}
		return []string{"-fprofile-generate=" + to}, nil
	}
	raw := []string{mode}
	if fi, err := os.Stat(mode); err != nil {
		return nil, fmt.Errorf("--pgo: %w (want collect, or the directory that a program built with --pgo=collect has written)", err)
	} else if fi.IsDir() {
		if raw, err = filepath.Glob(filepath.Join(mode, "*.profraw")); err != nil {
			return nil, err
		}
		if len(raw) == 0 {
			return nil, fmt.Errorf("--pgo: no profile in %s: run the program built with --pgo=collect first", mode)
		}
	}
	tool, err := exec.Command(t.cc, "-print-prog-name=llvm-profdata").Output()
	if err != nil {
		return nil, err
	}
	merged := filepath.Join(dir, "program.profdata")
	args := append([]string{"merge", "-o", merged}, raw...)
	if msg, err := exec.Command(strings.TrimSpace(string(tool)), args...).CombinedOutput(); err != nil {
		return nil, fmt.Errorf("--pgo: llvm-profdata: %w\n%s", err, msg)
	}
	return []string{"-fprofile-use=" + merged, "-Wno-backend-plugin", "-Wno-profile-instr-out-of-date", "-Wno-profile-instr-unprofiled"}, nil
}

func (t *toolchain) hasProfileRuntime() bool {
	// clang names a library it doesn't have without its directory.
	dir, err := exec.Command(t.cc, "-fprofile-generate", "--rtlib=compiler-rt", "-print-libgcc-file-name").Output()
	if err != nil {
		return false
	}
	builtins := strings.TrimSpace(string(dir))
	libs, _ := filepath.Glob(filepath.Join(filepath.Dir(builtins), "libclang_rt.profile*"))
	return len(libs) > 0
}
