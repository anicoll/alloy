package tests

import (
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// TestTargetFiles covers one-system files: the suffix picks the file for
// the target, -target picks another system to check for, and a name that
// is only on another system says so.
func TestTargetFiles(t *testing.T) {
	r := newRunner(t)
	hostOS, hostArch := runtime.GOOS, runtime.GOARCH
	otherOS, otherArch := "darwin", "arm64"
	if hostOS == "darwin" {
		otherOS = "linux"
	}
	if hostArch == "arm64" {
		otherArch = "amd64"
	}
	dir := func(name string, files map[string]string) string {
		t.Helper()
		d := filepath.Join(t.TempDir(), name)
		writeTree(t, d, files)
		return d
	}
	mainPrint := func(call string) string {
		return "package main\n\nimport \"fmt\"\n\nfunc main() { fmt.Println(" + call + ") }\n"
	}

	// One file per operating system, and one per architecture.
	d := dir("os", map[string]string{
		"main.alloy":     mainPrint("name()"),
		"a_linux.alloy":  "package main\n\nfunc name() string { return \"linux\" }\n",
		"a_darwin.alloy": "package main\n\nfunc name() string { return \"darwin\" }\n",
	})
	r.run(d, 0, args("run ."), hostOS+"\n")
	r.run(d, 0, args("check -target="+otherOS+" ."))
	r.run(d, 0, args("check -target "+otherOS+"/"+otherArch+" ."))
	if hostArch == "amd64" || hostArch == "arm64" {
		d = dir("arch", map[string]string{
			"main.alloy":    mainPrint("name()"),
			"a_amd64.alloy": "package main\n\nfunc name() string { return \"amd64\" }\n",
			"a_arm64.alloy": "package main\n\nfunc name() string { return \"arm64\" }\n",
		})
		r.run(d, 0, args("run ."), hostArch+"\n")
	}

	// A name only on the other operating system, called and as a type.
	d = dir("missing", map[string]string{
		"main.alloy":              mainPrint("otherOnly()"),
		"a_" + otherOS + ".alloy": "package main\n\nfunc otherOnly() string { return \"x\" }\n\ntype OtherOnly struct { N int }\n",
	})
	r.run(d, 1, args("check ."), "otherOnly exists only on "+otherOS)
	r.run(d, 0, args("check -target="+otherOS+" ."))
	d = dir("missingtype", map[string]string{
		"main.alloy":              "package main\n\nimport \"fmt\"\n\nfunc main() { var x OtherOnly; fmt.Println(x.N) }\n",
		"a_" + otherOS + ".alloy": "package main\n\ntype OtherOnly struct { N int }\n",
	})
	r.run(d, 1, args("check ."), "OtherOnly exists only on "+otherOS)

	// The same through a package imported by a relative path.
	d = dir("libsel", map[string]string{
		"main.alloy":                    "package main\n\nimport (\n\t\"fmt\"\n\t\"./lib\"\n)\n\nfunc main() { fmt.Println(lib.Foo()) }\n",
		"lib/lib.alloy":                 "package lib\n\nfunc Bar() string { return \"bar\" }\n",
		"lib/lib_" + otherOS + ".alloy": "package lib\n\nfunc Foo() string { return \"foo\" }\n",
	})
	r.run(d, 1, args("check ."), "Foo exists only on "+otherOS)
	r.run(d, 0, args("check -target="+otherOS+" ."))

	// os.GOOS and os.GOARCH are the target's constants.
	d = dir("goos", map[string]string{
		"main.alloy": "package main\n\nimport (\n\t\"fmt\"\n\t\"os\"\n)\n\nconst myOS = os.GOOS\n\nconst isLinux = os.GOOS == \"linux\"\n\nfunc main() { fmt.Println(os.GOOS + \"/\" + os.GOARCH + \"/\" + myOS, isLinux) }\n",
	})
	r.run(d, 0, args("run ."), hostOS+"/"+hostArch+"/"+hostOS+" ")
	r.run(d, 0, args("check -target=darwin/arm64 ."))
	r.run(d, 0, args("check -target=linux/amd64 ."))
	r.run(d, 1, args("check -target=plan9 ."), "unknown target")

	// Test files for one system only run on that system.
	d = dir("tests", map[string]string{
		"main.alloy":                     "package main\n\nfunc main() {}\n",
		"main_test.alloy":                "package main\n\nimport \"testing\"\n\nfunc TestAlways(t mut testing.T) {}\n",
		"a_" + hostOS + "_test.alloy":    "package main\n\nimport \"testing\"\n\nfunc TestHost(t mut testing.T) {}\n",
		"a_" + otherOS + "_test.alloy":   "package main\n\nimport \"testing\"\n\nfunc TestOther(t mut testing.T) { t.Errorf(\"no\") }\n",
		"a_" + otherArch + "_test.alloy": "package main\n\nimport \"testing\"\n\nfunc TestOtherArch(t mut testing.T) { t.Errorf(\"no\") }\n",
	})
	out := r.run(d, 0, args("test ."), "ok")
	if strings.Contains(out, "FAIL") {
		t.Errorf("a test for another system ran:\n%s", out)
	}

	// Both parts of the suffix at once.
	d = dir("both", map[string]string{
		"main.alloy":          mainPrint("name()"),
		"a_linux_arm64.alloy": "package main\n\nfunc name() string { return \"linux/arm64\" }\n",
	})
	r.run(d, 0, args("check -target=linux/arm64 ."))
	if hostOS == "linux" && hostArch == "arm64" {
		r.run(d, 0, args("run ."), "linux/arm64\n")
	} else {
		r.run(d, 1, args("check ."), "name exists only on linux/arm64")
	}

	// A build for another system refuses: the clang here builds for this
	// machine, and -target must agree with it.
	d = dir("buildother", map[string]string{
		"main.alloy": "package main\n\nfunc main() {}\n",
	})
	r.run(d, 1, args("build -target="+otherOS+"/"+otherArch+" ."), "ALLOYC_CC")

	// -target with no value is an error, not this machine silently.
	r.run(d, 1, args("check -target"), "-target needs a target")
	r.run(d, 1, args("check -target= ."), "-target needs a target")

	// A method only on the other operating system says so.
	d = dir("missingmethod", map[string]string{
		"main.alloy":              "package main\n\nimport \"fmt\"\n\ntype W struct { N int }\n\nfunc main() { w := W{N: 1}; fmt.Println(w.Only()) }\n",
		"a_" + otherOS + ".alloy": "package main\n\nfunc (w W) Only() string { return \"x\" }\n",
	})
	r.run(d, 1, args("check ."), "Only exists only on "+otherOS)
	r.run(d, 0, args("check -target="+otherOS+" ."))

	// A dir whose files are all for the other system says so.
	d = dir("onlyother", map[string]string{
		"app_" + otherOS + ".alloy": "package main\n\nfunc main() {}\n",
	})
	r.run(d, 1, args("check ."), "no .alloy files for", otherOS)

	// Naming a _test.alloy file directly is refused.
	d = dir("explicit", map[string]string{
		"main_test.alloy": "package main\n\nfunc main() {}\n",
	})
	r.run(d, 1, args("check main_test.alloy"), "_test.alloy")

	// A relative import whose files are all for the other system says so.
	d = dir("relonly", map[string]string{
		"main.alloy":                    "package main\n\nimport \"./lib\"\n\nfunc main() { _ = lib.F() }\n",
		"lib/lib_" + otherOS + ".alloy": "package lib\n\nfunc F() int { return 1 }\n",
	})
	r.run(d, 1, args("check ."), "files are for "+otherOS)

	// The same through a module import.
	moduleCache(t)
	modRoot := t.TempDir()
	appD := filepath.Join(modRoot, "app")
	depD := filepath.Join(modRoot, "dep")
	writeTree(t, depD, map[string]string{
		"alloy.mod":                 "module example.com/bob/dep\n",
		"dep_" + otherOS + ".alloy": "package dep\n\nfunc F() int { return 1 }\n",
	})
	writeTree(t, appD, map[string]string{
		"alloy.mod":  "module example.com/ann/app\n\nrequire example.com/bob/dep v1.0.0\nreplace example.com/bob/dep => ../dep\n",
		"main.alloy": "package main\n\nimport \"example.com/bob/dep\"\n\nfunc main() { _ = dep.F() }\n",
	})
	r.run(appD, 1, args("check ."), "files are for "+otherOS)

	// A name only on two other systems lists both, in file order.
	d = dir("twoonly", map[string]string{
		"main.alloy":              mainPrint("Two()"),
		"a_" + otherOS + ".alloy": "package main\n\nfunc Two() string { return \"a\" }\n",
		"b_" + hostOS + "_" + otherArch + ".alloy": "package main\n\nfunc Two() string { return \"b\" }\n",
	})
	r.run(d, 1, args("check -target="+hostOS+"/"+hostArch+" ."), "Two exists only on "+otherOS+", "+hostOS+"/"+otherArch)

	// A method defined for both systems is known whichever file a doc
	// listing happens to name first.
	d = dir("docboth", map[string]string{
		"w.alloy":        "package foo\n\ntype W struct { Name string }\n",
		"a_linux.alloy":  "package foo\n\nfunc (w W) Area() string { return w.Name }\n",
		"a_darwin.alloy": "package foo\n\nfunc (w W) Area() string { return w.Name }\n",
	})
	got := r.run(d, 0, args("doc ."))
	if !strings.Contains(got, "Area") {
		t.Errorf("doc without Area:\n%s", got)
	}
	if strings.Contains(got, "isn't known") {
		t.Errorf("doc says Area isn't known:\n%s", got)
	}

	// A good relative import isn't poisoned by another relative
	// import whose files are all for the other system.
	d = dir("relpoison", map[string]string{
		"main.alloy":                          "package main\n\nimport (\n\t\"fmt\"\n\t\"./good\"\n\t\"./badlib\"\n)\n\nfunc main() { fmt.Println(good.Good(), badlib.Bad()) }\n",
		"good/good.alloy":                     "package good\n\nfunc Good() string { return \"good\" }\n",
		"badlib/badlib_" + otherOS + ".alloy": "package badlib\n\nfunc Bad() string { return \"bad\" }\n",
	})
	out = r.run(d, 1, args("check ."), "files are for "+otherOS)
	if strings.Contains(out, `package "./good" not found`) {
		t.Errorf("good relative import reported missing:\n%s", out)
	}

	// The same nested: an import of an imported package, resolving
	// from that package's directory, not the main one.
	d = dir("relnested", map[string]string{
		"main.alloy":                  "package main\n\nimport (\n\t\"fmt\"\n\t\"./a\"\n)\n\nfunc main() { fmt.Println(a.A()) }\n",
		"a/a.alloy":                   "package a\n\nimport \"./b\"\n\nfunc A() string { return b.B() }\n",
		"a/b/b_" + otherOS + ".alloy": "package b\n\nfunc B() string { return \"b\" }\n",
	})
	out = r.run(d, 1, args("check ."), `"./b"`, "files are for "+otherOS)
	if strings.Contains(out, `package "./a" not found`) {
		t.Errorf("a reported missing:\n%s", out)
	}

	// A bare _test.alloy is a test file: builds leave it out.
	d = dir("baretest", map[string]string{
		"main.alloy":  "package main\n\nimport \"fmt\"\n\nfunc main() { fmt.Println(Skeleton()) }\n",
		"_test.alloy": "package main\n\nfunc Skeleton() string { return \"x\" }\n",
	})
	r.run(d, 1, args("run ."), "undefined: Skeleton")

	// A name only in another system's test file isn't blamed on
	// that system: tests are left out everywhere.
	d = dir("testhelper", map[string]string{
		"main.alloy":                        mainPrint("Helper()"),
		"helper_" + otherOS + "_test.alloy": "package main\n\nfunc Helper() string { return \"x\" }\n",
	})
	out = r.run(d, 1, args("check ."), "undefined: Helper")
	if strings.Contains(out, "exists only on") {
		t.Errorf("test-file name blamed on another system:\n%s", out)
	}

	// --emit goes through no toolchain, but an explicit -target the
	// clang here won't build for still refuses.
	d = dir("emittarget", map[string]string{
		"main.alloy": "package main\n\nfunc main() {}\n",
	})
	r.run(d, 1, args("build --emit=mir -target="+otherOS+"/"+otherArch+" ."), "ALLOYC_CC")

	// A free function of the same name on the other system doesn't
	// blame a missing method: methods are recorded by receiver.
	d = dir("methodblame", map[string]string{
		"main.alloy":                    "package main\n\nimport (\n\t\"fmt\"\n\t\"./lib\"\n)\n\nfunc main() { w := lib.W{N: 1}; fmt.Println(w.OnlyDarwin()) }\n",
		"lib/lib.alloy":                 "package lib\n\ntype W struct { N int }\n",
		"lib/lib_" + otherOS + ".alloy": "package lib\n\nfunc OnlyDarwin() string { return \"y\" }\n",
	})
	out = r.run(d, 1, args("check ."), "has no field or method OnlyDarwin")
	if strings.Contains(out, "exists only on") {
		t.Errorf("missing method blamed on another system:\n%s", out)
	}
	d = dir("methodhelp", map[string]string{
		"main.alloy":                    "package main\n\nimport (\n\t\"fmt\"\n\t\"./lib\"\n)\n\nfunc main() { w := lib.W{N: 1}; fmt.Println(w.OnlyDarwin()) }\n",
		"lib/lib.alloy":                 "package lib\n\ntype W struct { N int }\n",
		"lib/lib_" + otherOS + ".alloy": "package lib\n\nfunc (w W) OnlyDarwin() string { return \"x\" }\n",
	})
	r.run(d, 1, args("check ."), "OnlyDarwin exists only on "+otherOS)

	// doc: a symbol only on a system the package doesn't check on
	// (its file doesn't check there) is reported as such, not as
	// unknown for the host's reason.
	d = dir("docfailed", map[string]string{
		"w.alloy":                 "package foo\n\ntype W struct { Name string }\n",
		"a_" + hostOS + ".alloy":  "package foo\n\nfunc (w W) Area() string { return w.Name.clone() }\n",
		"b_" + otherOS + ".alloy": "package foo\n\nfunc (w W) OnlyOther() string { return undefinedOther() }\n",
	})
	got = r.run(d, 0, args("doc ."))
	for _, want := range []string{"Area", "OnlyOther", "another system"} {
		if !strings.Contains(got, want) {
			t.Errorf("doc has no %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "doesn't use them itself") {
		t.Errorf("doc reports the other-system symbol as host-unknown:\n%s", got)
	}

	// Naming one file: a sibling for another checked system is
	// where a used name may be declared, and the error says so.
	d = dir("explicitfile", map[string]string{
		"app_" + otherOS + ".alloy":   "package main\n\nimport \"fmt\"\n\nfunc main() { fmt.Println(helper()) }\n",
		"helper_" + hostOS + ".alloy": "package main\n\nfunc helper() string { return \"x\" }\n",
	})
	r.run(d, 1, args("check -target="+otherOS+" app_"+otherOS+".alloy"), "exists only on "+hostOS)

}
