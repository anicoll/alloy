#!/bin/bash
# check.sh PROGDIR(with main.go) : result per golife version
d=$1; shift; F=${@:--growth -typed -regions -stack-filter=false}
cd $d; go build -o /tmp/reva5/ck.exe . && a=$(/tmp/reva5/ck.exe 2>&1); 
for g in base 260b5be e59920e f9f4d29 head; do rm -rf /tmp/reva5/ckov; /tmp/reva5/bin/golife-$g reuse -format json -out /tmp/reva5/ckov $F . >/tmp/reva5/ck.json 2>/dev/null; n=$(grep -c '"transformed": true' /tmp/reva5/ck.json)
if [ -f /tmp/reva5/ckov/overlay.json ]; then go build -overlay=/tmp/reva5/ckov/overlay.json -o /tmp/reva5/ck2.exe . && b=$(/tmp/reva5/ck2.exe 2>&1); [ "$a" == "$b" ] && echo -n "$g:same($n) " || echo -n "$g:DIFF($n) "; else echo -n "$g:declined "; fi; done; echo
