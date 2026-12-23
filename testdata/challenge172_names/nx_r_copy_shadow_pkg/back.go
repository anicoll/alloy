package main

func copy(dst []byte, src string) int {
	for i := len(src) - 1; i >= 0; i -= 2 {
		dst[i] = src[i]
	}
	return len(src)
}
