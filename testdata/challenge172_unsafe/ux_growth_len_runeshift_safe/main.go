// ux_growth_len_runeshift_safe: the appended zeros come from make([]byte,
// '0'<<s>>s), 48 bytes whatever s is.
package main

import "fmt"

func tally(b []byte) int {
	t := 0
	for _, x := range b {
		t += int(x)
	}
	return t
}

func run(shifts []uint) int {
	total := 0
	for i, s := range shifts {
		var buf []byte
		buf = append(buf, make([]byte, '0'<<s>>s)...)
		buf = append(buf, 1.0<<(s&3))
		total = total*7 + len(buf) + 1000*tally(buf) + i
	}
	return total
}

func main() {
	fmt.Println(run([]uint{0, 28, 40, 1}))
}
