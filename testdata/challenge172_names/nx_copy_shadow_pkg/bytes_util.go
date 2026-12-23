package main

func copy(dst, src []byte) int {
	for i := 0; i < len(src); i += 2 {
		dst[i] = src[i]
	}
	return len(src)
}
