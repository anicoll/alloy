package main

import ("fmt"; _ "embed"; "hash/crc32")

//go:embed main.go
var src []byte
func main() {
	for i := 0; i < 2; i++ {
		b := make([]byte, 100+i)
		b[1] = 2
		fmt.Println(crc32.ChecksumIEEE(b), len(src), crc32.ChecksumIEEE(src))
	}
}
