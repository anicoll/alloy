package main

import (
	"fmt"
	"strconv"
	"strings"
)

func main() {
	check := 0
	for round := 0; round < 5; round++ {
		var b strings.Builder
		for i := 0; i < 500000; i++ {
			b.WriteString(strconv.Itoa(i + round))
			b.WriteByte(',')
		}
		s := b.String()
		for i := 0; i < len(s); i++ {
			check = (check*31 + int(s[i])) % 1000000007
		}
		var tb strings.Builder
		for i := 0; i < 100000; i++ {
			tb.WriteString("ab")
		}
		t := tb.String()
		fmt.Println(len(s), len(t), check)
	}
}
