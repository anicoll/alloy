# B172-22: a package that `./...` skips is never asked about

**Severity:** gap in the evidence, no defect. The program keeps its behaviour, and the file of the kept buffer is unchanged. **State:** expected to stay open.

`ux_path_hidden_dirs_retain` keeps a buffer in the package `_work`. The go command leaves directories that begin with `_` or `.` out of `./...`, so the tools are never asked about it and their report cannot name the site.

A case may accept such a gap only while its program is the stock program. Here `work`, which holds the same code without the retention, is rewritten, as its expectation allows. So the record stays incomplete, on record here, and fails when another tree is checked.

Replay, from the repository root. A second argument names another Alloy tree to build the tool from.

```sh
sh docs/research/172/discrepancies/replay.sh B172-22
```

The emitted source is in [`generated.diff`](generated.diff).

**Plan and events.** There are none: the tools are never asked about the package. That is the finding.
