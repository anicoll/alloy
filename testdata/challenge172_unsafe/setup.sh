#!/bin/sh
# Programs whose names some systems cannot store, so they are not committed
# and not in expectations.json. Each is a committed module with renamed files.
#
#	sh setup.sh OUTDIR
#
# Names that differ only in letter case are left out: go itself refuses them.
#
# Expected behaviour is that of the module each one is copied from, on every
# line of output: the site in the file with the kept buffer is must_retain.
#
#	backslash_test   mods/names, the keeping test is  keep\a_test.go
#	glob_test        mods/names, the keeping test is  keep*?_test.go
#	glob*?dir        mods/bytes [x], in a directory with * and ?
#	back\slash dir   mods/bytes [x], in a directory with a backslash
#	quote"dir        mods/bytes [x], in a directory with a double quote
#	backslash_files  mods/a=b@c, "work a.go" keeps; one of the others is  work\a.go
#	colon_files      mods/a=b@c, "work a.go" keeps; one of the others is
#	                 "work a.go:6:8.go", which reads like a position in the first
#	newline_files    mods/a=b@c, "work a.go" keeps; one of the others is
#	                 "work", a newline, "a.go"
#	colon:7:8 dir    mods/bytes [x], in a directory that ends like a position
set -eu
src=$(cd "$(dirname "$0")" && pwd)/mods
out=$1
mkdir -p "$out"
new() { cp -r "$src/$1" "$out/$2"; }

new names backslash_test
mv "$out/backslash_test/keep [1] ø@v=2_test.go" "$out/backslash_test/keep\\a_test.go"
new names glob_test
mv "$out/glob_test/keep [1] ø@v=2_test.go" "$out/glob_test/keep*?_test.go"
new 'bytes [x]' 'glob*?dir'
new 'bytes [x]' 'back\slash dir'
new 'bytes [x]' 'quote"dir'
new 'bytes [x]' 'colon:7:8 dir'
new 'a=b@c' backslash_files
mv "$out/backslash_files/work_a.go" "$out/backslash_files/work\\a.go"
new 'a=b@c' colon_files
mv "$out/colon_files/work_a.go" "$out/colon_files/work a.go:6:8.go"
new 'a=b@c' newline_files
mv "$out/newline_files/work_a.go" "$out/newline_files/work
a.go"
