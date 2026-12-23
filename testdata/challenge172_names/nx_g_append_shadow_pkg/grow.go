package main

func append(b []byte, s ...byte) []byte {
	n := len(b)
	if n+len(s)+1 > cap(b) {
		next := make([]byte, n, 32)
		copy(next, b)
		b = next
	}
	b = b[:n+len(s)+1]
	copy(b[n+1:], s)
	return b
}
