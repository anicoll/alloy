// nx_hook_variable: the library calls a package variable; the program replaces it with a function that keeps.
// Analysed: ./nx_hook_variable/lib. Run: ./nx_hook_variable/app.
// Package lib has a replaceable hook.
package lib

// Hook sees each row. The default ignores it.
var Hook = ignore

func ignore(b []byte) {}

// Each hands one buffer per size to Hook.
func Each(sizes []int) {
	for i, n := range sizes {
		buf := make([]byte, n)
		for j := range buf {
			buf[j] = byte('a' + i)
		}
		Hook(buf)
	}
}
