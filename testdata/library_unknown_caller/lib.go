package lib

// Library mode: Build is exported and has no caller inside the
// analysed world. Its result may be retained by unknown callers, so
// no release is proved (conditional summaries only in design terms).
func Build(n int) []byte {
	b := make([]byte, n)
	b[0] = 7
	return b
}

func Consume(p []byte, out chan<- byte) {
	v := p[0]
	out <- v
}
