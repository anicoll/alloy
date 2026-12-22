#!/usr/bin/env python3
"""Reduce a `golife coverage -reclamation -format=json` report to what the
issue #128 tables need: every aggregate, the lines whose bytes several sites
share, and the sites that allocated bytes in the profiled run. Sites with no
bytes of their own are counted by class, not listed.

usage: compact.py < full.json > compact.json
"""
import json, sys

rep = json.load(sys.stdin)
rc = rep["reclamation"]
zero = {}
for s in rc["sites"]:
    if s["bytes"] == 0:
        zero[s["primary"]] = zero.get(s["primary"], 0) + 1
rc["sites"] = sorted((s for s in rc["sites"] if s["bytes"] > 0), key=lambda s: (-s["bytes"], s["allocation_id"]))
rc["sites_without_profiled_bytes"] = zero
out = {k: rep[k] for k in ("tool", "version", "build", "profile", "runtime", "unmatched_by_kind", "ambiguous_bytes", "unmatched_bytes") if k in rep}
out["reclamation"] = rc
json.dump(out, sys.stdout, indent=1)
print()
