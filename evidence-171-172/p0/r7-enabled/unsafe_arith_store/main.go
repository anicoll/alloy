package main

import ("fmt"; "unsafe")

type reader struct{ cur *byte }
var rs []*reader
func (r *reader) at(b []byte, off uintptr) { r.cur = (*byte)(unsafe.Pointer(uintptr(unsafe.Pointer(&b[0])) + off)) }
func main() {
	for i := 0; i < 4; i++ {
		b := make([]byte, 103-i)
		c := make([]byte, 103-i)
		b[3], c[2] = byte('a'+i), byte('A'+i)
		r := new(reader)
		r.at(b, 3)
		s := new(reader)
		s.at(c, 2)
		rs = append(rs, r, s)
	}
	for _, r := range rs { fmt.Print(*r.cur, " ") }
	fmt.Println()
}
