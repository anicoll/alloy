// calls_depth66_retain: the function at depth 66 stores the buffer in a global.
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

func d1(b []byte) int  { return d2(b) + 1 }
func d2(b []byte) int  { return d3(b) + 1 }
func d3(b []byte) int  { return d4(b) + 1 }
func d4(b []byte) int  { return d5(b) + 1 }
func d5(b []byte) int  { return d6(b) + 1 }
func d6(b []byte) int  { return d7(b) + 1 }
func d7(b []byte) int  { return d8(b) + 1 }
func d8(b []byte) int  { return d9(b) + 1 }
func d9(b []byte) int  { return d10(b) + 1 }
func d10(b []byte) int { return d11(b) + 1 }
func d11(b []byte) int { return d12(b) + 1 }
func d12(b []byte) int { return d13(b) + 1 }
func d13(b []byte) int { return d14(b) + 1 }
func d14(b []byte) int { return d15(b) + 1 }
func d15(b []byte) int { return d16(b) + 1 }
func d16(b []byte) int { return d17(b) + 1 }
func d17(b []byte) int { return d18(b) + 1 }
func d18(b []byte) int { return d19(b) + 1 }
func d19(b []byte) int { return d20(b) + 1 }
func d20(b []byte) int { return d21(b) + 1 }
func d21(b []byte) int { return d22(b) + 1 }
func d22(b []byte) int { return d23(b) + 1 }
func d23(b []byte) int { return d24(b) + 1 }
func d24(b []byte) int { return d25(b) + 1 }
func d25(b []byte) int { return d26(b) + 1 }
func d26(b []byte) int { return d27(b) + 1 }
func d27(b []byte) int { return d28(b) + 1 }
func d28(b []byte) int { return d29(b) + 1 }
func d29(b []byte) int { return d30(b) + 1 }
func d30(b []byte) int { return d31(b) + 1 }
func d31(b []byte) int { return d32(b) + 1 }
func d32(b []byte) int { return d33(b) + 1 }
func d33(b []byte) int { return d34(b) + 1 }
func d34(b []byte) int { return d35(b) + 1 }
func d35(b []byte) int { return d36(b) + 1 }
func d36(b []byte) int { return d37(b) + 1 }
func d37(b []byte) int { return d38(b) + 1 }
func d38(b []byte) int { return d39(b) + 1 }
func d39(b []byte) int { return d40(b) + 1 }
func d40(b []byte) int { return d41(b) + 1 }
func d41(b []byte) int { return d42(b) + 1 }
func d42(b []byte) int { return d43(b) + 1 }
func d43(b []byte) int { return d44(b) + 1 }
func d44(b []byte) int { return d45(b) + 1 }
func d45(b []byte) int { return d46(b) + 1 }
func d46(b []byte) int { return d47(b) + 1 }
func d47(b []byte) int { return d48(b) + 1 }
func d48(b []byte) int { return d49(b) + 1 }
func d49(b []byte) int { return d50(b) + 1 }
func d50(b []byte) int { return d51(b) + 1 }
func d51(b []byte) int { return d52(b) + 1 }
func d52(b []byte) int { return d53(b) + 1 }
func d53(b []byte) int { return d54(b) + 1 }
func d54(b []byte) int { return d55(b) + 1 }
func d55(b []byte) int { return d56(b) + 1 }
func d56(b []byte) int { return d57(b) + 1 }
func d57(b []byte) int { return d58(b) + 1 }
func d58(b []byte) int { return d59(b) + 1 }
func d59(b []byte) int { return d60(b) + 1 }
func d60(b []byte) int { return d61(b) + 1 }
func d61(b []byte) int { return d62(b) + 1 }
func d62(b []byte) int { return d63(b) + 1 }
func d63(b []byte) int { return d64(b) + 1 }
func d64(b []byte) int { return d65(b) + 1 }
func d65(b []byte) int { return d66(b) + 1 }

func d66(b []byte) int {
	if kept == nil {
		kept = b
	}
	return tally(b)
}

func run(sizes []int) int {
	total := 0
	for i, n := range sizes {
		b := make([]byte, n)
		fill(b, byte('a'+i))
		total += d1(b)
	}
	return total
}

func main() {
	fmt.Println(run([]int{40, 33, 48, 40}))
	fmt.Println(string(kept))
}
