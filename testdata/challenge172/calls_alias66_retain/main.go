// calls_alias66_retain: the last of 66 call-result aliases is stored in a global.
package main

import "fmt"

func fill(b []byte, v byte) {
	for i := range b {
		b[i] = v
	}
}

func tally(b []byte) int {
	t := 0
	for _, x := range b {
		t += int(x)
	}
	return t
}

var kept []byte

// clip drops the last byte, so every call result is a different header on the
// same storage.
func clip(b []byte) []byte { return b[:len(b)-1] }

func follow(b []byte) int {
	a1 := clip(b)
	a2 := clip(a1)
	a3 := clip(a2)
	a4 := clip(a3)
	a5 := clip(a4)
	a6 := clip(a5)
	a7 := clip(a6)
	a8 := clip(a7)
	a9 := clip(a8)
	a10 := clip(a9)
	a11 := clip(a10)
	a12 := clip(a11)
	a13 := clip(a12)
	a14 := clip(a13)
	a15 := clip(a14)
	a16 := clip(a15)
	a17 := clip(a16)
	a18 := clip(a17)
	a19 := clip(a18)
	a20 := clip(a19)
	a21 := clip(a20)
	a22 := clip(a21)
	a23 := clip(a22)
	a24 := clip(a23)
	a25 := clip(a24)
	a26 := clip(a25)
	a27 := clip(a26)
	a28 := clip(a27)
	a29 := clip(a28)
	a30 := clip(a29)
	a31 := clip(a30)
	a32 := clip(a31)
	a33 := clip(a32)
	a34 := clip(a33)
	a35 := clip(a34)
	a36 := clip(a35)
	a37 := clip(a36)
	a38 := clip(a37)
	a39 := clip(a38)
	a40 := clip(a39)
	a41 := clip(a40)
	a42 := clip(a41)
	a43 := clip(a42)
	a44 := clip(a43)
	a45 := clip(a44)
	a46 := clip(a45)
	a47 := clip(a46)
	a48 := clip(a47)
	a49 := clip(a48)
	a50 := clip(a49)
	a51 := clip(a50)
	a52 := clip(a51)
	a53 := clip(a52)
	a54 := clip(a53)
	a55 := clip(a54)
	a56 := clip(a55)
	a57 := clip(a56)
	a58 := clip(a57)
	a59 := clip(a58)
	a60 := clip(a59)
	a61 := clip(a60)
	a62 := clip(a61)
	a63 := clip(a62)
	a64 := clip(a63)
	a65 := clip(a64)
	a66 := clip(a65)
	if kept == nil {
		kept = a66
	}
	return tally(a66)
}

func run(sizes []int) int {
	total := 0
	for i, n := range sizes {
		b := make([]byte, n)
		fill(b, byte('a'+i))
		total += follow(b)
	}
	return total
}

func main() {
	fmt.Println(run([]int{96, 96, 96}))
	fmt.Println(string(kept))
}
