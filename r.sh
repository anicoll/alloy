for f in *.alloy; do echo "== ${f%.alloy}: $(/tmp/alloyc-d2 run --sanitize $f 2>&1 | grep -v '^ ' | tr '\n' '|' | sed 's/[a-z0-9_]*\.alloy://g' | cut -c1-500)"; done
