package main

import ("fmt"; "unsafe")

type rec struct{ name string; next *rec; n int }
func field(r *rec) *int { return (*int)(unsafe.Pointer(uintptr(unsafe.Pointer(r)) + unsafe.Offsetof(r.n))) }
func main() {
	var ps []*int
	for i := 0; i < 4; i++ {
		r := &rec{name: "x", n: i * i}
		ps = append(ps, field(r))
	}
	for _, p := range ps { fmt.Print(*p, " ") }
	fmt.Println()
}
