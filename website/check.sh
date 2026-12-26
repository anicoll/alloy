#!/usr/bin/env bash
# Checks a built site (default: website/public). Fails on missing pages,
# unresolved .md / ../ links, or an empty search index. Run after
#   hugo --config website/hugo.toml --destination website/public
set -euo pipefail
dir=${1:-website/public}

for page in index language/index language/tour/index language/spec/index \
            language/packages/index language/stability/index language/concurrency/index language/std/index \
            language/std/strings/index language/std/fmt/index \
            language/std/container/deque/index language/std/os/exec/index \
            language/performance/index language/contracts/index \
            language/hir-notes/index language/mir-notes/index 404; do
  test -f "$dir/$page.html" || { echo "missing $dir/$page.html"; exit 1; }
done

# Source docs use sibling .md and ../ links; the render-link hook must
# have rewritten every one of them.
if grep -rE 'href="[^"]*\.md(["#])|href="\.\./' "$dir" --include='*.html' > /dev/null; then
  echo "unresolved source link in built site:" >&2
  grep -rE 'href="[^"]*\.md(["#])|href="\.\./' "$dir" --include='*.html' >&2
  exit 1
fi

python3 - "$dir/index.json" <<'PY'
import json, sys
pages = json.load(open(sys.argv[1]))
assert pages, "empty search index"
assert all(p["title"] and p["url"].endswith("/") for p in pages), pages
print(f"search index: {len(pages)} pages")
PY
