package main

import (
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/anicoll/alloy/lang/editors"
)

// vscodeCmd installs the VS Code extension that alloyc carries.
func vscodeCmd(args []string) int {
	fail := func(err error) int {
		fmt.Fprintln(os.Stderr, "alloyc vscode:", err)
		return 1
	}
	flags := flag.NewFlagSet("vscode", flag.ContinueOnError)
	flags.Usage = func() {
		fmt.Fprintln(os.Stderr, "usage: alloyc vscode [-code command] [-o file.vsix]\nInstalls the Alloy extension in VS Code, or writes it to a file.")
		flags.PrintDefaults()
	}
	code := flags.String("code", "code", "the editor's `command`, such as cursor or codium")
	out := flags.String("o", "", "write the extension to `file.vsix` and install nothing")
	if err := flags.Parse(args); err != nil || flags.NArg() > 0 {
		if err == nil {
			flags.Usage()
		}
		return 2
	}
	if *out != "" {
		data, err := editors.VSIX("")
		if err == nil {
			err = os.WriteFile(*out, data, 0o644)
		}
		if err != nil {
			return fail(err)
		}
		return 0
	}
	path, err := exec.LookPath(*code)
	if err != nil {
		return fail(fmt.Errorf("there is no command %q. In VS Code, run \"Shell Command: Install 'code' command in PATH\", or use -o alloy.vsix and then \"Extensions: Install from VSIX...\"", *code))
	}
	self, err := os.Executable()
	if err != nil {
		return fail(err)
	}
	data, err := editors.VSIX(self)
	if err != nil {
		return fail(err)
	}
	dir, err := os.MkdirTemp("", "alloyc")
	if err != nil {
		return fail(err)
	}
	defer os.RemoveAll(dir)
	file := filepath.Join(dir, "alloy.vsix")
	if err := os.WriteFile(file, data, 0o644); err != nil {
		return fail(err)
	}
	c := exec.Command(path, "--install-extension", file, "--force")
	c.Stdout, c.Stderr = os.Stdout, os.Stderr
	if err := c.Run(); err != nil {
		return fail(err)
	}
	fmt.Println("Reload VS Code's window, then open a .alloy file.")
	return 0
}
