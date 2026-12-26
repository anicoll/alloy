package main

import (
	"fmt"
	"os"

	"github.com/anicoll/alloy/driver"
	"github.com/anicoll/alloy/mod"
)

const modUsage = `usage: alloyc mod init PATH   write an alloy.mod here
       alloyc mod download    fetch everything the build needs
       alloyc mod tidy        drop requirements that nothing imports
       alloyc mod verify      check the downloaded modules against alloy.sum`

func getCmd(args []string) int {
	if len(args) != 1 || len(args[0]) == 0 || args[0][0] == '-' {
		fmt.Fprintln(os.Stderr, "usage: alloyc get PATH[@VERSION]\nRequires a module: its latest release, or a version, tag, branch or commit.")
		return 2
	}
	module, err := mod.Get(".", args[0], os.Stderr)
	if err == nil {
		err = driver.ReportUses(".", module, os.Stderr)
	}
	return report(err)
}

func modCmd(args []string) int {
	switch {
	case len(args) == 2 && args[0] == "init":
		return report(mod.Init(".", args[1]))
	case len(args) == 1 && args[0] == "download":
		return report(mod.Download(".", os.Stderr))
	case len(args) == 1 && args[0] == "tidy":
		return report(mod.Tidy(".", os.Stderr))
	case len(args) == 1 && args[0] == "verify":
		return report(mod.Verify(".", os.Stdout))
	}
	fmt.Fprintln(os.Stderr, modUsage)
	return 2
}

func report(err error) int {
	if err != nil {
		fmt.Fprintln(os.Stderr, "alloyc:", err)
		return 1
	}
	return 0
}
