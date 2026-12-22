// Command cf005 holds call chains shallower and deeper than the 12-round
// limit of effects.ComputeAll (CF-005).
package main

var sink []byte

func shallow0(p []byte) { shallow1(p) }
func shallow1(p []byte) { shallow2(p) }
func shallow2(p []byte) { shallow3(p) }
func shallow3(p []byte) { shallow4(p) }
func shallow4(p []byte) { shallow5(p) }
func shallow5(p []byte) { p[0]++ }

func deep0(p []byte)  { deep1(p) }
func deep1(p []byte)  { deep2(p) }
func deep2(p []byte)  { deep3(p) }
func deep3(p []byte)  { deep4(p) }
func deep4(p []byte)  { deep5(p) }
func deep5(p []byte)  { deep6(p) }
func deep6(p []byte)  { deep7(p) }
func deep7(p []byte)  { deep8(p) }
func deep8(p []byte)  { deep9(p) }
func deep9(p []byte)  { deep10(p) }
func deep10(p []byte) { deep11(p) }
func deep11(p []byte) { deep12(p) }
func deep12(p []byte) { deep13(p) }
func deep13(p []byte) { deep14(p) }
func deep14(p []byte) { deep15(p) }
func deep15(p []byte) { deep16(p) }
func deep16(p []byte) { deep17(p) }
func deep17(p []byte) { deep18(p) }
func deep18(p []byte) { deep19(p) }
func deep19(p []byte) { deep20(p) }
func deep20(p []byte) { p[0]++ }

func retain0(p []byte)  { retain1(p) }
func retain1(p []byte)  { retain2(p) }
func retain2(p []byte)  { retain3(p) }
func retain3(p []byte)  { retain4(p) }
func retain4(p []byte)  { retain5(p) }
func retain5(p []byte)  { retain6(p) }
func retain6(p []byte)  { retain7(p) }
func retain7(p []byte)  { retain8(p) }
func retain8(p []byte)  { retain9(p) }
func retain9(p []byte)  { retain10(p) }
func retain10(p []byte) { retain11(p) }
func retain11(p []byte) { retain12(p) }
func retain12(p []byte) { retain13(p) }
func retain13(p []byte) { retain14(p) }
func retain14(p []byte) { retain15(p) }
func retain15(p []byte) { retain16(p) }
func retain16(p []byte) { retain17(p) }
func retain17(p []byte) { retain18(p) }
func retain18(p []byte) { retain19(p) }
func retain19(p []byte) { retain20(p) }
func retain20(p []byte) { sink = p }

func main() {
	b := make([]byte, 1)
	shallow0(b)
	deep0(b)
	retain0(b)
	println(len(sink))
}
