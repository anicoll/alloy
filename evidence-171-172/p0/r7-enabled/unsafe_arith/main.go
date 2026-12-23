package main

import ("fmt"; "unsafe")

func second(b []byte) *byte { return (*byte)(unsafe.Pointer(uintptr(unsafe.Pointer(&b[0])) + 1)) }
func main() {
	var ps []*byte
	for i := 0; i < 4; i++ {
		b := make([]byte, 103-i)
		b[1] = byte('a' + i)
		ps = append(ps, second(b))
	}
	for _, p := range ps { fmt.Print(*p, " ") }
	fmt.Println()
}
