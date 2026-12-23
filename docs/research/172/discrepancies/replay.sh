#!/bin/sh
# Shows one finding: what stock Go prints, what the program prints after the
# rewrite, and whether the rewrite is the one on record.
#
#	sh docs/research/172/discrepancies/replay.sh B172-9 [ALLOY_TREE]
#
# The tool is built from ALLOY_TREE, by default this repository. With -w as the
# third argument the diff is written to generated.diff instead of compared.
set -eu
here=$(cd "$(dirname "$0")" && pwd)
repo=$(cd "$here/../../../.." && pwd)
id=${1:?name a report, for example B172-9}
tree=${2:-$repo}
# directory below testdata, flags, what the tool is asked about, how it is shown
show=run of=
case $id in
B172-8) dir=challenge172_loops flags=-regions ask=./lx_r_conditional_retain ;;
B172-9) dir=challenge172_generic flags= ask=./gx_bytes_iface_retain ;;
B172-10) dir=challenge172_generic flags= ask=./gx_bytes_libonly_retain/lib of=./gx_bytes_libonly_retain ;;
B172-11) dir=challenge172_generic flags=-slots ask=./gx_slots_tableiface_retain ;;
B172-12) dir=challenge172_generic flags=-slots ask=./gx_slots_tableinit_retain ;;
B172-13) dir=challenge172_generic flags=-slots ask=./gx_slots_broadcast_retain ;;
B172-14) dir=challenge172_generic flags=-typed ask=./gx_typed_genericrec_safe ;;
B172-15) dir=challenge172_names flags= ask=./nx_copy_param_shadow ;;
B172-16) dir=challenge172_names flags=-typed ask=./nx_t_owner_first ;;
B172-17) dir=challenge172_names flags=-typed ask=./nx_t_new_value ;;
B172-18) dir=challenge172_names flags= ask=./nx_two_value_shadow ;;
B172-19) dir=challenge172_unsafe flags= ask=./ux_bytes_twostep_retain ;;
B172-20) dir=challenge172_unsafe flags= ask=./ux_bytes_len_runeshift_safe ;;
B172-20-loud) dir=challenge172_unsafe flags= ask=./ux_bytes_len_floatshift_safe ;;
B172-21) dir=challenge172_unsafe/mods/promoted flags= ask=./... show='test -count=1' ;;
B172-23) dir=challenge172_cells flags=-typed ask=./cx_typed_selfphi_retain ;;
B172-24) dir=challenge172_cells flags= ask=./cx_bytes_retload_retain ;;
B172-25) dir=challenge172_cells/cx_tf_string_retain flags= ask=./... show='test -count=1' ;;
B172-22) dir=challenge172_unsafe/mods/hidden flags= ask=./... of=. ;;
*) echo "$id: no replay here, see its README" >&2; exit 2 ;;
esac
of=${of:-$ask}
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
export GOWORK=off
(cd "$tree" && go build -o "$work/golife" ./cmd/golife)
cd "$repo/testdata/$dir"
echo "== stock: go $show $of"
go $show "$of" 2>&1 || echo "exit status $?"
echo "== golife reuse $flags $ask"
"$work/golife" reuse -format=json $flags -out "$work/out" "$ask" >"$work/report" 2>"$work/err" || echo "exit status $?"
grep -E '"(position|transformed|reason|compiled|compile_error)":' "$work/report" || true
grep -E '^(panic|golife)' "$work/err" | head -5 || true
: >"$work/diff"
if [ -f "$work/out/overlay.json" ]; then
	echo "== rewritten: go $show -overlay $of"
	go $show -overlay "$work/out/overlay.json" "$of" 2>&1 || echo "exit status $?"
	# "from": "to", one pair on a line
	sed -n 's/^ *"\(\/.*\)": "\(.*\)",\{0,1\}$/\1\n\2/p' "$work/out/overlay.json" | while IFS= read -r from && IFS= read -r to; do
		name=${from#"$PWD"/}
		diff -u --label "a/$name" --label "b/$name" "$from" "$to" >>"$work/diff" || true
	done
fi
case $id in
*-loud) record=$here/${id%-loud}/generated-loud.diff ;;
*) record=$here/$id/generated.diff ;;
esac
if [ "${3:-}" = -w ]; then
	[ ! -s "$work/diff" ] || cp "$work/diff" "$record"
elif [ ! -s "$work/diff" ]; then
	echo "== the tool writes no changed source"
elif cmp -s "$work/diff" "$record"; then
	echo "== the rewrite is that of ${record#"$repo"/}"
else
	echo "== the rewrite:"
	cat "$work/diff"
fi
