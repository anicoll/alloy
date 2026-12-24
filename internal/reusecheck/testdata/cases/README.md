# Fixtures for a checker of unsafe memory reuse

Each `<case>/main.go` marks its fault: `// want CODE` (definite) or `// maybe CODE` (possible), and `// also CODE` for a second finding with the same cause. `<case>_ok` is its correct twin. Outputs are identical across 20 runs of a `go build` binary, without -race (race mode drops pool items at random).

Marking choices: stale_reuse marks the reuse line (`buf = buf[:n]`); a goroutine escape marks the `go` line; dp_defer marks the `defer` line (that Put runs second); uap_closure marks the call, not the read inside the closure.

| case | code | faulty output | correct output |
|---|---|---|---|
| dp_defer | double_put | `alicebob alicebob` | `alice bob` |
| dp_direct | double_put | `alicebob alicebob` | `alice bob` |
| dp_helper_branch | double_put | `alicebob alicebob` | `alice bob` |
| dp_loop | double_put | `alicebob alicebob` | `alice bob` |
| ebp_chan | escaped_before_put | `bobce` | `alice` |
| ebp_field | escaped_before_put | `bobce` | `alice` |
| ebp_global | escaped_before_put | `bob` | `alice` |
| ebp_goroutine | escaped_before_put | `bob` | `alice` |
| ebp_map | escaped_before_put | `value-bobce` | `value-alice` |
| rap_defer_bytes | returned_after_put | `bobce bob` | `alice bob` |
| rap_direct | returned_after_put | `bobce bob` | `alice bob` |
| rap_identity_helper | returned_after_put | `bobce bob` | `alice bob` |
| rap_method_wrapper | returned_after_put | `bob bob` | `ali bob` |
| sr_direct | stale_reuse | `bobce bob` | `alice bob` |
| sr_field_method | stale_reuse | `bobce bob` | `alice bob` |
| sr_loop | stale_reuse | `[bobce bob]` | `[alice bob]` |
| sr_prefix | stale_reuse | `id:bobce id:bob` | `id:alice id:bob` |
| uap_branch | use_after_put | `other` | `alice` |
| uap_bytes_alias | use_after_put | `bobce` | `alice` |
| uap_closure | use_after_put | `bob` | `alice` |
| uap_direct | use_after_put | `bob/bob` | `alice/bob` |
| uap_helper_elem | use_after_put | `Xob` | `bob` |
| uap_loop | use_after_put | `other:bob` | `other:` |

## Could not make misbehave

None.
