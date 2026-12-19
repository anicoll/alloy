package inner

// Twice allocates a temporary.
func Twice(n int) int {
	tmp := make([]int, n)
	return len(tmp) * 2
}
