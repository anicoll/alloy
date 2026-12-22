// nx_g_hook_variable: the program replaces the library hook with one that keeps the slice.
// Analysed: ./nx_g_hook_variable/lib. Run: ./nx_g_hook_variable/app.
// Package lib has a replaceable hook.
package lib

// Hook sees each row.
var Hook = func([]byte) {}

// Each grows one buffer per row.
func Each(rows []string) {
	for _, row := range rows {
		var buf []byte
		buf = append(buf, row...)
		Hook(buf)
	}
}
