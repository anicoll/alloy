package processor

var kept []byte

// Consume publishes its argument to a package-level variable.
func Consume(data []byte) int {
	kept = data
	return int(data[0])
}

// Recurse is a recursive group that passes its argument along.
func Recurse(data []byte, n int) int {
	if n == 0 {
		return int(data[0])
	}
	return Recurse(data, n-1)
}
