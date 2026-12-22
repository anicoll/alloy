// Package runner is a dependency: its body is not analysed.
package runner

// All runs t.
func All[T interface{ Run(int) }](t T, n int) { t.Run(n) }
