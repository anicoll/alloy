// Command arch008_appendgen rotates slice variables in a loop, so the
// borrowed storage of ext needs one fixpoint round per variable to reach
// the append (ARCH-008). Generated: do not edit by hand.
package main

//go:noinline
func short(ext []byte, k int) int {
	a0 := make([]byte, 0, 8)
	a1 := make([]byte, 0, 8)
	a2 := ext
	t := 0
	for i := 0; i < k; i++ {
		a0 = append(a0, 1)
		t += len(a0)
		a0, a1, a2 = a1, a2, a0
	}
	return t
}

//go:noinline
func long(ext []byte, k int) int {
	a0 := make([]byte, 0, 8)
	a1 := make([]byte, 0, 8)
	a2 := make([]byte, 0, 8)
	a3 := make([]byte, 0, 8)
	a4 := make([]byte, 0, 8)
	a5 := make([]byte, 0, 8)
	a6 := make([]byte, 0, 8)
	a7 := make([]byte, 0, 8)
	a8 := make([]byte, 0, 8)
	a9 := make([]byte, 0, 8)
	a10 := make([]byte, 0, 8)
	a11 := make([]byte, 0, 8)
	a12 := make([]byte, 0, 8)
	a13 := make([]byte, 0, 8)
	a14 := make([]byte, 0, 8)
	a15 := make([]byte, 0, 8)
	a16 := make([]byte, 0, 8)
	a17 := make([]byte, 0, 8)
	a18 := make([]byte, 0, 8)
	a19 := make([]byte, 0, 8)
	a20 := make([]byte, 0, 8)
	a21 := make([]byte, 0, 8)
	a22 := make([]byte, 0, 8)
	a23 := make([]byte, 0, 8)
	a24 := make([]byte, 0, 8)
	a25 := make([]byte, 0, 8)
	a26 := make([]byte, 0, 8)
	a27 := make([]byte, 0, 8)
	a28 := make([]byte, 0, 8)
	a29 := make([]byte, 0, 8)
	a30 := make([]byte, 0, 8)
	a31 := make([]byte, 0, 8)
	a32 := make([]byte, 0, 8)
	a33 := make([]byte, 0, 8)
	a34 := make([]byte, 0, 8)
	a35 := make([]byte, 0, 8)
	a36 := make([]byte, 0, 8)
	a37 := make([]byte, 0, 8)
	a38 := make([]byte, 0, 8)
	a39 := make([]byte, 0, 8)
	a40 := make([]byte, 0, 8)
	a41 := make([]byte, 0, 8)
	a42 := make([]byte, 0, 8)
	a43 := make([]byte, 0, 8)
	a44 := make([]byte, 0, 8)
	a45 := make([]byte, 0, 8)
	a46 := make([]byte, 0, 8)
	a47 := make([]byte, 0, 8)
	a48 := make([]byte, 0, 8)
	a49 := make([]byte, 0, 8)
	a50 := make([]byte, 0, 8)
	a51 := make([]byte, 0, 8)
	a52 := make([]byte, 0, 8)
	a53 := make([]byte, 0, 8)
	a54 := make([]byte, 0, 8)
	a55 := make([]byte, 0, 8)
	a56 := make([]byte, 0, 8)
	a57 := make([]byte, 0, 8)
	a58 := make([]byte, 0, 8)
	a59 := make([]byte, 0, 8)
	a60 := make([]byte, 0, 8)
	a61 := make([]byte, 0, 8)
	a62 := make([]byte, 0, 8)
	a63 := make([]byte, 0, 8)
	a64 := make([]byte, 0, 8)
	a65 := make([]byte, 0, 8)
	a66 := make([]byte, 0, 8)
	a67 := make([]byte, 0, 8)
	a68 := make([]byte, 0, 8)
	a69 := ext
	t := 0
	for i := 0; i < k; i++ {
		a0 = append(a0, 1)
		t += len(a0)
		a0, a1, a2, a3, a4, a5, a6, a7, a8, a9, a10, a11, a12, a13, a14, a15, a16, a17, a18, a19, a20, a21, a22, a23, a24, a25, a26, a27, a28, a29, a30, a31, a32, a33, a34, a35, a36, a37, a38, a39, a40, a41, a42, a43, a44, a45, a46, a47, a48, a49, a50, a51, a52, a53, a54, a55, a56, a57, a58, a59, a60, a61, a62, a63, a64, a65, a66, a67, a68, a69 = a1, a2, a3, a4, a5, a6, a7, a8, a9, a10, a11, a12, a13, a14, a15, a16, a17, a18, a19, a20, a21, a22, a23, a24, a25, a26, a27, a28, a29, a30, a31, a32, a33, a34, a35, a36, a37, a38, a39, a40, a41, a42, a43, a44, a45, a46, a47, a48, a49, a50, a51, a52, a53, a54, a55, a56, a57, a58, a59, a60, a61, a62, a63, a64, a65, a66, a67, a68, a69, a0
	}
	return t
}

func main() {
	ext := make([]byte, 0, 64)
	println(short(ext, 2000), long(ext, 2000))
}
