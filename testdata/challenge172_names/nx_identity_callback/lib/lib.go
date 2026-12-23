// nx_identity_callback: the library returns the last result of a callback; the unseen callback returns the buffer it was given.
// Analysed: ./nx_identity_callback/lib. Run: ./nx_identity_callback/app.
// Package lib folds rows.
package lib

// Pick returns the callback result of the longest row.
func Pick(sizes []int, f func([]byte) []byte) []byte {
	var best []byte
	for i, n := range sizes {
		buf := make([]byte, n)
		for j := range buf {
			buf[j] = byte('a' + i)
		}
		if r := f(buf); len(r) > len(best) {
			best = r
		}
	}
	return best
}

// Upper is a callback that copies.
func Upper(b []byte) []byte {
	return []byte("<" + string(b) + ">")
}

// PickUpper is the only use in this package.
func PickUpper(sizes []int) []byte { return Pick(sizes, Upper) }
